// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/launch"
	"github.com/throcken-sh/throcken/internal/layout"
)

func launchFixture(t *testing.T) (root, briefPath string) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "hq")
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{filepath.Join(root, layout.ControlDir), filepath.Join(root, "ops"), filepath.Join(root, "bin"), filepath.Join(home, ".example")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "internal", "launch", "testdata", "launch-template.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, layout.ControlDir, "launch-template.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{
		filepath.Join(root, "ops", "holds.yaml"),
		filepath.Join(home, ".example", "heavy-job"),
		filepath.Join(home, ".example", "op-cached"),
	} {
		if err := os.WriteFile(file, []byte("x\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	tpl, err := launch.Load(filepath.Join(root, layout.ControlDir, "launch-template.json"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := launch.Assemble(tpl, "build", "org/hq", "new-child", "host-a", 1, "Add a check to the harness")
	briefPath = filepath.Join(root, "brief.txt")
	if err := os.WriteFile(briefPath, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return root, briefPath
}

func launchCLI(t *testing.T, want int, args ...string) (string, string) {
	t.Helper()
	var out, errb strings.Builder
	code := runLaunch(args, strings.NewReader(""), &out, &errb)
	if code != want {
		t.Fatalf("%v: exit %d, want %d: %s %s", args, code, want, out.String(), errb.String())
	}
	return out.String(), errb.String()
}

func TestLaunchLintCleanAndMissingClause(t *testing.T) {
	root, brief := launchFixture(t)
	out, _ := launchCLI(t, 0, "lint", "--kind", "build", "--brief", brief, "--repo-root", root)
	if out != "" {
		t.Fatalf("stdout %q", out)
	}
	data, err := os.ReadFile(brief)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, l := range strings.Split(string(data), "\n") {
		if !strings.Contains(l, "heavy-job <label>") {
			kept = append(kept, l)
		}
	}
	if err := os.WriteFile(brief, []byte(strings.Join(kept, "\n")), 0644); err != nil {
		t.Fatal(err)
	}
	out, _ = launchCLI(t, 1, "lint", "--kind", "build", "--brief", brief, "--repo-root", root)
	if !strings.Contains(out, "clause-missing: heavy-job") {
		t.Fatalf("%q", out)
	}
}

func TestLaunchLintUsageAndJSON(t *testing.T) {
	root, brief := launchFixture(t)
	launchCLI(t, 2, "lint")
	launchCLI(t, 2)
	out, _ := launchCLI(t, 0, "lint", "--kind", "build", "--brief", brief, "--repo-root", root, "--json")
	if !strings.Contains(out, `"ok":true`) {
		t.Fatalf("%q", out)
	}
}

func TestLaunchLintReviewAliasesRequireIndependence(t *testing.T) {
	root, _ := launchFixture(t)
	tpl, err := launch.Load(filepath.Join(root, layout.ControlDir, "launch-template.json"))
	if err != nil {
		t.Fatal(err)
	}
	var clause launch.Clause
	for _, c := range tpl.Clauses {
		if c.ID == "review-independence" {
			clause = c
		}
	}
	if clause.ID == "" {
		t.Fatal("missing review-independence")
	}
	line := "- " + strings.ReplaceAll(clause.Text, "{item}", "1")
	for _, kind := range []string{"pr-review", "security-review"} {
		body, used := launch.Assemble(tpl, kind, "org/hq", "new-child", "host-a", 1, "Add a check to the harness")
		found := false
		for _, id := range used {
			if id == "review-independence" {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s assembled without review-independence", kind)
		}
		var kept []string
		for _, l := range strings.Split(body, "\n") {
			if l != line {
				kept = append(kept, l)
			}
		}
		brief := filepath.Join(root, kind+".txt")
		if err := os.WriteFile(brief, []byte(strings.Join(kept, "\n")), 0644); err != nil {
			t.Fatal(err)
		}
		out, _ := launchCLI(t, 1, "lint", "--kind", kind, "--brief", brief, "--repo-root", root)
		if !strings.Contains(out, "clause-missing: review-independence") {
			t.Fatalf("%s: %q", kind, out)
		}
	}
}

func TestLaunchLintHeaderWorktreeRoundTrips(t *testing.T) {
	root, _ := launchFixture(t)
	tpl, err := launch.Load(filepath.Join(root, layout.ControlDir, "launch-template.json"))
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	spaced := base + " tree"
	if err := os.MkdirAll(spaced, 0755); err != nil {
		t.Fatal(err)
	}
	for _, wt := range []string{spaced, "path:~/"} {
		body, _ := launch.Assemble(tpl, "build", "org/hq", wt, "host-a", 1, "Add a check to the harness")
		brief := filepath.Join(root, "wt-brief.txt")
		if err := os.WriteFile(brief, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		out, errb := launchCLI(t, 0, "lint", "--kind", "build", "--brief", brief, "--repo-root", root)
		if out != "" {
			t.Fatalf("%s: stdout %q stderr %q", wt, out, errb)
		}
	}
}

func TestLaunchHelp(t *testing.T) {
	var out, errb strings.Builder
	if code := runMain([]string{"launch", "-h"}, nil, &out, &errb, os.Getenv); code != 0 || !strings.Contains(out.String(), "Usage: throcken launch lint") {
		t.Fatalf("%d %q %q", code, out.String(), errb.String())
	}
	if nearCommand("launc") != "launch" {
		t.Fatalf("near %q", nearCommand("launc"))
	}
}
