// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/mirror"
	"github.com/throcken-sh/throcken/internal/claims/store"
	"github.com/throcken-sh/throcken/internal/claims/sweep"
	"github.com/throcken-sh/throcken/internal/comb"
	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/forge"
	"github.com/throcken-sh/throcken/internal/layout"
)

// sweepDeadline bounds one run; the timer's flock keeps two runs apart.
var sweepDeadline = 5 * time.Minute

// sweepOpen builds the dependencies of one run. Tests replace it with fakes.
var sweepOpen = openSweepDeps

var (
	sweepRemotePat = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	sweepRepoPat   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)
)

type sweepJSON struct {
	Version      int               `json:"version"`
	Command      string            `json:"command"`
	OK           bool              `json:"ok"`
	DryRun       bool              `json:"dry_run"`
	Expired      int               `json:"expired"`
	Released     int               `json:"released"`
	Rendered     int               `json:"rendered"`
	Vanished     int               `json:"vanished"`
	StateWritten bool              `json:"state_written"`
	Warnings     []string          `json:"warnings"`
	Reports      []sweepReportJSON `json:"reports"`
}

// sweepReportJSON is a report: a rule name, a key and a count, never a login,
// a path or a title.
type sweepReportJSON struct {
	Kind string `json:"kind"`
	Key  string `json:"key,omitempty"`
	N    int    `json:"n"`
}

// runSweep is throcken sweep [--remote <name>] [--repo <owner/repo>] [--dry-run]
// [--json]. Exit codes: 0 done (warnings allowed), 1 interrupted, 2 usage, 3
// environment (no token, no remote, listing failed). The token is read from
// the environment and never printed.
func runSweep(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("sweep", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	remote := fs.String("remote", "", "git remote name")
	repo := fs.String("repo", "", "owner/repo")
	dry := fs.Bool("dry-run", false, "print the plan and write nothing")
	asJSON := fs.Bool("json", false, "print one JSON object")
	fail := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "throcken sweep: %s\n", clean(fmt.Sprintf(format, a...)))
		return code
	}
	if err := fs.Parse(args); err != nil {
		return fail(exitUsage, "%v", err)
	}
	switch {
	case fs.NArg() > 0:
		return fail(exitUsage, "takes no arguments")
	case *remote != "" && !sweepRemotePat.MatchString(*remote):
		return fail(exitUsage, "--remote must be a plain remote name")
	case *repo != "" && !sweepRepoPat.MatchString(*repo):
		return fail(exitUsage, "--repo must be <owner>/<repo>")
	case getenv("GITHUB_TOKEN") == "":
		return fail(3, "GITHUB_TOKEN is not set")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, sweepDeadline)
	defer cancel()
	want := *repo
	if want == "" {
		if want = getenv("GITHUB_REPOSITORY"); want != "" && !sweepRepoPat.MatchString(want) {
			return fail(3, "GITHUB_REPOSITORY must be <owner>/<repo>")
		}
	}
	if want != "" {
		if got := sweepRemoteRepo(ctx, *remote); got == "" || !strings.EqualFold(got, want) {
			return fail(3, "the remote is not the wanted GitHub repository")
		}
	}
	deps, err := sweepOpen(ctx, *remote, *dry)
	if err != nil {
		return fail(3, "%v", err)
	}
	deps.Log = stderr
	if deps.Merged == nil {
		deps.Merged = sweepMerged(ctx, *remote, want, getenv("GITHUB_TOKEN"))
	}
	res, err := sweep.Run(ctx, deps, *dry)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return fail(1, "interrupted")
		}
		return fail(3, "git or remote failure; nothing was written")
	}
	if deps.Merged == nil {
		res.Warnings = append(res.Warnings, "no merged pull request lister (no token or repository): release on merge is off")
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(stderr, "throcken sweep: warning: %s\n", clean(w))
	}
	if *asJSON {
		o := sweepJSON{jsonVersion, "sweep", true, *dry, res.Expired, res.Released, res.Rendered, res.Vanished, res.StateWritten, []string{}, []sweepReportJSON{}}
		for _, r := range res.Reports {
			o.Reports = append(o.Reports, sweepReportJSON{r.Kind, r.Key, r.N})
		}
		for _, w := range res.Warnings {
			o.Warnings = append(o.Warnings, clean(w))
		}
		data, _ := json.Marshal(o)
		fmt.Fprintf(stdout, "%s\n", data)
		return 0
	}
	if *dry {
		fmt.Fprintf(stdout, "throcken sweep: dry run, would expire %d, release %d, render %d, announce %d vanished\n", res.Expired, res.Released, res.Rendered, res.Vanished)
		return 0
	}
	fmt.Fprintf(stdout, "throcken sweep: expired %d, released %d, rendered %d, vanished %d\n", res.Expired, res.Released, res.Rendered, res.Vanished)
	return 0
}

// sweepMerged is the merged pull request lister of one run, read-only and built
// from the token and the wanted (else the remote's) repository. It is nil when no
// repository can be named, which turns release on merge off. Tests replace it.
var sweepMerged = func(ctx context.Context, remote, repo, token string) func(context.Context, time.Time) ([]sweep.Merged, error) {
	if repo == "" {
		repo = sweepRemoteRepo(ctx, remote)
	}
	l, err := forge.NewTokenPullLister(repo, token, "https://api.github.com")
	if err != nil {
		return nil
	}
	return func(ctx context.Context, since time.Time) ([]sweep.Merged, error) {
		list, err := l.MergedSince(ctx, since)
		if err != nil {
			return nil, err
		}
		out := make([]sweep.Merged, 0, len(list.Pulls))
		for _, p := range list.Pulls {
			out = append(out, sweep.Merged{Number: p.Number, Author: p.Author, Branch: p.Branch, MergedAt: p.MergedAt, Task: sweep.TaskOf(p.Body)})
		}
		if list.Truncated {
			return out, sweep.ErrTruncated
		}
		return out, nil
	}
}

// sweepRemoteName is the remote to use: the flag, else forge.remote of the
// config, else origin.
func sweepRemoteName(root, remote string) string {
	if remote != "" {
		return remote
	}
	if cfg, err := config.Load(filepath.Join(root, layout.Config)); err == nil && cfg.Forge.Remote != "" {
		return cfg.Forge.Remote
	}
	return "origin"
}

// sweepRemoteRepo returns the owner/repo of the remote's github.com URL, read the
// way headTasks reads it, or "" when there is no repository, no remote or the URL
// is not github.com. Tests replace it.
var sweepRemoteRepo = func(ctx context.Context, remote string) string {
	root, err := repoRoot("")
	if err != nil {
		return ""
	}
	out, err := exec.CommandContext(ctx, "git", "-C", root, "remote", "get-url", sweepRemoteName(root, remote)).Output()
	if err != nil {
		return ""
	}
	if m := githubRepoURL.FindStringSubmatch(strings.TrimSpace(string(out))); m != nil {
		return m[1]
	}
	return ""
}

// openSweepDeps wires the store, the hive view, the state ref and the issue
// mirror of this repository's remote.
func openSweepDeps(ctx context.Context, remote string, dry bool) (sweep.Deps, error) {
	root, err := repoRoot("")
	if err != nil {
		return sweep.Deps{}, err
	}
	remote = sweepRemoteName(root, remote)
	now := func() time.Time { return claimNow().UTC().Truncate(time.Second) }
	st, err := store.New(store.Options{RepoDir: root, Remote: remote, Now: now})
	if err != nil {
		return sweep.Deps{}, err
	}
	cb, err := comb.NewGitBackend(comb.Options{RepoDir: root, Remote: remote, Now: now})
	if err != nil {
		return sweep.Deps{}, err
	}
	gs, err := sweep.NewGitState(root, remote, "", nil)
	if err != nil {
		return sweep.Deps{}, err
	}
	recs := map[string]store.Claim{}
	m := &sweepMirror{now: now, recs: recs}
	if !dry {
		m.ap = mirrorFor(ctx, root, remote)
	}
	return sweep.Deps{
		Claims: &sweepClaims{Store: st, recs: recs},
		Mirror: m,
		State:  gs,
		Now:    now,
		Hive: func(ctx context.Context) ([]claims.Claim, error) {
			leases, _, _, err := cb.ClaimsView(ctx)
			var out []claims.Claim
			for _, l := range leases {
				if c, err := claims.HiveClaimOf(l); err == nil {
					out = append(out, c)
				}
			}
			return out, err
		},
	}, nil
}

// sweepClaims is the store, remembering each listed claim so the mirror can
// render the release of one the sweep just deleted.
type sweepClaims struct {
	*store.Store
	recs map[string]store.Claim
}

func (s *sweepClaims) List(ctx context.Context) (store.Snapshot, error) {
	snap, err := s.Store.List(ctx)
	for _, c := range snap.Claims {
		s.recs[c.Key] = c
	}
	return snap, err
}

// sweepMirror adapts mirror.Mirror.Apply to sweep.Mirror. Render is a Claimed
// event (full state, idempotent) and Clear is a Released event with the log
// reason, so Apply writes "released" in the sticky comment, removes the label and
// removes the assignee only when Throcken set it. RenderHive and Vanished call the
// mirror when the applier has those methods (T-150) and are silent no-ops when it
// does not; a Result warning becomes the returned error.
type sweepMirror struct {
	ap   mirrorApplier
	now  func() time.Time
	recs map[string]store.Claim
}

func (m *sweepMirror) apply(ctx context.Context, ev mirror.Event) error {
	if m.ap == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, mirrorTimeout)
	defer cancel()
	ev.Now = m.now()
	if w := m.ap.Apply(ctx, ev).Warnings; len(w) > 0 {
		return errors.New(w[0])
	}
	return nil
}

func (m *sweepMirror) Render(ctx context.Context, c store.Claim) error {
	return m.apply(ctx, mirror.Event{Kind: mirror.Claimed, Rec: c.Record, OID: c.OID})
}

func (m *sweepMirror) Clear(ctx context.Context, key, reason string) error {
	c, ok := m.recs[key]
	if !ok {
		return errors.New("no record to clear")
	}
	return m.apply(ctx, mirror.Event{Kind: mirror.Released, Rec: c.Record, OID: c.OID, Reason: reason})
}

// hiveMirror is the part of the mirror a sweep needs for hive windows and
// vanished notices. mirrorApplier has only Apply, so it is reached by assertion.
type hiveMirror interface {
	RenderHive(ctx context.Context, c claims.Claim, now time.Time) mirror.Result
	Vanished(ctx context.Context, key, lastOID string, now time.Time) mirror.Result
}

// A signature drift in the mirror fails the build instead of silencing hive work.
var _ hiveMirror = (*mirror.Mirror)(nil)

// hive runs call under mirrorTimeout when the applier has the hive methods. A nil
// applier, or one without them, is a silent no-op.
func (m *sweepMirror) hive(ctx context.Context, call func(context.Context, hiveMirror, time.Time) mirror.Result) error {
	hm, ok := m.ap.(hiveMirror)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, mirrorTimeout)
	defer cancel()
	if w := call(ctx, hm, m.now()).Warnings; len(w) > 0 {
		return errors.New(w[0])
	}
	return nil
}

func (m *sweepMirror) RenderHive(ctx context.Context, c claims.Claim) error {
	return m.hive(ctx, func(ctx context.Context, hm hiveMirror, now time.Time) mirror.Result {
		return hm.RenderHive(ctx, c, now)
	})
}

func (m *sweepMirror) Vanished(ctx context.Context, key, lastOID string) error {
	return m.hive(ctx, func(ctx context.Context, hm hiveMirror, now time.Time) mirror.Result {
		return hm.Vanished(ctx, key, lastOID, now)
	})
}
