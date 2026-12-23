// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/layout"
)

// seededMode parses the config init wrote and returns its gate.mode.
func seededMode(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(layout.Config)))
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Parse(b)
	if err != nil {
		t.Fatalf("parse seeded config: %v\n%s", err, b)
	}
	return c.Gate.Mode
}

// terminal stands in for a terminal on stdin that types answer.
func terminal(t *testing.T, answer string) {
	t.Helper()
	initInteractive = func() bool { return true }
	initStdin = strings.NewReader(answer)
	t.Cleanup(func() { initInteractive, initStdin = nil, nil })
}

func gateOnlyDir(t *testing.T) string {
	t.Helper()
	requireGit(t)
	stampedBuild(t)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	return dir
}

// T-080: --mode seeds gate.mode in both the gate-only and the full config,
// and never asks.
func TestInitModeFlag(t *testing.T) {
	for _, mode := range []string{"guard", "open", "hold"} {
		t.Run("gate-only "+mode, func(t *testing.T) {
			dir := gateOnlyDir(t)
			terminal(t, "y\n")
			code, out, errb := runInitT(t, dir, "--gate-only", "--mode", mode)
			if code != 0 {
				t.Fatalf("code %d, stderr %q", code, errb)
			}
			if strings.Contains(out, "solo repo") {
				t.Errorf("asked despite --mode: %q", out)
			}
			if got := seededMode(t, dir); got != mode {
				t.Errorf("gate.mode %q, want %q", got, mode)
			}
			if !strings.Contains(out, "mode="+mode+")") {
				t.Errorf("stdout %q does not name the mode", out)
			}
		})
		t.Run("full "+mode, func(t *testing.T) {
			dir := gateOnlyDir(t)
			code, _, errb := runInitT(t, dir, "--runtime", "none", "--mode", mode)
			if code != 0 {
				t.Fatalf("code %d, stderr %q", code, errb)
			}
			if got := seededMode(t, dir); got != mode {
				t.Errorf("gate.mode %q, want %q", got, mode)
			}
		})
	}
}

// D-382: with no --mode and no terminal, init writes guard and asks nothing.
func TestInitModeDefaultGuard(t *testing.T) {
	for _, args := range [][]string{{"--gate-only"}, {"--runtime", "none"}} {
		dir := gateOnlyDir(t)
		code, out, errb := runInitT(t, dir, args...)
		if code != 0 {
			t.Fatalf("%v: code %d, stderr %q", args, code, errb)
		}
		if strings.Contains(out, "solo repo") {
			t.Errorf("%v: asked with no terminal: %q", args, out)
		}
		if got := seededMode(t, dir); got != config.GateModeGuard {
			t.Errorf("%v: gate.mode %q, want guard", args, got)
		}
	}
}

// T-080: on a terminal, init asks whether the repo is solo. Only y or yes
// writes open; anything else, an empty line or end of input keeps guard.
func TestInitSoloQuestion(t *testing.T) {
	for answer, want := range map[string]string{
		"y\n":      "open",
		"yes\n":    "open",
		"  YES \n": "open",
		"Y\r\n":    "open",
		"y":        "open",
		"\n":       "guard",
		"n\n":      "guard",
		"no\n":     "guard",
		"open\n":   "guard",
		"":         "guard",
		"yess\n":   "guard",
	} {
		for _, args := range [][]string{{"--gate-only"}, {"--runtime", "none"}} {
			dir := gateOnlyDir(t)
			terminal(t, answer)
			code, out, errb := runInitT(t, dir, args...)
			if code != 0 {
				t.Fatalf("%q %v: code %d, stderr %q", answer, args, code, errb)
			}
			if !strings.Contains(out, "Is this a solo repo, where you are the only one who merges?") || !strings.Contains(out, "[y/N]") {
				t.Errorf("%q %v: no question in %q", answer, args, out)
			}
			if got := seededMode(t, dir); got != want {
				t.Errorf("%q %v: gate.mode %q, want %q", answer, args, got, want)
			}
		}
	}
}

// A re-run never asks and never changes a seeded gate.mode; --mode on a
// re-run prints a note instead.
func TestInitRerunKeepsMode(t *testing.T) {
	dir := gateOnlyDir(t)
	if code, _, errb := runInitT(t, dir, "--gate-only", "--mode", "open"); code != 0 {
		t.Fatalf("code %d, stderr %q", code, errb)
	}
	terminal(t, "n\n")
	code, out, errb := runInitT(t, dir, "--gate-only")
	if code != 0 {
		t.Fatalf("re-run code %d, stderr %q", code, errb)
	}
	if strings.Contains(out, "solo repo") || !strings.Contains(out, "mode=unchanged") {
		t.Errorf("re-run stdout %q", out)
	}
	code, out, errb = runInitT(t, dir, "--gate-only", "--mode", "guard")
	if code != 0 {
		t.Fatalf("re-run with --mode code %d, stderr %q", code, errb)
	}
	if !strings.Contains(out, "[note]   "+layout.Config+" exists; --mode does not change its gate.mode") {
		t.Errorf("no note in %q", out)
	}
	if got := seededMode(t, dir); got != "open" {
		t.Errorf("gate.mode %q after re-runs, want open", got)
	}
}

// The null device, a regular file and a pipe are not terminals, so init
// never asks there.
func TestIsTerminal(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	file, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	for name, f := range map[string]*os.File{"null device": null, "regular file": file, "pipe": r} {
		if isTerminal(f) {
			t.Errorf("%s counts as a terminal", name)
		}
	}
}
