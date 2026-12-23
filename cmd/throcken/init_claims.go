// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/throcken-sh/throcken/internal/claims/mirror"
	"github.com/throcken-sh/throcken/internal/forge"
	"github.com/throcken-sh/throcken/internal/scaffold"
)

// claimsInitLabel is one label init --claims creates.
type claimsInitLabel struct{ name, color, desc string }

var claimsInitLabels = []claimsInitLabel{
	{mirror.ClaimedLabel, "fbca04", "A task someone holds; managed by Throcken"},
	{mirror.WindowLabel, "0e8a16", "Window issue for a task outside GitHub issues; managed by Throcken"},
}

// initConflictFlags are the hive and gate flags that --claims refuses.
var initConflictFlags = map[string]bool{
	"gate-only": true, "mode": true, "profile": true, "delivery": true,
	"forge": true, "comb-mode": true, "runtime": true, "force": true,
}

// openLabelEnsurer returns the label writer of the origin remote. Tests replace
// it so none reaches GitHub.
var openLabelEnsurer = func(repo string) (forge.LabelEnsurer, error) {
	f, err := forge.New("github", forge.Options{RepoDir: repo, Remote: "origin"})
	if err != nil {
		return nil, err
	}
	if l, ok := f.(forge.LabelEnsurer); ok {
		return l, nil
	}
	return nil, errors.New("this forge cannot create labels")
}

// runInitClaims is throcken init --claims: throcken.yml, one AGENTS.md block and the
// two labels, then the sweep setup text. Exit 0 done (labels may only warn), 1
// failed before or while writing, 2 usage.
func runInitClaims(fs *flag.FlagSet, claims, noLabels bool, cwd string, stdout, stderr io.Writer) int {
	if !claims {
		fmt.Fprintln(stderr, "throcken init: --no-labels needs --claims")
		return exitUsage
	}
	conflict := ""
	fs.Visit(func(f *flag.Flag) {
		if initConflictFlags[f.Name] && conflict == "" {
			conflict = f.Name
		}
	})
	if conflict != "" {
		fmt.Fprintf(stderr, "throcken init: --claims cannot be combined with --%s\n", conflict)
		return exitUsage
	}
	fmt.Fprintln(stdout, "Initializing Throcken claims...")
	if _, err := scaffold.InitClaims(scaffold.ClaimsOptions{TargetDir: cwd, Out: stdout}); err != nil {
		fmt.Fprintf(stderr, "throcken init failed: %v\n", err)
		return 1
	}
	repo := "<owner/repo>"
	if noLabels {
		printLabelCommands(stdout)
	} else if r := ensureLabels(cwd, stdout); r != "" {
		repo = r
	}
	printSweepSetup(stdout, repo)
	return 0
}

// ensureLabels creates the labels on the origin remote and returns its
// owner/repo, or "" when it could not open one. Nothing here fails the run.
func ensureLabels(cwd string, out io.Writer) string {
	l, err := openLabelEnsurer(cwd)
	if err != nil {
		cause := "could not open the GitHub forge"
		switch {
		case errors.Is(err, forge.ErrNoForgeAuth):
			cause = "no GitHub auth (run gh auth login, or set GITHUB_TOKEN)"
		case errors.Is(err, forge.ErrForgeRemote):
			cause = "no origin remote, or it is not a github.com remote"
		}
		fmt.Fprintf(out, "  [warn]   labels not created: %s\n", cause)
		printLabelCommands(out)
		return ""
	}
	fmt.Fprintf(out, "  labels: %s (creating a label needs write access to issues on this repo)\n", l.Repository())
	for _, lb := range claimsInitLabels {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		created, err := l.EnsureLabel(ctx, lb.name, lb.color, lb.desc)
		cancel()
		switch {
		case err != nil:
			fmt.Fprintf(out, "  [warn]   label %s: %v\n", lb.name, err)
		case created:
			fmt.Fprintf(out, "  [create] label %s\n", lb.name)
		default:
			fmt.Fprintf(out, "  [skip]   label %s (exists)\n", lb.name)
		}
	}
	return l.Repository()
}

func printLabelCommands(out io.Writer) {
	fmt.Fprintln(out, "Create the labels by hand:")
	for _, lb := range claimsInitLabels {
		fmt.Fprintf(out, "  gh label create %s --description %q --color %s\n", lb.name, lb.desc, lb.color)
	}
}

func printSweepSetup(out io.Writer, repo string) {
	fmt.Fprintf(out, `
Claims need a sweep. "throcken sweep" expires stale claims, repairs the issue mirror and announces vanished claims, and nothing else runs it.
Run it from a timer every 15 minutes. Do not use a GitHub-hosted scheduled workflow: it is delayed under load and a custom ref push triggers none.
It needs GITHUB_TOKEN, a fine-grained token limited to this repo's contents and issues, and GITHUB_REPOSITORY=%s. You create and store the token; init never asks for it.
Try it first with "throcken sweep --dry-run", which writes nothing.
The systemd timer, service and pinned wrapper are in examples/sweep/ of the Throcken repo (throcken-sweep.timer, throcken-sweep.service, throcken-sweep-run.sh, steps in its README.md): https://github.com/throcken-sh/throcken/tree/main/examples/sweep
Until the sweep runs, claims still work; they just do not expire or mirror on their own.
`, repo)
}
