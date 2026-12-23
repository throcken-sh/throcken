// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/waggle-sh/waggle/internal/scaffold"
)

// The text inside a block scalar is data. A shell case pattern that starts
// with * is not an alias, and a real anchor is still found whatever comes
// before or after the block.
func TestYAMLRedirectSkipsBlockScalars(t *testing.T) {
	const script = "      - name: Build\n        run: |\n          case \"$help\" in\n            *-counts*) counts=(--counts x) ;;\n          esac\n"
	for _, tc := range []struct {
		name, text string
		want       bool
	}{
		{"case pattern in a literal block", script, false},
		{"case pattern in a sequence item block", "      - run: |\n          *-x*) echo\n", false},
		{"folded block with a star line", "    if: >-\n      *x* ||\n      y\n", false},
		{"keep and indent indicators", "        run: |2+\n            *-x*) echo\n", false},
		{"block with a comment after the indicator", "        run: | # note\n          *-x*) echo\n", false},
		{"blank lines inside a block", "        run: |\n          a\n\n          *-x*) b\n", false},
		{"anchor after the block ends", script + "    needs: &n gate\n", true},
		{"alias after the block ends", script + "        env: *shared\n", true},
		{"merge key after the block ends", script + "    <<: *base\n", true},
		{"anchor on a block's own key", "    steps: &s\n      - run: |\n          x\n", true},
		{"anchor before the block", "  image: &img\n    run: |\n      x\n", true},
		{"alias at the key's own indent ends the block", "        run: |\n          x\n        env: *e\n", true},
		{"star line that is not in a block", "*-counts*) x\n", true},
		{"plain text ending in a pipe is not a block", "        run: echo a |\n*bad\n", true},
	} {
		if got := hasYAMLRedirect(tc.text); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func scaffoldedGateRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	err := scaffold.InitRepo(scaffold.InitOptions{
		TargetDir: root, Profile: "cli", Delivery: "installed", Forge: "github",
		CombMode: "direct", Runtime: "claude-code", GateOnly: true, Out: &strings.Builder{},
		BuildInfo: func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: strings.Repeat("a", 40)}, {Key: "vcs.modified", Value: "false"},
			}}, true
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// The gate workflow that waggle init --gate-only writes gets past the alias test and
// the check does not fail once the repo has a gate entry. Before the block scalar fix its shell case pattern
// read as a YAML alias and failed every such repo.
func TestScaffoldedGateWorkflowIsNotAnAlias(t *testing.T) {
	root := scaffoldedGateRepo(t)
	wf, err := os.ReadFile(filepath.Join(root, ".github/workflows/waggle-gate.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wf), "*-counts*)") {
		t.Fatal("the scaffolded workflow no longer has the case pattern this test is about")
	}
	if hasYAMLRedirect(string(wf)) {
		t.Fatal("the scaffolded gate workflow reads as having a YAML alias")
	}
	write(t, root, "scripts/gate/run.sh", "#!/bin/sh\nexit 0\n")
	got := gateStatus(t, root, false, DefaultConfig())
	if got.Status != "UNKNOWN" || !strings.Contains(got.Detail, "no deploy job detected") {
		t.Fatalf("a repo with a gate entry and the scaffolded workflow must reach the deploy check: %+v", got)
	}
	if Failed(Run(root, false, DefaultConfig()), false, true) {
		t.Fatal("the new-repo check fails a repo whose only problem was the case pattern")
	}

	// Without an entry the check still fails, for that reason alone.
	if err := os.Remove(filepath.Join(root, "scripts/gate/run.sh")); err != nil {
		t.Fatal(err)
	}
	got = gateStatus(t, root, false, DefaultConfig())
	if got.Status != "FAIL" || strings.Contains(got.Detail, "YAML") {
		t.Fatalf("no gate entry: %+v", got)
	}

	// A real anchor in the same workflow still fails.
	write(t, root, "scripts/gate/run.sh", "#!/bin/sh\nexit 0\n")
	anchored := strings.Replace(string(wf), "    runs-on: ubuntu-latest\n", "    runs-on: &runner ubuntu-latest\n", 1)
	if anchored == string(wf) {
		t.Fatal("no runs-on line to anchor")
	}
	write(t, root, ".github/workflows/waggle-gate.yml", anchored)
	got = gateStatus(t, root, false, DefaultConfig())
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "YAML anchors or aliases") {
		t.Fatalf("a real anchor must still fail: %+v", got)
	}
}
