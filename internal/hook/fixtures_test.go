// SPDX-License-Identifier: Apache-2.0

package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fixtureFile struct {
	Policy struct {
		ApplyAssign  string `json:"apply_assign"`
		ApplyRule    string `json:"apply_rule"`
		MergeWrapper string `json:"merge_wrapper"`
		MergeRule    string `json:"merge_rule"`
	} `json:"policy"`
	Cases []struct {
		Source  string `json:"source"`
		Command string `json:"command"`
		Verdict string `json:"verdict"`
		Rule    string `json:"rule"`
	} `json:"cases"`
}

func TestLaunchGuardFixtures(t *testing.T) {
	path := filepath.Join("testdata", "launch-guard.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fx fixtureFile
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Cases) == 0 {
		t.Fatal("no fixtures")
	}
	policy := Policy{
		ApplyAssign:  fx.Policy.ApplyAssign,
		ApplyRule:    fx.Policy.ApplyRule,
		MergeWrapper: fx.Policy.MergeWrapper,
		MergeRule:    fx.Policy.MergeRule,
	}
	for _, c := range fx.Cases {
		got := Deny(c.Command, policy)
		switch c.Verdict {
		case "allow":
			if got != nil {
				t.Errorf("%s: %q denied as %s, want allow", c.Source, c.Command, got.Rule)
			}
		case "deny":
			if got == nil {
				t.Errorf("%s: %q allowed, want deny %s", c.Source, c.Command, c.Rule)
				continue
			}
			if got.Rule != c.Rule {
				t.Errorf("%s: %q denied as %s, want %s", c.Source, c.Command, got.Rule, c.Rule)
			}
		default:
			t.Errorf("%s: unknown verdict %q", c.Source, c.Verdict)
		}
	}
}

func TestFixturesStaySanitized(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "launch-guard.json"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, needle := range []string{"~/.orca", "/Users/", "/home/", "l19-", "gh19", "oy-tofu"} {
		if strings.Contains(text, needle) {
			t.Errorf("fixture still contains %q", needle)
		}
	}
}
