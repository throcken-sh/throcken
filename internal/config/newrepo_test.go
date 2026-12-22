// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"strings"
	"testing"
)

func TestNewrepoDefault(t *testing.T) {
	c := mustParse(t, "version: 1\n")
	if !c.Newrepo.Enforce || !c.Newrepo.Gate.Enabled {
		t.Fatalf("defaults = %+v", c.Newrepo)
	}
	if c.Newrepo.Gate.Deploys != nil {
		t.Fatal("deploys should be unset")
	}
}

func TestNewrepoGateMapping(t *testing.T) {
	src := `version: 1
newrepo:
  enforce: false
  gate:
    enabled: true
    entry: "npm:gate:evidence, ci/gate.sh"
    jobs:
      release.yml: "gate-local, gate-email, gate-drift"
    deploy_jobs:
      release.yml: release
    exempt:
      preview-dev.yml:
        publish-preview: "dev image only"
    deploys: false
    no_deploy_reason: "Vercel deploys main"
    merge_gate: "gate.yml:gate"
    release_evidence: external
`
	c := mustParse(t, src)
	g := c.Newrepo.Gate
	if c.Newrepo.Enforce {
		t.Fatal("enforce false not read")
	}
	if strings.Join(g.Entry, ",") != "npm:gate:evidence,ci/gate.sh" {
		t.Fatalf("entry = %v", g.Entry)
	}
	if strings.Join(g.Jobs["release.yml"], ",") != "gate-local,gate-email,gate-drift" {
		t.Fatalf("jobs = %v", g.Jobs)
	}
	if strings.Join(g.DeployJobs["release.yml"], ",") != "release" {
		t.Fatalf("deploy_jobs = %v", g.DeployJobs)
	}
	if g.Exempt["preview-dev.yml:publish-preview"] != "dev image only" {
		t.Fatalf("exempt = %v", g.Exempt)
	}
	if g.Deploys == nil || *g.Deploys {
		t.Fatal("deploys false not read")
	}
	if g.NoDeployReason != "Vercel deploys main" || g.MergeGate != "gate.yml:gate" || g.ReleaseEvidence != "external" {
		t.Fatalf("gate = %+v", g)
	}
}

func TestNewrepoInvalid(t *testing.T) {
	bad := []struct{ name, src, want string }{
		{"not a mapping", "version: 1\nnewrepo: true\n", "newrepo"},
		{"unknown key", "version: 1\nnewrepo:\n  extra: 1\n", "newrepo.extra"},
		{"unknown gate key", "version: 1\nnewrepo:\n  gate:\n    foo: 1\n", "newrepo.gate.foo"},
		{"quoted bool", "version: 1\nnewrepo:\n  enforce: \"false\"\n", "newrepo.enforce"},
		{"jobs not mapping", "version: 1\nnewrepo:\n  gate:\n    jobs: release.yml\n", "newrepo.gate.jobs"},
		{"empty jobs", "version: 1\nnewrepo:\n  gate:\n    jobs:\n      release.yml: \"\"\n", "newrepo.gate.jobs.release.yml"},
		{"exempt scalar", "version: 1\nnewrepo:\n  gate:\n    exempt:\n      dev.yml: reason\n", "newrepo.gate.exempt.dev.yml"},
		{"bad merge gate", "version: 1\nnewrepo:\n  gate:\n    merge_gate: gate.yml\n", "merge_gate"},
		{"bad evidence", "version: 1\nnewrepo:\n  gate:\n    release_evidence: local\n", "release_evidence"},
		{"bad workflow name", "version: 1\nnewrepo:\n  gate:\n    jobs:\n      release: gate\n", "newrepo.gate.jobs"},
		{"drift not mapping", "version: 1\nnewrepo:\n  drift: true\n", "newrepo.drift"},
		{"unknown drift key", "version: 1\nnewrepo:\n  drift:\n    foo: 1\n", "newrepo.drift.foo"},
		{"quoted drift enabled", "version: 1\nnewrepo:\n  drift:\n    enabled: \"no\"\n", "newrepo.drift.enabled"},
		{"absolute drift script", "version: 1\nnewrepo:\n  drift:\n    scripts: /tmp/drift.sh\n", "newrepo.drift.scripts"},
		{"parent drift script", "version: 1\nnewrepo:\n  drift:\n    scripts: ../drift.sh\n", "newrepo.drift.scripts"},
		{"history not mapping", "version: 1\nnewrepo:\n  history: true\n", "newrepo.history"},
		{"unknown history key", "version: 1\nnewrepo:\n  history:\n    foo: 1\n", "newrepo.history.foo"},
		{"quoted history enabled", "version: 1\nnewrepo:\n  history:\n    enabled: \"no\"\n", "newrepo.history.enabled"},
		{"absolute web spec", "version: 1\nnewrepo:\n  history:\n    web_specs: /tmp/h.spec.ts\n", "newrepo.history.web_specs"},
		{"parent web spec", "version: 1\nnewrepo:\n  history:\n    web_specs: \"e2e/h.spec.ts, ../h.spec.ts\"\n", "newrepo.history.web_specs"},
		{"ios not mapping", "version: 1\nnewrepo:\n  history:\n    ios: x\n", "newrepo.history.ios"},
		{"unknown ios key", "version: 1\nnewrepo:\n  history:\n    ios:\n      script: a\n", "newrepo.history.ios.script"},
		{"android driver mapping", "version: 1\nnewrepo:\n  history:\n    android:\n      driver:\n        a: b\n", "newrepo.history.android.driver"},
		{"absolute ios driver", "version: 1\nnewrepo:\n  history:\n    ios:\n      driver: /tmp/h.sh\n", "newrepo.history.ios.driver"},
		{"parent android trace", "version: 1\nnewrepo:\n  history:\n    android:\n      trace: ../t.json\n", "newrepo.history.android.trace"},
		{"keyboard not mapping", "version: 1\nnewrepo:\n  keyboard_done: true\n", "newrepo.keyboard_done"},
		{"unknown keyboard key", "version: 1\nnewrepo:\n  keyboard_done:\n    foo: 1\n", "newrepo.keyboard_done.foo"},
		{"quoted keyboard enabled", "version: 1\nnewrepo:\n  keyboard_done:\n    enabled: \"no\"\n", "newrepo.keyboard_done.enabled"},
		{"platforms mapping", "version: 1\nnewrepo:\n  keyboard_done:\n    platforms:\n      a: b\n", "newrepo.keyboard_done.platforms"},
		{"unknown platform", "version: 1\nnewrepo:\n  keyboard_done:\n    platforms: web, tv\n", "newrepo.keyboard_done.platforms"},
		{"empty platform entry", "version: 1\nnewrepo:\n  keyboard_done:\n    platforms: \"web,,ios\"\n", "newrepo.keyboard_done.platforms"},
		{"capitalized platform", "version: 1\nnewrepo:\n  keyboard_done:\n    platforms: Web\n", "newrepo.keyboard_done.platforms"},
		{"absolute entry", "version: 1\nnewrepo:\n  gate:\n    entry: /tmp/gate.sh\n", "newrepo.gate.entry"},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(c.src))
			if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want %q", err, c.want)
			}
		})
	}
}

func TestNewrepoDriftDefaultAndMapping(t *testing.T) {
	c := mustParse(t, "version: 1\n")
	if !c.Newrepo.Drift.Enabled || len(c.Newrepo.Drift.Scripts) != 0 {
		t.Fatalf("defaults = %+v", c.Newrepo.Drift)
	}
	c = mustParse(t, "version: 1\nnewrepo:\n  drift:\n    enabled: false\n    scripts: \"scripts/gate/auth-drift.ts, tools/drift.sh\"\n")
	d := c.Newrepo.Drift
	if d.Enabled || len(d.Scripts) != 2 || d.Scripts[0] != "scripts/gate/auth-drift.ts" || d.Scripts[1] != "tools/drift.sh" {
		t.Fatalf("drift = %+v", d)
	}
	if !c.Newrepo.Gate.Enabled || !c.Newrepo.Enforce {
		t.Fatalf("other defaults lost: %+v", c.Newrepo)
	}
}

func TestNewrepoKeyboardDefaultAndMapping(t *testing.T) {
	c := mustParse(t, "version: 1\n")
	if k := c.Newrepo.Keyboard; !k.Enabled || len(k.Platforms) != 0 {
		t.Fatalf("defaults = %+v", k)
	}
	c = mustParse(t, "version: 1\nnewrepo:\n  keyboard_done:\n    enabled: false\n    platforms: \"web, android\"\n")
	k := c.Newrepo.Keyboard
	if k.Enabled || strings.Join(k.Platforms, ",") != "web,android" {
		t.Fatalf("keyboard = %+v", k)
	}
	if !c.Newrepo.Gate.Enabled || !c.Newrepo.Drift.Enabled || !c.Newrepo.History.Enabled || !c.Newrepo.Enforce {
		t.Fatalf("other defaults lost: %+v", c.Newrepo)
	}
}

func TestNewrepoHistoryDefaultAndMapping(t *testing.T) {
	c := mustParse(t, "version: 1\n")
	if h := c.Newrepo.History; !h.Enabled || len(h.WebSpecs) != 0 || h.IOS != (NewrepoNativeHistory{}) || h.Android != (NewrepoNativeHistory{}) {
		t.Fatalf("defaults = %+v", h)
	}
	src := `version: 1
newrepo:
  history:
    enabled: false
    web_specs: "e2e/a.spec.ts, e2e/b.spec.ts"
    ios:
      driver: ios/gate/history.sh
      trace: ios/gate/trace.json
    android:
      driver: android/gate/history.sh
`
	c = mustParse(t, src)
	h := c.Newrepo.History
	if h.Enabled || strings.Join(h.WebSpecs, ",") != "e2e/a.spec.ts,e2e/b.spec.ts" {
		t.Fatalf("history = %+v", h)
	}
	if h.IOS != (NewrepoNativeHistory{Driver: "ios/gate/history.sh", Trace: "ios/gate/trace.json"}) {
		t.Fatalf("ios = %+v", h.IOS)
	}
	if h.Android != (NewrepoNativeHistory{Driver: "android/gate/history.sh"}) {
		t.Fatalf("android = %+v", h.Android)
	}
	if !c.Newrepo.Gate.Enabled || !c.Newrepo.Drift.Enabled || !c.Newrepo.Enforce {
		t.Fatalf("other defaults lost: %+v", c.Newrepo)
	}
}

func TestNewrepoDesktopAndExclude(t *testing.T) {
	c := mustParse(t, "version: 1\nnewrepo:\n  desktop: true\n  exclude: \"prototypes, ./notes/\"\n")
	if c.Newrepo.Desktop == nil || !*c.Newrepo.Desktop {
		t.Fatalf("desktop = %v", c.Newrepo.Desktop)
	}
	if got := strings.Join(c.Newrepo.Exclude, "|"); got != "prototypes|notes" {
		t.Fatalf("exclude = %q", got)
	}
	if c := mustParse(t, "version: 1\n"); c.Newrepo.Desktop != nil || len(c.Newrepo.Exclude) != 0 {
		t.Fatalf("defaults = %+v", c.Newrepo)
	}
	for _, bad := range []string{"newrepo:\n  desktop: yes\n", "newrepo:\n  exclude: ../x\n", "newrepo:\n  exclude: /abs\n"} {
		if _, err := Parse([]byte("version: 1\n" + bad)); err == nil {
			t.Fatalf("%q must be refused", bad)
		}
	}
}
