// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/layout"
)

// A project that keeps its registry and launch template outside
// .throcken/control/ names them in the config instead of copying them.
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

// A link that leaves the repository is refused whether it is the file or one
// of its folders, for both settings, and a link that stays inside is followed.
func TestConfiguredPathsResolveLinks(t *testing.T) {
	outside := t.TempDir()
	writeRuleFile(t, outside, "rules.json", `{"version":1,"rules":[]}`)
	writeRuleFile(t, outside, "template.json", `{"version":1,"clauses":[]}`)
	for _, setting := range []string{"path", "template"} {
		for _, shape := range []string{"file", "folder", "chain"} {
			root := t.TempDir()
			target := "rules.json"
			if setting == "template" {
				target = "template.json"
			}
			rel := "conf/" + target
			switch shape {
			case "file":
				if err := os.MkdirAll(filepath.Join(root, "conf"), 0o755); err != nil {
					t.Fatal(err)
				}
				mustLink(t, filepath.Join(outside, target), filepath.Join(root, rel))
			case "folder":
				mustLink(t, outside, filepath.Join(root, "conf"))
			case "chain":
				if err := os.MkdirAll(filepath.Join(root, "conf"), 0o755); err != nil {
					t.Fatal(err)
				}
				mustLink(t, filepath.Join(outside, target), filepath.Join(root, "hop"))
				mustLink(t, filepath.Join(root, "hop"), filepath.Join(root, rel))
			}
			writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  "+setting+": "+rel+"\n")
			if setting == "template" {
				ruleFixture(t, root, projectRules, "valid/minimal.json")
			}
			name := setting + "/" + shape
			if got := rulesCLI(t, root, "", 2, "check"); !strings.Contains(got, "outside the repository") {
				t.Fatalf("%s: %q", name, got)
			}
			if setting == "path" {
				got := hookRequest(t, root, `{"tool_name":"Bash","tool_input":{"command":"git status"}}`)
				if !strings.HasPrefix(got, "[hook-error]") {
					t.Fatalf("%s: the hook must refuse a registry outside the repository: %q", name, got)
				}
			}
		}
	}

	// A link inside the repository is fine.
	root := t.TempDir()
	writeRuleFile(t, root, "real/rules.json", `{"version":1,"rules":[]}`)
	mustLink(t, filepath.Join(root, "real"), filepath.Join(root, "conf"))
	writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  path: conf/rules.json\n")
	if got := rulesCLI(t, root, "", 0, "check"); got != "" {
		t.Fatal(got)
	}
}

func mustLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
}

// Every reader treats a configured file that is missing as an error. Naming the
// default location in the config does not make it optional.
func TestMissingConfiguredFilesFail(t *testing.T) {
	root := t.TempDir()
	writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  path: conf/rules.json\n")
	got := hookRequest(t, root, `{"tool_name":"Bash","tool_input":{"command":"git status"}}`)
	if !strings.HasPrefix(got, "[hook-error]") {
		t.Fatalf("the hook allowed a command with no registry: %q", got)
	}

	for _, name := range []string{"rules.json", "launch-template.json"} {
		root := t.TempDir()
		setting := "path"
		if name == "launch-template.json" {
			setting = "template"
			ruleFixture(t, root, projectRules, "valid/minimal.json")
		}
		// Implicit default: optional, the check passes or skips.
		if setting == "template" {
			rulesCLI(t, root, "", 0, "check")
		}
		writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  "+setting+": .throcken/control/"+name+"\n")
		if got := rulesCLI(t, root, "", 2, "check"); !strings.Contains(got, "E01") {
			t.Fatalf("explicit %s: %q", name, got)
		}
	}
}

// With --base the settings come from that revision: a change that removes
// rules.path cannot make the check skip, and the output says the base decided.
func TestRulesCheckBaseDecides(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init", "-q")
	git(t, root, "config", "user.email", "t@example.com")
	git(t, root, "config", "user.name", "t")
	writeRuleFile(t, root, "conf/rules.json", `{"version":1,"rules":[]}`)
	writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  path: conf/rules.json\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "base")
	base := strings.TrimSpace(gitOut(t, root, "", "rev-parse", "HEAD"))

	writeRuleFile(t, root, layout.Config, "version: 1\n")
	if err := os.Remove(filepath.Join(root, "conf/rules.json")); err != nil {
		t.Fatal(err)
	}
	got := rulesCLI(t, root, "", 2, "check", "--if-configured", "--base", base)
	if !strings.Contains(got, "Judged by the base: rules.path is conf/rules.json at "+base+" and not set here.") || !strings.Contains(got, "E01") || strings.Contains(got, "Skipping") {
		t.Fatal(got)
	}
	// Without --base the same tree skips, which is the hole the flag closes.
	if got := rulesCLI(t, root, "", 0, "check", "--if-configured"); !strings.Contains(got, "Skipping") {
		t.Fatal(got)
	}
	rulesCLI(t, root, "", 2, "check", "--base", "no-such-rev")
}
