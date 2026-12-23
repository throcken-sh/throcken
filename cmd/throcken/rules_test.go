// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/layout"
)

func writeRuleFile(t *testing.T, root, file, body string) {
	t.Helper()
	path := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func ruleFixture(t *testing.T, root, file, fixture string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "internal", "rules", "testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	writeRuleFile(t, root, file, string(data))
}

func rulesCLI(t *testing.T, root, extra string, want int, args ...string) string {
	t.Helper()
	var out, errs strings.Builder
	argv := append([]string{"rules", args[0], "--repo", root}, args[1:]...)
	code := runMain(argv, nil, &out, &errs, func(key string) string {
		if key == "THROCKEN_RULES_EXTRA" {
			return extra
		}
		return ""
	})
	if code != want {
		t.Fatalf("%v: exit %d, want %d: %s %s", argv, code, want, out.String(), errs.String())
	}
	return out.String() + errs.String()
}

const projectRules = layout.ControlDir + "/rules.json"

func TestRulesCheck(t *testing.T) {
	for _, tc := range []struct {
		file string
		code int
		want string
	}{
		{"valid/minimal.json", 0, ""},
		{"invalid/v03-missing-summary.json", 1, "V03 r-c summary: missing summary\n"},
		{"invalid/v00-wrong-version.json", 1, "V00: version must be 1\n"},
		{"loader/wrong-type-field.json", 1, "E02 rules[1].summary:"},
		{"loader/truncated.txt", 2, "E01 <root>:"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			root := t.TempDir()
			ruleFixture(t, root, projectRules, tc.file)
			got := rulesCLI(t, root, "", tc.code, "check")
			if !strings.HasPrefix(got, tc.want) || tc.code == 0 && got != "" {
				t.Fatal(got)
			}
			if tc.file == "loader/wrong-type-field.json" && !strings.Contains(got, "V03 r-c summary:") {
				t.Fatal(got)
			}
		})
	}
}

func TestRulesLayers(t *testing.T) {
	root := t.TempDir()
	ruleFixture(t, root, projectRules, "layers/base.json")
	ruleFixture(t, root, "later.json", "layers/extra-ok.json")
	writeRuleFile(t, root, layout.Config, "rules:\n  extra: later.json\n")
	writeRuleFile(t, root, "scripts/later.sh", "")
	writeRuleFile(t, root, "final.json", `{"version":1,"rules":[{"id":"rule-two","status":"enforced"}]}`)
	rulesCLI(t, root, "final.json", 0, "check")
	if got := rulesCLI(t, root, "final.json", 0, "list"); got != "rule-one\tproject\ta\tOne.\nrule-two\textra\ta\tTwo.\nrule-three\textra\ta\tThree.\n" {
		t.Fatal(got)
	}
	got := rulesCLI(t, root, "final.json", 0, "summary")
	for _, want := range []string{"project 1, extra 2", "Classes: a 3", "enforced 3"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	got = rulesCLI(t, root, "final.json", 0, "explain", "rule-two")
	for _, want := range []string{"final.json", "docs/POLICY.md:2", "Two.", "later (enforced, exec:scripts/later.sh)"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	rulesCLI(t, root, "absent.json", 2, "check")
}

func TestRulesInspect(t *testing.T) {
	root := t.TempDir()
	ruleFixture(t, root, projectRules, "valid/full.json")
	got := rulesCLI(t, root, "", 0, "list", "--class", "d", "--json")
	var rows []struct {
		Layer string
		Rule  struct{ ID string }
	}
	if json.Unmarshal([]byte(got), &rows) != nil || len(rows) != 1 || rows[0].Layer != "project" || rows[0].Rule.ID != "old-theme-note" {
		t.Fatal(got)
	}
	if got := rulesCLI(t, root, "", 0, "summary"); !strings.Contains(got, "Unread: notes/editor-habits.md") || strings.Contains(got, "docs/STYLE.md") {
		t.Fatal(got)
	}
	if got := rulesCLI(t, root, "", 0, "explain", "changelog-entry"); !strings.Contains(got, "Default launch clause: changelog") {
		t.Fatal(got)
	}
	writeRuleFile(t, root, layout.ControlDir+"/launch-template.json", `{"clauses":[]}`)
	if got := rulesCLI(t, root, "", 1, "check"); !strings.Contains(got, "V09 changelog-entry:") || !strings.Contains(got, "V13 index-check:") {
		t.Fatal(got)
	}
	rulesCLI(t, root, "", 1, "explain", "absent")
	rulesCLI(t, root, "", 2, "explain")
	rulesCLI(t, root, "", 2, "list", "--class", "z")
	rulesCLI(t, root, "", 2, "summary", "unexpected")
}

func TestRulesTemplateErrors(t *testing.T) {
	root := t.TempDir()
	ruleFixture(t, root, projectRules, "invalid/v03-missing-summary.json")
	for _, tc := range []struct {
		body, code string
		exit       int
	}{{"[]", "E02", 1}, {"{", "E01", 2}} {
		writeRuleFile(t, root, layout.ControlDir+"/launch-template.json", tc.body)
		got := rulesCLI(t, root, "", tc.exit, "check")
		if !strings.Contains(got, "V03 r-c summary:") || !strings.Contains(got, tc.code+" <root>:") {
			t.Fatal(got)
		}
	}
}

func TestRulesHelp(t *testing.T) {
	for _, cmd := range []string{"list", "check", "summary", "explain"} {
		if !strings.Contains(driftHelp(t, "rules"), cmd) || !strings.Contains(driftHelp(t, "rules", cmd), cmd) {
			t.Errorf("missing help for rules %s", cmd)
		}
	}
}
