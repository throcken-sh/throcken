// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"reflect"
	"strings"
	"testing"
)

func TestG9Defaults(t *testing.T) {
	for _, file := range []string{"throcken.yml", ".throcken/control/config.yaml"} {
		g, err := NewGovernance(GovernanceSpec{}, []string{"Root"}, file)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(g.Owners(), []string{"root"}) || !g.IsOwner("ROOT") {
			t.Fatalf("owners %v", g.Owners())
		}
		for _, p := range []string{"VISION.md", "ROADMAP.md", file} {
			if !g.IsSteering(p) {
				t.Errorf("%s: %s is not steering", file, p)
			}
		}
	}
	if _, err := NewGovernance(GovernanceSpec{}, nil, "throcken.yml"); err == nil {
		t.Error("no admins and no owners must fail")
	}
	if _, err := NewGovernance(GovernanceSpec{Owners: []string{}}, []string{"root"}, "throcken.yml"); err == nil {
		t.Error("empty owners must fail")
	}
	if _, err := NewGovernance(GovernanceSpec{SteeringPaths: []string{}}, []string{"root"}, "throcken.yml"); err == nil {
		t.Error("empty steering must fail")
	}
	if _, err := NewGovernance(GovernanceSpec{}, []string{"root"}, ""); err == nil {
		t.Error("no config file must fail")
	}
	if _, err := NewGovernance(GovernanceSpec{Reprioritizers: map[string][]string{"ui": {"c"}}}, []string{"root"}, "throcken.yml"); err == nil {
		t.Error("area without areas entry must fail")
	}
}

func TestG9EmptyLogins(t *testing.T) {
	cases := []struct {
		name   string
		spec   GovernanceSpec
		admins []string
		want   string
	}{
		{"empty owner", GovernanceSpec{Owners: []string{"alice", ""}}, []string{"root"}, "owners"},
		{"blank owner", GovernanceSpec{Owners: []string{"  "}}, []string{"root"}, "owners"},
		{"blank lead", GovernanceSpec{
			Reprioritizers: map[string][]string{"ui": {"carol", " "}},
			Areas:          map[string]string{"ui": "label:ui"},
		}, []string{"root"}, "reprioritizers"},
		{"empty admin with no owners", GovernanceSpec{}, []string{"root", ""}, "admins"},
	}
	for _, c := range cases {
		g, err := NewGovernance(c.spec, c.admins, "throcken.yml")
		if err == nil || g != nil {
			t.Errorf("%s: want error and nil Governance, got %v %v", c.name, g, err)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q does not name %q", c.name, err, c.want)
		}
	}
	g, err := NewGovernance(GovernanceSpec{}, []string{"root"}, "throcken.yml")
	if err != nil {
		t.Fatal(err)
	}
	if g.IsOwner("") || g.IsReprioritizer("", nil, nil) {
		t.Error("empty login must not be an owner or reprioritizer")
	}
}

func TestG10Steering(t *testing.T) {
	g, err := NewGovernance(GovernanceSpec{SteeringPaths: []string{"VISION.md", "docs/steering/"}}, []string{"root"}, "throcken.yml")
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{
		"VISION.md":            true,
		"vision.md":            true,
		"docs/steering/x.md":   true,
		"docs/steeringx":       false,
		"docs/steering":        false,
		"throcken.yml":         true, // omitted from the list, still steering
		"src/throcken.yml":     false,
		"ROADMAP.md":           false, // an explicit list replaces the defaults
		"sub/VISION.md":        false,
		"docs/steering/a/b.md": true,
	} {
		if got := g.IsSteering(p); got != want {
			t.Errorf("IsSteering(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestG11Reprioritizer(t *testing.T) {
	g, err := NewGovernance(GovernanceSpec{
		Owners:         []string{"alice"},
		Reprioritizers: map[string][]string{"ui": {"Carol"}, "core": {"dave"}, "ops": {"erin"}},
		Areas:          map[string]string{"ui": "label:UI", "core": "path:internal/claims/", "ops": "label:ops"},
	}, nil, "throcken.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, login string
		labels      []string
		paths       []string
		want        bool
	}{
		{"owner", "ALICE", nil, nil, true},
		{"label lead", "carol", []string{"ui"}, nil, true},
		{"path lead", "dave", nil, []string{"internal/claims/key.go"}, true},
		{"lead of another area", "carol", []string{"ops"}, []string{"internal/claims/key.go"}, false},
		{"path boundary", "dave", nil, []string{"internal/claimsx/a.go"}, false},
		{"stranger", "mallory", []string{"ui"}, []string{"internal/claims/key.go"}, false},
	} {
		if got := g.IsReprioritizer(c.login, c.labels, c.paths); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if g.IsOwner("carol") {
		t.Error("a lead is not an owner")
	}
}
