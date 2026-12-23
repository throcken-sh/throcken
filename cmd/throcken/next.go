// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/source"
	"github.com/throcken-sh/throcken/internal/claims/store"
	"github.com/throcken-sh/throcken/internal/forge"
	"github.com/throcken-sh/throcken/internal/layout"
)

const (
	// maxClaimTries is the most tasks one next --claim tries.
	maxClaimTries = 5
	// maxNextReport caps the skipped and source_skips lists.
	maxNextReport = 50
	maxNextLabels = 5
	maxNextPaths  = 5
)

// defaultNextOrder is the source order of T-124 4.4.
var defaultNextOrder = []string{claims.SourceBacklog, claims.SourceGitHub, claims.SourceHive}

// nextAPIBase is the GitHub API the issue source reads, the same host sweep
// uses. An empty base gave a request with no host, so next never read issues
// (T-160). Tests point it at a local server.
var nextAPIBase = "https://api.github.com"

// newIssueLister opens the GitHub issue lister. Tests replace it.
var newIssueLister = func(repository, token string) (source.IssueLister, error) {
	return forge.NewTokenIssueLister(repository, token, nextAPIBase)
}

// afterPick runs once after the offered list is fixed and before the first
// claim try. Tests set it to inject a rival claim. It is nil in production.
var afterPick func()

// claimTask is the one write of next --claim. Tests that need no git replace it.
var claimTask = claimOnce

// nextOpts are the parsed flags of throcken next.
type nextOpts struct {
	claim   bool
	sources []string
	labels  []string
	paths   []string
}

// nextSkip is a task left out of the offer. Note holds a holder or a store rule.
type nextSkip struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
	Note   string `json:"note,omitempty"`
}

type tryRecord struct {
	Key  string `json:"key"`
	Code string `json:"code"`
	// Holder is the login that holds the key when the try lost to a live
	// claim (already_claimed), else empty (T-159).
	Holder string `json:"holder,omitempty"`
}

// triedLine is the text line for one failed try; a lost race names the holder.
func triedLine(t tryRecord) string {
	if t.Holder != "" {
		return fmt.Sprintf("throcken next: tried %s: %s (held by %s)", clean(t.Key), t.Code, clean(t.Holder))
	}
	return fmt.Sprintf("throcken next: tried %s: %s", clean(t.Key), t.Code)
}

type tryResult struct{ Task source.Task }

// retryCodes are the claim failures after which the next task is tried.
var retryCodes = []string{"already_claimed", "overlap", "lost", "expired", "bad_ref"}

func skipReason(t source.Task, snap store.Snapshot, held []claims.Claim, o nextOpts) (reason, note string) {
	// A task whose record could never validate (Record.Validate: task length
	// 1..MaxTaskBytes) would make every claim try fail as usage and stop next.
	if len(t.ID) < 1 || len(t.ID) > claims.MaxTaskBytes {
		return "bad_task", ""
	}
	if i := slices.IndexFunc(held, func(c claims.Claim) bool { return c.Key == t.Key }); i >= 0 {
		return "held", "held by " + held[i].Holder
	}
	if i := slices.IndexFunc(snap.Bad, func(b store.Bad) bool { return b.Key == t.Key }); i >= 0 {
		return "bad_ref", snap.Bad[i].Rule
	}
	if t.Paths != nil && len(claims.Overlaps(claims.Claim{Key: t.Key, Paths: t.Paths}, held)) > 0 {
		return "overlap", ""
	}
	for _, l := range o.labels {
		if !slices.ContainsFunc(t.Labels, func(x string) bool { return sameHolder(x, l) }) { // ASCII fold
			return "label", ""
		}
	}
	if len(o.paths) > 0 && len(t.Paths) > 0 {
		if _, _, ok := claims.PathsOverlap(t.Paths, o.paths); !ok {
			return "paths", ""
		}
	}
	if len(o.sources) > 0 && !slices.Contains(o.sources, t.Source) {
		return "source", ""
	}
	return "", ""
}

// selectNext applies section 5.2 and 5.3 of T-131 in order. It returns the
// offered tasks in the order given and why each other task was left out.
func selectNext(tasks []source.Task, snap store.Snapshot, held []claims.Claim, o nextOpts) ([]source.Task, []nextSkip) {
	var offered []source.Task
	var skips []nextSkip
	for _, t := range tasks {
		if reason, note := skipReason(t, snap, held, o); reason != "" {
			skips = append(skips, nextSkip{t.Key, reason, note})
		} else {
			offered = append(offered, t)
		}
	}
	return offered, skips
}

// truncKey shortens a key for a warning line; a bad_task key can carry a long raw id.
func truncKey(k string) string {
	const max = 16
	if len(k) <= max {
		return k
	}
	return strings.ToValidUTF8(k[:max], "") + "..."
}

// claimTries tries the offered tasks in order, at most maxClaimTries, and never
// a hive task. A code in retryCodes goes on to the next task; any other error
// stops and is returned. claimed is nil when no try won.
func claimTries(offered []source.Task, try func(source.Task) error) (claimed *tryResult, tried []tryRecord, err error) {
	for _, t := range offered {
		if t.Source == claims.SourceHive {
			continue
		}
		if len(tried) == maxClaimTries {
			break
		}
		err := try(t)
		if err == nil {
			return &tryResult{t}, tried, nil
		}
		ce := asClaimError(err)
		rec := tryRecord{Key: t.Key, Code: ce.code}
		var he *store.HeldError
		if ce.code == "already_claimed" && errors.As(err, &he) && he.Held != nil {
			rec.Holder = he.Held.Record.Holder
		}
		tried = append(tried, rec)
		if !slices.Contains(retryCodes, ce.code) {
			return nil, tried, err
		}
	}
	return nil, tried, nil
}

// parseNextOpts validates the flag values.
func parseNextOpts(claim bool, src string, labels []string, paths string, args int) (nextOpts, error) {
	o := nextOpts{claim: claim, labels: labels}
	switch {
	case args > 0:
		return o, usageError("usage: throcken next [--claim] [flags]; it takes no key")
	case src != "" && !slices.Contains(defaultNextOrder, src):
		return o, usageError("--source %q: use backlog, github or hive", src)
	case len(labels) > maxNextLabels || slices.Contains(labels, ""):
		return o, usageError("--label: at most %d labels, none empty", maxNextLabels)
	}
	if src != "" {
		o.sources = []string{src}
	}
	l, err := splitList("paths", paths, maxNextPaths)
	if err != nil {
		return o, err
	}
	if len(l) > 0 {
		o.paths, err = claims.NormalizePaths(l)
	}
	return o, err
}

type nextTaskJSON struct {
	Key    string   `json:"key"`
	Source string   `json:"source"`
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Paths  []string `json:"paths"`
	Bucket string   `json:"bucket"`
}

type nextSourceSkipJSON struct {
	Source string `json:"source"`
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
}

type nextJSON struct {
	Version     int                  `json:"version"`
	Command     string               `json:"command"`
	OK          bool                 `json:"ok"`
	Task        *nextTaskJSON        `json:"task"`
	Claimed     *claimRowJSON        `json:"claimed"`
	Tried       []tryRecord          `json:"tried"`
	Skipped     []nextSkip           `json:"skipped"`
	Truncated   bool                 `json:"truncated"`
	SourceSkips []nextSourceSkipJSON `json:"source_skips"`
	Warnings    []string             `json:"warnings"`
	Error       *taskErrorJSON       `json:"error,omitempty"`
}

func bucketName(b int) string {
	if b >= 0 && b <= 3 {
		return fmt.Sprintf("p%d", b)
	}
	return "none"
}

func taskJSONOf(t source.Task) *nextTaskJSON {
	return &nextTaskJSON{t.Key, t.Source, t.ID, t.Title, nonNil(t.Paths), bucketName(t.Bucket)}
}

// taskLine is the one line printed for the chosen task.
func taskLine(t source.Task) string {
	s := fmt.Sprintf("%s %s %s", t.Key, t.Source, t.Title)
	if len(t.Paths) > 0 {
		s += " paths " + strings.Join(t.Paths, ", ")
	}
	return clean(s + " bucket " + bucketName(t.Bucket))
}

// nextSources builds the sources to read. A source that cannot be opened is a
// warning, and failed counts it; an explicit --source github with no token is an
// error.
//
// With GITHUB_REPOSITORY unset the repository comes from the claims remote when
// that is a github.com URL (T-161); note then says so, for stderr.
func nextSources(ctx context.Context, tree source.Tree, o nextOpts, getenv func(string) string, root, remote string) (srcs []source.Source, warns []string, failed int, note string, err error) {
	want := func(name string) bool { return len(o.sources) == 0 || slices.Contains(o.sources, name) }
	if want(claims.SourceBacklog) {
		srcs = append(srcs, source.NewBacklog(tree))
	}
	if want(claims.SourceGitHub) {
		repo, token := getenv("GITHUB_REPOSITORY"), getenv("GITHUB_TOKEN")
		why, fromRemote := "GITHUB_TOKEN is not set", false
		if token != "" && repo == "" {
			if repo, why = nextRepoFromRemote(ctx, root, remote); repo == "" {
				why = "GITHUB_REPOSITORY is not set and remote " + remote + " " + why
			}
			fromRemote = repo != ""
		}
		switch {
		case repo == "" || token == "":
			if len(o.sources) > 0 {
				return nil, nil, 0, "", cerr("environment", 3, "--source github needs GITHUB_TOKEN and a repository (GITHUB_REPOSITORY or a github.com remote)")
			}
			warns = append(warns, "github source skipped: "+why)
		default:
			if l, lerr := newIssueLister(repo, token); lerr != nil {
				warns, failed = append(warns, "github: the issue source could not be opened"), failed+1
			} else {
				srcs = append(srcs, source.NewIssues(l))
				if fromRemote {
					note = fmt.Sprintf("throcken next: github issues from %s (remote %s)", repo, remote)
				}
			}
		}
	}
	// A repo with no hive has no hive source to fail.
	if _, rerr := tree.ReadDir(layout.TasksDir); want(claims.SourceHive) && !errors.Is(rerr, source.ErrNotFound) {
		srcs = append(srcs, source.NewHive(tree))
	}
	return srcs, warns, failed, note, nil
}

// runNext implements `throcken next`.
func runNext(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	f := newClaimFlags("next", "throcken next [--claim] [--source backlog|github|hive] [--label <l>]... [--paths a,b] [--lead <name>] [--owner <login>] [--max-per-holder <n>] [--repo <dir>] [--json]", stderr)
	claim := f.fs.Bool("claim", false, "claim the first task offered, trying the next on a lost race, at most 5 tries")
	src, paths := f.fs.String("source", "", "read one source: backlog, github or hive"), f.fs.String("paths", "", "comma-separated repo paths to focus on, at most 5")
	lead, maxHeld := f.fs.String("lead", "", "with --claim: who works under the claim; default the holder"), f.fs.Int("max-per-holder", 0, "with --claim: most held claims per holder; default 5")
	var labels repeatFlag
	f.fs.Var(&labels, "label", "keep tasks with this label; repeat for more, at most 5")
	if code, ok := f.parse(args); !ok {
		return code
	}
	o := taskOut{"next", *f.asJSON, stdout, stderr}
	opts, err := parseNextOpts(*claim, *src, labels, *paths, f.fs.NArg())
	if err == nil && *maxHeld < 0 {
		err = usageError("--max-per-holder %d: must be 0 or more", *maxHeld)
	}
	if err != nil {
		return failClaims(o, "", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	env, err := openEnv(ctx, *f.repo, *f.owner, *maxHeld)
	if err == nil && opts.claim {
		err = env.requireHolder() // read-only next looks up no holder
	}
	var root string
	var v claimView
	if err == nil {
		root, err = repoRoot(*f.repo)
	}
	if err == nil {
		v, err = env.view(ctx) // the one ls-remote
	}
	if err == nil && v.Snap.Head == "" {
		err = cerr("environment", 3, "the remote has no default branch head")
	}
	var tree *source.GitTree
	if err == nil {
		tree, err = source.OpenGitTree(ctx, root, v.Snap.Head)
		if errors.Is(err, source.ErrHeadMissing) {
			if err = env.Store.FetchCommit(ctx, v.Snap.Head); err == nil {
				tree, err = source.OpenGitTree(ctx, root, v.Snap.Head)
			}
		}
	}
	if err != nil {
		return failClaims(o, "", err)
	}
	defer tree.Close()
	srcs, warns, failed, note, err := nextSources(ctx, tree, opts, getenv, root, env.remote)
	if err != nil {
		return failClaims(o, "", err)
	}
	if note != "" {
		fmt.Fprintln(stderr, clean(note))
	}
	order := defaultNextOrder
	if len(opts.sources) > 0 {
		order = opts.sources
	}
	got, gerr := source.Gather(ctx, srcs, order)
	errs := []error{gerr}
	if j, ok := gerr.(interface{ Unwrap() []error }); ok {
		errs = j.Unwrap()
	}
	if ctx.Err() != nil {
		return failClaims(o, "", ctx.Err())
	}
	attempted := len(srcs) + failed
	if gerr != nil {
		for _, e := range errs {
			warns = append(warns, e.Error())
		}
		failed += len(errs)
	}
	if failed > 0 && failed == attempted {
		return failClaims(o, "", cerr("environment", 3, "no task source could be read"))
	}
	if len(got.Skipped) > 0 {
		warns = append(warns, fmt.Sprintf("%d items were skipped by the sources", len(got.Skipped)))
	}
	offered, skips := selectNext(got.Tasks, v.Snap, v.Held, opts)
	for _, s := range skips[:min(len(skips), maxNextReport)] {
		if s.Reason == "bad_task" {
			warns = append(warns, fmt.Sprintf("%s skipped: %s", truncKey(clean(s.Key)), s.Reason))
		}
	}
	out := nextJSON{Version: jsonVersion, Command: "next", OK: true, Tried: []tryRecord{}, Skipped: []nextSkip{}, SourceSkips: []nextSourceSkipJSON{}, Truncated: len(skips) > maxNextReport}
	out.Skipped = append(out.Skipped, skips[:min(len(skips), maxNextReport)]...)
	for _, k := range got.Skipped[:min(len(got.Skipped), maxNextReport)] {
		out.SourceSkips = append(out.SourceSkips, nextSourceSkipJSON{k.Source, k.Ref, k.Reason})
	}
	var chosen *source.Task
	if len(offered) > 0 {
		chosen = &offered[0]
	}
	var won claimResult
	var failure error
	if opts.claim {
		if chosen != nil && chosen.Source == claims.SourceHive {
			warns = append(warns, chosen.ID+" is a hive task and is not claimed here; claim it with throcken claim "+chosen.ID)
		}
		if afterPick != nil {
			afterPick()
		}
		r, tried, terr := claimTries(offered, func(t source.Task) error {
			res, err := claimTask(ctx, env, claims.Task{Source: t.Source, ID: t.ID, Key: t.Key}, claimInput{Paths: t.Paths, Lead: *lead, Title: t.Title})
			won = res
			warns = append(warns, res.Warnings...) // every try's warnings, not only the last
			return err
		})
		out.Tried = append(out.Tried, tried...)
		chosen, failure = nil, terr
		switch {
		case terr != nil:
			// claimTries appends the failed try to tried before it returns an error.
			return nextFail(o, out, warns, tried[len(tried)-1].Key, terr)
		case r == nil:
			failure = cerr("nothing_to_claim", 4, "nothing to claim: %d tried, none won", len(tried))
		default:
			chosen = &r.Task
		}
	}
	if opts.claim && failure == nil && chosen != nil && gateInstalled(root) {
		warns = append(warns, gateWarning(chosen.Key))
	}
	o.warn(warns)
	out.Warnings = nonNil(warns)
	if chosen != nil {
		out.Task = taskJSONOf(*chosen)
	}
	if failure != nil {
		return nextFail(o, out, nil, "", failure)
	}
	if opts.claim {
		row := rowOf(won.Claim, env.Now())
		out.Claimed = &row
	}
	if *f.asJSON {
		o.json(out)
		return 0
	}
	for _, t := range out.Tried {
		fmt.Fprintln(o.stderr, triedLine(t))
	}
	switch {
	case chosen == nil:
		fmt.Fprintln(stdout, "no task to offer")
	default:
		fmt.Fprintln(stdout, taskLine(*chosen))
	}
	if out.Claimed != nil {
		fmt.Fprintln(stdout, claimRowLine(strings.ReplaceAll(won.Outcome, "_", " "), won.Claim))
	}
	return 0
}

// gateInstalled reports whether the checkout has the merge gate workflow.
func gateInstalled(root string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(layout.GateWorkflow)))
	return err == nil
}

// gateWarning says why the merge gate cannot use a cooperative claim: the gate
// reads claims for T-<id> tickets only, so a pull request for this task would
// fail its leases check (T-215).
func gateWarning(key string) string {
	return key + " is a cooperative claim, and the merge gate reads T-<id> claims only; this repository has the gate installed, so claim a ticket with throcken claim T-<id> --dirs <dirs> --owner <you> --branch <branch> before you commit"
}

// nextFail prints a failed run. nothing_to_claim keeps the whole object with its
// tried list; every other failure is today's taskFailJSON naming the last key.
func nextFail(o taskOut, out nextJSON, warns []string, key string, err error) int {
	o.warn(warns)
	for _, t := range out.Tried {
		if !o.asJSON {
			fmt.Fprintln(o.stderr, triedLine(t))
		}
	}
	ce := asClaimError(err)
	if ce.code != "nothing_to_claim" {
		return failClaims(o, key, err)
	}
	if o.asJSON {
		out.OK, out.Error = false, &taskErrorJSON{ce.code, ce.exit, ce.Error()}
		o.json(out)
	}
	fmt.Fprintf(o.stderr, "throcken next: %s: %s\n", ce.code, clean(ce.Error()))
	return ce.exit
}
