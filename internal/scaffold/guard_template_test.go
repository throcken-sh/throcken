// SPDX-License-Identifier: Apache-2.0

package scaffold

import (
	"strings"
	"testing"
)

// T-033: the guard writes no file in the repo, and the gate workflow keeps
// read-only permissions.
func TestGuardTemplateWritesNothing(t *testing.T) {
	dir := t.TempDir()
	o, _ := opts(dir, "claude-code")
	mustInit(t, o)
	guard := get(t, dir, ".throcken/control/roles/guard.md")
	for _, s := range []string{".throcken/hive/reviews/", ".throcken/hive/media/"} {
		if strings.Contains(guard, s) {
			t.Errorf("guard.md contains %q", s)
		}
	}
	if !strings.Contains(guard, "final message") {
		t.Error("guard.md does not name the final message as the review")
	}
	roster := get(t, dir, ".throcken/control/roster.json")
	i := strings.Index(roster, `"id": "guard"`)
	if i < 0 || !strings.Contains(roster[i:], `"owns": []`) {
		t.Error(`roster guard entry lacks "owns": []`)
	}
	for rel, content := range snapshot(t, dir) {
		if strings.Contains(content, "hive/reviews/T-<id>.md") && strings.Contains(rel, ".throcken/control/") {
			t.Errorf("%s names a review file path", rel)
		}
	}
}

func TestGateTemplateBaseBuilt(t *testing.T) {
	dir := t.TempDir()
	o, _ := opts(dir, "claude-code")
	mustInit(t, o)
	gate := get(t, dir, ".github/workflows/throcken-gate.yml")
	if !strings.HasPrefix(gate[strings.Index(gate, "\npermissions:"):], "\npermissions:\n  contents: read\n\njobs:") {
		t.Error("workflow-level permissions are not contents: read only")
	}
	verify := strings.Index(gate, "  verify-leases-and-tiers:")
	receipt := strings.Index(gate, "  gate-receipt:")
	if receipt < verify {
		t.Fatal("gate-receipt job is missing or before the verify job")
	}
	if strings.Contains(gate[:receipt], ": write") || strings.Count(gate, ": write") != 1 {
		t.Error("only the gate-receipt job may hold a write permission")
	}
	if !strings.Contains(gate[verify:receipt], "    permissions:\n      contents: read\n") {
		t.Error("verify job lacks job-level contents: read")
	}
	// Only the --counts flag probe may swallow an exit (help text capture).
	probe := `help=$("$RUNNER_TEMP/throcken-gate/throcken" gate verify --help 2>&1 || true)`
	if strings.Contains(strings.ReplaceAll(gate, probe, ""), "|| true") {
		t.Error("claim fetch swallows its exit")
	}
	for _, s := range []string{
		`gate verify --base "$BASE_SHA" --head "$HEAD_SHA"`,
		`$BASE_SHA:cmd/throcken/gate.go`,
		"id: src",
		"        env:\n          BASE_SHA: ${{ github.event.pull_request.base.sha }}\n        run: |\n          if ! git cat-file",
	} {
		if !strings.Contains(gate, s) {
			t.Errorf("gate lacks %q", s)
		}
	}
	if n := strings.Count(gate, "if: steps.src.outputs.present == 'true'"); n != 2 {
		t.Errorf("present guard on %d steps, want 2 (setup-go, gate)", n)
	}
	for _, s := range []string{"gate decisions", "pull_request_target", "github.event.pull_request.head.ref"} {
		if strings.Contains(gate, s) {
			t.Errorf("gate contains %q", s)
		}
	}
}
