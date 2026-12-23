// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	iofs "io/fs"
	"path/filepath"
	"time"

	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/dispatch"
	"github.com/throcken-sh/throcken/internal/forge"
	"github.com/throcken-sh/throcken/internal/layout"
)

// Injection points for tests, which never run in parallel in this package.
var (
	newForge    = forge.New
	probeClaims = forge.ProbeClaimRefs
)

const doctorTimeout = 2 * time.Minute

// runDoctor implements `throcken doctor`: can this clone push claim refs, and
// is the gate a required check with up-to-date branches. Exit codes: 0 every
// required finding is ok or skipped, 1 a required finding is missing or
// unknown, 2 usage, 3 config, forge or default branch could not be read.
func runDoctor(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprintln(stderr, "Usage: throcken doctor [--repo <dir>] [--no-write]"); fs.PrintDefaults() }
	repo := fs.String("repo", "", "Repository directory (default: the current work tree root)")
	noWrite := fs.Bool("no-write", false, "Do not push test refs to the remote")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	exit := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "throcken doctor "+format+"\n", a...)
		return code
	}
	if fs.NArg() > 0 {
		return exit(2, "unexpected argument %q", fs.Arg(0))
	}
	root, err := repoRoot(*repo)
	if err != nil {
		if code, ok := noRepoExit(stderr, "doctor", err); ok {
			return code
		}
		return exit(3, "failed: %v", err)
	}
	cfg, err := config.Load(filepath.Join(root, layout.Config))
	if errors.Is(err, iofs.ErrNotExist) {
		fmt.Fprintf(stderr, "throcken doctor failed: %v\n", err)
		fmt.Fprintf(stderr, "No %s here. To set up the gate, run: throcken init --gate-only\n", layout.Config)
		return 3
	}
	if err != nil {
		return exit(3, "failed: %v", err)
	}
	if line, warns := paceDoctor(root); line != "" {
		fmt.Fprintln(stdout, line)
		for _, w := range warns {
			fmt.Fprintln(stderr, w)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), doctorTimeout)
	defer cancel()
	if err := dispatch.CheckRemote(ctx, &dispatch.Git{Dir: root}, cfg.Forge.Remote); err != nil {
		if line, ok := missingRemoteLine("doctor", err); ok {
			fmt.Fprintln(stderr, line)
			return 3
		}
		return exit(3, "failed: %v", err)
	}
	cf, cline := claimsFinding(ctx, root, cfg)
	if cfg.Forge.Remote == "" {
		fmt.Fprintln(stdout, "Local-only repo: no forge checks. After adding a remote and setting forge.remote, run throcken doctor.")
		printClaims(stdout, cf, cline)
		return 0
	}
	f, err := newForge(cfg.Forge.Provider, forge.Options{RepoDir: root, Remote: cfg.Forge.Remote, Getenv: getenv})
	if err != nil {
		return exit(3, "failed: %v", err)
	}
	report, err := f.Probe(ctx, forge.ProbeOptions{Write: !*noWrite, MergeStrategy: cfg.Forge.MergeStrategy,
		GateCheck: forge.DefaultGateCheck})
	if err != nil {
		return exit(3, "failed: %v", err)
	}
	holdFindings(&report, cfg.Gate.Mode)
	claims := probeClaims(ctx, root, cfg.Forge.Remote, !*noWrite, stdout)
	report.Findings = append([]forge.Finding{claims}, report.Findings...)
	if err := forge.Render(stdout, report); err != nil {
		return exit(3, "failed: %v", err)
	}
	printClaims(stdout, cf, cline)
	for _, fd := range report.Findings {
		if fd.Required && (fd.Status == forge.StatusMissing || fd.Status == forge.StatusUnknown) {
			return 1
		}
	}
	return 0
}
