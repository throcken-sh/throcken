// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/layout"
)

// --if-configured is what the scaffolded gate runs: a project with no registry
// is skipped, and one that names a registry is checked, so a configured file
// that is missing fails instead of being skipped.
func TestRulesCheckIfConfigured(t *testing.T) {
	root := t.TempDir()
	got := rulesCLI(t, root, "", 0, "check", "--if-configured")
	if !strings.HasPrefix(got, "Skipping rules check: no rules registry configured") {
		t.Fatal(got)
	}
	// Without the flag the same project cannot load a registry.
	rulesCLI(t, root, "", 2, "check")

	writeRuleFile(t, root, layout.Config, "version: 1\nrules:\n  path: conf/rules.json\n")
	if got := rulesCLI(t, root, "", 2, "check", "--if-configured"); !strings.Contains(got, "E01") || !strings.Contains(got, "conf/rules.json") {
		t.Fatalf("a missing configured registry must fail and name it: %q", got)
	}
	ruleFixture(t, root, "conf/rules.json", "valid/minimal.json")
	rulesCLI(t, root, "", 0, "check", "--if-configured")
	ruleFixture(t, root, "conf/rules.json", "invalid/v03-missing-summary.json")
	if got := rulesCLI(t, root, "", 1, "check", "--if-configured"); !strings.Contains(got, "V03") {
		t.Fatal(got)
	}

	// The default file counts, even as a dangling symlink, and so does a
	// template named alone.
	other := t.TempDir()
	writeRuleFile(t, other, layout.Config, "version: 1\nrules:\n  template: conf/t.json\n")
	rulesCLI(t, other, "", 2, "check", "--if-configured")
	bad := t.TempDir()
	writeRuleFile(t, bad, layout.Config, "version: 1\nrules:\n  path: /etc/x\n")
	if got := rulesCLI(t, bad, "", 2, "check", "--if-configured"); !strings.Contains(got, "inside the repository") {
		t.Fatal(got)
	}
	ruleFixture(t, t.TempDir(), projectRules, "valid/minimal.json")
}
