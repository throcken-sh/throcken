// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"

	"github.com/throcken-sh/throcken/internal/scaffold"
)

// upgradeBuildInfo is the build stamp reader; tests inject a pinned one.
var upgradeBuildInfo = debug.ReadBuildInfo

// upgradeExec runs git and gh for --pr; nil means the real commands, tests inject a mock.
var upgradeExec scaffold.ExecFunc

// runUpgrade implements `throcken upgrade`. It prints the plan to re-render the
// managed files from this build and move throcken.pin, and, with --apply,
// executes it. Exit codes: 0 ok (dry run or applied), 1 refused (a
// precondition failed, nothing changed), 2 usage, 3 git or I/O failure.
func runUpgrade(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: throcken upgrade [--apply] [--diff] [--allow-downgrade] [--runtime=claude-code|none] [--pr [--author \"Name <email>\"]] [--to <tag-or-sha>]")
		fmt.Fprintln(stderr, "Print the plan to re-render managed files from this build and move throcken.pin; --apply executes it.")
		fmt.Fprintln(stderr, "--to pins to a published release tag or a full 40-hex commit even when this build is newer; the templates still come from this build, so they must stay compatible with that pin.")
		fmt.Fprintln(stderr, "--pr (after --apply) commits the changes on a new branch, pushes it and opens a bump PR with gh (GH_TOKEN or gh auth); it never merges. The commit author, committer and Signed-off-by come from git config user.name and user.email, or --author; with neither it refuses. --pr also refuses when the work tree has uncommitted or untracked files, and stages only the files apply wrote.")
		fs.PrintDefaults()
	}
	apply := fs.Bool("apply", false, "Execute the plan (default: dry run, print it and change nothing)")
	diff := fs.Bool("diff", false, "Print a unified diff under every [rewrite] line")
	allowDowngrade := fs.Bool("allow-downgrade", false, "Permit a release tag lower than the current pin")
	rt := fs.String("runtime", "claude-code", "Local agent runtime whose shims to regenerate ('claude-code' or 'none')")
	to := fs.String("to", "", "Pin to this release tag (vMAJOR.MINOR.PATCH) or full 40-hex commit instead of this build's own stamp")
	pr := fs.Bool("pr", false, "After --apply, commit on a new branch, push and open a PR on this repo (never merges)")
	author := fs.String("author", "", "With --pr, commit as \"Name <email>\" instead of git config user.name and user.email")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "throcken upgrade: unexpected argument %q\n", fs.Arg(0))
		fs.Usage()
		return 2
	}
	if *rt != "claude-code" && *rt != "none" {
		fmt.Fprintf(stderr, "throcken upgrade: unsupported --runtime=%q (supported: 'claude-code', 'none')\n", *rt)
		return 2
	}

	if *author != "" && !*pr {
		fmt.Fprintln(stderr, "throcken upgrade: --author needs --pr")
		return 2
	}
	if *pr && !*apply {
		fmt.Fprintln(stderr, "throcken upgrade: --pr needs --apply")
		return 2
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "throcken upgrade: resolving working directory: %v\n", err)
		return 3
	}
	err = scaffold.Upgrade(scaffold.UpgradeOptions{
		Dir: cwd, Apply: *apply, Diff: *diff, AllowDowngrade: *allowDowngrade, Runtime: *rt, Out: stdout,
		BuildInfo: upgradeBuildInfo, To: *to, PR: *pr, Author: *author, Exec: upgradeExec,
	})
	switch {
	case err == nil:
		return 0
	case errors.Is(err, scaffold.ErrRefused):
		fmt.Fprintf(stderr, "throcken upgrade refused: %v\n", err)
		return 1
	default:
		fmt.Fprintf(stderr, "throcken upgrade failed: %v\n", err)
		return 3
	}
}
