// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/claims"
)

func govParse(t *testing.T, block string) (*Config, error) {
	t.Helper()
	return Parse([]byte("version: 1\ngovernance:\n" + block))
}

func wantGovErr(t *testing.T, block string, subs ...string) {
	t.Helper()
	_, err := govParse(t, block)
	if err == nil {
		t.Fatalf("%q: want error", block)
	}
	if !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("%q: not ErrInvalidConfig: %v", block, err)
	}
	for _, s := range subs {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("%q: error %q lacks %q", block, err, s)
		}
	}
}

func TestG1Mode(t *testing.T) {
	wantGovErr(t, "  mode: quorum\n", "frozen", "governance.mode", "line 3")
	wantGovErr(t, "  mode: Owners\n", "unknown mode", "governance.mode", "line 3")
	wantGovErr(t, "  mode: x\n", "unknown mode", "governance.mode")
	c, err := govParse(t, "  mode: owners\n")
	if err != nil || c.Governance.Mode != "owners" {
		t.Fatalf("mode owners: %+v %v", c, err)
	}
	c, err = Parse([]byte("version: 1\n"))
	if err != nil || !reflect.DeepEqual(c.Governance, GovernanceConfig{}) {
		t.Fatalf("absent block: %+v %v", c, err)
	}
}

func TestG2Empty(t *testing.T) {
	wantGovErr(t, "  owners: \"\"\n", "governance.owners", "line 3")
	wantGovErr(t, "  steering_paths: \"\"\n", "governance.steering_paths", "line 3")
	wantGovErr(t, "  owners:\n  mode: owners\n", "governance.owners", "line 3")
	c, err := govParse(t, "  mode: owners\n")
	if err != nil || c.Governance.Owners != nil || c.Governance.SteeringPaths != nil {
		t.Fatalf("absent keys: %+v %v", c, err)
	}
}

func TestG3Outside(t *testing.T) {
	for _, v := range []string{"../x", "/etc/passwd", "a/../../b", `a\\b`, "./"} {
		wantGovErr(t, "  steering_paths: "+v+"\n", "governance.steering_paths", "entries must")
	}
}

func TestG4Glob(t *testing.T) {
	for _, v := range []string{"docs/*", "a?", "[ab]"} {
		wantGovErr(t, "  steering_paths: \""+v+"\"\n", "wildcards are not supported")
	}
	c, err := govParse(t, "  steering_paths: \"docs/\"\n")
	if err != nil || !reflect.DeepEqual(c.Governance.SteeringPaths, []string{"docs/"}) {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestG5Duplicates(t *testing.T) {
	wantGovErr(t, "  owners: alice, Alice\n", "duplicate")
	wantGovErr(t, "  steering_paths: a, a\n", "duplicate")
	c, err := govParse(t, "  reprioritizers:\n    ui: carol\n    api: carol\n  areas:\n    ui: label:ui\n    api: label:api\n")
	if err != nil || len(c.Governance.Reprioritizers) != 2 {
		t.Fatalf("same login in two areas: %+v %v", c, err)
	}
}

func TestG6Login(t *testing.T) {
	wantGovErr(t, "  owners: \"@alice\"\n", "logins")
	wantGovErr(t, "  owners: -a\n", "logins")
	wantGovErr(t, "  owners: "+strings.Repeat("a", 40)+"\n", "logins")
	var many []string
	for i := 0; i < 33; i++ {
		many = append(many, "u"+strings.Repeat("x", i))
	}
	wantGovErr(t, "  owners: "+strings.Join(many, ", ")+"\n", "at most 32")
}

func TestG7Areas(t *testing.T) {
	wantGovErr(t, "  reprioritizers:\n    ui: carol\n", "governance.reprioritizers.ui", "no governance.areas")
	wantGovErr(t, "  areas:\n    ui: team:x\n", "governance.areas.ui")
	wantGovErr(t, "  areas:\n    ui: path:../x\n", "governance.areas.ui")
	wantGovErr(t, "  areas: x\n", "must be a mapping")
	c, err := govParse(t, "  areas:\n    ui: label:ui\n    core: path:internal/claims/\n")
	if err != nil || c.Governance.Areas["ui"] != "label:ui" || c.Governance.Areas["core"] != "path:internal/claims/" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestG7SteeringCap(t *testing.T) {
	paths := func(n int) string {
		var p []string
		for i := 0; i < n; i++ {
			p = append(p, "d"+strings.Repeat("x", i)+"/")
		}
		return "  steering_paths: " + strings.Join(p, ", ") + "\n"
	}
	c, err := govParse(t, paths(64))
	if err != nil || len(c.Governance.SteeringPaths) != 64 {
		t.Fatalf("64 entries: %v", err)
	}
	wantGovErr(t, paths(65), "governance.steering_paths", "at most 64")
}

func TestG7AreaValues(t *testing.T) {
	wantGovErr(t, "  areas:\n    ui: \"label:a,b\"\n", "governance.areas.ui")
	wantGovErr(t, "  areas:\n    ui: \"label:\"\n", "governance.areas.ui")
	wantGovErr(t, "  areas:\n    ui: \"path:\"\n", "governance.areas.ui")
	wantGovErr(t, "  areas:\n    ui: \"team:x\"\n", "governance.areas.ui")
	wantGovErr(t, "  areas:\n    ui: \"Label:x\"\n", "governance.areas.ui")
}

func TestG5DuplicateLeadInArea(t *testing.T) {
	wantGovErr(t, "  reprioritizers:\n    ui: carol, Carol\n  areas:\n    ui: label:ui\n", "governance.reprioritizers.ui", "duplicate")
}

func TestUnknownGovernanceKey(t *testing.T) {
	wantGovErr(t, "  admins: alice\n", "governance.admins", "unknown key")
}

const govBlock = "governance:\n  owners: alice, bob\n  reprioritizers:\n    ui: carol\n  areas:\n    ui: label:ui\n  steering_paths: VISION.md\n"

func govWrite(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestG8Layout(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	govWrite(t, a, "throcken.yml", "version: 1\n"+govBlock)
	govWrite(t, b, ".throcken/control/config.yaml", "version: 1\n"+govBlock)
	if f, l, err := FindFile(a); err != nil || f != "throcken.yml" || l != "claims-only" {
		t.Fatalf("claims-only: %q %q %v", f, l, err)
	}
	if f, l, err := FindFile(b); err != nil || f != ".throcken/control/config.yaml" || l != "hive" {
		t.Fatalf("hive: %q %q %v", f, l, err)
	}
	ga, fa, err := LoadGovernance(a)
	if err != nil || fa != "throcken.yml" {
		t.Fatal(fa, err)
	}
	gb, fb, err := LoadGovernance(b)
	if err != nil || fb != ".throcken/control/config.yaml" {
		t.Fatal(fb, err)
	}
	if !reflect.DeepEqual(ga, gb) || !reflect.DeepEqual(ga.Owners, []string{"alice", "bob"}) {
		t.Fatalf("layouts differ: %+v %+v", ga, gb)
	}

	both := t.TempDir()
	govWrite(t, both, "throcken.yml", "version: 1\n")
	govWrite(t, both, ".throcken/control/config.yaml", "version: 1\n")
	_, _, err = FindFile(both)
	if !errors.Is(err, errBothConfigFiles) || !strings.Contains(err.Error(), "throcken.yml") || !strings.Contains(err.Error(), "config.yaml") {
		t.Fatalf("both: %v", err)
	}
	_, _, err = FindFile(t.TempDir())
	if !errors.Is(err, errNoConfigFile) || errors.Is(err, errBothConfigFiles) {
		t.Fatalf("neither: %v", err)
	}
	if _, _, err := LoadGovernance(t.TempDir()); err == nil {
		t.Fatal("LoadGovernance with no file must fail")
	}
	// version: 1 is required in throcken.yml (Q-T141-4).
	nv := t.TempDir()
	govWrite(t, nv, "throcken.yml", govBlock)
	if _, _, err := LoadGovernance(nv); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("missing version: %v", err)
	}
}

func TestSpec(t *testing.T) {
	c, err := govParse(t, "  owners: alice\n  reprioritizers:\n    ui: carol\n  areas:\n    ui: label:ui\n  steering_paths: a/\n")
	if err != nil {
		t.Fatal(err)
	}
	want := claims.GovernanceSpec{
		Owners:         []string{"alice"},
		Reprioritizers: map[string][]string{"ui": {"carol"}},
		Areas:          map[string]string{"ui": "label:ui"},
		SteeringPaths:  []string{"a/"},
	}
	got := c.Governance.Spec()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	got.Owners[0] = "x"
	if c.Governance.Owners[0] != "alice" {
		t.Fatal("Spec shares a slice")
	}
	if z := (GovernanceConfig{}).Spec(); z.Owners != nil || z.Reprioritizers != nil || z.Areas != nil || z.SteeringPaths != nil {
		t.Fatalf("zero spec: %+v", z)
	}
	g, err := claims.NewGovernance(want, nil, "throcken.yml")
	if err != nil || !g.IsOwner("ALICE") || !g.IsSteering("a/b") {
		t.Fatal(g, err)
	}
}
