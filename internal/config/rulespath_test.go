// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

func TestParseRulesFiles(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     RulesFiles
		err      string
	}{
		{"absent", "version: 1\n", RulesFiles{}, ""},
		{"extra only", "rules:\n  extra: a.json\n", RulesFiles{}, ""},
		{"both", "rules:\n  path: config/rules.json\n  template: ./config/t.json\n", RulesFiles{"config/rules.json", "config/t.json"}, ""},
		{"empty", "rules:\n  path: \n", RulesFiles{}, "no value"},
		{"absolute", "rules:\n  path: /etc/r.json\n", RulesFiles{}, "inside the repository"},
		{"parent", "rules:\n  template: ../t.json\n", RulesFiles{}, "inside the repository"},
		{"dot", "rules:\n  path: .\n", RulesFiles{}, "inside the repository"},
		{"drive", "rules:\n  path: C:r.json\n", RulesFiles{}, "inside the repository"},
		{"mapping", "rules:\n  path:\n    a: b\n", RulesFiles{}, "scalar"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseRulesFiles([]byte(tc.in))
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("want error %q, got %v", tc.err, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v want %+v", got, err, tc.want)
			}
		})
	}
}
