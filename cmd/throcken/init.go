// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/layout"
	"github.com/throcken-sh/throcken/internal/scaffold"
)

// initBuildInfo is the build stamp source for init. Nil means the running
// binary's build info; tests set it to stand in for a stamped build.
var initBuildInfo func() (*debug.BuildInfo, bool)

// initStdin and initInteractive feed the solo question (T-080). Nil means
// os.Stdin and a check that stdin is a terminal; tests set both.
var (
	initStdin       io.Reader
	initInteractive func() bool
)

// stdinIsTerminal reports whether stdin is a terminal, so init never waits on
// a pipe, a file or CI.
func stdinIsTerminal() bool { return isTerminal(os.Stdin) }

// isTerminal reports whether f is a character device other than the null
// device, which CI often gives as stdin.
func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(fi, null)
}

// soloQuestion is asked when --mode is not given and stdin is a terminal.
const soloQuestion = `Gate mode. Open reports lease, tier and decision findings as warnings and lets the merge go ahead; guard fails the check on them.
Is this a solo repo, where you are the only one who merges? Yes writes gate.mode: open, no keeps guard. [y/N] `

// askGateMode returns the --mode value, or asks the solo question on a
// terminal. Anything but y or yes, an empty line or no terminal keeps guard
// (D-382: open is an explicit opt-in).
func askGateMode(flagMode string, stdout io.Writer) string {
	if flagMode != "" {
		return flagMode
	}
	interactive := initInteractive
	if interactive == nil {
		interactive = stdinIsTerminal
	}
	if !interactive() {
		return config.GateModeGuard
	}
	in := initStdin
	if in == nil {
		in = os.Stdin
	}
	fmt.Fprint(stdout, soloQuestion)
	line, _ := bufio.NewReader(io.LimitReader(in, 256)).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return config.GateModeOpen
	}
	return config.GateModeGuard
}

// checkInitChoices rejects an invalid --profile, --delivery, --forge or
// --comb-mode or --mode before anything is written. The wording is the scaffold's.
func checkInitChoices(profile, delivery, forge, combMode, mode string) error {
	if profile != "cli" {
		return fmt.Errorf("unsupported profile %q in v0.1 (only 'cli' is supported; others arrive in v0.2)", profile)
	}
	if delivery != "installed" && delivery != "hosted" {
		return fmt.Errorf("invalid --delivery=%q (must be 'installed' or 'hosted')", delivery)
	}
	if forge != "github" && forge != "none" {
		return fmt.Errorf("invalid --forge=%q (must be 'github' or 'none')", forge)
	}
	if combMode != "direct" && combMode != "relay" {
		return fmt.Errorf("invalid --comb-mode=%q (must be 'direct' or 'relay')", combMode)
	}
	switch mode {
	case "", config.GateModeGuard, config.GateModeOpen, config.GateModeHold:
	default:
		return fmt.Errorf("invalid --mode=%q (must be 'guard', 'open' or 'hold')", mode)
	}
	return nil
}

// runInit scaffolds a hive in cwd or, with --gate-only, just the gate. Exit
// codes: 0 done, 1 init failed, 2 usage (bad flag, stray argument, invalid
// value).
func runInit(args []string, cwd string, stdout, stderr io.Writer) int {
	initCmd := flag.NewFlagSet("init", flag.ContinueOnError)
	initCmd.SetOutput(stderr)
	profile := initCmd.String("profile", "cli", "Project profile (v0.1: 'cli')")
	delivery := initCmd.String("delivery", "installed", "Delivery model: 'installed' or 'hosted'")
	forge := initCmd.String("forge", "github", "Forge adapter (v0.1: 'github')")
	combMode := initCmd.String("comb-mode", "direct", "Claim ref mode: 'direct' ('relay' is accepted but not implemented)")
	rt := initCmd.String("runtime", "claude-code", "Local agent runtime ('claude-code' or 'none')")
	force := initCmd.Bool("force", false, "Rewrite managed Throcken files (seeded files are never overwritten)")
	gateOnly := initCmd.Bool("gate-only", false, "Write only the gate workflow, a small config and DECISIONS.md")
	mode := initCmd.String("mode", "", "Gate mode to seed: 'guard', 'open' (findings are warnings, for a solo repo) or 'hold'. Without it, init asks on a terminal and uses guard otherwise")
	claims := initCmd.Bool("claims", false, "Claims-only install: throcken.yml, an AGENTS.md section and the two labels; no hive, gate or ruleset")
	noLabels := initCmd.Bool("no-labels", false, "With --claims, do not create the labels (print the gh commands instead)")
	if err := initCmd.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}
	if initCmd.NArg() > 0 {
		fmt.Fprintln(stderr, "throcken init takes no arguments")
		return exitUsage
	}
	if *claims || *noLabels {
		return runInitClaims(initCmd, *claims, *noLabels, cwd, stdout, stderr)
	}
	if err := checkInitChoices(*profile, *delivery, *forge, *combMode, *mode); err != nil {
		fmt.Fprintf(stderr, "throcken init failed: %v\n", err)
		return exitUsage
	}

	opts := scaffold.InitOptions{
		TargetDir: cwd,
		Profile:   *profile,
		Delivery:  *delivery,
		Forge:     *forge,
		CombMode:  *combMode,
		Runtime:   *rt,
		Force:     *force,
		GateOnly:  *gateOnly,
		GateMode:  *mode,
		BuildInfo: initBuildInfo,
		Out:       stdout,
	}

	// A seeded config is never rewritten, so a re-run neither asks nor changes
	// gate.mode.
	shown := "unchanged"
	if _, err := os.Lstat(filepath.Join(cwd, filepath.FromSlash(layout.Config))); err == nil {
		if *mode != "" {
			fmt.Fprintf(stdout, "  [note]   %s exists; --mode does not change its gate.mode\n", layout.Config)
		}
	} else {
		opts.GateMode = askGateMode(*mode, stdout)
		shown = opts.GateMode
	}

	if opts.GateOnly {
		fmt.Fprintf(stdout, "Initializing Throcken gate (gate-only, mode=%s)...\n", shown)
		if err := scaffold.InitRepo(opts); err != nil {
			fmt.Fprintf(stderr, "throcken init failed: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Gate initialized. Next: commit %s, %s and %s, then require the check verify-leases-and-tiers on your default branch.\n",
			layout.GateWorkflow, layout.Config, layout.Decisions)
		return 0
	}
	fmt.Fprintf(stdout, "Initializing Throcken Hive (profile=%s, delivery=%s, comb=%s, runtime=%s, mode=%s)...\n",
		opts.Profile, opts.Delivery, opts.CombMode, opts.Runtime, shown)
	if err := scaffold.InitRepo(opts); err != nil {
		fmt.Fprintf(stderr, "throcken init failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Hive initialized. Next: edit %s, then commit CLAUDE.md (or AGENTS.md) and .gitignore with the rest.\n", layout.ThrockenMD)
	return 0
}
