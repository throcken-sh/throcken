// SPDX-License-Identifier: Apache-2.0

package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/waggle-sh/waggle/internal/layout"
)

// A project that keeps its registry and launch template outside
// .waggle/control/ names them in the config instead of copying them.
func TestRulesConfiguredPaths(t *testing.T) {
	root := t.TempDir()
	writeRuleFile(t, root, "conf/rules.json", `{"version":1,"rules":[{"id":"sign-off","class":"b","clause":"sign-off","source":"CONTRIBUTING.md","summary":"Sign off every commit."}]}`)
	writeRuleFile(t, root, "conf/launch-template.json", `{"version":1,"clauses":[{"id":"sign-off","rule":"sign-off","text":"Sign off every commit.","require":"Sign off"}]}`)
	writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  path: conf/rules.json\n  template: conf/launch-template.json\n")

	if got := rulesCLI(t, root, "", 0, "check"); got != "" {
		t.Fatal(got)
	}
	if got := rulesCLI(t, root, "", 0, "list"); !strings.Contains(got, "\tproject\t") {
		t.Fatalf("rules from rules.path are the project layer: %q", got)
	}
	// The template is read from rules.template: a class b rule whose clause
	// is missing from it is reported.
	writeRuleFile(t, root, "conf/launch-template.json", `{"version":1,"clauses":[]}`)
	if got := rulesCLI(t, root, "", 1, "check"); !strings.Contains(got, "V09") {
		t.Fatalf("want V09 from the configured template: %q", got)
	}
}

func TestRulesConfiguredPathMissing(t *testing.T) {
	root := t.TempDir()
	writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  path: conf/rules.json\n")
	if got := rulesCLI(t, root, "", 2, "check"); !strings.Contains(got, "conf") || !strings.Contains(got, "E01") {
		t.Fatalf("a missing configured registry must name it: %q", got)
	}
	// The default location is not used when a path is configured.
	ruleFixture(t, root, projectRules, "valid/minimal.json")
	rulesCLI(t, root, "", 2, "check")

	// A configured template that does not exist is an error, unlike the default.
	root = t.TempDir()
	ruleFixture(t, root, "conf/rules.json", "valid/minimal.json")
	writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  path: conf/rules.json\n  template: conf/none.json\n")
	if got := rulesCLI(t, root, "", 2, "check"); !strings.Contains(got, "E01") {
		t.Fatal(got)
	}
}

func TestRulesConfiguredPathMustStayInRepo(t *testing.T) {
	for _, p := range []string{"/etc/rules.json", "../rules.json", "a/../../rules.json", "C:rules.json", "."} {
		root := t.TempDir()
		writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  path: "+p+"\n")
		if got := rulesCLI(t, root, "", 2, "check"); !strings.Contains(got, "inside the repository") {
			t.Fatalf("%q: %q", p, got)
		}
	}
}

func TestLaunchLintUsesConfiguredTemplate(t *testing.T) {
	root := t.TempDir()
	writeRuleFile(t, root, "conf/launch-template.json", `{"version":1,"hosts":["laptop"],"clauses":[{"id":"sign-off","rule":"sign-off","text":"Sign off every commit.","require":"Sign off"}]}`)
	writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  template: conf/launch-template.json\n")
	brief := "Item 1. Repo acme/site. Worktree current. Host laptop. Kind build.\n\nAdd a page. Check that the tests pass.\n\nStanding rules:\n- Sign off every commit.\n"
	writeRuleFile(t, root, "brief.md", brief)
	var out, errb strings.Builder
	code := runMain([]string{"launch", "lint", "--kind", "build", "--brief", root + "/brief.md", "--repo-root", root}, nil, &out, &errb, func(string) string { return "" })
	if code != 0 {
		t.Fatalf("exit %d: %s%s", code, out.String(), errb.String())
	}
}

func TestHookReadsConfiguredRegistry(t *testing.T) {
	root := t.TempDir()
	hookFile(t, filepath.Join(root, "conf/rules.json"), `{"version":1,"checks":{"deny-force-push":{"impl":"hook:deny-force-push","match":{"command":"git","subcommand":"push","args_any":["--force"]}}},"rules":[{"id":"no-force-push","class":"a","check":"deny-force-push","status":"enforced","source":"x","summary":"Never force push."}]}`)
	hookFile(t, filepath.Join(root, layout.Config), "version: 1\nrules:\n  path: conf/rules.json\n")
	if got := hookRequest(t, root, `{"tool_name":"Bash","tool_input":{"command":"git push --force origin main"}}`); !strings.HasPrefix(got, "[no-force-push]") {
		t.Fatalf("the hook ignored rules.path: %q", got)
	}
}
