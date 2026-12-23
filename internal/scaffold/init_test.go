// SPDX-License-Identifier: Apache-2.0

package scaffold

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"sort"
	"strings"
	"testing"
)

const testPin = "v1.2.3"

func fixedBuild() (*debug.BuildInfo, bool) {
	return &debug.BuildInfo{Main: debug.Module{Version: testPin}}, true
}

func opts(dir, rt string) (InitOptions, *bytes.Buffer) {
	var out bytes.Buffer
	return InitOptions{
		TargetDir: dir, Profile: "cli", Delivery: "installed", Forge: "github",
		CombMode: "direct", Runtime: rt, BuildInfo: fixedBuild, Out: &out,
	}, &out
}

func mustInit(t *testing.T, o InitOptions) {
	t.Helper()
	if err := InitRepo(o); err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// tree returns every file (and every empty directory, with a trailing slash) under dir.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel := filepath.ToSlash(p[len(dir)+1:])
		if !d.IsDir() {
			out = append(out, rel)
			return nil
		}
		if ents, _ := os.ReadDir(p); len(ents) == 0 {
			out = append(out, rel+"/")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// roleNames are the role prompt files init ships, sorted (D-074 names).
var roleNames = []string{"builder", "forager", "guard", "queen", "scout"}

// retiredRole is the pre-T-020 planning role name, assembled so this source
// does not match the whole-word audit for it.
var retiredRole = "archi" + "tect"

func TestRoleTemplateSet(t *testing.T) {
	entries, err := fs.ReadDir(templateFS, "templates/roles")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	var want []string
	for _, r := range roleNames {
		want = append(want, r+".md")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("embedded role templates = %v; want %v", got, want)
	}

	dir := t.TempDir()
	o, _ := opts(dir, "claude-code")
	mustInit(t, o)
	for _, sub := range []struct{ dir, prefix, suffix string }{
		{".throcken/control/roles", "", ".md"},
		{".claude/agents", "throcken-", ".md"},
	} {
		ents, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(sub.dir)))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		want = nil
		for _, r := range roleNames {
			want = append(want, sub.prefix+r+sub.suffix)
		}
		if !reflect.DeepEqual(names, want) {
			t.Errorf("%s = %v; want %v", sub.dir, names, want)
		}
	}
	for _, r := range roleNames {
		heading := "# Role: " + strings.ToUpper(r[:1]) + r[1:] + " ("
		if body := get(t, dir, ".throcken/control/roles/"+r+".md"); !strings.Contains(body, heading) {
			t.Errorf("%s.md lacks heading %q", r, heading)
		}
	}
}

func TestRosterRoleIDs(t *testing.T) {
	dir := t.TempDir()
	o, _ := opts(dir, "none")
	mustInit(t, o)
	var roster struct {
		Entry string `json:"entry"`
		Roles []struct {
			ID string `json:"id"`
		} `json:"roles"`
	}
	if err := json.Unmarshal([]byte(get(t, dir, ".throcken/control/roster.json")), &roster); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range roster.Roles {
		ids = append(ids, r.ID)
	}
	if want := []string{"queen", "scout", "forager", "builder", "guard"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("roster ids = %v; want %v", ids, want)
	}
	if roster.Entry != "queen" {
		t.Errorf("roster entry = %q", roster.Entry)
	}
}

const wantGitignore = "# --- throcken:start ---\n" +
	".throcken/control/local.yaml\n.throcken/control/run.sock\n.throcken/control/handoffs/\n.throcken/control/usage.jsonl\n.throcken/worktrees/\n.claude/agents/throcken-*.md\n" +
	"# --- throcken:end ---\n"

const wantClaudeBlock = "<!-- throcken:start -->\n@.throcken/control/THROCKEN.md\n<!-- throcken:end -->\n"

func TestInitFileSet(t *testing.T) {
	dir := t.TempDir()
	o, _ := opts(dir, "claude-code")
	mustInit(t, o)

	want := []string{
		".github/workflows/throcken-gate.yml", ".gitignore", ".throcken/control/THROCKEN.md",
		".throcken/control/config.yaml", ".throcken/control/devcontainer.json", ".throcken/control/local.yaml",
		".throcken/control/roster.json", ".throcken/hive/media/", ".throcken/hive/reviews/", ".throcken/hive/tasks/", "CLAUDE.md",
	}
	for _, r := range roleNames {
		want = append(want, ".claude/agents/throcken-"+r+".md", ".throcken/control/roles/"+r+".md")
	}
	sort.Strings(want)
	if got := tree(t, dir); !reflect.DeepEqual(got, want) {
		t.Errorf("file set:\n got %v\nwant %v", got, want)
	}
	if got := get(t, dir, ".gitignore"); got != wantGitignore {
		t.Errorf(".gitignore = %q", got)
	}
	if got := get(t, dir, "CLAUDE.md"); got != wantClaudeBlock {
		t.Errorf("CLAUDE.md = %q", got)
	}
	if cfg := get(t, dir, ".throcken/control/config.yaml"); !strings.Contains(cfg, "\n  pin: "+testPin+" # ") {
		t.Errorf("config.yaml missing pin:\n%s", cfg)
	}
	if !reflect.DeepEqual(tree(t, dir), want) {
		t.Fatal("unstable")
	}
	// Rerunning changes nothing.
	before := snapshot(t, dir)
	mustInit(t, o)
	if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
		t.Error("second init changed files")
	}
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, rel := range tree(t, dir) {
		if strings.HasSuffix(rel, "/") {
			m[rel] = ""
			continue
		}
		m[rel] = get(t, dir, rel)
	}
	return m
}

const legacyGitignore = `
# --- throcken:start ---
# Local Keeper preferences & runtime daemon state
.throcken/local.yaml
.throcken/run.sock
.throcken/worktrees/
.dashboard/

# Materialized vendor/IDE shims (generated from .throcken/roles/ and THROCKEN.md)
.claude/
CLAUDE.md
AGENTS.md
GEMINI.md
.cursor/
.aider*
# --- throcken:end ---
`

func TestInitPreservesProjectFiles(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "CLAUDE.md", "# Project rules\n\nBe nice.\n")
	put(t, dir, ".gitignore", "node_modules/"+legacyGitignore+"dist/\n")
	put(t, dir, ".claude/agents/builder.md", "mine\n")
	o, _ := opts(dir, "claude-code")
	mustInit(t, o)

	if got := get(t, dir, "CLAUDE.md"); got != "# Project rules\n\nBe nice.\n"+wantClaudeBlock {
		t.Errorf("CLAUDE.md = %q", got)
	}
	want := "node_modules/\n" + wantGitignore + "dist/\n"
	if got := get(t, dir, ".gitignore"); got != want {
		t.Errorf(".gitignore = %q; want %q", got, want)
	}
	if got := get(t, dir, ".claude/agents/builder.md"); got != "mine\n" {
		t.Errorf("project agent changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Error("AGENTS.md created alongside CLAUDE.md")
	}
}

func TestInitImportTarget(t *testing.T) {
	agentsBlock := "<!-- throcken:start -->\nRead .throcken/control/THROCKEN.md before working in this repo.\n<!-- throcken:end -->\n"

	dir := t.TempDir()
	o, _ := opts(dir, "none")
	mustInit(t, o)
	if got := get(t, dir, "AGENTS.md"); got != agentsBlock {
		t.Errorf("runtime none: AGENTS.md = %q", got)
	}
	for _, p := range []string{"CLAUDE.md", ".claude"} {
		if _, err := os.Stat(filepath.Join(dir, p)); !os.IsNotExist(err) {
			t.Errorf("runtime none created %s", p)
		}
	}

	dir = t.TempDir()
	put(t, dir, "AGENTS.md", "# Agents\n")
	o, out := opts(dir, "claude-code")
	mustInit(t, o)
	if got := get(t, dir, "AGENTS.md"); got != "# Agents\n"+agentsBlock {
		t.Errorf("existing AGENTS.md = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Error("CLAUDE.md created alongside AGENTS.md")
	}
	if !strings.Contains(out.String(), "Claude Code reads CLAUDE.md") {
		t.Error("missing CLAUDE.md note")
	}
}

func TestInitForce(t *testing.T) {
	dir := t.TempDir()
	o, _ := opts(dir, "none")
	mustInit(t, o)
	roster := get(t, dir, ".throcken/control/roster.json")
	put(t, dir, ".throcken/control/roster.json", "hand edit\n")
	put(t, dir, ".throcken/control/config.yaml", "hive owned\n")
	put(t, dir, ".throcken/control/THROCKEN.md", "ours\n")

	mustInit(t, o)
	if got := get(t, dir, ".throcken/control/roster.json"); got != "hand edit\n" {
		t.Error("managed file rewritten without --force")
	}
	o.Force = true
	mustInit(t, o)
	if got := get(t, dir, ".throcken/control/roster.json"); got != roster {
		t.Error("--force did not rewrite managed roster.json")
	}
	if get(t, dir, ".throcken/control/config.yaml") != "hive owned\n" || get(t, dir, ".throcken/control/THROCKEN.md") != "ours\n" {
		t.Error("--force overwrote a seeded file")
	}
}

func TestInitRefusesWithoutWriting(t *testing.T) {
	setups := map[string]func(dir string){
		"legacy config": func(dir string) { put(t, dir, ".throcken/config.yaml", "x\n") },
		"legacy roles":  func(dir string) { put(t, dir, ".throcken/roles/queen.md", "x\n") },
		"bad markers":   func(dir string) { put(t, dir, ".gitignore", "# --- throcken:start ---\nx\n") },
	}
	for name, setup := range setups {
		dir := t.TempDir()
		setup(dir)
		before := snapshot(t, dir)
		o, _ := opts(dir, "claude-code")
		err := InitRepo(o)
		if err == nil {
			t.Errorf("%s: init succeeded", name)
		}
		if strings.HasPrefix(name, "legacy") && !errors.Is(err, ErrLegacyLayout) {
			t.Errorf("%s: %v; want ErrLegacyLayout", name, err)
		}
		if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
			t.Errorf("%s: files changed: %v", name, after)
		}
	}
}

func TestResolvePin(t *testing.T) {
	rev := strings.Repeat("ab", 20)
	bi := func(v string, settings ...string) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			b := &debug.BuildInfo{Main: debug.Module{Version: v}}
			for i := 0; i+1 < len(settings); i += 2 {
				b.Settings = append(b.Settings, debug.BuildSetting{Key: settings[i], Value: settings[i+1]})
			}
			return b, true
		}
	}
	cases := []struct {
		name string
		read func() (*debug.BuildInfo, bool)
		want string
		ok   bool
	}{
		{"release", bi("v0.2.0"), "v0.2.0", true},
		{"prerelease", bi("v0.2.0-rc.1"), "v0.2.0-rc.1", true},
		{"pseudo clean", bi("v0.0.0-20261017120000-abcdefabcdef", "vcs.revision", rev, "vcs.modified", "false"), rev, true},
		{"devel clean", bi("(devel)", "vcs.revision", rev, "vcs.modified", "false"), rev, true},
		{"dirty", bi("v0.0.0-20261017120000-abcdefabcdef+dirty", "vcs.revision", rev, "vcs.modified", "true"), Unpinned, false},
		{"no vcs", bi("(devel)"), Unpinned, false},
		{"short rev", bi("(devel)", "vcs.revision", "abc", "vcs.modified", "false"), Unpinned, false},
		{"no info", func() (*debug.BuildInfo, bool) { return nil, false }, Unpinned, false},
	}
	for _, tc := range cases {
		if got, ok := resolvePin(tc.read); got != tc.want || ok != tc.ok {
			t.Errorf("%s: got %q, %v; want %q, %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}

	dir := t.TempDir()
	o, out := opts(dir, "none")
	o.BuildInfo = bi("(devel)")
	mustInit(t, o)
	if !strings.Contains(get(t, dir, ".throcken/control/config.yaml"), "pin: unpinned #") {
		t.Error("unpinned not rendered")
	}
	if !strings.Contains(out.String(), "[warn]   built from a modified or unstamped tree; set throcken.pin by hand") {
		t.Errorf("missing warning in %q", out.String())
	}
}

func TestRenderedTemplatesClean(t *testing.T) {
	dir := t.TempDir()
	o, _ := opts(dir, "claude-code")
	mustInit(t, o)
	forbidden := []string{"docs/tasks", "docs/reviews", "docs/media", "Master" + " Keeper", "Control" + "ler", "\u2014", "\u2013", "internal/comb", retiredRole}
	for rel, content := range snapshot(t, dir) {
		for _, f := range forbidden {
			if strings.Contains(content, f) {
				t.Errorf("%s contains %q", rel, f)
			}
		}
		if strings.Contains(strings.ReplaceAll(content, "${{", ""), "{{") {
			t.Errorf("%s has an unrendered placeholder", rel)
		}
	}
	gate := get(t, dir, ".github/workflows/throcken-gate.yml")
	if lines := strings.SplitN(gate, "\n", 3); lines[1] != "# throcken:managed: installed by throcken init; removed by throcken uninstall. Do not edit by hand." {
		t.Errorf("gate second line = %q", lines[1])
	}
	if strings.Contains(gate, "for file in") || strings.Contains(gate, "::notice file=") {
		t.Error("gate still has the shell tier step")
	}
	if strings.Contains(gate, "gate decisions") {
		t.Error("gate has a decisions step")
	}
	if !strings.Contains(get(t, dir, ".throcken/control/devcontainer.json"), `"/workspace/.throcken/control/run.sock"`) {
		t.Error("devcontainer socket path")
	}
	cfg := get(t, dir, ".throcken/control/config.yaml")
	for _, s := range []string{"socket_path: .throcken/control/run.sock", "derived_workplan: .throcken/hive/WORKPLAN.md", "merge_strategy: up_to_date"} {
		if !strings.Contains(cfg, s) {
			t.Errorf("config.yaml missing %q", s)
		}
	}
}
