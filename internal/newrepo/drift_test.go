// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const authPkg = `{"dependencies":{"better-auth":"1"}}`

func driftOnly(t *testing.T, root string, release bool, cfg Config) Result {
	t.Helper()
	cfg.Gate.Enabled = false
	cfg.History.Enabled = false
	cfg.Keyboard.Enabled = false
	out := Run(root, release, cfg)
	if len(out) != 1 || out[0].Check != "config-drift" {
		t.Fatalf("results = %+v", out)
	}
	return out[0]
}

func driftApp(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "package.json", authPkg)
	write(t, root, "scripts/gate/config-drift.ts", "")
	return root
}

func driftReport(commit, finished string, rows ...[2]string) string {
	s := report(commit, "release", "PASS", finished)
	for _, r := range rows {
		s += "| " + r[0] + " | " + r[1] + " | d |\n"
	}
	return s
}

func TestDriftSkipsWithoutAuth(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", "{}")
	wantDetail(t, driftOnly(t, root, false, DefaultConfig()), "NA", "no auth dependency in package.json")
	// No package.json at all: nothing to compare, skip rather than fail.
	wantDetail(t, driftOnly(t, t.TempDir(), false, DefaultConfig()), "NA", "no auth dependency in package.json")
	// A drift script does not make a repo without auth apply.
	write(t, root, "scripts/gate/config-drift.ts", "")
	wantDetail(t, driftOnly(t, root, false, DefaultConfig()), "NA", "no auth dependency in package.json")
	// Unreadable package.json counts as no dependencies.
	bad := t.TempDir()
	write(t, bad, "package.json", "{not json")
	wantDetail(t, driftOnly(t, bad, false, DefaultConfig()), "NA", "no auth dependency in package.json")
}

func TestDriftAuthDependencies(t *testing.T) {
	for _, dep := range []string{"better-auth", "@supabase/supabase-js", "@supabase/ssr", "next-auth", "firebase"} {
		for _, field := range []string{"dependencies", "devDependencies"} {
			root := t.TempDir()
			write(t, root, "package.json", `{"`+field+`":{"`+dep+`":"1"}}`)
			got := driftOnly(t, root, false, DefaultConfig())
			if got.Status != "FAIL" {
				t.Fatalf("%s in %s: %+v", dep, field, got)
			}
		}
	}
	root := t.TempDir()
	write(t, root, "package.json", `{"dependencies":{"left-pad":"1"}}`)
	if got := driftOnly(t, root, false, DefaultConfig()); got.Status != "NA" {
		t.Fatalf("%+v", got)
	}
}

func TestDriftAuthWithoutScriptFailsAndWithOnePasses(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", authPkg)
	wantDetail(t, driftOnly(t, root, false, DefaultConfig()), "FAIL",
		"app has auth but no config-drift or auth-drift script comparing production with staging")
	write(t, root, "scripts/gate/config-drift.ts", "")
	wantDetail(t, driftOnly(t, root, false, DefaultConfig()), "PASS", "scripts/gate/config-drift.ts")
}

func TestDriftTestFileAloneIsNotTheCheck(t *testing.T) {
	for _, name := range []string{"config-drift-lib.test.ts", "test_auth-drift.py"} {
		root := t.TempDir()
		write(t, root, "package.json", authPkg)
		write(t, root, "scripts/gate/"+name, "")
		if got := driftOnly(t, root, false, DefaultConfig()); got.Status != "FAIL" {
			t.Fatalf("%s: %+v", name, got)
		}
	}
}

func TestDriftNameAndSuffixRules(t *testing.T) {
	for _, name := range []string{"auth-drift.ts", "auth-drift.mjs", "x/config-drift.js", "config-drift.py", "a/b/auth-drift.sh", "my-config-drift-check.ts"} {
		root := t.TempDir()
		write(t, root, "package.json", authPkg)
		write(t, root, name, "")
		got := driftOnly(t, root, false, DefaultConfig())
		if got.Status != "PASS" || got.Detail != name {
			t.Fatalf("%s: %+v", name, got)
		}
	}
	for _, name := range []string{"config-drift.md", "config-drift.json", "config-drift", "drift.ts", "config_drift.ts"} {
		root := t.TempDir()
		write(t, root, "package.json", authPkg)
		write(t, root, name, "")
		if got := driftOnly(t, root, false, DefaultConfig()); got.Status != "FAIL" {
			t.Fatalf("%s: %+v", name, got)
		}
	}
}

func TestDriftSkipsVendoredDirectories(t *testing.T) {
	for _, dir := range []string{"node_modules", ".git", "dist", "build", ".next", "out", "Pods", ".dashboard"} {
		root := t.TempDir()
		write(t, root, "package.json", authPkg)
		write(t, root, dir+"/pkg/config-drift.ts", "")
		if got := driftOnly(t, root, false, DefaultConfig()); got.Status != "FAIL" {
			t.Fatalf("%s: %+v", dir, got)
		}
	}
}

func TestDriftConfiguredScriptComesFirst(t *testing.T) {
	root := driftApp(t)
	write(t, root, "tools/custom.ts", "")
	cfg := DefaultConfig()
	cfg.Drift.Scripts = []string{"missing.ts", "./tools/custom.ts"}
	wantDetail(t, driftOnly(t, root, false, cfg), "PASS", "tools/custom.ts")
	// A mapped script counts even when no file matches the name search.
	only := t.TempDir()
	write(t, only, "package.json", authPkg)
	write(t, only, "tools/custom.ts", "")
	wantDetail(t, driftOnly(t, only, false, cfg), "PASS", "tools/custom.ts")
	// A mapped path that is absent falls back to the name search.
	cfg.Drift.Scripts = []string{"missing.ts"}
	wantDetail(t, driftOnly(t, root, false, cfg), "PASS", "scripts/gate/config-drift.ts")
	// Several matches: the first in path order is named.
	write(t, root, "a/auth-drift.ts", "")
	wantDetail(t, driftOnly(t, root, false, DefaultConfig()), "PASS", "a/auth-drift.ts")
}

func TestDriftDisabledIsNotRun(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gate.Enabled = false
	cfg.History.Enabled = false
	cfg.Keyboard.Enabled = false
	cfg.Drift.Enabled = false
	if out := Run(driftApp(t), false, cfg); len(out) != 0 {
		t.Fatalf("%+v", out)
	}
}

func TestChecksRunInPythonOrder(t *testing.T) {
	out := Run(driftApp(t), false, DefaultConfig())
	if len(out) != 4 || out[0].Check != "gate" || out[1].Check != "config-drift" || out[2].Check != "mobile-history" || out[3].Check != "keyboard-done" {
		t.Fatalf("%+v", out)
	}
}

func TestDriftReleaseNeedsRowInTheSameReport(t *testing.T) {
	root := driftApp(t)
	head := initGit(t, root)
	wantDetail(t, driftOnly(t, root, true, DefaultConfig()), "FAIL", "release evidence: no docs/gate/*.md report")

	write(t, root, "docs/gate/r.md", driftReport(head, "2026-12-20T10:00:00Z", [2]string{"config drift check", "PASS"}))
	wantDetail(t, driftOnly(t, root, true, DefaultConfig()), "PASS", "scripts/gate/config-drift.ts")

	// Not release mode: reports are not read.
	root = driftApp(t)
	wantDetail(t, driftOnly(t, root, false, DefaultConfig()), "PASS", "scripts/gate/config-drift.ts")
}

func TestDriftLocalHeadReportPlusOldDriftRowFails(t *testing.T) {
	root := driftApp(t)
	head := initGit(t, root)
	write(t, root, "docs/gate/local.md", report(head, "local", "PASS", "2026-12-20T10:00:00Z"))
	write(t, root, "docs/gate/old.md", driftReport(strings.Repeat("1", 40), "2026-12-19T10:00:00Z", [2]string{"config drift check", "PASS"}))
	got := driftOnly(t, root, true, DefaultConfig())
	if got.Status != "FAIL" || !strings.HasPrefix(got.Detail, "release evidence: ") {
		t.Fatalf("%+v", got)
	}
}

func TestDriftRowInAnotherFileCountsForNothing(t *testing.T) {
	root := driftApp(t)
	head := initGit(t, root)
	write(t, root, "docs/gate/head.md", driftReport(head, "2026-12-20T12:00:00Z"))
	write(t, root, "docs/gate/older.md", driftReport(head, "2026-12-20T09:00:00Z", [2]string{"config drift check", "PASS"}))
	wantDetail(t, driftOnly(t, root, true, DefaultConfig()), "FAIL", "head.md (release, HEAD) has no PASS config drift row")
}

func TestDriftFailedRowFails(t *testing.T) {
	root := driftApp(t)
	head := initGit(t, root)
	write(t, root, "docs/gate/r.md", driftReport(head, "2026-12-20T10:00:00Z", [2]string{"config drift check", "FAIL"}))
	wantDetail(t, driftOnly(t, root, true, DefaultConfig()), "FAIL", "r.md (release, HEAD) has no PASS config drift row")
}

func TestDriftNAInReleaseNeedsNoReport(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", "{}")
	initGit(t, root)
	wantDetail(t, driftOnly(t, root, true, DefaultConfig()), "NA", "no auth dependency in package.json")
}

func TestDriftMissingScriptFailsBeforeReleaseEvidence(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", authPkg)
	initGit(t, root)
	wantDetail(t, driftOnly(t, root, true, DefaultConfig()), "FAIL",
		"app has auth but no config-drift or auth-drift script comparing production with staging")
}

func TestDriftSymlinkedRootAndScript(t *testing.T) {
	real := driftApp(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	// A symlinked repository root is searched like the real one.
	wantDetail(t, driftOnly(t, link, false, DefaultConfig()), "PASS", "scripts/gate/config-drift.ts")

	// Release evidence is read through the link too.
	head := initGit(t, real)
	write(t, real, "docs/gate/r.md", driftReport(head, "2026-12-20T10:00:00Z", [2]string{"config drift check", "PASS"}))
	wantDetail(t, driftOnly(t, link, true, DefaultConfig()), "PASS", "scripts/gate/config-drift.ts")

	// A symlink to a script file counts, as Python's is_file follows it.
	root := t.TempDir()
	write(t, root, "package.json", authPkg)
	target := filepath.Join(t.TempDir(), "target.ts")
	write(t, filepath.Dir(target), "target.ts", "")
	if err := os.Symlink(target, filepath.Join(root, "auth-drift.ts")); err != nil {
		t.Fatal(err)
	}
	wantDetail(t, driftOnly(t, root, false, DefaultConfig()), "PASS", "auth-drift.ts")

	// A symlinked directory is not searched, and a symlink to a directory
	// named like a script is not a script.
	other := t.TempDir()
	write(t, other, "auth-drift.ts", "")
	root = t.TempDir()
	write(t, root, "package.json", authPkg)
	if err := os.Symlink(other, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(root, "config-drift.ts")); err != nil {
		t.Fatal(err)
	}
	if got := driftOnly(t, root, false, DefaultConfig()); got.Status != "FAIL" {
		t.Fatalf("%+v", got)
	}

	// A root that is itself named like a skipped directory is still searched.
	nm := filepath.Join(t.TempDir(), "node_modules")
	write(t, nm, "package.json", authPkg)
	write(t, nm, "config-drift.ts", "")
	wantDetail(t, driftOnly(t, nm, false, DefaultConfig()), "PASS", "config-drift.ts")
}
