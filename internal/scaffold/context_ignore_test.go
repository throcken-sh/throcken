// SPDX-License-Identifier: Apache-2.0

package scaffold

import (
	"strings"
	"testing"
)

// T-021 test 12: init --force rewrites a pre-T-021 ignore block so that it
// lists the handoff folder and the usage ledger.
func TestInitForceIgnoresHandoffsAndUsage(t *testing.T) {
	dir := t.TempDir()
	o, _ := opts(dir, "none")
	mustInit(t, o)
	put(t, dir, ".gitignore", "node_modules/\n# --- throcken:start ---\n"+
		".throcken/control/local.yaml\n.throcken/control/run.sock\n.throcken/worktrees/\n.claude/agents/throcken-*.md\n"+
		"# --- throcken:end ---\n")
	o.Force = true
	mustInit(t, o)
	got := get(t, dir, ".gitignore")
	if got != "node_modules/\n"+wantGitignore {
		t.Fatalf(".gitignore = %q; want %q", got, "node_modules/\n"+wantGitignore)
	}
	for _, line := range []string{".throcken/control/handoffs/\n", ".throcken/control/usage.jsonl\n"} {
		if !strings.Contains(got, line) {
			t.Errorf(".gitignore lacks %q", line)
		}
	}
}
