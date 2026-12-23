// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/scaffold"
)

// Every place YAML allows the header of a block scalar (see blockScalarParent).
// The scalar's text starts with a star, which outside a block would read as an
// alias. parent is the column of the node the content must be indented past.
// An anchor on the header line is a real anchor and is reported, whatever
// follows; those rows only check that it is.
func TestBlockScalarHeaderForms(t *testing.T) {
	for _, tc := range []struct {
		name, header string
		parent       int
		anchor       bool // the header line itself holds an anchor
	}{
		{"key", "run: |", 0, false},
		{"nested key", "      run: >", 6, false},
		{"quoted double key", `"run": |`, 0, false},
		{"quoted single key", `'run': >`, 0, false},
		{"key with spaces", "  Check the rules: |", 2, false},
		{"item", "    - |", 4, false},
		{"item, folded", "    - >", 4, false},
		{"item with a chomp mark", "    - |-", 4, false},
		{"item with keep", "    - |+", 4, false},
		{"item with an indent digit", "    - |2", 4, false},
		{"item with digit then mark", "    - >2-", 4, false},
		{"item with mark then digit", "    - |-2", 4, false},
		{"item with a comment", "    - | # note", 4, false},
		{"item with a tag", "    - !!str |", 4, false},
		{"item with a verbatim tag", "    - !<tag:yaml.org,2002:str> >-", 4, false},
		{"item with an anchor", "    - &a |", 4, true},
		{"item with a tag and an anchor", "    - !!str &a |", 4, true},
		{"item with an anchor and a tag", "    - &a !!str |", 4, true},
		{"item key", "    - run: |", 6, false},
		{"item key, folded with marks", "    - run: >-2 # note", 6, false},
		{"item key with a tag", "    - run: !!str |", 6, false},
		{"item key with an anchor", "    - run: &a |", 6, true},
		{"item before the key", "    - &a run: |", 6, true},
		{"item, tag before the key", "    - !!str run: |", 6, false},
		{"nested items", "  - - |", 4, false},
		{"item, then key", "  - - run: |", 6, false},
		{"explicit key", "  ? |", 2, false},
		{"explicit key in an item", "  - ? |", 4, false},
		{"explicit value", "  : |", 2, false},
		{"explicit value folded", "  : >-", 2, false},
		{"compact sequence under a key", "- |-", 0, false},
	} {
		for _, final := range []string{"\n", ""} {
			content := strings.Repeat(" ", tc.parent+2) + "*-linux"
			text := tc.header + "\n" + content + final
			if got := hasYAMLRedirect(text); got != tc.anchor {
				t.Errorf("%s (final newline %q): got %v, want %v\n%s", tc.name, final, got, tc.anchor, text)
			}
			if tc.anchor {
				continue
			}
			// The block ends at the parent's own indent: an alias there is real.
			after := text + "\n" + strings.Repeat(" ", tc.parent) + "*shared" + final
			if !hasYAMLRedirect(after) {
				t.Errorf("%s: an alias after the block must be found\n%s", tc.name, after)
			}
			// Blank lines and deeper lines stay inside the block.
			inside := tc.header + "\n\n" + content + "\n" + strings.Repeat(" ", tc.parent+4) + "*deeper" + final
			if hasYAMLRedirect(inside) {
				t.Errorf("%s: blank and deeper lines belong to the block\n%s", tc.name, inside)
			}
		}
	}

	// A document-level scalar runs to the next document marker.
	for _, tc := range []struct {
		name, text string
		want       bool
	}{
		{"document start", "--- |\n*-x*) a\n", false},
		{"document start folded", "--- >-\n*-x*) a\n", false},
		{"document start, then a new document", "--- |\n*-x\n--- \n*a\n", true},
		{"document start, then an end marker", "--- |\n*-x\n...\n*a\n", true},
	} {
		if got := hasYAMLRedirect(tc.text); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Things that look like a header and are not one stay plain YAML, so the star
// line after them is read as the alias it is.
func TestNotABlockScalarHeader(t *testing.T) {
	for _, header := range []string{
		"run: |x",       // text after the indicator
		"run: |#x",      // a comment must be separated by a space
		"run: echo a |", // a pipe ending a plain scalar
		"run: [|]",      // flow collection
		`run: "|"`,      // quoted
		"run: |2+x",     // junk after the marks
		"run: |33",      // two digits
		"- echo a >",    // plain item ending in an angle bracket
		"run: a: |",     // not a mapping value
	} {
		text := header + "\n    *-x*) a\n"
		if !hasYAMLRedirect(text) {
			t.Errorf("%q must not open a block scalar", header)
		}
	}
}

// Anchors, aliases and merge keys are still found around real scripts.
func TestYAMLRedirectStillFound(t *testing.T) {
	const script = "      - name: Build\n        run: |\n          case \"$help\" in\n            *-counts*) counts=(--counts x) ;;\n          esac\n"
	for _, tc := range []struct {
		name, text string
		want       bool
	}{
		{"script alone", script, false},
		{"anchor after the script", script + "    needs: &n gate\n", true},
		{"alias after the script", script + "        env: *shared\n", true},
		{"merge key after the script", script + "    <<: *base\n", true},
		{"anchor on a key above", "    steps: &s\n      - run: |\n          x\n", true},
		{"anchor before the script", "  image: &img\n    run: |\n      x\n", true},
		{"alias at the key's indent ends the block", "        run: |\n          x\n        env: *e\n", true},
		{"star line outside a block", "*-counts*) x\n", true},
		{"windows line endings", "run: |\r\n  *-x*) a\r\nenv: *e\r\n", true},
		{"windows line endings, no alias", "run: |\r\n  *-x*) a\r\n", false},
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

// The gate workflow that throcken init --gate-only writes gets past the alias test and
// the check does not fail once the repo has a gate entry. Before the block scalar fix its shell case pattern
// read as a YAML alias and failed every such repo.
func TestScaffoldedGateWorkflowIsNotAnAlias(t *testing.T) {
	root := scaffoldedGateRepo(t)
	wf, err := os.ReadFile(filepath.Join(root, ".github/workflows/throcken-gate.yml"))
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
	write(t, root, ".github/workflows/throcken-gate.yml", anchored)
	got = gateStatus(t, root, false, DefaultConfig())
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "YAML anchors or aliases") {
		t.Fatalf("a real anchor must still fail: %+v", got)
	}
}
