// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/layout"
	"github.com/throcken-sh/throcken/internal/newrepo"
)

const newrepoUsage = `Usage: throcken newrepo check [--release] [--json] [PATH]
  Run the new-repo checks (gate, config-drift, mobile-history, keyboard-done). PATH defaults to the current directory.
  Exit 0 clean, 1 findings, 2 cannot run.

Flags:
  --release    require a current release-mode gate report; UNKNOWN fails
  --json       print one JSON object`

func runNewrepo(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stdout, newrepoUsage)
		if len(args) == 0 {
			return exitUsage
		}
		return 0
	}
	if args[0] != "check" {
		fmt.Fprintln(stderr, newrepoUsage)
		return exitUsage
	}
	fs := flag.NewFlagSet("newrepo check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprintln(stderr, newrepoUsage) }
	release := fs.Bool("release", false, "require release evidence")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(stderr, newrepoUsage)
		return exitUsage
	}
	root := "."
	if fs.NArg() == 1 {
		root = fs.Arg(0)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		fmt.Fprintln(stderr, newrepoUsage)
		return exitUsage
	}
	cfg, err := loadNewrepoConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "throcken newrepo: %v\n", err)
		return exitUsage
	}
	results := newrepo.Run(root, *release, cfg)
	if results == nil {
		results = []newrepo.Result{}
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(struct {
			Enforce bool             `json:"enforce"`
			Results []newrepo.Result `json:"results"`
		}{cfg.Enforce, results}); err != nil {
			fmt.Fprintf(stderr, "throcken newrepo: %v\n", err)
			return 1
		}
	} else {
		for _, r := range results {
			fmt.Fprintf(stdout, "%-7s %s: %s\n", r.Status, r.Check, r.Detail)
		}
		if !cfg.Enforce {
			fmt.Fprintln(stdout, "advisory: this repo is not enforced yet (config enforce is false)")
		}
	}
	if newrepo.Failed(results, *release, cfg.Enforce) {
		return 1
	}
	return 0
}

func loadNewrepoConfig(root string) (newrepo.Config, error) {
	path := filepath.Join(root, layout.Config)
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return newrepo.DefaultConfig(), nil
		}
		return newrepo.Config{}, err
	}
	loaded, err := config.Load(path)
	if err != nil {
		return newrepo.Config{}, err
	}
	return fromHiveNewrepo(loaded.Newrepo), nil
}

func fromHiveNewrepo(c config.NewrepoConfig) newrepo.Config {
	return newrepo.Config{
		Enforce: c.Enforce,
		Desktop: c.Desktop,
		Exclude: c.Exclude,
		Gate: newrepo.GateConfig{
			Enabled:         c.Gate.Enabled,
			Entry:           c.Gate.Entry,
			Jobs:            c.Gate.Jobs,
			DeployJobs:      c.Gate.DeployJobs,
			Exempt:          c.Gate.Exempt,
			Deploys:         c.Gate.Deploys,
			NoDeployReason:  c.Gate.NoDeployReason,
			MergeGate:       c.Gate.MergeGate,
			ReleaseEvidence: c.Gate.ReleaseEvidence,
		},
		Drift: newrepo.DriftConfig{
			Enabled: c.Drift.Enabled,
			Scripts: c.Drift.Scripts,
		},
		History: newrepo.HistoryConfig{
			Enabled:  c.History.Enabled,
			WebSpecs: c.History.WebSpecs,
			IOS:      newrepo.NativeHistory{Driver: c.History.IOS.Driver, Trace: c.History.IOS.Trace},
			Android:  newrepo.NativeHistory{Driver: c.History.Android.Driver, Trace: c.History.Android.Trace},
		},
		Keyboard: newrepo.KeyboardConfig{Enabled: c.Keyboard.Enabled, Platforms: c.Keyboard.Platforms},
	}
}
