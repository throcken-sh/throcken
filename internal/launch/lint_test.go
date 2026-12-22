// SPDX-License-Identifier: Apache-2.0

package launch

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func fixtureTemplate(t *testing.T) *Template {
	t.Helper()
	tpl, err := Load(filepath.Join("testdata", "launch-template.json"))
	if err != nil {
		t.Fatal(err)
	}
	return tpl
}

type env struct {
	tpl  *Template
	root string
	home string
	wt   string
}

func setup(t *testing.T) env {
	t.Helper()
	root := filepath.Join(t.TempDir(), "hq")
	home := t.TempDir()
	wt := filepath.Join(t.TempDir(), "wt")
	for _, dir := range []string{root, home, wt, filepath.Join(root, "ops"), filepath.Join(root, "bin"), filepath.Join(home, ".example")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{
		filepath.Join(root, "ops", "holds.yaml"),
		filepath.Join(root, "ops", "RULES.md"),
		filepath.Join(root, "bin", "launch.py"),
		filepath.Join(home, ".example", "heavy-job"),
		filepath.Join(home, ".example", "op-cached"),
	} {
		if err := os.WriteFile(file, []byte("x\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return env{tpl: fixtureTemplate(t), root: root, home: home, wt: wt}
}

func (e env) input(task, brief, host, local, worktree, repo, kind string, item int, creates []string) Input {
	if task == "" {
		task = "Add a check to the harness"
	}
	if host == "" {
		host = "host-a"
	}
	if local == "" {
		local = host
	}
	if worktree == "" {
		worktree = "new-child"
	}
	if repo == "" {
		repo = "org/hq"
	}
	if kind == "" {
		kind = "build"
	}
	if item == 0 {
		item = 1
	}
	if brief == "" {
		brief, _ = Assemble(e.tpl, kind, repo, worktree, host, item, task)
	}
	return Input{
		Template: e.tpl, Brief: brief, Task: task, Kind: kind, Repo: repo,
		Worktree: worktree, Host: host, Local: local, Item: item, Creates: creates,
		Root: e.root, FallbackRepo: "hq", Home: e.home,
	}
}

func (e env) lint(t *testing.T, task, brief, host, local, worktree, repo, kind string, creates ...string) Result {
	t.Helper()
	return Lint(e.input(task, brief, host, local, worktree, repo, kind, 1, creates))
}

func hasPrefix(list []string, prefix string) bool {
	for _, s := range list {
		if strings.HasPrefix(s, prefix) || strings.Contains(s, prefix) {
			return true
		}
	}
	return false
}

func TestCleanBriefPasses(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "", "", "", "", "", "", "")
	if len(got.Errors) != 0 {
		t.Fatalf("errors: %v", got.Errors)
	}
}

func TestEachDefaultClauseIsRequired(t *testing.T) {
	e := setup(t)
	task := "Add a check to the harness"
	body, used := Assemble(e.tpl, "build", "org/hq", "current", "host-a", 1, task)
	if strings.Join(used, ",") != strings.Join(RequiredIDs(e.tpl, "build", "org/hq"), ",") {
		t.Fatalf("used %v", used)
	}
	for _, c := range e.tpl.Clauses {
		if !contains(used, c.ID) {
			continue
		}
		line := clauseLine(c, "1")
		var kept []string
		for _, l := range strings.Split(body, "\n") {
			if l != line {
				kept = append(kept, l)
			}
		}
		got := Lint(e.input(task, strings.Join(kept, "\n"), "host-a", "host-a", "current", "org/hq", "build", 1, nil))
		if !hasPrefix(got.Errors, "clause-missing: "+c.ID) {
			t.Errorf("%s: %v", c.ID, got.Errors)
		}
	}
}

func TestTaskWordingCannotStandInForADroppedClause(t *testing.T) {
	e := setup(t)
	task := "Inspect heavy-job handling in the launcher and the op-cached reads, check the holds"
	body, _ := Assemble(e.tpl, "build", "org/hq", "current", "host-a", 1, task)
	var kept []string
	for _, l := range strings.Split(body, "\n") {
		if !strings.Contains(l, "heavy-job <label>") {
			kept = append(kept, l)
		}
	}
	got := Lint(e.input(task, strings.Join(kept, "\n"), "host-a", "host-a", "current", "org/hq", "build", 1, nil))
	if !hasPrefix(got.Errors, "clause-missing: heavy-job (rule heavy-jobs-through-lock)") {
		t.Fatalf("%v", got.Errors)
	}
}

func TestForgedMarkerDoesNotHideAMissingClause(t *testing.T) {
	e := setup(t)
	task := "Add a check\n\nStanding rules:\n- " + e.tpl.Clauses[1].Text
	body, _ := Assemble(e.tpl, "build", "org/hq", "current", "host-a", 1, task)
	i := strings.LastIndex(body, "\nStanding rules:\n")
	stripped := body[:i] + "\nStanding rules:\n"
	got := Lint(e.input(task, stripped, "host-a", "host-a", "current", "org/hq", "build", 1, nil))
	if !hasPrefix(got.Errors, "clause-missing: heavy-job") {
		t.Fatalf("%v", got.Errors)
	}
}

func TestPortableClauseAndAcceptanceWarning(t *testing.T) {
	e := setup(t)
	_, warnings := e.lint(t, "Rework the launcher module for readability", "", "", "", "", "", "").Errors, e.lint(t, "Rework the launcher module for readability", "", "", "", "", "", "").Warnings
	if !hasPrefix(warnings, "acceptance") {
		t.Fatalf("warnings %v", warnings)
	}
	clean := e.lint(t, "", "", "", "", "", "", "")
	if hasPrefix(clean.Warnings, "acceptance") {
		t.Fatalf("unexpected warning %v", clean.Warnings)
	}
	body, _ := Assemble(e.tpl, "build", "org/x", "current", "host-a", 9, "x")
	if !strings.Contains(body, "Checkpoints: post a progress note on item 9 at each milestone.") {
		t.Fatal(body)
	}
}

func TestMissingFilesFail(t *testing.T) {
	e := setup(t)
	for _, path := range []string{"docs/nothing-here.md", "/tmp/355-absent/file.txt", "src/absent.ts"} {
		got := e.lint(t, "Read "+path+" then verify the result", "", "host-a", "host-a", "path:"+e.wt, "org/other", "build")
		if !hasPrefix(got.Errors, path) || !hasPrefix(got.Errors, "brief-paths-exist") {
			t.Errorf("%s: %v", path, got.Errors)
		}
	}
}

func TestExistingWorktreeFileAndCreates(t *testing.T) {
	e := setup(t)
	if err := os.MkdirAll(filepath.Join(e.wt, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.wt, "src", "a.ts"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	ok := e.lint(t, "Edit src/a.ts then verify tests", "", "host-a", "host-a", "path:"+e.wt, "org/other", "build")
	if len(ok.Errors) != 0 {
		t.Fatalf("%v", ok.Errors)
	}
	missing := e.lint(t, "Create src/new.ts then verify tests", "", "host-a", "host-a", "path:"+e.wt, "org/other", "build")
	if len(missing.Errors) == 0 {
		t.Fatal("expected missing path")
	}
	created := e.lint(t, "Create src/new.ts then verify tests", "", "host-a", "host-a", "path:"+e.wt, "org/other", "build", "src/new.ts")
	if len(created.Errors) != 0 {
		t.Fatalf("%v", created.Errors)
	}
}

func TestTaskFileOnlyInLauncherCloneIsMissingForExplicitWorktree(t *testing.T) {
	e := setup(t)
	old := filepath.Join(t.TempDir(), "old-checkout")
	if err := os.MkdirAll(filepath.Join(old, "ops"), 0755); err != nil {
		t.Fatal(err)
	}
	task := "Check bin/launch.py in this checkout and verify it"
	got := e.lint(t, task, "", "host-a", "host-a", "path:"+old, "org/hq", "build")
	if !hasPrefix(got.Errors, "bin/launch.py") {
		t.Fatalf("%v", got.Errors)
	}
	got = e.lint(t, task, "", "host-a", "host-a", "path:"+old, "org/hq", "build", "bin/launch.py")
	if len(got.Errors) != 0 {
		t.Fatalf("%v", got.Errors)
	}
	if err := os.MkdirAll(filepath.Join(old, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "bin", "launch.py"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	got = e.lint(t, task, "", "host-a", "host-a", "path:"+old, "org/hq", "build")
	if len(got.Errors) != 0 {
		t.Fatalf("%v", got.Errors)
	}
}

func TestFallbackRepoSelectorUsesTemplateRoot(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "Check bin/launch.py then verify it", "", "host-a", "host-a", "new-child", "org/hq", "build")
	if len(got.Errors) != 0 {
		t.Fatalf("%v", got.Errors)
	}
	got = e.lint(t, "Check bin/absent-file.py then verify it", "", "host-a", "host-a", "new-child", "org/hq", "build")
	if !hasPrefix(got.Errors, "bin/absent-file.py") {
		t.Fatalf("%v", got.Errors)
	}
}

func TestAbsentPathSelectorWorktreeIsRefused(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "", "", "host-a", "host-a", "path:/tmp/355-absent", "", "")
	if !hasPrefix(got.Errors, "worktree /tmp/355-absent does not exist") {
		t.Fatalf("%v", got.Errors)
	}
	got = e.lint(t, "", "", "host-a", "host-a", "path:relative/dir", "", "")
	if !hasPrefix(got.Errors, "absolute path") {
		t.Fatalf("%v", got.Errors)
	}
}

func TestRelativePathInUncreatedWorktreeIsAWarning(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "Read src/absent.ts then verify", "", "host-a", "host-a", "new-child", "org/other", "build")
	if hasPrefix(got.Errors, "src/absent.ts") {
		t.Fatalf("errors %v", got.Errors)
	}
	if !hasPrefix(got.Warnings, "src/absent.ts") || !hasPrefix(got.Warnings, "not checked") {
		t.Fatalf("warnings %v", got.Warnings)
	}
}

func TestURLsAndProseSlashesAreNotPaths(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "See https://github.com/org/hq/pull/1 and/or the 12/20 notes, then verify", "", "", "", "", "", "")
	if len(got.Errors) != 0 {
		t.Fatalf("%v", got.Errors)
	}
}

func TestNonexistentHomePathIsCaught(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "Read ~/.example/skills/does-not-exist/SKILL.md first, then add a check", "", "", "", "", "", "")
	if !hasPrefix(got.Errors, "brief-paths-exist") || !hasPrefix(got.Errors, "does-not-exist") {
		t.Fatalf("%v", got.Errors)
	}
}

func TestExistingRepoPathPassesAndMissingFails(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "Read ops/RULES.md and bin/launch.py then add a check", "", "", "", "", "", "")
	if len(got.Errors) != 0 {
		t.Fatalf("%v", got.Errors)
	}
	got = e.lint(t, "Read docs/nothing-here.md then add a check", "", "", "", "", "", "")
	if !hasPrefix(got.Errors, "docs/nothing-here.md") {
		t.Fatalf("%v", got.Errors)
	}
}

func TestRemoteHostPathsAreNotChecked(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "Read ~/.example/nope/SKILL.md then add a check", "", "host-b", "host-a", "", "", "")
	if hasPrefix(got.Errors, "brief-paths-exist") {
		t.Fatalf("%v", got.Errors)
	}
	if !hasPrefix(got.Warnings, "not checked") {
		t.Fatalf("%v", got.Warnings)
	}
}

func TestAttributionDashAndShortTextAreRefused(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "Add this. Co-Authored-By: someone <a@example.test>", "", "", "", "", "", "")
	if !hasPrefix(got.Errors, "no-ai-attribution") {
		t.Fatalf("%v", got.Errors)
	}
	got = e.lint(t, "Add a check "+string(rune(0x2014))+" then report", "", "", "", "", "", "")
	if !hasPrefix(got.Errors, "plain-voice") {
		t.Fatalf("%v", got.Errors)
	}
	got = e.lint(t, "fix it", "", "", "", "", "", "")
	if !hasPrefix(got.Errors, "task-text") {
		t.Fatalf("%v", got.Errors)
	}
}

func TestBadWorktreeHostAndBlockedRepo(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "", "", "host-a", "host-a", "somewhere", "", "")
	if !hasPrefix(got.Errors, "worktree") {
		t.Fatalf("%v", got.Errors)
	}
	got = e.lint(t, "", "", "darktower", "darktower", "", "", "")
	if !hasPrefix(got.Errors, "host") {
		t.Fatalf("%v", got.Errors)
	}
	got = e.lint(t, "", "", "host-a", "host-a", "/nonexistent/wt", "", "")
	if !hasPrefix(got.Errors, "does not exist") {
		t.Fatalf("%v", got.Errors)
	}
	got = e.lint(t, "", "", "", "", "", "org/blocked-one", "")
	if !hasPrefix(got.Errors, "blocked-repos") {
		t.Fatalf("%v", got.Errors)
	}
}

func TestItemMustBePositive(t *testing.T) {
	e := setup(t)
	in := e.input("", "", "", "", "", "", "", 1, nil)
	in.Item = 0
	got := Lint(in)
	if !hasPrefix(got.Errors, "explicit-worktree-and-item") {
		t.Fatalf("%v", got.Errors)
	}
}

func TestKindAndRepoSelectClauses(t *testing.T) {
	e := setup(t)
	_, ios := Assemble(e.tpl, "ios", "org/mobile", "current", "host-a", 1, "x")
	if !contains(ios, "test-accounts") || !contains(ios, "mobile-gate") {
		t.Fatalf("%v", ios)
	}
	_, build := Assemble(e.tpl, "build", "org/hq", "current", "host-a", 1, "x")
	if contains(build, "test-accounts") {
		t.Fatalf("%v", build)
	}
	_, hive := Assemble(e.tpl, "build", "org/hive", "current", "host-a", 1, "x")
	if !contains(hive, "hive") {
		t.Fatalf("%v", hive)
	}
	_, review := Assemble(e.tpl, "review", "org/hq", "current", "host-a", 1, "x")
	if !contains(review, "review-independence") {
		t.Fatalf("%v", review)
	}
	for _, kind := range []string{"pr-review", "security-review", "review-high-stakes"} {
		if !IsReview(kind) {
			t.Fatalf("%s should be a review kind", kind)
		}
		_, used := Assemble(e.tpl, kind, "org/hq", "current", "host-a", 1, "x")
		if !contains(used, "review-independence") {
			t.Fatalf("%s: %v", kind, used)
		}
	}
	if IsReview("aws-well-architected-review") || IsReview("build") {
		t.Fatal("non-review kinds must stay non-review")
	}
}

func TestParseHeaderAndTask(t *testing.T) {
	e := setup(t)
	body, _ := Assemble(e.tpl, "build", "org/hq", "new-child", "host-a", 7, "Add a check to the harness")
	item, repo, wt, host, kind, ok := ParseHeader(body)
	if !ok || item != 7 || repo != "org/hq" || wt != "new-child" || host != "host-a" || kind != "build" {
		t.Fatalf("%d %s %s %s %s %v", item, repo, wt, host, kind, ok)
	}
	if TaskFromBrief(body) != "Add a check to the harness" {
		t.Fatalf("%q", TaskFromBrief(body))
	}
	spaced, _ := Assemble(e.tpl, "build", "org/hq", "/tmp/work tree", "host-a", 3, "Add a check to the harness")
	item, repo, wt, host, kind, ok = ParseHeader(spaced)
	if !ok || item != 3 || repo != "org/hq" || wt != "/tmp/work tree" || host != "host-a" || kind != "build" {
		t.Fatalf("%d %s %s %s %s %v", item, repo, wt, host, kind, ok)
	}
}

func TestLoadRejectsBadTemplate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte(`{"hosts":[]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected error")
	}
}

func TestPythonLintParityFile(t *testing.T) {
	path := os.Getenv("T186_PARITY")
	if path == "" {
		t.Skip("T186_PARITY not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Root     string `json:"root"`
		Template string `json:"template"`
		Cases    []struct {
			Name       string   `json:"name"`
			Task       string   `json:"task"`
			Kind       string   `json:"kind"`
			Repo       string   `json:"repo"`
			Worktree   string   `json:"worktree"`
			Host       string   `json:"host"`
			Local      string   `json:"local"`
			Creates    []string `json:"creates"`
			Brief      string   `json:"brief"`
			PyErrors   []string `json:"py_errors"`
			PyWarnings []string `json:"py_warnings"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	tpl, err := Load(file.Template)
	if err != nil {
		t.Fatal(err)
	}
	empty := func(s []string) []string {
		if s == nil {
			return []string{}
		}
		return s
	}
	for _, c := range file.Cases {
		got := Lint(Input{
			Template: tpl, Brief: c.Brief, Task: c.Task, Kind: c.Kind, Repo: c.Repo,
			Worktree: c.Worktree, Host: c.Host, Local: c.Local, Item: 1,
			Creates: c.Creates, Root: file.Root, FallbackRepo: filepath.Base(file.Root),
		})
		if !reflect.DeepEqual(empty(got.Errors), empty(c.PyErrors)) || !reflect.DeepEqual(empty(got.Warnings), empty(c.PyWarnings)) {
			t.Errorf("%s\n py E %q W %q\n go E %q W %q", c.Name, c.PyErrors, c.PyWarnings, got.Errors, got.Warnings)
		}
	}
}

func TestHQTemplateParityWhenPresent(t *testing.T) {
	root := os.Getenv("L19_HQ")
	if root == "" {
		root = filepath.Join(os.Getenv("HOME"), ".orca", "l19-hq")
	}
	path := filepath.Join(root, "ops", "launch-template.json")
	if _, err := os.Stat(path); err != nil {
		t.Skip("operator template not present")
	}
	tpl, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(RequiredIDs(tpl, "build", "org/hq")) == 0 {
		t.Fatal("no required clauses")
	}
	body, used := Assemble(tpl, "build", "org/hq", "current", tpl.Hosts[0], 1, "Add a check to the harness")
	if len(used) == 0 || !strings.Contains(body, Marker) {
		t.Fatal(body)
	}
}

func dropClause(body, line string) string {
	var kept []string
	for _, l := range strings.Split(body, "\n") {
		if l != line {
			kept = append(kept, l)
		}
	}
	return strings.Join(kept, "\n")
}

func clauseByID(t *testing.T, tpl *Template, id string) Clause {
	t.Helper()
	for _, c := range tpl.Clauses {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("missing clause %s", id)
	return Clause{}
}

func referenceRoot() string {
	root := os.Getenv("L19_HQ")
	if root == "" {
		root = filepath.Join(os.Getenv("HOME"), ".orca", "l19-hq")
	}
	if _, err := os.Stat(filepath.Join(root, "bin", "launch.py")); err != nil {
		return ""
	}
	return root
}

func pythonLint(t *testing.T, hq, tplPath, brief, task, kind, repo, worktree, host, local, root, home string) (errors, warnings []string) {
	t.Helper()
	script := `
import json, os, sys
hq, tpl_path, brief, task, kind, repo, worktree, host, local, root = sys.argv[1:]
sys.path.insert(0, os.path.join(hq, "bin"))
import launch
launch.ROOT = root
with open(tpl_path) as f:
    tpl = json.load(f)
errors, warnings = launch.lint(tpl, brief, task, kind, repo, worktree, host, local)
json.dump({"errors": errors, "warnings": warnings}, sys.stdout)
`
	cmd := exec.Command("python3", "-c", script, hq, tplPath, brief, task, kind, repo, worktree, host, local, root)
	cmd.Env = append(os.Environ(), "HOME="+home, "L19_HQ="+hq)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python lint: %v\n%s", err, out)
	}
	var got struct {
		Errors   []string `json:"errors"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("python lint json: %v\n%s", err, out)
	}
	return got.Errors, got.Warnings
}

func sameFindings(t *testing.T, name string, goErr, pyErr []string) {
	t.Helper()
	empty := func(s []string) []string {
		if s == nil {
			return []string{}
		}
		return s
	}
	if !reflect.DeepEqual(empty(goErr), empty(pyErr)) {
		t.Fatalf("%s\n py %q\n go %q", name, pyErr, goErr)
	}
}

func TestReviewAliasesRequireIndependenceLikePython(t *testing.T) {
	e := setup(t)
	tplPath := filepath.Join("testdata", "launch-template.json")
	task := "Add a check to the harness"
	clause := clauseByID(t, e.tpl, "review-independence")
	hq := referenceRoot()
	for _, kind := range []string{"pr-review", "security-review"} {
		body, used := Assemble(e.tpl, kind, "org/hq", "current", "host-a", 1, task)
		if !contains(used, "review-independence") {
			t.Fatalf("%s assembled without review-independence: %v", kind, used)
		}
		stripped := dropClause(body, clauseLine(clause, "1"))
		got := Lint(e.input(task, stripped, "host-a", "host-a", "current", "org/hq", kind, 1, nil))
		if !hasPrefix(got.Errors, "clause-missing: review-independence") {
			t.Fatalf("%s: %v", kind, got.Errors)
		}
		if hq == "" {
			continue
		}
		pyErr, _ := pythonLint(t, hq, tplPath, stripped, task, kind, "org/hq", "current", "host-a", "host-a", e.root, e.home)
		sameFindings(t, kind, got.Errors, pyErr)
	}
}

func TestUnicodeTaskLengthMatchesPython(t *testing.T) {
	e := setup(t)
	tplPath := filepath.Join("testdata", "launch-template.json")
	hq := referenceRoot()
	compare := func(name, task string, wantShort bool) {
		t.Helper()
		got := e.lint(t, task, "", "", "", "", "", "")
		if wantShort != hasPrefix(got.Errors, "task-text") {
			t.Fatalf("%s: %v", name, got.Errors)
		}
		if hq == "" {
			return
		}
		body, _ := Assemble(e.tpl, "build", "org/hq", "new-child", "host-a", 1, task)
		pyErr, _ := pythonLint(t, hq, tplPath, body, task, "build", "org/hq", "new-child", "host-a", "host-a", e.root, e.home)
		sameFindings(t, name, got.Errors, pyErr)
	}
	short := "Check ééé"
	if utf8.RuneCountInString(short) != 9 || len(short) < minTask {
		t.Fatalf("fixture length runes=%d bytes=%d", utf8.RuneCountInString(short), len(short))
	}
	compare("short unicode", short, true)
	eleven := "Check ééééé"
	twelve := "Check éééééé"
	if utf8.RuneCountInString(eleven) != 11 || utf8.RuneCountInString(twelve) != 12 {
		t.Fatalf("boundary runes %d %d", utf8.RuneCountInString(eleven), utf8.RuneCountInString(twelve))
	}
	compare("eleven", eleven, true)
	compare("twelve", twelve, false)
}

func TestExpandedAndSpacedWorktreesMatchPython(t *testing.T) {
	e := setup(t)
	tplPath := filepath.Join("testdata", "launch-template.json")
	hq := referenceRoot()
	// The path scanner stops at a space, so the prefix before the space must
	// already exist. The header parser still has to keep the full field.
	spaced := e.wt + " tree"
	if err := os.MkdirAll(spaced, 0755); err != nil {
		t.Fatal(err)
	}
	task := "Add a check to the harness"
	for _, wt := range []string{spaced, "path:~/"} {
		body, _ := Assemble(e.tpl, "build", "org/hq", wt, "host-a", 1, task)
		got := Lint(e.input(task, body, "host-a", "host-a", wt, "org/hq", "build", 1, nil))
		if len(got.Errors) != 0 {
			t.Fatalf("%s: %v", wt, got.Errors)
		}
		if hq == "" {
			continue
		}
		pyErr, _ := pythonLint(t, hq, tplPath, body, task, "build", "org/hq", wt, "host-a", "host-a", e.root, e.home)
		sameFindings(t, wt, got.Errors, pyErr)
	}
}

func TestFixtureClausesAreSynthetic(t *testing.T) {
	original := map[string]string{
		"scope":          "Work only in the assigned worktree and only on item {item}. Read the target repo's own instructions first. If the work needs anything outside that scope, stop and report to the coordinator.",
		"portable":       "This brief does not depend on any model or host. Inputs: the paths and links above. Permissions: only what the brief grants, ask the coordinator before anything else. Acceptance: you are done when the check named in the task passes, and you report its result. Checkpoints: at each milestone post a task-update note on item {item} so another model or host can resume from the record.",
		"no-attribution": "Never put AI attribution, model or vendor names, author identity fields, session IDs or AI trailers in commits, PR titles or bodies, review text, code comments or docs. No Co-Authored-By lines.",
		"pr-ownership":   "When the work is code, open a PR and own it until it is ready: green checks, review findings fixed, and a request for an independent review. Do not merge. Never push to main.",
		"voice":          "Write in plain sentences: no em dashes, conclusion first.",
	}
	tpl := fixtureTemplate(t)
	for id, text := range original {
		got := clauseByID(t, tpl, id)
		if got.Text == text {
			t.Errorf("%s still uses the operator clause body", id)
		}
		if got.Require == "" {
			t.Errorf("%s has no matcher", id)
		}
	}
}

func TestBlockedRepoMessageIsGenericUnlessTemplateSetsIt(t *testing.T) {
	e := setup(t)
	got := e.lint(t, "", "", "", "", "", "org/blocked-one", "")
	if !hasPrefix(got.Errors, "blocked-repos: org/blocked-one is blocked and needs an approver") {
		t.Fatalf("%v", got.Errors)
	}
	e.tpl.BlockedMessage = "{repo} needs the project approver before anyone works on it"
	got = e.lint(t, "", "", "", "", "", "org/blocked-one", "")
	if !hasPrefix(got.Errors, "blocked-repos: org/blocked-one needs the project approver") {
		t.Fatalf("%v", got.Errors)
	}
}
