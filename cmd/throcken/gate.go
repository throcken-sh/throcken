// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/throcken-sh/throcken/internal/decisions"
	"github.com/throcken-sh/throcken/internal/layout"
)

// Exit codes shared by every gate check. CI fails on any non-zero code.
const (
	gatePass  = 0 // pass or unchanged
	gateFail  = 1 // the check rejected the change
	gateUsage = 2
	gateError = 3 // git or I/O failure: the check could not run
)

// errGit marks a failure of the git plumbing itself (exit 3), as opposed to a
// check failure (exit 1).
var errGit = errors.New("git")

// oidPattern is the only form a resolved revision may take before it is used
// as a git argument.
var oidPattern = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// runGate implements `throcken gate <check> [flags]`. It never calls os.Exit,
// and there is no override flag: an override is an admin merge, never a
// flag an agent can pass.
func runGate(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) > 0 {
		switch args[0] {
		case "decisions":
			return runGateDecisions(args[1:], stdout, stderr, getenv)
		case "verify", checkLeases, checkTiers:
			return runGateRange(args[0], args[1:], stdout, stderr, getenv)
		}
		fmt.Fprintf(stderr, "throcken gate: unknown check %q\n\n", args[0])
	}
	fmt.Fprintf(stderr, `Usage: throcken gate <check> --base <rev> --head <rev> [--repo <dir>]

Merge-gate checks CI runs against a pull request. Each compares
merge-base(base, head) to head. Exit codes: 0 pass or unchanged, 1 check
failed, 2 usage, 3 git or I/O error. No override flag exists; an override is
an admin merge that bypasses the required check.

Checks:
  verify      Run leases, tiers and decisions; report every failure and exit
              with the worst code.
  leases      Every commit is bound to a ticket (T-<id>: subject, Throcken-Ticket:
              trailer or --branch) and its paths stay inside the claim
              directories, exact case, with no new symlink or submodule. The
              only merge accepted is an update from the base branch.
  tiers       No commit touches a Tier 3 path (including gate.protected_paths
              of the base config) or, under a light claim, a Tier 2 path; no
              two head paths differ only in case.
  decisions   Reject any change to %s that is not a pure append of
              well-formed entries.

verify, leases and tiers also take --branch <name> (default GITHUB_HEAD_REF
under GitHub Actions); throcken/T-<id> and t-<id> branches bind that ticket.
Under GitHub Actions on a pull request event, a listed gate.approvers account
approving the exact head passes a gate.protected_paths change, and verify
warns when the PR body lacks matching Throcken-Ticket, Throcken-Risk-Tier and
Throcken-Verdict trailers. A head commit SSH-signed with the key that
%s at base lists for the first gate.approvers
entry, checked with ssh-keygen -Y verify, passes every Tier 3 path, on or
off Actions.

verify reads gate.mode from the base config. guard, the default, fails on a
finding. open prints each finding as a warning and exits 0. Exit codes 2 and 3
do not change, a change too large to check still fails, and leases, tiers and
decisions run alone stay strict.
`, layout.Decisions, allowedSignersPath)
	return gateUsage
}

func runGateDecisions(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	return runGateDecisionsMode(args, stdout, stderr, getenv, false)
}

// runGateDecisionsMode is runGateDecisions; with open set (gate.mode open, from
// verify only) a failure prints as a would-be finding and exits 0. Exit 3 stays.
func runGateDecisionsMode(args []string, stdout, stderr io.Writer, getenv func(string) string, open bool) int {
	fs := flag.NewFlagSet("gate decisions", flag.ContinueOnError)
	fs.SetOutput(stderr)
	base := fs.String("base", "", "PR base revision (required)")
	head := fs.String("head", "", "PR head revision (required)")
	repo := fs.String("repo", ".", "Git repository to inspect")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return gatePass
		}
		return gateUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "throcken gate decisions: unexpected argument %q\n", fs.Arg(0))
		return gateUsage
	}
	for _, f := range []struct{ name, rev string }{{"--base", *base}, {"--head", *head}} {
		if err := checkRev(f.rev); err != nil {
			fmt.Fprintf(stderr, "throcken gate decisions: %s %v\n", f.name, err)
			return gateUsage
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	added, err := gateDecisions(gitRunner{ctx, *repo}, *base, *head)
	if err != nil {
		// CR and LF become a space first (unchanged), then annotData encodes
		// %, tab and backslash; text without those bytes is byte-identical.
		reason := annotData.Replace(strings.NewReplacer("\r", " ", "\n", " ").Replace(err.Error()))
		switch {
		case errors.Is(err, errGit):
			fmt.Fprintf(stderr, "decisions: error: %s\n", reason)
			return gateError
		case open:
			printWouldFail(stderr, getenv("GITHUB_ACTIONS") == "true", "decisions", layout.Decisions, reason)
			return gatePass
		case getenv("GITHUB_ACTIONS") == "true":
			fmt.Fprintf(stderr, "::error file=%s::%s\n", layout.Decisions, reason)
		default:
			fmt.Fprintf(stderr, "decisions: FAIL: %s\n", reason)
		}
		return gateFail
	}
	if len(added) == 0 {
		fmt.Fprintln(stdout, "decisions: unchanged")
		return gatePass
	}
	ids := make([]string, len(added))
	for i, id := range added {
		ids[i] = fmt.Sprintf("D-%03d", id)
	}
	fmt.Fprintf(stdout, "decisions: ok, appended %s\n", strings.Join(ids, ", "))
	return gatePass
}

// checkRev rejects anything that could be read as a git option or that git
// could not have produced as a revision name.
func checkRev(rev string) error {
	switch {
	case rev == "":
		return errors.New("is required")
	case len(rev) > 255:
		return errors.New("is longer than 255 bytes")
	case rev[0] == '-':
		return errors.New("must not start with -")
	case strings.IndexByte(rev, 0) >= 0 || strings.IndexFunc(rev, unicode.IsSpace) >= 0:
		return errors.New("must not contain NUL or whitespace")
	}
	return nil
}

// gateDecisions compares merge-base(base, head) to head, not base to head.
// In CI, base is the current tip of main. If main gained D-019 after the
// branch was cut and the PR never touched the log, base to head would show
// D-019 "removed" and fail a clean PR; against the merge-base that PR shows no
// change. Two PRs that both append D-019 each pass against their own
// merge-base. The second cannot merge anyway: both append after the same final
// line, so git reports a textual conflict, and once the author merges main the
// merge-base moves and the check reruns against the new D-019. Only the net
// change matters; intermediate commits that edit and then revert an entry are
// not inspected, what lands is head. Blobs are read raw from the object store,
// never from the working tree, so .gitattributes conversion cannot alter them.
func gateDecisions(g gitRunner, base, head string) ([]int, error) {
	baseOID, err := g.resolve(base)
	if err != nil {
		return nil, err
	}
	headOID, err := g.resolve(head)
	if err != nil {
		return nil, err
	}
	out, err := g.run("merge-base", baseOID, headOID)
	mb := strings.TrimSpace(string(out))
	if err != nil || !oidPattern.MatchString(mb) {
		return nil, fmt.Errorf("%w: no merge-base; is the clone shallow? use fetch-depth: 0 (%v)", errGit, err)
	}
	out, err = g.run("diff-tree", "-r", "-z", "--name-only", "--no-renames", mb, headOID)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, p := range strings.Split(string(out), "\x00") {
		for _, log := range decisionsPaths {
			switch {
			case p == log:
				changed = true
			case strings.EqualFold(p, log):
				return nil, fmt.Errorf("%s is a case variant of %s and would shadow it on case-insensitive checkouts", p, log)
			}
		}
	}
	if !changed {
		return nil, nil
	}
	old, oldExists, err := g.readLog(mb, "base")
	if err != nil {
		return nil, err
	}
	next, nextExists, err := g.readLog(headOID, "head")
	if err != nil {
		return nil, err
	}
	return decisions.VerifyTransition(old, oldExists, next, nextExists)
}

// gitRunner runs read-only git plumbing in one repository: rev-parse,
// merge-base, diff-tree, ls-tree, and cat-file. Separate argv, no shell.
type gitRunner struct {
	ctx  context.Context
	repo string
}

func (g gitRunner) run(args ...string) ([]byte, error) {
	cmd := exec.CommandContext(g.ctx, "git", append([]string{"-C", g.repo}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w %s: %v: %s", errGit, args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// resolve turns a validated revision into a commit OID.
func (g gitRunner) resolve(rev string) (string, error) {
	out, err := g.run("rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	oid := strings.TrimSpace(string(out))
	if err != nil || !oidPattern.MatchString(oid) {
		return "", fmt.Errorf("%w: cannot resolve %q to a commit (%v)", errGit, rev, err)
	}
	return oid, nil
}

// legacyDecisions is layout.Decisions under the old control folder name (T-176).
const legacyDecisions = ".waggle/hive/DECISIONS.md"

// decisionsPaths lists the paths whose change starts the decisions check: the
// log, and the same file under the old folder name. The old path is watched
// so that a change to it fails (readLog) and never passes as no change.
var decisionsPaths = []string{layout.Decisions, legacyDecisions}

// readLog returns the raw DECISIONS.md blob at commit, or exists=false when
// the commit holds none. A log under the old folder name is a check failure:
// it is no longer read, and a silent skip would let its entries be edited.
func (g gitRunner) readLog(commit, side string) (data []byte, exists bool, err error) {
	out, err := g.run("ls-tree", "-z", "--full-tree", commit, "--", legacyDecisions)
	if err != nil {
		return nil, false, err
	}
	if len(out) != 0 {
		return nil, false, fmt.Errorf("%s: the decisions log is still at %s, which this gate no longer reads; move it with throcken migrate while the gate is pinned to a %s release", side, legacyDecisions, lastLegacyGate)
	}
	return g.readLogAt(commit, side, layout.Decisions)
}

// readLogAt is readLog for one path. Anything but a regular 100644 blob under
// the size cap is a check failure.
func (g gitRunner) readLogAt(commit, side, log string) (data []byte, exists bool, err error) {
	out, err := g.run("ls-tree", "-z", "--full-tree", commit, "--", log)
	if err != nil || len(out) == 0 {
		return nil, false, err
	}
	rec, _, _ := strings.Cut(string(out), "\x00")
	meta, _, _ := strings.Cut(rec, "\t")
	f := strings.Fields(meta)
	if len(f) != 3 || !oidPattern.MatchString(f[2]) {
		return nil, false, fmt.Errorf("%w ls-tree: unexpected output %q", errGit, rec)
	}
	if f[0] != "100644" || f[1] != "blob" {
		return nil, false, fmt.Errorf("%s: %s is mode %s type %s; it must be a regular file (100644 blob)", side, log, f[0], f[1])
	}
	out, err = g.run("cat-file", "-s", f[2])
	if err != nil {
		return nil, false, err
	}
	size, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return nil, false, fmt.Errorf("%w cat-file -s: unexpected output %q", errGit, out)
	}
	if size > decisions.MaxLogBytes {
		return nil, false, fmt.Errorf("%s: %s is %d bytes, over the %d byte cap", side, log, size, decisions.MaxLogBytes)
	}
	data, err = g.run("cat-file", "blob", f[2])
	return data, err == nil, err
}
