// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/mirror"
	"github.com/throcken-sh/throcken/internal/claims/source"
	"github.com/throcken-sh/throcken/internal/claims/store"
	"github.com/throcken-sh/throcken/internal/comb"
	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/dispatch"
	"github.com/throcken-sh/throcken/internal/forge"
	"github.com/throcken-sh/throcken/internal/layout"
)

// claimNow is the clock of every claims command. Tests replace it.
var claimNow = time.Now

// afterWrite runs after every successful claim write and before the re-list.
// Tests set it to inject a rival write. It is nil in production.
var afterWrite func()

// mirrorApplier is what a claims verb needs of the issue mirror.
type mirrorApplier = interface {
	Apply(context.Context, mirror.Event) mirror.Result
}

// mirrorFor returns the issue mirror of a repo and remote, or nil for none. It
// is nil off github.com, silently. Tests replace it with a recorder.
var mirrorFor = func(ctx context.Context, repo, remote string) mirrorApplier {
	m, warning := openMirror(repo, remote)
	if warning != "" {
		fmt.Fprintln(os.Stderr, "mirror: "+warning)
	}
	return m
}

var mirrorTimeout = 20 * time.Second

// openMirror builds the writer of a github.com remote. No config file is needed.
// A remote that is not github.com gives nil and no warning; missing auth gives
// nil and one.
func openMirror(repo, remote string) (mirrorApplier, string) {
	f, err := forge.New("github", forge.Options{RepoDir: repo, Remote: remote})
	if errors.Is(err, forge.ErrNoForgeAuth) {
		return nil, "skipped, no GitHub auth (gh login or GITHUB_TOKEN)"
	}
	if err != nil {
		return nil, ""
	}
	if w, ok := f.(forge.IssueWriter); ok {
		o := mirror.Options{}
		if st, err := store.New(store.Options{RepoDir: repo, Remote: remote}); err == nil {
			o.Window = &headTasks{repo: repo, store: st, remote: remote}
		}
		return mirror.New(w, o), ""
	}
	return nil, ""
}

// headTasks reads a Backlog.md or hive task file at the remote's default branch
// head, never from the working tree.
type headTasks struct {
	repo, remote string
	store        *store.Store
}

var githubRepoURL = regexp.MustCompile(`github\.com[:/]([^/]+/[^/]+?)(?:\.git)?/?$`)

func (h *headTasks) Task(ctx context.Context, rec claims.Record) (mirror.WindowTask, error) {
	snap, err := h.store.List(ctx)
	if err != nil || snap.Head == "" {
		return mirror.WindowTask{}, errors.New("no default branch head")
	}
	tree, err := source.OpenGitTree(ctx, h.repo, snap.Head)
	if errors.Is(err, source.ErrHeadMissing) {
		if err = h.store.FetchCommit(ctx, snap.Head); err == nil {
			tree, err = source.OpenGitTree(ctx, h.repo, snap.Head)
		}
	}
	if err != nil {
		return mirror.WindowTask{}, err
	}
	defer tree.Close()
	out, _ := exec.CommandContext(ctx, "git", "-C", h.repo, "remote", "get-url", h.remote).Output()
	var thisRepo string
	if m := githubRepoURL.FindStringSubmatch(strings.TrimSpace(string(out))); m != nil {
		thisRepo = m[1]
	}
	return readWindowTask(tree, rec, thisRepo)
}

// readWindowTask finds the file of rec in the tasks folder of t. A file that is
// not there (finished into completed/ or removed) is Gone. A reference to an
// issue of repo ("owner/repo") is written as #<n>; any other stays as written.
func readWindowTask(t source.Tree, rec claims.Record, repo string) (mirror.WindowTask, error) {
	if claims.IsHiveKey(rec.Key) {
		// A hive task is .throcken/hive/tasks/T-<n>.md; no Backlog.md folder is needed.
		// The title and stage rules are those of source's hive reader: the title is
		// the first "# T-<n>: " heading outside a backtick or tilde fence, the stage
		// the single "- **Stage:** " line. A missing, repeated or unknown stage is
		// neither Last nor Gone, so the window stays open and is rendered again.
		entries, err := t.ReadDir(layout.TasksDir)
		if errors.Is(err, source.ErrNotFound) {
			return mirror.WindowTask{Gone: true}, nil
		}
		if err != nil {
			return mirror.WindowTask{}, err
		}
		name := rec.Task + ".md"
		for _, e := range entries {
			if e.Kind != source.KindFile || e.Name != name {
				continue
			}
			data, err := t.Read(e)
			if err != nil {
				return mirror.WindowTask{}, err
			}
			w := mirror.WindowTask{Path: layout.TasksDir + "/" + name, SHA: e.ID, Body: string(data)}
			var fc byte
			var run, stages int
			var stage string
			bad, headed := false, false
			for _, l := range strings.Split(string(data), "\n") {
				if c := strings.ToLower(strings.TrimLeft(l, " \t")); strings.HasPrefix(c, "- **stage") || strings.HasPrefix(c, "stage:") {
					v, ok := strings.CutPrefix(l, "- **Stage:** ")
					bad = bad || !ok || len(l) > 64 || stages > 0 || !slices.Contains([]string{"backlog", "ready", "in-progress", "done"}, v)
					stage, stages = v, stages+1
				}
				s := strings.TrimLeft(l, " ")
				if n := len(s) - len(strings.TrimLeft(s, s[:min(1, len(s))])); len(l)-len(s) <= 3 && n >= 3 && (s[0] == '`' || s[0] == '~') {
					if fc == 0 {
						fc, run = s[0], n
						continue
					}
					if fc == s[0] && n >= run {
						fc = 0
						continue
					}
				}
				if fc == 0 && !headed && strings.HasPrefix(l, "# ") {
					headed = true
					if title, ok := strings.CutPrefix(l, "# "+rec.Task+": "); ok {
						w.Title = title
					}
				}
			}
			w.Last = !bad && stage == "done"
			return w, nil
		}
		return mirror.WindowTask{Gone: true}, nil
	}
	cfg, ok, _, err := source.ResolveBacklog(t)
	if err != nil || !ok {
		return mirror.WindowTask{}, errors.New("no backlog folder")
	}
	dir, prefix := cfg.Folder+"/tasks", strings.ToLower(rec.Task)+" - "
	entries, err := t.ReadDir(dir)
	if errors.Is(err, source.ErrNotFound) {
		return mirror.WindowTask{Gone: true}, nil
	}
	if err != nil {
		return mirror.WindowTask{}, err
	}
	for _, e := range entries {
		if e.Kind != source.KindFile || !strings.HasPrefix(strings.ToLower(e.Name), prefix) || !strings.HasSuffix(e.Name, ".md") {
			continue
		}
		data, err := t.Read(e)
		if err != nil {
			return mirror.WindowTask{}, err
		}
		fm, _ := source.ParseFrontMatter(data)
		if id, _ := fm.Scalar("id"); !strings.EqualFold(id, rec.Task) {
			continue
		}
		w := mirror.WindowTask{Path: dir + "/" + e.Name, SHA: e.ID}
		if rest, ok := strings.CutPrefix(strings.ReplaceAll(string(data), "\r\n", "\n"), "---\n"); ok {
			if _, body, ok := strings.Cut("\n"+rest, "\n---\n"); ok {
				w.Body = body
			}
		}
		status, _ := fm.Scalar("status")
		w.Last = len(cfg.Statuses) > 0 && strings.EqualFold(status, cfg.Statuses[len(cfg.Statuses)-1])
		refs, _ := fm.List("references")
		for _, r := range refs {
			if u, ok := strings.CutPrefix(r, "https://github.com/"+repo+"/issues/"); ok && repo != "" {
				r = "#" + u
			}
			w.References = append(w.References, r)
		}
		return w, nil
	}
	return mirror.WindowTask{Gone: true}, nil
}

// mirrorAfter shows a claim event on its issue. It runs after the claim is
// final, is bounded by mirrorTimeout and cannot change any result: warnings go
// to stderr and nothing else comes back.
func mirrorAfter(ctx context.Context, env *claimEnv, ev mirror.Event) {
	if ctx.Err() != nil || claims.IsHiveKey(ev.Rec.Key) {
		return
	}
	if !env.mirrorOpen {
		env.mirror, env.mirrorOpen = mirrorFor(ctx, env.root, env.remote), true
	}
	if env.mirror == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, mirrorTimeout)
	defer cancel()
	ev.Now = env.Now()
	for _, w := range env.mirror.Apply(ctx, ev).Warnings {
		fmt.Fprintln(os.Stderr, "mirror: "+clean(w))
	}
}

var (
	claimShapeHash    = regexp.MustCompile(`^(?:#|gh-)[0-9]+$`)
	claimShapeBacklog = regexp.MustCompile(`^[A-Za-z]{2,}-[0-9]+(?:\.[0-9]+)*$`)
)

// claimsRoute reports whether args name a key of the new claims layer. It looks
// only at args[0] and returns args untouched, so every other argument reaches
// today's claim and release code unread.
func claimsRoute(args []string) ([]string, bool) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return nil, false
	}
	a := args[0]
	if _, err := comb.ParseTicketID(a); err == nil {
		return nil, false
	}
	t, err := claims.ParseTyped(a)
	if err != nil || t.Source == claims.SourceHive {
		return nil, false
	}
	typed := (strings.HasPrefix(a, "bl-") && len(a) > 3) || (strings.HasPrefix(a, "h-") && len(a) > 2)
	if typed || claimShapeHash.MatchString(a) || claimShapeBacklog.MatchString(a) {
		return args, true
	}
	return nil, false
}

// typedTask is claims.ParseTyped for the CLI. A hash-shaped argument (#<digits>,
// gh-<digits>) must read as GitHub, and a hand-typed bl- or h- key must read as
// a key; anything else would quietly become a Backlog.md id such as "#007".
func typedTask(a string) (claims.Task, error) {
	t, err := claims.ParseTyped(a)
	if err != nil {
		return t, err
	}
	typed := (strings.HasPrefix(a, "bl-") || strings.HasPrefix(a, "h-")) && t.ID != ""
	if typed || (claimShapeHash.MatchString(a) && t.Source != claims.SourceGitHub) {
		return t, cerr("invalid_key", 2, "not a valid key: type #<issue number>, gh-<number> or a bl- or h- key exactly as listed")
	}
	return t, nil
}

// claimError is a failure of the new layer with its own code and exit.
type claimError struct {
	code string
	exit int
	err  error
}

func (e *claimError) Error() string { return e.err.Error() }
func (e *claimError) Unwrap() error { return e.err }

func cerr(code string, exit int, format string, a ...any) *claimError {
	return &claimError{code, exit, fmt.Errorf(format, a...)}
}

// heldMessage names the holder of a claim someone else wrote.
func heldMessage(c store.Claim) string {
	r := c.Record
	return fmt.Sprintf("%s is held by %s (lead %s) until %s", c.Key, r.Holder, r.Lead, rfc3339(r.ExpiresAt))
}

// heldClaimError is an already_claimed failure that keeps the live claim, so a
// caller can name the holder (next's tried list, T-159). Its text is
// heldMessage; it unwraps to the store's HeldError.
type heldClaimError struct{ c store.Claim }

func (e heldClaimError) Error() string { return heldMessage(e.c) }
func (e heldClaimError) Unwrap() error { return &store.HeldError{Key: e.c.Key, Held: &e.c} }

// alreadyClaimed is the already_claimed failure for a live claim held by another.
func alreadyClaimed(c store.Claim) *claimError {
	return &claimError{"already_claimed", 4, heldClaimError{c}}
}

// asClaimError gives every failure a code and an exit (section 4.3 of T-130).
// A message holds the key, rules and counts; a holder appears only where the
// code says so.
func asClaimError(err error) *claimError {
	var ce *claimError
	var he *store.HeldError
	var re *claims.RecordError
	var de *dispatch.Error
	var nr *notRepoError
	var mr *dispatch.MissingRemoteError
	switch {
	case errors.As(err, &ce):
		return ce
	case errors.As(err, &nr):
		return cerr("environment", 3, "%s", nr.Error())
	case errors.As(err, &mr):
		return cerr("environment", 3, "remote %q does not exist; add it with git remote add %s <url> or set forge.remote to a remote that exists", mr.Name, mr.Name)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return cerr("interrupted", 1, "interrupted; nothing was written")
	case errors.As(err, &he):
		if he.Held == nil {
			return cerr("bad_ref", 4, "%s", he.Error())
		}
		return alreadyClaimed(*he.Held)
	case errors.Is(err, store.ErrExists):
		return &claimError{"already_claimed", 4, err}
	case errors.Is(err, store.ErrLost):
		return &claimError{"lost", 4, err}
	case errors.Is(err, store.ErrNotHolder):
		return &claimError{"not_holder", 4, err}
	case errors.Is(err, claims.ErrHolderCap):
		return &claimError{"holder_cap", 4, err}
	case errors.Is(err, store.ErrNotTakeable):
		return &claimError{"expired", 4, err}
	case errors.Is(err, store.ErrHiveKey), errors.Is(err, claims.ErrInvalidKey):
		return &claimError{"invalid_key", 2, err}
	case errors.As(err, &re):
		return &claimError{"usage", 2, err}
	case errors.As(err, &de) && de.Code == dispatch.ExitUsage:
		return &claimError{"usage", 2, err}
	}
	return cerr("environment", 3, "git or remote failure; claim state unchanged")
}

// failClaims prints err for o and returns its exit code.
func failClaims(o taskOut, key string, err error) int {
	ce := asClaimError(err)
	if o.asJSON {
		o.json(taskFailJSON{jsonVersion, o.command, false, key, taskErrorJSON{ce.code, ce.exit, ce.Error()}})
	}
	fmt.Fprintf(o.stderr, "throcken %s: %s\n", o.command, clean(ce.Error()))
	return ce.exit
}

// claimEnv is everything one claims command needs, built once.
type claimEnv struct {
	Store     *store.Store
	Comb      *comb.GitBackend
	Holder    string
	Now       func() time.Time
	Max       int
	holderErr error
	common    string

	root, remote string // for the issue mirror
	mirror       mirrorApplier
	mirrorOpen   bool
}

// openClaimEnv resolves the repo, the remote and the holder. A missing holder is
// kept as an error that requireHolder returns, so listing needs none.
func openClaimEnv(repo, owner string, max int) (*claimEnv, error) {
	root, err := repoRoot(repo)
	if err != nil {
		return nil, err
	}
	remote := "origin"
	if cfg, err := config.Load(filepath.Join(root, layout.Config)); err == nil && cfg.Forge.Remote != "" {
		remote = cfg.Forge.Remote
	}
	e := &claimEnv{Holder: owner, Now: func() time.Time { return claimNow().UTC().Truncate(time.Second) }, Max: max, root: root, remote: remote}
	if e.Holder == "" {
		if e.Holder, err = config.LoadKeeperID(root); err != nil {
			e.holderErr = usageError("no claim owner; pass --owner <your GitHub login> or create .throcken/control/local.yaml with keeper_id: <your GitHub login>")
		}
	}
	if e.Store, err = store.New(store.Options{RepoDir: root, Remote: remote, Now: e.Now}); err != nil {
		return nil, err
	}
	if e.Comb, err = comb.NewGitBackend(comb.Options{RepoDir: root, Remote: remote, Now: e.Now}); err != nil {
		return nil, err
	}
	if out, err := exec.Command("git", "-C", root, "rev-parse", "--path-format=absolute", "--git-common-dir").Output(); err == nil {
		e.common = strings.TrimSpace(string(out))
	}
	return e, nil
}

func (e *claimEnv) requireHolder() error { return e.holderErr }

// lastFile is where this clone records the oid of its own latest write.
func (e *claimEnv) lastFile(key string) string {
	return filepath.Join(e.common, "throcken", "claims-last", key)
}

func (e *claimEnv) remember(key, oid string) error {
	if e.common == "" {
		return errors.New("no git directory to record the claim oid in")
	}
	p := e.lastFile(key)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(oid+"\n"), 0o600)
}

func (e *claimEnv) forget(key string) {
	if e.common != "" {
		_ = os.Remove(e.lastFile(key))
	}
}

func (e *claimEnv) lastWrote(key string) string {
	if e.common == "" {
		return ""
	}
	data, err := os.ReadFile(e.lastFile(key))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// claimView is one listing of new-kind claims and hive leases.
type claimView struct {
	Snap   store.Snapshot
	Recs   []claims.Record
	Leases []comb.Lease
	Held   []claims.Claim
}

func (e *claimEnv) view(ctx context.Context) (claimView, error) {
	snap, err := e.Store.List(ctx)
	if err != nil {
		return claimView{}, err
	}
	leases, _, _, err := e.Comb.ClaimsView(ctx)
	if err != nil {
		return claimView{}, err
	}
	v := claimView{Snap: snap, Leases: leases}
	for _, c := range snap.Claims {
		v.Recs = append(v.Recs, c.Record)
	}
	v.Held = claims.HeldClaims(e.Now(), v.Recs, leases)
	return v, nil
}

func findClaim(snap store.Snapshot, key string) (store.Claim, bool) {
	for _, c := range snap.Claims {
		if c.Key == key {
			return c, true
		}
	}
	return store.Claim{}, false
}

func isBad(snap store.Snapshot, key string) bool {
	for _, b := range snap.Bad {
		if b.Key == key {
			return true
		}
	}
	return false
}

// sameHolder compares logins with A to Z folded and nothing else.
func sameHolder(a, b string) bool {
	lower := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'A' && r <= 'Z' {
				return r + 'a' - 'A'
			}
			return r
		}, s)
	}
	return lower(a) == lower(b)
}

// overlapError names the winning claim of a lost overlap.
func overlapError(cs []claims.Conflict) error {
	for _, c := range cs {
		if c.OtherWins {
			return cerr("overlap", 4, "paths overlap %s, held by %s", c.Other.Key, c.Other.Holder)
		}
	}
	return nil
}

// taskRecordID is the record's task id for a typed task, before any git call.
func taskRecordID(t claims.Task) (string, error) {
	switch {
	case t.Source == claims.SourceHive || claims.IsHiveKey(t.Key):
		return "", cerr("invalid_key", 2, "hive tickets are claimed with T-<n> and --dirs, not here")
	case t.Source == "":
		return "", cerr("invalid_key", 2, "an h- key cannot be claimed from the key alone; type the id as the source shows it")
	case t.Source == claims.SourceGitHub && t.ID != "":
		return strings.TrimPrefix(t.ID, "#"), nil
	case t.ID != "":
		return t.ID, nil
	case t.Source == claims.SourceGitHub:
		return strings.TrimPrefix(t.Key, "gh-"), nil
	}
	return strings.TrimPrefix(t.Key, "bl-"), nil
}

type claimInput struct {
	Paths, Workers      []string
	Lead, Title, Branch string
	TTL                 time.Duration
}

type claimResult struct {
	Claim    store.Claim
	Outcome  string
	Warnings []string
}

// claimOnce is one full claim: list, cap, pre-check, create, re-list, back-off.
// On a failure after the write it still returns the claim and its warnings.
func claimOnce(ctx context.Context, env *claimEnv, task claims.Task, in claimInput) (claimResult, error) {
	id, err := taskRecordID(task)
	if err == nil {
		err = env.requireHolder()
	}
	if err != nil {
		return claimResult{}, err
	}
	v, err := env.view(ctx)
	if err != nil {
		return claimResult{}, err
	}
	now := env.Now()
	if isBad(v.Snap, task.Key) {
		return claimResult{}, cerr("bad_ref", 4, "%s: the ref holds an unreadable claim", task.Key)
	}
	var lapsed *store.Claim // a claim past expiry and grace, taken over below
	if c, ok := findClaim(v.Snap, task.Key); ok {
		switch {
		case c.Record.CanTakeOver(now):
			lapsed = &c
		case !sameHolder(c.Record.Holder, env.Holder):
			return claimResult{}, alreadyClaimed(c)
		default:
			res := claimResult{Claim: c, Outcome: "already_held"}
			env.record(c, &res.Warnings)
			return res, nil
		}
	}
	if err := claims.CheckHolderCap(v.Recs, env.Holder, task.Key, now, env.Max); err != nil {
		return claimResult{}, err
	}
	rec := claims.Record{V: claims.RecordVersion, Key: task.Key, Source: task.Source, Task: id,
		Title: claims.CapText(in.Title, claims.MaxTitleBytes), Holder: env.Holder,
		Lead:    cmp.Or(claims.CapText(in.Lead, claims.MaxLeadBytes), env.Holder),
		Workers: []string{}, Paths: []string{}, ClaimedAt: now, RenewedAt: now,
		ExpiresAt: claims.ClampExpiry(now, in.TTL), Branch: claims.CapText(in.Branch, claims.MaxBranchBytes)}
	for _, w := range in.Workers {
		if w = claims.CapText(w, claims.MaxWorkerBytes); w != "" {
			rec.Workers = append(rec.Workers, w)
		}
	}
	if rec, err = claims.Scoped(rec, in.Paths, now); err == nil {
		err = rec.Validate()
	}
	if err != nil {
		return claimResult{}, err
	}
	me := claims.ClaimOf(rec)
	if err := overlapError(claims.Overlaps(me, v.Held)); err != nil {
		return claimResult{}, err
	}
	write, outcome := env.Store.Create, "claimed"
	if lapsed != nil {
		write = func(ctx context.Context, rec claims.Record) (store.Claim, error) {
			return env.Store.Takeover(ctx, *lapsed, rec)
		}
		outcome = "taken_over"
	}
	c, err := write(ctx, rec)
	if err != nil {
		return claimResult{}, err
	}
	res := claimResult{Claim: c, Outcome: outcome}
	env.record(c, &res.Warnings)
	if afterWrite != nil {
		afterWrite()
	}
	v2, err := env.view(ctx)
	if err != nil {
		return res, cerr("environment", 3, "claim %s was written (%s) but the overlap re-check failed; run throcken claims --check %s", c.Key, c.OID[:12], c.Key)
	}
	cs := claims.Overlaps(me, v2.Held)
	if !claims.Loses(cs) {
		ev := mirror.Event{Kind: mirror.Claimed, Rec: c.Record, OID: c.OID}
		if lapsed != nil {
			ev.Kind, ev.Prev = mirror.TakenOver, &lapsed.Record
		}
		mirrorAfter(ctx, env, ev)
		return res, nil
	}
	if err := env.Store.Release(ctx, c, env.Holder, claims.ReasonBackedOff); err != nil {
		res.Warnings = append(res.Warnings, "the back-off release failed; run throcken claims --check")
	} else {
		env.forget(c.Key)
		mirrorAfter(ctx, env, mirror.Event{Kind: mirror.BackedOff, Rec: c.Record, OID: c.OID, Reason: claims.ReasonBackedOff})
	}
	return res, overlapError(cs)
}

// releaseOnce gives back the caller's claim on key. The outcome is released,
// merged or no_claim.
func releaseOnce(ctx context.Context, env *claimEnv, key string, merged bool) (string, store.Claim, error) {
	if claims.IsHiveKey(key) {
		return "", store.Claim{}, cerr("invalid_key", 2, "hive tickets are released with T-<n>, not here")
	}
	if err := env.requireHolder(); err != nil {
		return "", store.Claim{}, err
	}
	snap, err := env.Store.List(ctx)
	if err != nil {
		return "", store.Claim{}, err
	}
	if isBad(snap, key) {
		return "", store.Claim{}, cerr("bad_ref", 4, "%s: the ref holds an unreadable claim", key)
	}
	c, ok := findClaim(snap, key)
	if !ok {
		return "no_claim", store.Claim{Key: key}, nil
	}
	outcome, reason := "released", claims.ReasonReleased
	if merged {
		outcome, reason = "merged", claims.ReasonMerged
	}
	if err := env.Store.Release(ctx, c, env.Holder, reason); err != nil {
		return "", c, err
	}
	env.forget(key)
	mirrorAfter(ctx, env, mirror.Event{Kind: mirror.Released, Rec: c.Record, OID: c.OID, Reason: reason})
	return outcome, c, nil
}

// splitList splits a comma list; an empty entry or more than max entries is a
// usage error. An empty value is no entries.
func splitList(flagName, v string, max int) ([]string, error) {
	if v == "" {
		return nil, nil
	}
	l := strings.Split(v, ",")
	if strings.Contains(v, ",,") || strings.HasPrefix(v, ",") || strings.HasSuffix(v, ",") {
		return nil, usageError("--%s: a comma-separated list with no empty entry", flagName)
	}
	if len(l) > max {
		return nil, usageError("--%s has %d entries; at most %d", flagName, len(l), max)
	}
	return l, nil
}

// claimFlags are the flags every claims verb shares.
type claimFlags struct {
	fs          *flag.FlagSet
	owner, repo *string
	asJSON      *bool
}

func newClaimFlags(name, usage string, stderr io.Writer) claimFlags {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: "+usage)
		fs.PrintDefaults()
	}
	return claimFlags{fs, fs.String("owner", "", "claim holder, usually your GitHub login; default keeper_id of .throcken/control/local.yaml"),
		fs.String("repo", ".", "repository"), fs.Bool("json", false, "print one JSON object")}
}

// parse parses flags; ok is false when usage was printed (code 2) or help asked for (code 0).
func (f claimFlags) parse(args []string) (code int, ok bool) {
	if err := f.fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, false
		}
		return dispatch.ExitUsage, false
	}
	return 0, true
}

func (f claimFlags) isSet(name string) bool {
	set := false
	f.fs.Visit(func(x *flag.Flag) { set = set || x.Name == name })
	return set
}

// openEnv checks the repo and the remote and builds the environment.
func openEnv(ctx context.Context, repo, owner string, max int) (*claimEnv, error) {
	if err := checkRepo(repo); err != nil {
		return nil, err
	}
	if err := checkMissingRemote(ctx, repo); err != nil {
		return nil, err
	}
	return openClaimEnv(repo, owner, max)
}

// claimJSON is a claim as listed.
type claimRowJSON struct {
	Key       string   `json:"key"`
	Source    string   `json:"source"`
	Task      string   `json:"task"`
	Title     string   `json:"title"`
	Holder    string   `json:"holder"`
	Lead      string   `json:"lead"`
	Workers   []string `json:"workers"`
	Paths     []string `json:"paths"`
	State     string   `json:"state"`
	ScopedAt  string   `json:"scoped_at"`
	ClaimedAt string   `json:"claimed_at"`
	RenewedAt string   `json:"renewed_at"`
	ExpiresAt string   `json:"expires_at"`
	Branch    string   `json:"branch"`
	Ref       string   `json:"ref"`
	OID       string   `json:"oid"`
}

func rowOf(c store.Claim, now time.Time) claimRowJSON {
	r := c.Record
	return claimRowJSON{r.Key, r.Source, r.Task, r.Title, r.Holder, r.Lead, nonNil(r.Workers), nonNil(r.Paths), r.StateAt(now).String(),
		rfc3339(r.ScopedAt), rfc3339(r.ClaimedAt), rfc3339(r.RenewedAt), rfc3339(r.ExpiresAt), r.Branch, c.Ref, c.OID}
}

func hiveRowOf(l comb.Lease) (claimRowJSON, bool) {
	hc, err := claims.HiveClaimOf(l)
	if err != nil {
		return claimRowJSON{}, false
	}
	ref, _ := comb.RefName(l.TicketID)
	return claimRowJSON{Key: hc.Key, Source: claims.SourceHive, Task: l.TicketID, Holder: l.KeeperID, Workers: []string{}, Paths: nonNil(l.Directories),
		State: "live", ClaimedAt: rfc3339(l.ClaimedAt), RenewedAt: rfc3339(l.ClaimedAt), ExpiresAt: rfc3339(l.ExpiresAt), Ref: ref}, true
}

// line is the text form of a row.
func (r claimRowJSON) line() string {
	s := fmt.Sprintf("%s %s %s", r.State, r.Key, r.Holder)
	if r.Lead != "" {
		s += " lead " + r.Lead
	}
	if len(r.Workers) > 0 {
		s += " workers " + strings.Join(r.Workers, ",")
	}
	s += " until " + r.ExpiresAt
	if len(r.Paths) > 0 {
		s += ": " + strings.Join(r.Paths, ", ")
	}
	if len(r.OID) >= 12 {
		s += " (claim " + r.OID[:12] + ")"
	}
	return clean(s)
}

type claimKeyJSON struct {
	Version  int          `json:"version"`
	Command  string       `json:"command"`
	OK       bool         `json:"ok"`
	Task     string       `json:"task"`
	Outcome  string       `json:"outcome"`
	Claim    claimRowJSON `json:"claim"`
	Warnings []string     `json:"warnings"`
}

// runClaimKey implements `throcken claim <key>` for a key of the new layer. The
// router has already seen the key; it comes first.
func runClaimKey(args []string, stdout, stderr io.Writer) int {
	f := newClaimFlags("claim", "throcken claim <key> [--paths a,b] [--lead <name>] [--workers w1,w2] [--title <text>] [--branch <name>] [--ttl <duration>] [--owner <login>] [--max-per-holder <n>] [--repo <dir>] [--json]  (the key comes first)", stderr)
	paths, workers := f.fs.String("paths", "", "comma-separated repo paths this claim touches, at most 5"), f.fs.String("workers", "", "comma-separated worker names, at most 8")
	lead, title := f.fs.String("lead", "", "who works under the claim; default the holder"), f.fs.String("title", "", "short title, cut at 120 bytes")
	branch, ttl := f.fs.String("branch", "", "branch the work is on"), f.fs.Duration("ttl", 0, "claim lifetime; default 2h, at most 24h")
	maxHeld := f.fs.Int("max-per-holder", 0, "most held claims per holder; default 5")
	dirs, gate := f.fs.String("dirs", "", "not for keys: hive tasks only"), f.fs.String("gate", "", "not for keys: hive tasks only")
	if code, ok := f.parse(args[1:]); !ok {
		return code
	}
	o := taskOut{"claim", *f.asJSON, stdout, stderr}
	key := args[0]
	var in claimInput
	var err error
	switch {
	case f.fs.NArg() > 0:
		err = usageError("usage: throcken claim <key> [--paths a,b] ...; the key comes first and there is only one")
	case *dirs != "" || *gate != "" || f.isSet("dirs") || f.isSet("gate"):
		err = usageError("--dirs and --gate are for hive tasks (T-<n>); a key takes --paths")
	case f.isSet("ttl") && *ttl <= 0:
		err = usageError("ttl %s: must be a duration of at least 1 minute", *ttl)
	case *maxHeld < 0:
		err = usageError("--max-per-holder %d: must be 0 or more", *maxHeld)
	}
	if err == nil {
		in.Paths, err = splitList("paths", *paths, 99)
	}
	if err == nil {
		in.Workers, err = splitList("workers", *workers, claims.MaxWorkers)
	}
	task, terr := typedTask(key)
	if err == nil && terr != nil {
		err = terr
	}
	if err == nil {
		_, err = taskRecordID(task)
	}
	if err != nil {
		return failClaims(o, key, err)
	}
	in.Lead, in.Title, in.Branch, in.TTL = *lead, *title, *branch, *ttl
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	env, err := openEnv(ctx, *f.repo, *f.owner, *maxHeld)
	if err != nil {
		return failClaims(o, task.Key, err)
	}
	res, err := claimOnce(ctx, env, task, in)
	o.warn(res.Warnings)
	if err != nil {
		return failClaims(o, task.Key, err)
	}
	if *f.asJSON {
		o.json(claimKeyJSON{jsonVersion, "claim", true, task.Key, res.Outcome, rowOf(res.Claim, env.Now()), nonNil(res.Warnings)})
		return 0
	}
	fmt.Fprintln(stdout, claimRowLine(strings.ReplaceAll(res.Outcome, "_", " "), res.Claim))
	return 0
}

// claimRowLine is the one line printed for a claim just written or found.
func claimRowLine(verb string, c store.Claim) string {
	r := c.Record
	s := fmt.Sprintf("%s %s for %s (lead %s) until %s", verb, r.Key, r.Holder, r.Lead, rfc3339(r.ExpiresAt))
	if len(r.Paths) > 0 {
		s += ": " + strings.Join(r.Paths, ", ")
	}
	return clean(s) + ", claim " + c.OID[:12]
}

type releaseKeyJSON struct {
	Version  int      `json:"version"`
	Command  string   `json:"command"`
	OK       bool     `json:"ok"`
	Task     string   `json:"task"`
	Outcome  string   `json:"outcome"`
	Ref      string   `json:"ref"`
	OID      string   `json:"oid"`
	Warnings []string `json:"warnings"`
}

// runReleaseKey implements `throcken release <key>` for a key of the new layer.
func runReleaseKey(args []string, stdout, stderr io.Writer) int {
	f := newClaimFlags("release", "throcken release <key> [--merged] [--owner <login>] [--repo <dir>] [--json]  (the key comes first)", stderr)
	merged := f.fs.Bool("merged", false, "the claim's work merged: log reason merged, not released")
	if code, ok := f.parse(args[1:]); !ok {
		return code
	}
	o := taskOut{"release", *f.asJSON, stdout, stderr}
	task, err := typedTask(args[0])
	if err == nil && f.fs.NArg() > 0 {
		err = usageError("usage: throcken release <key> [--merged]; the key comes first and there is only one")
	}
	if err == nil {
		_, err = taskRecordID(task)
	}
	if err != nil {
		return failClaims(o, args[0], err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	env, err := openEnv(ctx, *f.repo, *f.owner, 0)
	if err != nil {
		return failClaims(o, task.Key, err)
	}
	outcome, c, err := releaseOnce(ctx, env, task.Key, *merged)
	if err != nil {
		return failClaims(o, task.Key, err)
	}
	ref, _ := claims.RefName(task.Key)
	if *f.asJSON {
		o.json(releaseKeyJSON{jsonVersion, "release", true, task.Key, outcome, ref, c.OID, []string{}})
		return 0
	}
	if outcome == "no_claim" {
		fmt.Fprintf(stdout, "no_claim %s: no claim exists, %s was not found\n", clean(task.Key), ref)
		return 0
	}
	fmt.Fprintf(stdout, "%s %s for %s (claim %s)\n", outcome, clean(task.Key), clean(c.Record.Holder), c.OID[:12])
	return 0
}

type claimBadJSON struct {
	Key  string `json:"key"`
	OID  string `json:"oid"`
	Rule string `json:"rule"`
}

type claimsListJSON struct {
	Version int            `json:"version"`
	Command string         `json:"command"`
	OK      bool           `json:"ok"`
	Claims  []claimRowJSON `json:"claims"`
	Hive    []claimRowJSON `json:"hive"`
	Bad     []claimBadJSON `json:"bad"`
}

// checkMine says whether the caller's claim on key is still the one this clone
// wrote and is live. The error names why not.
func checkMine(snap store.Snapshot, env *claimEnv, key string) (store.Claim, error) {
	c, ok := findClaim(snap, key)
	switch {
	case isBad(snap, key):
		return c, cerr("bad_ref", 4, "%s: unreadable", key)
	case !ok:
		return c, cerr("not_holder", 4, "%s: not held", key)
	case !sameHolder(c.Record.Holder, env.Holder):
		return c, cerr("not_holder", 4, "%s: held by %s", key, c.Record.Holder)
	case c.Record.StateAt(env.Now()) != claims.StateLive:
		return c, cerr("expired", 4, "%s: expired", key)
	}
	switch last := env.lastWrote(key); {
	case last == "":
		return c, cerr("not_holder", 4, "%s: not held (this clone wrote no claim for it)", key)
	case last != c.OID:
		return c, cerr("lost", 4, "%s: moved (the ref is not the claim this clone wrote)", key)
	}
	return c, nil
}

// runClaims implements `throcken claims`.
func runClaims(args []string, stdout, stderr io.Writer) int {
	f := newClaimFlags("claims", "throcken claims [--mine] [--check <key>] [--owner <login>] [--repo <dir>] [--json]", stderr)
	mine, check := f.fs.Bool("mine", false, "list only your claims"), f.fs.String("check", "", "exit 0 only if you still hold this key's live claim, as this clone wrote it")
	if code, ok := f.parse(args); !ok {
		return code
	}
	o := taskOut{"claims", *f.asJSON, stdout, stderr}
	var task claims.Task
	var err error
	switch {
	case f.fs.NArg() > 0:
		err = usageError("usage: throcken claims [--mine] [--check <key>]")
	case f.isSet("check") && *check == "":
		err = usageError("--check needs a key")
	case *check != "":
		if task, err = typedTask(*check); err == nil {
			_, err = taskRecordID(task)
		}
	}
	if err != nil {
		return failClaims(o, *check, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	env, err := openEnv(ctx, *f.repo, *f.owner, 0)
	if err == nil && (*mine || *check != "") {
		err = env.requireHolder()
	}
	if err != nil {
		return failClaims(o, task.Key, err)
	}
	v, err := env.view(ctx)
	if err != nil {
		return failClaims(o, task.Key, err)
	}
	now := env.Now()
	if *check != "" {
		c, err := checkMine(v.Snap, env, task.Key)
		if err != nil {
			return failClaims(o, task.Key, err)
		}
		if *f.asJSON {
			o.json(claimKeyJSON{jsonVersion, "claims", true, task.Key, "held", rowOf(c, now), []string{}})
		} else {
			fmt.Fprintln(stdout, claimRowLine("held", c))
		}
		return 0
	}
	out := claimsListJSON{Version: jsonVersion, Command: "claims", OK: true, Claims: []claimRowJSON{}, Hive: []claimRowJSON{}, Bad: []claimBadJSON{}}
	for _, c := range v.Snap.Claims {
		if !*mine || sameHolder(c.Record.Holder, env.Holder) {
			out.Claims = append(out.Claims, rowOf(c, now))
		}
	}
	for _, l := range v.Leases {
		if r, ok := hiveRowOf(l); ok && (!*mine || sameHolder(l.KeeperID, env.Holder)) {
			out.Hive = append(out.Hive, r)
		}
	}
	for _, b := range v.Snap.Bad {
		out.Bad = append(out.Bad, claimBadJSON{b.Key, b.OID, b.Rule})
	}
	if *f.asJSON {
		o.json(out)
		return 0
	}
	for _, r := range append(out.Claims, out.Hive...) {
		fmt.Fprintln(stdout, r.line())
	}
	for _, b := range out.Bad {
		fmt.Fprintf(stdout, "bad %s: %s\n", clean(b.Key), clean(b.Rule))
	}
	if len(out.Claims)+len(out.Hive)+len(out.Bad) == 0 {
		fmt.Fprintln(stdout, "no claims")
	}
	return 0
}

const (
	recordWarn     = "could not record the claim oid; run throcken claims --check"
	scopeGraceMsg  = "%s: the claim is in grace; run throcken renew --mine first"
	scopeLapsedMsg = "%s: the claim has lapsed; claim it again with throcken claim %s"
)

// record notes the oid of this clone's own write, warning once when it cannot.
func (e *claimEnv) record(c store.Claim, ws *[]string) {
	if e.remember(c.Key, c.OID) != nil && !slices.Contains(*ws, recordWarn) {
		*ws = append(*ws, recordWarn)
	}
}

// scopeOnce sets the paths of the caller's claim on key. A scope that loses an
// overlap after the write is reverted to the previous record and the claim stays.
func scopeOnce(ctx context.Context, env *claimEnv, key string, paths []string) (claimResult, error) {
	if claims.IsHiveKey(key) {
		return claimResult{}, cerr("invalid_key", 2, "hive tickets are scoped with their lease, not here")
	}
	if err := env.requireHolder(); err != nil {
		return claimResult{}, err
	}
	v, err := env.view(ctx)
	if err != nil {
		return claimResult{}, err
	}
	now := env.Now()
	prev, ok := findClaim(v.Snap, key)
	switch {
	case isBad(v.Snap, key):
		return claimResult{}, cerr("bad_ref", 4, "%s: the ref holds an unreadable claim", key)
	case !ok, !sameHolder(prev.Record.Holder, env.Holder):
		return claimResult{}, cerr("not_holder", 4, "%s: not held by you", key)
	case prev.Record.StateAt(now) == claims.StateGrace:
		return claimResult{}, cerr("lost", 4, scopeGraceMsg, key)
	case prev.Record.StateAt(now) != claims.StateLive:
		return claimResult{}, cerr("lost", 4, scopeLapsedMsg, key, key)
	}
	rec, err := claims.Scoped(prev.Record, paths, now)
	if err != nil {
		return claimResult{}, err
	}
	rec.Holder = prev.Record.Holder // never the caller's spelling
	me := claims.ClaimOf(rec)
	if err := overlapError(claims.Overlaps(me, v.Held)); err != nil {
		return claimResult{}, err
	}
	c, err := env.Store.Update(ctx, prev, rec)
	if errors.Is(err, store.ErrLost) {
		err = cerr("lost", 4, scopeLapsedMsg, key, key)
	}
	if err != nil {
		return claimResult{}, err
	}
	res := claimResult{Claim: c, Outcome: "scoped"}
	env.record(c, &res.Warnings)
	if afterWrite != nil {
		afterWrite()
	}
	v2, err := env.view(ctx)
	if err != nil {
		return res, cerr("environment", 3, "scope of %s was written (%s) but the overlap re-check failed; run throcken claims --check %s", key, c.OID[:12], key)
	}
	cs := claims.Overlaps(me, v2.Held)
	if !claims.Loses(cs) {
		mirrorAfter(ctx, env, mirror.Event{Kind: mirror.Scoped, Rec: c.Record, OID: c.OID})
		return res, nil
	}
	if back, err := env.Store.Update(ctx, c, prev.Record); err != nil {
		res.Warnings = append(res.Warnings, "the scope revert failed; run throcken claims --check")
	} else {
		res.Claim = back
		env.record(back, &res.Warnings)
		mirrorAfter(ctx, env, mirror.Event{Kind: mirror.Scoped, Rec: back.Record, OID: back.OID})
	}
	return res, overlapError(cs)
}

// renewProblem is a claim a renewal did not leave renewed.
type renewProblem struct {
	Key   string `json:"key"`
	Cause string `json:"cause"` // moved, gone, expired or overlap
}

type renewResult struct {
	Renewed  []store.Claim
	Problems []renewProblem
	Warnings []string
}

// renewOnce renews every live or grace claim the caller holds in one push, then
// re-lists once and backs off any renewed claim with paths that now loses an
// overlap. A claim past grace is reported expired, not renewed.
func renewOnce(ctx context.Context, env *claimEnv, ttl time.Duration) (renewResult, error) {
	var res renewResult
	if err := env.requireHolder(); err != nil {
		return res, err
	}
	v, err := env.view(ctx)
	if err != nil {
		return res, err
	}
	var mine []store.Claim
	for _, c := range v.Snap.Claims {
		switch {
		case !sameHolder(c.Record.Holder, env.Holder):
		case c.Record.StateAt(env.Now()).Held():
			mine = append(mine, c)
		default:
			res.Problems = append(res.Problems, renewProblem{c.Key, "expired"})
		}
	}
	if len(mine) == 0 {
		return res, nil
	}
	rn, err := env.Store.RenewMany(ctx, env.Holder, ttl, mine)
	for _, l := range rn.Lost {
		res.Problems = append(res.Problems, renewProblem{l.Key, l.Cause})
	}
	if err != nil {
		return res, err
	}
	for _, c := range rn.Renewed {
		env.record(c, &res.Warnings)
	}
	if afterWrite != nil {
		afterWrite()
	}
	v2, err := env.view(ctx)
	if err != nil {
		return res, cerr("environment", 3, "claims were renewed but the overlap re-check failed; run throcken claims --check <key>")
	}
	for _, c := range rn.Renewed {
		if len(c.Record.Paths) == 0 || !claims.Loses(claims.Overlaps(claims.ClaimOf(c.Record), v2.Held)) {
			res.Renewed = append(res.Renewed, c)
			ev := mirror.Event{Kind: mirror.Renewed, Rec: c.Record, OID: c.OID}
			if i := slices.IndexFunc(mine, func(m store.Claim) bool { return m.Key == c.Key }); i >= 0 {
				ev.Prev = &mine[i].Record
			}
			mirrorAfter(ctx, env, ev)
			continue
		}
		if env.Store.Release(ctx, c, env.Holder, claims.ReasonBackedOff) != nil {
			res.Warnings = append(res.Warnings, "the back-off release failed; run throcken claims --check")
		} else {
			env.forget(c.Key)
			mirrorAfter(ctx, env, mirror.Event{Kind: mirror.BackedOff, Rec: c.Record, OID: c.OID, Reason: claims.ReasonBackedOff})
		}
		res.Problems = append(res.Problems, renewProblem{c.Key, "overlap"})
	}
	return res, nil
}

type renewJSON struct {
	Version  int            `json:"version"`
	Command  string         `json:"command"`
	OK       bool           `json:"ok"`
	Renewed  []claimRowJSON `json:"renewed"`
	Problems []renewProblem `json:"problems"`
	Warnings []string       `json:"warnings"`
	Error    *taskErrorJSON `json:"error,omitempty"`
}

// runRenew implements `throcken renew --mine`.
func runRenew(args []string, stdout, stderr io.Writer) int {
	f := newClaimFlags("renew", "throcken renew --mine [--ttl <duration>] [--owner <login>] [--repo <dir>] [--json]", stderr)
	mine, ttl := f.fs.Bool("mine", false, "renew every claim you hold, in one push"), f.fs.Duration("ttl", 0, "new lifetime; default 2h, at most 24h")
	if code, ok := f.parse(args); !ok {
		return code
	}
	o := taskOut{"renew", *f.asJSON, stdout, stderr}
	var err error
	switch {
	case f.fs.NArg() > 0:
		err = usageError("usage: throcken renew --mine; renew takes no argument")
	case !*mine:
		err = usageError("renew needs --mine: throcken renew --mine renews every claim you hold")
	case f.isSet("ttl") && *ttl <= 0:
		err = usageError("ttl %s: must be a duration of at least 1 minute", *ttl)
	}
	if err != nil {
		return failClaims(o, "", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	env, err := openEnv(ctx, *f.repo, *f.owner, 0)
	if err != nil {
		return failClaims(o, "", err)
	}
	res, err := renewOnce(ctx, env, *ttl)
	o.warn(res.Warnings)
	if err != nil {
		return failClaims(o, "", err)
	}
	exit, rows := 0, []claimRowJSON{}
	for _, c := range res.Renewed {
		rows = append(rows, rowOf(c, env.Now()))
	}
	out := renewJSON{jsonVersion, "renew", true, rows, append([]renewProblem{}, res.Problems...), nonNil(res.Warnings), nil}
	if len(res.Problems) > 0 {
		code := map[string]string{"expired": "expired", "overlap": "overlap"}[res.Problems[0].Cause]
		exit, out.OK, out.Error = 4, false, &taskErrorJSON{cmp.Or(code, "lost"), 4, "some claims were not renewed"}
	}
	if *f.asJSON {
		o.json(out)
		return exit
	}
	for _, c := range res.Renewed {
		fmt.Fprintln(stdout, claimRowLine("renewed", c))
	}
	for _, p := range res.Problems {
		fmt.Fprintf(stderr, "throcken renew: %s: %s\n", clean(p.Key), p.Cause)
	}
	if len(rows)+len(res.Problems) == 0 {
		fmt.Fprintln(stdout, "no claims held")
	}
	return exit
}

// runScope implements `throcken scope <key> --paths a,b`; the key comes first.
func runScope(args []string, stdout, stderr io.Writer) int {
	f := newClaimFlags("scope", "throcken scope <key> --paths a,b [--owner <login>] [--repo <dir>] [--json]  (the key comes first; --paths \"\" clears the scope)", stderr)
	paths := f.fs.String("paths", "", "comma-separated repo paths, at most 5; empty clears the scope")
	var key string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		key, args = args[0], args[1:]
	}
	if code, ok := f.parse(args); !ok {
		return code
	}
	o := taskOut{"scope", *f.asJSON, stdout, stderr}
	var task claims.Task
	var list []string
	var err error
	switch {
	case key == "" || f.fs.NArg() > 0:
		err = usageError("usage: throcken scope <key> --paths a,b; the key comes first and there is only one")
	case !f.isSet("paths"):
		err = usageError("scope needs --paths a,b (--paths \"\" clears the scope)")
	}
	if err == nil {
		if task, err = typedTask(key); err == nil {
			_, err = taskRecordID(task)
		}
	}
	if err == nil {
		if list, err = splitList("paths", *paths, 99); err == nil {
			_, err = claims.NormalizePaths(list) // refuse bad paths before any git call
		}
	}
	if err != nil {
		return failClaims(o, key, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	env, err := openEnv(ctx, *f.repo, *f.owner, 0)
	if err != nil {
		return failClaims(o, task.Key, err)
	}
	res, err := scopeOnce(ctx, env, task.Key, list)
	o.warn(res.Warnings)
	if err != nil {
		return failClaims(o, task.Key, err)
	}
	if *f.asJSON {
		o.json(claimKeyJSON{jsonVersion, "scope", true, task.Key, res.Outcome, rowOf(res.Claim, env.Now()), nonNil(res.Warnings)})
		return 0
	}
	fmt.Fprintln(stdout, claimRowLine(res.Outcome, res.Claim))
	return 0
}
