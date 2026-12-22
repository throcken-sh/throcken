// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"strings"
	"testing"
)

func statuses(out []Result) map[string]Result {
	m := map[string]Result{}
	for _, r := range out {
		m[r.Check] = r
	}
	return m
}

// A desktop app has no mobile history and no on-screen keyboard.
func TestDesktopAppSkipsMobileChecks(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"electron dependency": {"package.json": `{"devDependencies":{"electron":"1","react":"1"}}`, "src/App.tsx": `<input name="a" />`},
		"tauri directory":     {"package.json": `{"dependencies":{"react":"1"}}`, "src-tauri/tauri.conf.json": `{}`, "src/App.tsx": `<input name="a" />`},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for p, text := range files {
				write(t, root, p, text)
			}
			got := statuses(Run(root, false, DefaultConfig()))
			for _, c := range []string{"mobile-history", "keyboard-done"} {
				if got[c].Status != "NA" || !strings.HasPrefix(got[c].Detail, "desktop app (") {
					t.Fatalf("%s = %+v", c, got[c])
				}
			}
		})
	}
}

func TestDesktopDetectionAndConfig(t *testing.T) {
	yes, no := true, false
	root := t.TempDir()
	write(t, root, "package.json", `{"devDependencies":{"electron":"1","react":"1"}}`)
	write(t, root, "src/App.tsx", `<input name="a" />`)

	cfg := DefaultConfig()
	cfg.Desktop = &no
	if got := statuses(Run(root, false, cfg)); got["keyboard-done"].Status != "FAIL" {
		t.Fatalf("desktop: false must run the checks: %+v", got["keyboard-done"])
	}

	// A repo with a native mobile shell is not treated as desktop on its own.
	write(t, root, "ios/App.swift", "// shell")
	if got := statuses(Run(root, false, DefaultConfig())); got["keyboard-done"].Status == "NA" && strings.HasPrefix(got["keyboard-done"].Detail, "desktop app") {
		t.Fatalf("a repo with an ios shell is not desktop: %+v", got["keyboard-done"])
	}
	// The config can still say it is.
	cfg = DefaultConfig()
	cfg.Desktop = &yes
	if got := statuses(Run(root, false, cfg)); got["mobile-history"].Status != "NA" || !strings.Contains(got["mobile-history"].Detail, "newrepo.desktop is true") {
		t.Fatalf("desktop: true: %+v", got["mobile-history"])
	}
	// A disabled check stays absent.
	cfg.Keyboard.Enabled = false
	if _, ok := statuses(Run(root, false, cfg))["keyboard-done"]; ok {
		t.Fatal("a disabled check must not report")
	}
}

// Nothing is skipped by default: a text input in a design or docs folder is
// reported, and naming the folder in the config leaves it out.
func TestFoldersAreReadUnlessExcluded(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"dependencies":{"react":"1"}}`)
	write(t, root, "design/mockup.html", `<input name="a" />`)
	write(t, root, "docs/example.html", `<textarea></textarea>`)
	got := keyboardOnly(t, root, DefaultConfig())
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "design/mockup.html") {
		t.Fatalf("by default the design folder is read: %+v", got)
	}

	cfg := DefaultConfig()
	cfg.Exclude = []string{"design", "docs"}
	if got := keyboardOnly(t, root, cfg); got.Status != "NA" {
		t.Fatalf("excluded folders are not read: %+v", got)
	}
	write(t, root, "src/page.html", `<input name="a" />`)
	got = keyboardOnly(t, root, cfg)
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "src/page.html") || strings.Contains(got.Detail, "design/") {
		t.Fatalf("source outside the excluded folders is still read: %+v", got)
	}
}

func TestExcludeAddsDirectories(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"dependencies":{"react":"1"}}`)
	write(t, root, "prototypes/form.html", `<input name="a" />`)
	if got := keyboardOnly(t, root, DefaultConfig()); got.Status != "FAIL" {
		t.Fatalf("without exclude: %+v", got)
	}
	cfg := DefaultConfig()
	cfg.Exclude = []string{"prototypes"}
	if got := keyboardOnly(t, root, cfg); got.Status != "NA" {
		t.Fatalf("with exclude: %+v", got)
	}
}

// Build output folders are always skipped, and that is the only default: a page
// under build/ is not read, while a page under any other folder is read until
// the config excludes it.
func TestBuildFoldersAreAlwaysSkipped(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"dependencies":{"react":"1"}}`)
	write(t, root, "build/page.html", `<input name="a" />`)
	if got := keyboardOnly(t, root, DefaultConfig()); got.Status != "NA" {
		t.Fatalf("build/ is skipped: %+v", got)
	}
	write(t, root, "site/page.html", `<input name="a" />`)
	got := keyboardOnly(t, root, DefaultConfig())
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "site/page.html") || strings.Contains(got.Detail, "build/") {
		t.Fatalf("site/ is read, build/ is not: %+v", got)
	}
	cfg := DefaultConfig()
	cfg.Exclude = []string{"site"}
	if got := keyboardOnly(t, root, cfg); got.Status != "NA" {
		t.Fatalf("site/ excluded: %+v", got)
	}
}
