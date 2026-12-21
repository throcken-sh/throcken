// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"strings"
	"testing"
)

// Exact details from the Python gate check on the same sanitized fixtures.
func TestGateDetailsMatchPython(t *testing.T) {
	pass := repoDeploy(t, deployOK)
	got := gateStatus(t, pass, false, DefaultConfig())
	wantDetail(t, got, "PASS", "gate entry present, 1 deploy job(s) need a gate job")

	got = gateStatus(t, repoDeploy(t, strings.Replace(deployOK, "    needs: gate\n", "", 1)), false, DefaultConfig())
	wantDetail(t, got, "FAIL", "deploy.yml: job image deploys but does not need a job that calls ./.github/workflows/gate.yml")

	got = gateStatus(t, repoDeploy(t, strings.Replace(deployOK, "    needs: gate\n", "    needs: gate\n    if: always()\n", 1)), false, DefaultConfig())
	wantDetail(t, got, "FAIL", "deploy.yml: the if on image (always()) can run after a failed or skipped gate")

	got = gateStatus(t, repoDeploy(t, strings.Replace(deployOK, "    needs: gate\n", "    needs: gate\n    if: >-\n      github.ref == 'refs/heads/main' ||\n      always()\n", 1)), false, DefaultConfig())
	wantDetail(t, got, "FAIL", "deploy.yml: the if on image (github.ref == 'refs/heads/main' || always()) can run after a failed or skipped gate")

	got = gateStatus(t, repoDeploy(t, deployOK+"      - name: push again\n        if: ${{ always() }}\n        run: podman push img2\n"), false, DefaultConfig())
	wantDetail(t, got, "FAIL", "deploy.yml: a deploy step in image runs under `${{ always() }}`, past a failed earlier step")

	got = gateStatus(t, repoDeploy(t, strings.Replace(deployOK, "  image:", "  image: &img", 1)), false, DefaultConfig())
	wantDetail(t, got, "FAIL", "deploy.yml: YAML anchors or aliases are not supported, so deploy jobs cannot be checked")

	root := t.TempDir()
	write(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	write(t, root, ".github/workflows/gate.yml", gateYML)
	got = gateStatus(t, root, false, DefaultConfig())
	wantDetail(t, got, "UNKNOWN", "no deploy job detected, so what the gate protects is unknown. Declare gate.deploys false with a reason if the repo does not deploy from Actions")

	no := false
	cfg := DefaultConfig()
	cfg.Gate.Deploys = &no
	cfg.Gate.NoDeployReason = "Vercel deploys main after the merge gate"
	cfg.Gate.MergeGate = "gate.yml:gate"
	got = gateStatus(t, root, false, cfg)
	wantDetail(t, got, "PASS", "gate entry present, declared no deploys: Vercel deploys main after the merge gate")

	cfg = DefaultConfig()
	cfg.Gate.Deploys = &no
	got = gateStatus(t, root, false, cfg)
	wantDetail(t, got, "FAIL", "gate.deploys is false but no_deploy_reason is empty")

	got = gateStatus(t, t.TempDir(), false, DefaultConfig())
	wantDetail(t, got, "FAIL", "no gate entry: add scripts/gate/run.* or an npm `gate` script (or map it in the config); no .github/workflows: nothing runs the gate before a deploy")

	wf := "name: release\non: push\njobs:\n  gate-local:\n    runs-on: x\n    steps:\n      - run: a\n" +
		"  gate-email:\n    runs-on: x\n    steps:\n      - run: b\n  gate-drift:\n    runs-on: x\n    steps:\n      - run: c\n" +
		"  release:\n    needs: [gate-local]\n    runs-on: x\n    steps:\n      - uses: aws-actions/configure-aws-credentials@v5\n"
	root = t.TempDir()
	write(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	write(t, root, ".github/workflows/release.yml", wf)
	cfg = DefaultConfig()
	cfg.Gate.Jobs = map[string][]string{"release.yml": {"gate-local", "gate-email", "gate-drift"}}
	got = gateStatus(t, root, false, cfg)
	wantDetail(t, got, "FAIL", "release.yml: job release deploys but does not need every mapped gate job (missing gate-drift, gate-email)")

	root = repoDeploy(t, deployOK)
	head := initGit(t, root)
	got = gateStatus(t, root, true, DefaultConfig())
	wantDetail(t, got, "FAIL", "release evidence: no docs/gate/*.md report")
	write(t, root, "docs/gate/local.md", report(head, "local", "PASS", "2026-12-20T10:00:00Z"))
	got = gateStatus(t, root, true, DefaultConfig())
	wantDetail(t, got, "FAIL", "release evidence: no release-mode report (local reports compare fixtures, not staging and production)")
	write(t, root, "docs/gate/r1.md", report(head, "release", "PASS", "2026-12-20T10:00:00Z"))
	got = gateStatus(t, root, true, DefaultConfig())
	wantDetail(t, got, "PASS", "gate entry present, 1 deploy job(s) need a gate job, release report for HEAD")
}

func wantDetail(t *testing.T, got Result, status, detail string) {
	t.Helper()
	if got.Status != status || got.Detail != detail {
		t.Fatalf("got %s %q, want %s %q", got.Status, got.Detail, status, detail)
	}
}
