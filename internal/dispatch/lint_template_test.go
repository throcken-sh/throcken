// SPDX-License-Identifier: Apache-2.0

//go:build unix

package dispatch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The launch lint reads the template that rules.template names, from the base
// revision. A configured template that is missing there stops the dispatch.
func TestRunLaunchLintConfiguredTemplate(t *testing.T) {
	const template = `{"hosts":["local"],"clauses":[{"id":"verify","rule":"checks","text":"Verify item {item}.","require":"Verify","kinds":["build"]}]}`
	const header = "Item 23. Repo repo. Worktree new-child. Host local. Kind build.\n\n"
	const brief = header + "Test the updated command.\n\nStanding rules:\n- Verify item 23.\n"
	const blocked = header + "Short"
	for _, tc := range []struct {
		name, brief, config string
		template            bool
		code                int
		want                string
	}{
		{"configured template is used", brief, "rules:\n  template: conf/launch-template.json\n", true, 0, ""},
		{"configured template lints", blocked, "rules:\n  template: conf/launch-template.json\n", true, ExitFailed, "clause-missing: verify"},
		{"configured template is missing", brief, "rules:\n  template: conf/launch-template.json\n", false, ExitEnv, "rules.template names conf/launch-template.json, which is missing at the base revision"},
		{"config without a template keeps the default", blocked, "", false, 0, ""},
		{"path escaping the repo", brief, "rules:\n  template: ../t.json\n", false, ExitEnv, "inside the repository"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, false, false)
			existing, err := os.ReadFile(filepath.Join(f.real, ".waggle/control/config.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			write(t, f.real, ".waggle/control/config.yaml", string(existing)+"\n"+tc.config)
			if tc.template {
				write(t, f.real, "conf/launch-template.json", template)
			}
			write(t, f.real, ".waggle/hive/tasks/T-023.md", tc.brief)
			f.git("add", "-A")
			f.git("commit", "-qm", "configure launch lint")
			_, err = f.run(okScenario)
			if ExitCode(err) != tc.code {
				t.Fatalf("wanted exit %d, got %v", tc.code, err)
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("missing %q in %v", tc.want, err)
			}
		})
	}
}
