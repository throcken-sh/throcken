// SPDX-License-Identifier: Apache-2.0

package scaffold

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/layout"
)

// T-080: GateMode is seeded into the full and the gate-only config; empty
// means guard (D-382), and an unknown mode is refused before any write.
func TestInitGateMode(t *testing.T) {
	for _, gateOnly := range []bool{false, true} {
		for in, want := range map[string]string{"": "guard", "guard": "guard", "open": "open", "hold": "hold"} {
			dir := t.TempDir()
			o, _ := opts(dir, "none")
			o.GateOnly, o.GateMode = gateOnly, in
			mustInit(t, o)
			b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(layout.Config)))
			if err != nil {
				t.Fatal(err)
			}
			c, err := config.Parse(b)
			if err != nil {
				t.Fatalf("gateOnly=%v mode %q: parse: %v", gateOnly, in, err)
			}
			if c.Gate.Mode != want {
				t.Errorf("gateOnly=%v mode %q: gate.mode %q, want %q", gateOnly, in, c.Gate.Mode, want)
			}
		}
		dir := t.TempDir()
		before := snapshot(t, dir)
		o, _ := opts(dir, "none")
		o.GateOnly, o.GateMode = gateOnly, "watch"
		if err := InitRepo(o); err == nil {
			t.Errorf("gateOnly=%v: mode watch accepted", gateOnly)
		}
		if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
			t.Errorf("gateOnly=%v: files changed on a refused mode: %v", gateOnly, after)
		}
	}
}

func TestSeededMode(t *testing.T) {
	if seededMode("") != config.GateModeGuard || seededMode("open") != "open" {
		t.Fatal("seededMode")
	}
}

// throcken upgrade never rewrites a seeded gate.mode, and a full hive whose
// config has no gate: block gets the existing missing-key note.
func TestUpgradeKeepsGateMode(t *testing.T) {
	dir := hive(t, "none", fixedBuild, nil)
	cfg := get(t, dir, layout.Config)
	open := strings.Replace(cfg, "  mode: guard\n", "  mode: open\n", 1)
	if open == cfg {
		t.Fatal("seeded config has no mode: guard line")
	}
	put(t, dir, layout.Config, open)
	commitAll(t, dir, "open mode")
	o, _ := upgradeOpts(dir, "none", fixedBuild, false)
	out := upgrade(t, o)
	if got := get(t, dir, layout.Config); got != open || strings.Contains(out, "[note]") {
		t.Errorf("config changed or noted:\n%s\n%s", got, out)
	}

	dir = hive(t, "none", fixedBuild, nil)
	cfg = get(t, dir, layout.Config)
	i := strings.Index(cfg, "\ngate:\n")
	if i < 0 {
		t.Fatal("seeded config has no gate: block")
	}
	put(t, dir, layout.Config, cfg[:i+1])
	commitAll(t, dir, "drop gate")
	o, _ = upgradeOpts(dir, "none", fixedBuild, false)
	out = upgrade(t, o)
	wantLines(t, out, `[note]    `+layout.Config+` lacks top-level key "gate"`)
}
