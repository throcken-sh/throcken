// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/layout"
)

func readRuleFile(t *testing.T, root, file string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type ruleDiffWriter func([]byte) (int, error)

func (w ruleDiffWriter) Write(b []byte) (int, error) { return w(b) }

func TestRulesAddConcurrentEdit(t *testing.T) {
	root := t.TempDir()
	writeRuleFile(t, root, projectRules, `{"version":1,"rules":[]}`)
	const edited = `{"version":1,"rules":[],"edited":true}`
	out := ruleDiffWriter(func(b []byte) (int, error) {
		writeRuleFile(t, root, projectRules, edited)
		return len(b), nil
	})
	var errs strings.Builder
	args := []string{"add", "--repo", root, "--id", "first", "--class", "c", "--source", "policy", "--summary", "First."}
	code := runRules(args, out, &errs, func(string) string { return "" })
	if code != 2 || !strings.Contains(errs.String(), "registry changed") || readRuleFile(t, root, projectRules) != edited {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
}

func TestRulesAddProject(t *testing.T) {
	root := t.TempDir()
	args := []string{"add", "--id", "first", "--class", "c", "--source", "policy", "--summary", "First.", "--moved", "1"}
	dry := rulesCLI(t, root, "", 0, append(args, "--dry-run")...)
	if _, err := os.Stat(filepath.Join(root, layout.ControlDir)); !os.IsNotExist(err) {
		t.Fatalf("dry run created directory: %v", err)
	}
	if got := rulesCLI(t, root, "", 0, args...); got != dry || !strings.Contains(got, "+++ "+filepath.Join(root, projectRules)) || !strings.Contains(got, "@@ -0,0") || !strings.Contains(got, `+      "moved": 1`) {
		t.Fatal(got)
	}
	before := readRuleFile(t, root, projectRules)
	if got := rulesCLI(t, root, "", 1, args...); !strings.Contains(got, "V01") || readRuleFile(t, root, projectRules) != before {
		t.Fatal(got)
	}
	rulesCLI(t, root, "", 0, "add", "--id", "old", "--class", "d", "--source", "policy", "--reason", "Retired.")
	if got := rulesCLI(t, root, "", 0, "list"); got != "first\tproject\tc\tFirst.\nold\tproject\td\tRetired.\n" {
		t.Fatal(got)
	}
}

func TestRulesAddExtra(t *testing.T) {
	root := t.TempDir()
	const project = `{"version":1,"checks":{"lint":{"impl":null}},"rules":[]}`
	writeRuleFile(t, root, projectRules, project)
	writeRuleFile(t, root, layout.Config, "rules:\n  extra: local.json\n")
	const old = `{"version":1, "rules": [ ], "extension": 123456789123456789}`
	writeRuleFile(t, root, "local.json", old)
	writeRuleFile(t, root, "one.json", `{"id":"one","class":"a","source":"policy","summary":"One.","status":"proposed","check":"lint","custom":true}`)
	args := []string{"add", "--layer", "local.json", "--file", filepath.Join(root, "one.json")}
	dry := rulesCLI(t, root, "", 0, append(args, "--dry-run")...)
	if !strings.Contains(dry, "-"+old) || readRuleFile(t, root, "local.json") != old {
		t.Fatal(dry)
	}
	if got := rulesCLI(t, root, "", 0, args...); got != dry {
		t.Fatal(got)
	}
	local := readRuleFile(t, root, "local.json")
	if !strings.Contains(local, `"custom": true`) || !strings.Contains(local, `"extension": 123456789123456789`) || readRuleFile(t, root, projectRules) != project {
		t.Fatal(local)
	}
	got := rulesCLI(t, root, "env.json", 1, "add", "--layer", "env.json", "--id", "one", "--class", "c")
	if !strings.Contains(got, "L02") {
		t.Fatal(got)
	}
	rulesCLI(t, root, "env.json", 0, "add", "--layer", "env.json", "--id", "two", "--class", "a", "--source", "policy", "--summary", "Two.", "--check", "lint", "--status", "proposed")
	rulesCLI(t, root, "env.json", 0, "check")
}

func TestRulesAddRejects(t *testing.T) {
	root := t.TempDir()
	const old = `{"version":1,"rules":[]}`
	writeRuleFile(t, root, projectRules, old)
	writeRuleFile(t, root, layout.ControlDir+"/launch-template.json", `{"clauses":[]}`)
	file := filepath.Join(root, "input.json")
	for _, tc := range []struct {
		input string
		args  []string
		exit  int
		want  string
	}{
		{"", nil, 2, "Usage"},
		{"", []string{"--layer", "unknown", "--id", "x"}, 2, "--layer"},
		{"{}", []string{"--file", file, "--id", "x"}, 2, "Usage"},
		{"{", []string{"--file", file}, 2, "E01"},
		{"[]", []string{"--file", file}, 1, "E02"},
		{"", []string{"--id", "x", "--class", "z"}, 1, "V02"},
		{"", []string{"--id", "x", "--class", "c"}, 1, "V03"},
		{"", []string{"--id", "x", "--class", "b", "--clause", "absent", "--source", "policy", "--summary", "X."}, 1, "V09"},
	} {
		writeRuleFile(t, root, "input.json", tc.input)
		got := rulesCLI(t, root, "", tc.exit, append([]string{"add"}, tc.args...)...)
		if !strings.Contains(got, tc.want) || readRuleFile(t, root, projectRules) != old {
			t.Errorf("%v: %s", tc.args, got)
		}
	}
	for _, bad := range []string{"{", `{"rules":null}`, `{"version":1}`} {
		writeRuleFile(t, root, projectRules, bad)
		code := 1
		if bad == "{" {
			code = 2
		}
		want := rulesCLI(t, root, "", code, "check")
		if got := rulesCLI(t, root, "", code, "add", "--id", "x"); got != want || readRuleFile(t, root, projectRules) != bad {
			t.Fatal(got)
		}
	}
}
