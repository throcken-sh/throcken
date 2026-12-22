// SPDX-License-Identifier: Apache-2.0

package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var fencedBlock = regexp.MustCompile("(?s)```([a-z]*)\n(.*?)```")

// harnessBlocks returns the fenced code blocks of the given language, in order.
func harnessBlocks(doc, lang string) []string {
	var out []string
	for _, m := range fencedBlock.FindAllStringSubmatch(doc, -1) {
		if m[1] == lang {
			out = append(out, m[2])
		}
	}
	return out
}

func runHarness(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb strings.Builder
	code := runMain(args, strings.NewReader(stdin), &out, &errb, func(string) string { return "" })
	return code, out.String(), errb.String()
}

// TestHarnessDocExamples runs the examples in docs/harness.md: the config
// blocks load, the private rules file validates, and the hook denies the
// documented force push but leaves a quoted mention of it alone.
func TestHarnessDocExamples(t *testing.T) {
	doc := driftRead(t, driftRepoRoot(t), "docs/harness.md")
	yaml := harnessBlocks(doc, "yaml")
	json := harnessBlocks(doc, "json")
	if len(yaml) != 2 || len(json) != 1 {
		t.Fatalf("want 2 yaml and 1 json example, got %d and %d", len(yaml), len(json))
	}
	root := t.TempDir()
	hookFile(t, filepath.Join(root, ".waggle/control/config.yaml"), "version: 1\n"+yaml[0]+yaml[1])
	hookFile(t, filepath.Join(root, ".waggle/control/rules.json"), `{"version":1,"rules":[]}`)
	hookFile(t, filepath.Join(root, ".private/rules.json"), json[0])

	if code, out, errb := runHarness(t, "", "rules", "check", "--repo", root); code != 0 {
		t.Fatalf("rules check exit %d: %s%s", code, out, errb)
	}
	if code, out, _ := runHarness(t, "", "rules", "list", "--repo", root); code != 0 || !strings.Contains(out, "no-force-push\textra") {
		t.Fatalf("rules list exit %d, want the extra layer rule: %q", code, out)
	}

	deny := hookRequest(t, root, `{"tool_name":"Bash","tool_input":{"command":"git push --force origin main"}}`)
	if deny != "[no-force-push] Never force push. Add a commit on top." {
		t.Fatalf("hook reason %q", deny)
	}
	if got := hookRequest(t, root, `{"tool_name":"Bash","tool_input":{"command":"git commit -m \"never git push --force\""}}`); got != "" {
		t.Fatalf("a quoted mention was denied: %q", got)
	}

	// The newrepo block must parse. The empty repo still fails the gate check,
	// so the exit is 1, never 2 (cannot run).
	if code, out, errb := runHarness(t, "", "newrepo", "check", root); code != 1 {
		t.Fatalf("newrepo check exit %d, want 1: %s%s", code, out, errb)
	}
}

// TestHarnessDocFlags fails when a flag the guide names is missing from the
// help of the command it is listed under.
func TestHarnessDocFlags(t *testing.T) {
	doc := driftRead(t, driftRepoRoot(t), "docs/harness.md")
	for cmd, flags := range map[string][]string{
		"hook":    {"--write", "--settings", "--action", "--rule", "--since", "--until", "--limit", "--json"},
		"rules":   {"--class", "--dry-run", "--file", "--layer", "--id", "--check", "--clause"},
		"launch":  {"--kind", "--brief"},
		"newrepo": {"--release", "--json"},
	} {
		help := driftHelp(t, cmd)
		if cmd == "rules" {
			help += driftHelp(t, "rules", "add")
		}
		for _, f := range flags {
			name := strings.TrimPrefix(f, "--")
			if !strings.Contains(doc, f) {
				t.Errorf("harness.md does not mention %s", f)
			}
			if !strings.Contains(help, f) && !strings.Contains(help, " -"+name) && !strings.Contains(help, "\n  -"+name) {
				t.Errorf("waggle %s -h does not list %s", cmd, f)
			}
		}
	}
	if !strings.HasPrefix(doc, "<!-- SPDX-License-Identifier: Apache-2.0 -->\n") {
		t.Error("harness.md must start with the SPDX header")
	}
	if strings.ContainsAny(doc, "\u2013\u2014") {
		t.Error("harness.md contains an en or em dash")
	}
}
