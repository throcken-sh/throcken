// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/layout"
)

const (
	baseRulesConfig = "version: 1\ngate:\n  approvers: alice, bob\nrules:\n  path: conf/rules.json\n  template: conf/template.json\n"
	validRegistry   = `{"version":1,"rules":[]}`
	validTemplate   = `{"version":1,"clauses":[]}`
)

func rulesBase(t *testing.T, k signKeys) gateRepo {
	t.Helper()
	r := newGateRepo(t)
	r.write("README.md", []byte("hive\n"))
	r.write(layout.Decisions, gateLog(1))
	r.write(layout.Config, []byte(baseRulesConfig))
	r.write(allowedSignersPath, []byte(signerLine("alice", k.alicePub)))
	r.write("conf/rules.json", []byte(validRegistry))
	r.write("conf/template.json", []byte(validTemplate))
	r.write("other/rules.json", []byte(validRegistry))
	r.write("other/template.json", []byte(validTemplate))
	r.commit("init")
	r.git("checkout", "-q", "-b", "branch")
	return r
}

// Each required setting is tested on its own with the original files left valid:
// removing, redirecting or adding one fails by itself, unless the Head Keeper
// signed the head commit.
func TestRulesSettingChangeNeedsApproval(t *testing.T) {
	k := newSignKeys(t)
	for _, tc := range []struct {
		name, config, key string
		signed            int
	}{
		{"remove path", "rules:\n  template: conf/template.json\n", "rules.path", 2},
		{"redirect path", "rules:\n  path: other/rules.json\n  template: conf/template.json\n", "rules.path", 0},
		{"remove template", "rules:\n  path: conf/rules.json\n", "rules.template", 0},
		{"redirect template", "rules:\n  path: conf/rules.json\n  template: other/template.json\n", "rules.template", 0},
		{"add extra", "rules:\n  path: conf/rules.json\n  template: conf/template.json\n  extra: other/rules.json\n", "rules.extra", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := rulesBase(t, k)
			r.write(layout.Config, []byte("version: 1\ngate:\n  approvers: alice, bob\n"+tc.config))
			r.commit("change the setting")
			check := func(want int, args ...string) string {
				return rulesCLI(t, r.dir, "", want, append([]string{"check", "--base", "main"}, args...)...)
			}
			// Unsigned, with and without --head: a finding, and the base files stay checked.
			for _, extra := range [][]string{nil, {"--head", "HEAD"}} {
				got := check(1, extra...)
				if !strings.Contains(got, "G01: "+tc.key+" changed from") || !strings.Contains(got, "Head Keeper's signature") {
					t.Fatalf("%v: %s", extra, got)
				}
			}
			// The same change signed by the Head Keeper: no finding. Removing
			// rules.path while a template stays leaves no registry to load, which
			// is reported on its own.
			r.signedCommit(k.alice, "approve")
			got := check(tc.signed, "--head", "HEAD")
			if strings.Contains(got, "G01") {
				t.Fatalf("approved change still has a finding: %s", got)
			}
			// Signed by someone who is not the Head Keeper does not count.
			r.git("reset", "-q", "--hard", "HEAD~1")
			r.write(layout.Config, []byte("version: 1\ngate:\n  approvers: alice, bob\n"+tc.config))
			r.signedCommit(k.mallory, "not approved")
			check(1, "--head", "HEAD")
		})
	}
}

// An approved change must leave settings that load: the new files are checked too.
func TestRulesApprovedChangeMustLoad(t *testing.T) {
	k := newSignKeys(t)
	r := rulesBase(t, k)
	r.write(layout.Config, []byte("version: 1\ngate:\n  approvers: alice, bob\nrules:\n  path: missing/rules.json\n  template: conf/template.json\n"))
	r.signedCommit(k.alice, "approve")
	got := rulesCLI(t, r.dir, "", 2, "check", "--base", "main", "--head", "HEAD")
	if !strings.Contains(got, "E01") || !strings.Contains(got, "missing/rules.json") {
		t.Fatal(got)
	}
}

// PR one changes the setting; PR two relies on it. PR one cannot land unsigned,
// so the base PR two is judged by still requires the original registry.
func TestRulesSettingChangeTwoSteps(t *testing.T) {
	k := newSignKeys(t)
	r := rulesBase(t, k)
	// PR one removes rules.path and rules.template and keeps nothing at the
	// default location, so the weaker base would skip the check entirely.
	r.write(layout.Config, []byte("version: 1\ngate:\n  approvers: alice, bob\n"))
	r.commit("PR one")
	one := r.git("rev-parse", "HEAD")
	got := rulesCLI(t, r.dir, "", 1, "check", "--if-configured", "--base", "main", "--head", one)
	if !strings.Contains(got, "G01: rules.path changed") || strings.Contains(got, "Skipping") {
		t.Fatalf("PR one passed: %s", got)
	}
	// The tier check on the same change is also red without the signature.
	if code, out := r.run("tiers", false); code != 1 || !strings.Contains(out, layout.Config) {
		t.Fatalf("tiers did not stop PR one: exit %d\n%s", code, out)
	}

	// PR two starts from main (PR one was not merged), deletes the registry and
	// the template and leaves the config alone, hoping the check is skipped.
	r.git("checkout", "-q", "main")
	r.git("checkout", "-q", "-b", "pr-two")
	r.git("rm", "-q", "conf/rules.json", "conf/template.json")
	r.commit("PR two")
	got = rulesCLI(t, r.dir, "", 2, "check", "--if-configured", "--base", "main", "--head", "HEAD")
	if !strings.Contains(got, "E01") || !strings.Contains(got, "conf/rules.json") {
		t.Fatalf("PR two passed: %s", got)
	}

	// When the Head Keeper does sign PR one and it lands, the new base decides
	// PR two: here the setting points at other/, which PR two then empties.
	r.git("checkout", "-q", "main")
	r.git("checkout", "-q", "-b", "pr-one-signed")
	r.write(layout.Config, []byte("version: 1\ngate:\n  approvers: alice, bob\nrules:\n  path: other/rules.json\n  template: other/template.json\n"))
	r.signedCommit(k.alice, "PR one, approved")
	rulesCLI(t, r.dir, "", 0, "check", "--base", "main", "--head", "HEAD")
	r.git("checkout", "-q", "main")
	r.git("merge", "-q", "--ff-only", "pr-one-signed")
	r.git("checkout", "-q", "-b", "pr-two-after")
	r.git("rm", "-q", "other/rules.json")
	r.write(layout.Config, []byte("version: 1\ngate:\n  approvers: alice, bob\n"))
	r.commit("PR two after")
	got = rulesCLI(t, r.dir, "", 2, "check", "--if-configured", "--base", "main", "--head", "HEAD")
	if !strings.Contains(got, "other/rules.json") {
		t.Fatalf("PR two after PR one: %s", got)
	}
}
