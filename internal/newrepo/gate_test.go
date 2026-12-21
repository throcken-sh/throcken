// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

const gateYML = "name: gate\non: pull_request\njobs:\n  gate:\n    runs-on: [self-hosted, self-hosted-ci]\n    steps:\n      - run: npm run gate\n"

const deployOK = `name: deploy
on:
  push:
    branches: [main]
jobs:
  gate:
    uses: ./.github/workflows/gate.yml
  image:
    needs: gate
    runs-on: [self-hosted, ci-deploy]
    steps:
      - run: podman push img
`

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func repoDeploy(t *testing.T, deploy string) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "package.json", `{"scripts":{"gate":"tsx scripts/gate/run.ts"}}`)
	write(t, root, ".github/workflows/gate.yml", gateYML)
	write(t, root, ".github/workflows/deploy.yml", deploy)
	return root
}

func gateStatus(t *testing.T, root string, release bool, cfg Config) Result {
	t.Helper()
	cfg.Drift.Enabled = false
	cfg.History.Enabled = false
	cfg.Keyboard.Enabled = false
	out := Run(root, release, cfg)
	if len(out) != 1 {
		t.Fatalf("results = %+v", out)
	}
	return out[0]
}

func TestDeployThatNeedsTheGatePasses(t *testing.T) {
	got := gateStatus(t, repoDeploy(t, deployOK), false, DefaultConfig())
	if got.Status != "PASS" {
		t.Fatalf("%+v", got)
	}
}

func TestCRLFWorkflowMatchesLF(t *testing.T) {
	lf := gateStatus(t, repoDeploy(t, deployOK), false, DefaultConfig())
	crlf := strings.ReplaceAll(deployOK, "\n", "\r\n")
	got := gateStatus(t, repoDeploy(t, crlf), false, DefaultConfig())
	if got.Status != lf.Status || got.Detail != lf.Detail {
		t.Fatalf("CRLF %+v, LF %+v", got, lf)
	}
	wantDetail(t, got, "PASS", "gate entry present, 1 deploy job(s) need a gate job")
}

func TestUnsafeConditionKeepsUnicodeInTheDetail(t *testing.T) {
	cond := "always() || github.ref == 'refs/heads/" + strings.Repeat("€", 15) + "'"
	bad := strings.Replace(deployOK, "    needs: gate\n", "    needs: gate\n    if: "+cond+"\n", 1)
	got := gateStatus(t, repoDeploy(t, bad), false, DefaultConfig())
	wantDetail(t, got, "FAIL", "deploy.yml: the if on image ("+cond+") can run after a failed or skipped gate")
	if !utf8.ValidString(got.Detail) {
		t.Fatal("detail is not valid UTF-8")
	}
}

func TestDeployWithoutTheGateFails(t *testing.T) {
	root := repoDeploy(t, strings.Replace(deployOK, "    needs: gate\n", "", 1))
	got := gateStatus(t, root, false, DefaultConfig())
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "does not need") {
		t.Fatalf("%+v", got)
	}
}

func TestJobNamedGateThatOnlyEchoesFails(t *testing.T) {
	bad := strings.Replace(deployOK, "    uses: ./.github/workflows/gate.yml\n", "    runs-on: [self-hosted]\n    steps:\n      - run: echo ok\n", 1)
	got := gateStatus(t, repoDeploy(t, bad), false, DefaultConfig())
	if got.Status != "FAIL" {
		t.Fatalf("%+v", got)
	}
}

func TestNeedsReachesTheGateThroughAChain(t *testing.T) {
	chain := strings.Replace(deployOK, "  image:", "  build:\n    needs: [gate]\n    runs-on: x\n    steps:\n      - run: npm run build\n  image:", 1)
	chain = strings.Replace(chain, "    needs: gate\n    runs-on: [self-hosted, ci-deploy]", "    needs:\n      - build\n    runs-on: [self-hosted, ci-deploy]", 1)
	got := gateStatus(t, repoDeploy(t, chain), false, DefaultConfig())
	if got.Status != "PASS" {
		t.Fatalf("%+v", got)
	}
}

func TestAlwaysIfOnTheDeployJobFails(t *testing.T) {
	bad := strings.Replace(deployOK, "    needs: gate\n", "    needs: gate\n    if: always()\n", 1)
	got := gateStatus(t, repoDeploy(t, bad), false, DefaultConfig())
	if got.Status != "FAIL" {
		t.Fatalf("%+v", got)
	}
}

func TestFoldedAlwaysConditionOnTheDeployJobFails(t *testing.T) {
	for _, style := range []string{">-", ">", "|", "|-"} {
		bad := strings.Replace(deployOK, "    needs: gate\n", "    needs: gate\n    if: "+style+"\n      github.ref == 'refs/heads/main' ||\n      always()\n", 1)
		got := gateStatus(t, repoDeploy(t, bad), false, DefaultConfig())
		if got.Status != "FAIL" {
			t.Fatalf("%s: %+v", style, got)
		}
	}
}

func TestFoldedPlainConditionIsAllowed(t *testing.T) {
	ok := strings.Replace(deployOK, "    needs: gate\n", "    needs: gate\n    if: >-\n      github.ref == 'refs/heads/main' &&\n      github.event_name == 'push'\n", 1)
	got := gateStatus(t, repoDeploy(t, ok), false, DefaultConfig())
	if got.Status != "PASS" {
		t.Fatalf("%+v", got)
	}
}

func TestAlwaysOnADeployStepFailsButOnACleanupStepPasses(t *testing.T) {
	bad := deployOK + "      - name: push again\n        if: ${{ always() }}\n        run: podman push img2\n"
	got := gateStatus(t, repoDeploy(t, bad), false, DefaultConfig())
	if got.Status != "FAIL" {
		t.Fatalf("deploy step: %+v", got)
	}
	ok := deployOK + "      - name: cleanup\n        if: always()\n        run: rm -rf tmp\n"
	got = gateStatus(t, repoDeploy(t, ok), false, DefaultConfig())
	if got.Status != "PASS" {
		t.Fatalf("cleanup: %+v", got)
	}
}

func TestYAMLAnchorsAreRejectedNotSkipped(t *testing.T) {
	bad := strings.Replace(deployOK, "  image:", "  image: &img", 1)
	root := repoDeploy(t, bad)
	got := gateStatus(t, root, false, DefaultConfig())
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "anchors") {
		t.Fatalf("%+v", got)
	}
}

func TestZeroDetectedDeploysIsUnknownUntilDeclared(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	write(t, root, ".github/workflows/gate.yml", gateYML)
	got := gateStatus(t, root, false, DefaultConfig())
	if got.Status != "UNKNOWN" {
		t.Fatalf("undeclared: %+v", got)
	}
	no := false
	cfg := DefaultConfig()
	cfg.Gate.Deploys = &no
	cfg.Gate.NoDeployReason = "Vercel deploys main after the merge gate"
	cfg.Gate.MergeGate = "gate.yml:gate"
	got = gateStatus(t, root, false, cfg)
	if got.Status != "PASS" {
		t.Fatalf("declared: %+v", got)
	}
	cfg = DefaultConfig()
	cfg.Gate.Deploys = &no
	got = gateStatus(t, root, false, cfg)
	if got.Status != "FAIL" {
		t.Fatalf("no reason: %+v", got)
	}
	cfg.Gate.NoDeployReason = "r"
	cfg.Gate.MergeGate = "gate.yml:missing"
	got = gateStatus(t, root, false, cfg)
	if got.Status != "FAIL" {
		t.Fatalf("missing merge gate: %+v", got)
	}
}

func TestDeclaredNoDeploysWithoutAMergeGateIsUnknown(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	write(t, root, ".github/workflows/lint.yml", "name: lint\non: push\njobs:\n  lint:\n    runs-on: x\n    steps:\n      - run: npm run lint\n")
	no := false
	cfg := DefaultConfig()
	cfg.Gate.Deploys = &no
	cfg.Gate.NoDeployReason = "Vercel deploys main"
	got := gateStatus(t, root, false, cfg)
	if got.Status != "UNKNOWN" {
		t.Fatalf("%+v", got)
	}
	if !Failed([]Result{got}, true, true) {
		t.Fatal("UNKNOWN must fail in release mode")
	}
	cfg.Gate.MergeGate = "lint.yml:lint"
	got = gateStatus(t, root, false, cfg)
	if got.Status != "FAIL" {
		t.Fatalf("merge gate not on pull_request: %+v", got)
	}
}

func TestEveryMappedGateJobIsRequired(t *testing.T) {
	wf := "name: release\non: push\njobs:\n  gate-local:\n    runs-on: x\n    steps:\n      - run: a\n" +
		"  gate-email:\n    runs-on: x\n    steps:\n      - run: b\n  gate-drift:\n    runs-on: x\n    steps:\n      - run: c\n" +
		"  release:\n    needs: [gate-local, gate-email, gate-drift]\n    runs-on: x\n    steps:\n      - uses: aws-actions/configure-aws-credentials@v5\n"
	root := t.TempDir()
	write(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	write(t, root, ".github/workflows/release.yml", wf)
	cfg := DefaultConfig()
	cfg.Gate.Jobs = map[string][]string{"release.yml": {"gate-local", "gate-email", "gate-drift"}}
	got := gateStatus(t, root, false, cfg)
	if got.Status != "PASS" {
		t.Fatalf("all needed: %+v", got)
	}
	write(t, root, ".github/workflows/release.yml", strings.Replace(wf, "needs: [gate-local, gate-email, gate-drift]", "needs: [gate-local]", 1))
	got = gateStatus(t, root, false, cfg)
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "gate-drift, gate-email") {
		t.Fatalf("missing jobs: %+v", got)
	}
	write(t, root, ".github/workflows/release.yml", strings.Replace(wf, "needs: [gate-local, gate-email, gate-drift]", "needs:\n      - gate-local\n      - gate-email\n      - gate-drift", 1))
	got = gateStatus(t, root, false, cfg)
	if got.Status != "PASS" {
		t.Fatalf("needs list: %+v", got)
	}
	cfg.Gate.Jobs["release.yml"] = append(cfg.Gate.Jobs["release.yml"], "gate-nope")
	got = gateStatus(t, root, false, cfg)
	if got.Status != "FAIL" {
		t.Fatalf("missing mapped job: %+v", got)
	}
}

func TestDeclaredNoDeploysButOneExistsFails(t *testing.T) {
	no := false
	cfg := DefaultConfig()
	cfg.Gate.Deploys = &no
	cfg.Gate.NoDeployReason = "none"
	got := gateStatus(t, repoDeploy(t, deployOK), false, cfg)
	if got.Status != "FAIL" {
		t.Fatalf("%+v", got)
	}
}

func TestConfiguredGateJobsAndExemptions(t *testing.T) {
	wf := "name: release\non: push\njobs:\n  gate-local:\n    runs-on: x\n    steps:\n      - run: npm test\n  release:\n    needs: [gate-local]\n    runs-on: x\n    steps:\n      - uses: aws-actions/configure-aws-credentials@v5\n"
	dev := "name: dev\non: push\njobs:\n  build:\n    runs-on: x\n    steps:\n      - run: podman push img\n"
	root := t.TempDir()
	write(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	write(t, root, ".github/workflows/release.yml", wf)
	write(t, root, ".github/workflows/dev.yml", dev)
	got := gateStatus(t, root, false, DefaultConfig())
	if got.Status != "FAIL" {
		t.Fatalf("unmapped: %+v", got)
	}
	cfg := DefaultConfig()
	cfg.Gate.Jobs = map[string][]string{"release.yml": {"gate-local"}}
	cfg.Gate.Exempt = map[string]string{"dev.yml:build": "dev image, staging roll only"}
	got = gateStatus(t, root, false, cfg)
	if got.Status != "PASS" {
		t.Fatalf("mapped: %+v", got)
	}
	cfg.Gate.Exempt["dev.yml:build"] = " "
	got = gateStatus(t, root, false, cfg)
	if got.Status != "FAIL" {
		t.Fatalf("blank exempt: %+v", got)
	}
}

func TestADeclaredDeployJobIsCheckedEvenWhenItsStepsHideTheDeploy(t *testing.T) {
	wf := "name: r\non: push\njobs:\n  release:\n    runs-on: x\n    steps:\n      - run: python3 scripts/release.py\n"
	root := t.TempDir()
	write(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	write(t, root, ".github/workflows/release.yml", wf)
	got := gateStatus(t, root, false, DefaultConfig())
	if got.Status != "UNKNOWN" {
		t.Fatalf("hidden: %+v", got)
	}
	cfg := DefaultConfig()
	cfg.Gate.DeployJobs = map[string][]string{"release.yml": {"release"}}
	got = gateStatus(t, root, false, cfg)
	if got.Status != "FAIL" {
		t.Fatalf("declared deploy: %+v", got)
	}
	wf2 := strings.Replace(wf, "  release:", "  gate-local:\n    runs-on: x\n    steps:\n      - run: npm test\n  release:\n    needs: [gate-local]", 1)
	write(t, root, ".github/workflows/release.yml", wf2)
	cfg.Gate.Jobs = map[string][]string{"release.yml": {"gate-local"}}
	got = gateStatus(t, root, false, cfg)
	if got.Status != "PASS" {
		t.Fatalf("declared deploy with gate: %+v", got)
	}
}

func TestMissingEntryAndWorkflowsFail(t *testing.T) {
	got := gateStatus(t, t.TempDir(), false, DefaultConfig())
	if got.Status != "FAIL" {
		t.Fatalf("%+v", got)
	}
}

func TestConfiguredEntryPathAndNpmScript(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"scripts":{"gate:evidence":"x"}}`)
	write(t, root, "ci/gate.sh", "#!/bin/sh\n")
	write(t, root, ".github/workflows/gate.yml", gateYML)
	got := gateStatus(t, root, false, DefaultConfig())
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "no gate entry") {
		t.Fatalf("default entry: %+v", got)
	}
	cfg := DefaultConfig()
	cfg.Gate.Entry = []string{"npm:gate:evidence"}
	got = gateStatus(t, root, false, cfg)
	if got.Status != "UNKNOWN" {
		t.Fatalf("npm entry: %+v", got)
	}
	cfg.Gate.Entry = []string{"ci/gate.sh"}
	got = gateStatus(t, root, false, cfg)
	if got.Status != "UNKNOWN" {
		t.Fatalf("path entry: %+v", got)
	}
}

func TestScriptsGateRunFilesCountAsTheEntry(t *testing.T) {
	for _, name := range []string{"run.ts", "run.mjs", "run.sh", "run.py"} {
		root := t.TempDir()
		write(t, root, "scripts/gate/"+name, "")
		write(t, root, ".github/workflows/gate.yml", gateYML)
		got := gateStatus(t, root, false, DefaultConfig())
		if got.Status != "UNKNOWN" {
			t.Fatalf("%s: %+v", name, got)
		}
	}
}

func gitDo(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func initGit(t *testing.T, root string) string {
	t.Helper()
	cmd := exec.Command("git", "init", "-q", root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return commitAll(t, root, "x")
}

func commitAll(t *testing.T, root, msg string) string {
	t.Helper()
	gitDo(t, root, "add", "-A")
	gitDo(t, root, "commit", "-q", "--allow-empty", "-m", msg)
	return headOf(root)
}

func report(commit, mode, result, finished string) string {
	return "# Gate: r\n\n**Result: " + result + "**\n\n- Commit: `" + commit + "`\n- Finished: " + finished + "\n- Mode: " + mode + " (x)\n\n## Checks\n\n| Check | Result | Detail |\n| --- | --- | --- |\n| npm test | PASS | d |\n"
}

func TestReleaseAcceptsOnlyAReleaseReportForHead(t *testing.T) {
	root := repoDeploy(t, deployOK)
	head := initGit(t, root)
	got := gateStatus(t, root, true, DefaultConfig())
	if got.Status != "FAIL" {
		t.Fatalf("no report: %+v", got)
	}
	write(t, root, "docs/gate/local.md", report(head, "local", "PASS", "2026-12-20T10:00:00Z"))
	got = gateStatus(t, root, true, DefaultConfig())
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "local reports") {
		t.Fatalf("local report: %+v", got)
	}
	write(t, root, "docs/gate/r1.md", report(head, "release", "PASS", "2026-12-20T10:00:00Z"))
	got = gateStatus(t, root, true, DefaultConfig())
	if got.Status != "PASS" {
		t.Fatalf("release report: %+v", got)
	}
	write(t, root, "docs/gate/r1.md", report(head, "release", "FAIL", "2026-12-20T10:00:00Z"))
	got = gateStatus(t, root, true, DefaultConfig())
	if got.Status != "FAIL" {
		t.Fatalf("failed report: %+v", got)
	}
}

func TestCommittingTheReportDoesNotMakeItStaleButACodeChangeDoes(t *testing.T) {
	root := repoDeploy(t, deployOK)
	tested := initGit(t, root)
	write(t, root, "docs/gate/r1.md", report(tested, "release", "PASS", "2026-12-20T10:00:00Z"))
	commitAll(t, root, "record gate evidence")
	if headOf(root) == tested {
		t.Fatal("HEAD did not move")
	}
	got := gateStatus(t, root, true, DefaultConfig())
	if got.Status != "PASS" {
		t.Fatalf("evidence commit: %+v", got)
	}
	write(t, root, "src/app.ts", "export {}\n")
	commitAll(t, root, "change code")
	got = gateStatus(t, root, true, DefaultConfig())
	if got.Status != "FAIL" || !strings.Contains(got.Detail, "stale") {
		t.Fatalf("code change: %+v", got)
	}
}

func TestAnUnrelatedCommitNamedInTheReportIsNotCurrent(t *testing.T) {
	root := repoDeploy(t, deployOK)
	initGit(t, root)
	write(t, root, "docs/gate/r1.md", report(strings.Repeat("0", 40), "release", "PASS", "2026-12-20T10:00:00Z"))
	got := gateStatus(t, root, true, DefaultConfig())
	if got.Status != "FAIL" {
		t.Fatalf("%+v", got)
	}
}

func TestReleaseEvidenceExternalSkipsTheReport(t *testing.T) {
	root := repoDeploy(t, deployOK)
	initGit(t, root)
	cfg := DefaultConfig()
	cfg.Gate.ReleaseEvidence = "external"
	got := gateStatus(t, root, true, cfg)
	if got.Status != "PASS" {
		t.Fatalf("%+v", got)
	}
}

func TestDisabledGateCheckIsOmitted(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gate.Enabled = false
	cfg.Drift.Enabled = false
	cfg.History.Enabled = false
	cfg.Keyboard.Enabled = false
	if out := Run(t.TempDir(), false, cfg); len(out) != 0 {
		t.Fatalf("%+v", out)
	}
}

func TestAdvisoryEnforceDoesNotFail(t *testing.T) {
	got := gateStatus(t, t.TempDir(), false, DefaultConfig())
	if !Failed([]Result{got}, false, true) {
		t.Fatal("enforced FAIL should fail")
	}
	if Failed([]Result{got}, false, false) {
		t.Fatal("advisory FAIL should not fail")
	}
}

func TestUnknownFailsOnlyInReleaseMode(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	write(t, root, ".github/workflows/gate.yml", gateYML)
	got := gateStatus(t, root, false, DefaultConfig())
	if got.Status != "UNKNOWN" {
		t.Fatalf("%+v", got)
	}
	if Failed([]Result{got}, false, true) {
		t.Fatal("UNKNOWN should pass outside release")
	}
	if !Failed([]Result{got}, true, true) {
		t.Fatal("UNKNOWN should fail in release")
	}
}

func TestJobsOfAndNeeds(t *testing.T) {
	jobs := jobsOf(deployOK)
	if _, ok := jobs["gate"]; !ok {
		t.Fatalf("jobs = %v", jobs)
	}
	if got := needsOf(jobs["image"]); len(got) != 1 || got[0] != "gate" {
		t.Fatalf("needs = %v", got)
	}
	if order := jobOrder(deployOK); len(order) != 2 || order[0] != "gate" || order[1] != "image" {
		t.Fatalf("order = %v", order)
	}
}

func TestMalformedPackageJSONIsIgnored(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", "{")
	write(t, root, "scripts/gate/run.sh", "")
	write(t, root, ".github/workflows/gate.yml", gateYML)
	got := gateStatus(t, root, false, DefaultConfig())
	if got.Status != "UNKNOWN" {
		t.Fatalf("%+v", got)
	}
}

func TestJSONShape(t *testing.T) {
	r := Result{Check: "gate", Status: "PASS", Detail: "ok"}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"check":"gate","status":"PASS","detail":"ok"}` {
		t.Fatalf("%s", b)
	}
}
