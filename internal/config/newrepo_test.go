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
