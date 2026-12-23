// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/forge"
)

type fakeLabels struct {
	calls  []string
	exists map[string]bool
	fail   map[string]error
}

func (f *fakeLabels) Repository() string { return "acme/widgets" }

func (f *fakeLabels) EnsureLabel(_ context.Context, name, color, desc string) (bool, error) {
	if color == "" || desc == "" {
		return false, errors.New("no colour or description")
	}
	f.calls = append(f.calls, name)
	if err := f.fail[name]; err != nil {
		return false, err
	}
	return !f.exists[name], nil
}

// claimsGuard keeps a leak from reaching GitHub: no gh on PATH, no token, and an
// opener that reports no auth until a test sets one.
func claimsGuard(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GITHUB_TOKEN", "")
	old := openLabelEnsurer
	openLabelEnsurer = func(string) (forge.LabelEnsurer, error) { return nil, forge.ErrNoForgeAuth }
	t.Cleanup(func() { openLabelEnsurer = old })
}

func withLabels(t *testing.T, l forge.LabelEnsurer) {
	t.Helper()
	openLabelEnsurer = func(string) (forge.LabelEnsurer, error) { return l, nil }
}

func TestInitClaimsWritesOnlyTwoFiles(t *testing.T) {
	claimsGuard(t)
	dir := t.TempDir()
	code, out, errb := runInitT(t, dir, "--claims", "--no-labels")
	if code != 0 {
		t.Fatalf("code %d, stderr %q", code, errb)
	}
	got := files(t, dir)
	if len(got) != 2 || got["throcken.yml"] == "" || got["AGENTS.md"] == "" {
		t.Fatalf("tree holds %v, want only throcken.yml and AGENTS.md", got)
	}
	yml := got["throcken.yml"]
	if !strings.HasPrefix(yml, "# SPDX-License-Identifier: MIT-0\n") || !strings.Contains(yml, "\nversion: 1\nclaims:\n") {
		t.Errorf("throcken.yml:\n%s", yml)
	}
	md := got["AGENTS.md"]
	if !strings.Contains(md, "<!-- throcken:claims:start -->\n## Claims") || !strings.HasSuffix(md, "<!-- throcken:claims:end -->\n") {
		t.Errorf("AGENTS.md lacks the block:\n%s", md)
	}
	if strings.Contains(md, "SPDX-License-Identifier") {
		t.Error("AGENTS.md carries an SPDX line")
	}
	if !strings.Contains(out, "gh label create claimed") {
		t.Errorf("no label commands in %q", out)
	}
}

func TestInitClaimsConfigParses(t *testing.T) {
	claimsGuard(t)
	dir := t.TempDir()
	if code, _, errb := runInitT(t, dir, "--claims", "--no-labels"); code != 0 {
		t.Fatalf("code %d, %q", code, errb)
	}
	if _, err := config.Load(filepath.Join(dir, "throcken.yml")); err != nil {
		t.Fatal(err)
	}
	if file, lay, err := config.FindFile(dir); err != nil || file != "throcken.yml" || lay != "claims-only" {
		t.Errorf("FindFile = %q, %q, %v", file, lay, err)
	}
	g, _, err := config.LoadGovernance(dir)
	if err != nil || len(g.Owners) != 0 {
		t.Errorf("governance %+v, %v", g, err)
	}
}

func TestInitClaimsRerunChangesNothing(t *testing.T) {
	claimsGuard(t)
	dir := t.TempDir()
	runInitT(t, dir, "--claims", "--no-labels")
	first := files(t, dir)
	code, out, _ := runInitT(t, dir, "--claims", "--no-labels")
	if code != 0 {
		t.Fatalf("code %d", code)
	}
	for _, want := range []string{"[skip]   throcken.yml (seeded)", "[skip]   AGENTS.md (throcken block up to date)"} {
		if !strings.Contains(out, want) {
			t.Errorf("rerun output lacks %q:\n%s", want, out)
		}
	}
	for k, v := range files(t, dir) {
		if first[k] != v {
			t.Errorf("%s changed on a rerun", k)
		}
	}
	edited := "# mine\nversion: 1\n"
	if err := os.WriteFile(filepath.Join(dir, "throcken.yml"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	runInitT(t, dir, "--claims", "--no-labels")
	if b, _ := os.ReadFile(filepath.Join(dir, "throcken.yml")); string(b) != edited {
		t.Errorf("hand edit lost: %q", b)
	}
}

func TestInitClaimsKeepsAgentsText(t *testing.T) {
	claimsGuard(t)
	dir := t.TempDir()
	before, after := "# Mine\n\nrules\n", "\n## Tail\nmore\n"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("@AGENTS.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := runInitT(t, dir, "--claims", "--no-labels")
	if !strings.Contains(out, "Claude Code reads CLAUDE.md") {
		t.Errorf("no CLAUDE.md note:\n%s", out)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	withBlock := string(b)
	withTail := strings.Replace(withBlock, "<!-- throcken:claims:end -->\n", "<!-- throcken:claims:end -->\n"+after, 1)
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(withTail), 0o644); err != nil {
		t.Fatal(err)
	}
	runInitT(t, dir, "--claims", "--no-labels")
	got, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if !strings.HasPrefix(string(got), before) || !strings.HasSuffix(string(got), after) || string(got) != withTail {
		t.Errorf("text outside the markers changed:\n%s", got)
	}
	if c, _ := os.ReadFile(filepath.Join(dir, "CLAUDE.md")); string(c) != "@AGENTS.md\n" {
		t.Error("CLAUDE.md changed")
	}
}

func TestInitClaimsMalformedMarkers(t *testing.T) {
	claimsGuard(t)
	dir := t.TempDir()
	lone := "text\n<!-- throcken:claims:start -->\n"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(lone), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errb := runInitT(t, dir, "--claims", "--no-labels")
	if code != 1 || !strings.Contains(errb, "malformed throcken marker block") {
		t.Errorf("code %d, stderr %q", code, errb)
	}
	if _, err := os.Lstat(filepath.Join(dir, "throcken.yml")); err == nil {
		t.Error("throcken.yml written despite the refusal")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md")); string(b) != lone {
		t.Error("AGENTS.md changed")
	}

	dir = t.TempDir()
	if err := os.Symlink("elsewhere.yml", filepath.Join(dir, "throcken.yml")); err != nil {
		t.Skip("no symlinks")
	}
	code, _, errb = runInitT(t, dir, "--claims", "--no-labels")
	if code != 1 || !strings.Contains(errb, "is a symlink") {
		t.Errorf("symlink: code %d, stderr %q", code, errb)
	}
	if _, err := os.Lstat(filepath.Join(dir, "AGENTS.md")); err == nil {
		t.Error("AGENTS.md written despite the symlink")
	}
}

func TestInitClaimsHiveRepo(t *testing.T) {
	claimsGuard(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, ".throcken", "control", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errb := runInitT(t, dir, "--claims", "--no-labels")
	if code != 0 {
		t.Fatalf("code %d, %q", code, errb)
	}
	if _, err := os.Lstat(filepath.Join(dir, "throcken.yml")); err == nil {
		t.Error("throcken.yml written in a hive repo")
	}
	if _, lay, err := config.FindFile(dir); err != nil || lay != "hive" {
		t.Errorf("FindFile layout %q, %v", lay, err)
	}
	if !strings.Contains(out, "claims:\n  sources: backlog, github") {
		t.Errorf("no claims block note:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Error("AGENTS.md not written")
	}

	both := t.TempDir()
	for _, p := range []string{filepath.Join(both, "throcken.yml"), filepath.Join(both, ".throcken", "control", "config.yaml")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("version: 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, out, _ = runInitT(t, both, "--claims", "--no-labels")
	if !strings.Contains(out, "[warn]   both throcken.yml and .throcken/control/config.yaml exist") {
		t.Errorf("no both-files warning:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(both, "throcken.yml")); string(b) != "version: 1\n" {
		t.Error("throcken.yml changed")
	}
}

func TestInitClaimsFlagConflicts(t *testing.T) {
	claimsGuard(t)
	for _, args := range [][]string{
		{"--claims", "--gate-only"}, {"--claims", "--mode", "open"}, {"--claims", "--delivery", "hosted"},
		{"--claims", "--runtime", "none"}, {"--claims", "--force"}, {"--no-labels"},
	} {
		dir := t.TempDir()
		code, _, errb := runInitT(t, dir, args...)
		if code != 2 || errb == "" {
			t.Errorf("%v: code %d, stderr %q", args, code, errb)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%v wrote %d entries", args, len(entries))
		}
	}

	initInteractive = func() bool { return true }
	initStdin = &failReader{t}
	t.Cleanup(func() { initInteractive, initStdin = nil, nil })
	code, out, _ := runInitT(t, t.TempDir(), "--claims", "--no-labels")
	if code != 0 || strings.Contains(out, "solo repo") {
		t.Errorf("--claims asked the solo question: code %d, %q", code, out)
	}
}

type failReader struct{ t *testing.T }

func (r *failReader) Read([]byte) (int, error) {
	r.t.Error("--claims read stdin")
	return 0, errors.New("no stdin")
}

func TestInitClaimsNoAuth(t *testing.T) {
	claimsGuard(t)
	t.Setenv("GITHUB_TOKEN", "tok-secret-123")
	for name, err := range map[string]error{
		"no auth":   forge.ErrNoForgeAuth,
		"no remote": fmt.Errorf("forge: github: remote origin: %w", forge.ErrForgeRemote),
	} {
		dir := t.TempDir()
		openLabelEnsurer = func(string) (forge.LabelEnsurer, error) { return nil, err }
		code, out, errb := runInitT(t, dir, "--claims")
		if code != 0 || len(files(t, dir)) != 2 {
			t.Fatalf("%s: code %d, %q", name, code, errb)
		}
		if strings.Count(out, "[warn]   labels not created") != 1 ||
			!strings.Contains(out, "gh label create claimed") || !strings.Contains(out, "gh label create throcken-task") {
			t.Errorf("%s output:\n%s", name, out)
		}
		if name == "no auth" && !(strings.Contains(out, "gh auth login") && strings.Contains(out, "GITHUB_TOKEN")) {
			t.Errorf("no auth warning lacks the fix:\n%s", out)
		}
		if strings.Contains(out+errb, "tok-secret-123") {
			t.Error("token leaked")
		}
	}
}

func TestInitClaimsLabels(t *testing.T) {
	claimsGuard(t)
	f := &fakeLabels{}
	withLabels(t, f)
	dir := t.TempDir()
	code, out, _ := runInitT(t, dir, "--claims")
	if code != 0 || strings.Join(f.calls, ",") != "claimed,throcken-task" {
		t.Fatalf("code %d, calls %v", code, f.calls)
	}
	if !strings.Contains(out, "labels: acme/widgets") || !strings.Contains(out, "[create] label claimed") {
		t.Errorf("output:\n%s", out)
	}

	f = &fakeLabels{exists: map[string]bool{"claimed": true, "throcken-task": true}}
	withLabels(t, f)
	_, out, _ = runInitT(t, dir, "--claims")
	if strings.Count(out, "(exists)") != 2 || strings.Contains(out, "[create] label") {
		t.Errorf("rerun output:\n%s", out)
	}

	f = &fakeLabels{fail: map[string]error{"claimed": &forge.StatusError{Status: 403}}}
	withLabels(t, f)
	code, out, _ = runInitT(t, dir, "--claims")
	if code != 0 || strings.Join(f.calls, ",") != "claimed,throcken-task" || !strings.Contains(out, "[warn]   label claimed: GitHub answered 403") {
		t.Errorf("403: code %d, calls %v\n%s", code, f.calls, out)
	}

	f = &fakeLabels{}
	withLabels(t, f)
	runInitT(t, dir, "--claims", "--no-labels")
	if len(f.calls) != 0 {
		t.Errorf("--no-labels made calls: %v", f.calls)
	}
}

func TestInitClaimsSweepText(t *testing.T) {
	claimsGuard(t)
	dir := t.TempDir()
	for _, args := range [][]string{{"--claims"}, {"--claims"}, {"--claims", "--no-labels"}} {
		_, out, _ := runInitT(t, dir, args...)
		tail := out[strings.Index(out, "Claims need a sweep"):]
		for _, want := range []string{"throcken sweep", "15 minutes", "GITHUB_TOKEN", "GITHUB_REPOSITORY", "--dry-run", "examples/sweep"} {
			if !strings.Contains(tail, want) {
				t.Errorf("%v: sweep text lacks %q", args, want)
			}
		}
		if !strings.HasSuffix(out, tail) {
			t.Errorf("%v: output does not end with the sweep text", args)
		}
		for _, bad := range []string{"ruleset", "admin", "branch protection"} {
			if strings.Contains(strings.ToLower(tail), bad) {
				t.Errorf("sweep text mentions %q", bad)
			}
		}
	}
}

func TestFullInitUnchangedByClaims(t *testing.T) {
	stampedBuild(t)
	dir := t.TempDir()
	code, out, errb := runInitT(t, dir, "--gate-only", "--mode", "guard")
	if code != 0 {
		t.Fatalf("gate-only: code %d, %q", code, errb)
	}
	if _, err := os.Lstat(filepath.Join(dir, "throcken.yml")); err == nil {
		t.Error("gate-only wrote throcken.yml")
	}
	if strings.Contains(out, "Claims") {
		t.Errorf("gate-only output mentions claims:\n%s", out)
	}
	initInteractive = func() bool { return true }
	initStdin = strings.NewReader("y\n")
	t.Cleanup(func() { initInteractive, initStdin = nil, nil })
	full := t.TempDir()
	code, out, _ = runInitT(t, full, "--runtime", "none")
	if code != 0 || !strings.Contains(out, "solo repo") {
		t.Errorf("full init: code %d, no solo question:\n%s", code, out)
	}
	if _, err := os.Lstat(filepath.Join(full, "throcken.yml")); err == nil {
		t.Error("full init wrote throcken.yml")
	}
}
