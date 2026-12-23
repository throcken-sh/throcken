// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/layout"
)

const newrepoGateYML = "name: gate\non: pull_request\njobs:\n  gate:\n    runs-on: [self-hosted, self-hosted-ci]\n    steps:\n      - run: npm run gate\n"

const newrepoDeployOK = `name: deploy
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

func writeNewrepo(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func passingNewrepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeNewrepo(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	writeNewrepo(t, root, ".github/workflows/gate.yml", newrepoGateYML)
	writeNewrepo(t, root, ".github/workflows/deploy.yml", newrepoDeployOK)
	return root
}

func runNewrepoCLI(t *testing.T, want int, args ...string) (string, string) {
	t.Helper()
	var out, errb strings.Builder
	code := runMain(append([]string{"newrepo"}, args...), nil, &out, &errb, func(string) string { return "" })
	if code != want {
		t.Fatalf("%v: exit %d, want %d\nstdout: %s\nstderr: %s", args, code, want, out.String(), errb.String())
	}
	return out.String(), errb.String()
}

func TestNewrepoUsage(t *testing.T) {
	runNewrepoCLI(t, exitUsage)
	runNewrepoCLI(t, 0, "-h")
	runNewrepoCLI(t, exitUsage, "lint")
	runNewrepoCLI(t, exitUsage, "check", t.TempDir(), "extra")
	runNewrepoCLI(t, exitUsage, "check", filepath.Join(t.TempDir(), "missing"))
}

func TestNewrepoCheckPassAndFail(t *testing.T) {
	root := passingNewrepo(t)
	out, _ := runNewrepoCLI(t, 0, "check", root)
	if !strings.Contains(out, "PASS") || !strings.Contains(out, "gate:") {
		t.Fatalf("pass output: %s", out)
	}
	empty := t.TempDir()
	out, _ = runNewrepoCLI(t, 1, "check", empty)
	if !strings.Contains(out, "FAIL") {
		t.Fatalf("fail output: %s", out)
	}
}

func TestNewrepoJSONAndAdvisory(t *testing.T) {
	root := passingNewrepo(t)
	out, _ := runNewrepoCLI(t, 0, "check", "--json", root)
	var body struct {
		Enforce bool `json:"enforce"`
		Results []struct {
			Check  string `json:"check"`
			Status string `json:"status"`
			Detail string `json:"detail"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(out), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Enforce || len(body.Results) != 4 || body.Results[0].Check != "gate" || body.Results[0].Status != "PASS" ||
		body.Results[1].Check != "config-drift" || body.Results[1].Status != "NA" ||
		body.Results[2].Check != "mobile-history" || body.Results[2].Status != "NA" ||
		body.Results[3].Check != "keyboard-done" || body.Results[3].Status != "NA" || body.Results[3].Detail != "no text input found" {
		t.Fatalf("%+v", body)
	}

	writeNewrepo(t, root, layout.Config, "version: 1\nnewrepo:\n  enforce: false\n")
	writeNewrepo(t, root, ".github/workflows/deploy.yml", strings.Replace(newrepoDeployOK, "    needs: gate\n", "", 1))
	out, _ = runNewrepoCLI(t, 0, "check", root)
	if !strings.Contains(out, "FAIL") || !strings.Contains(out, "advisory:") {
		t.Fatalf("advisory: %s", out)
	}
}

func TestNewrepoUnknownFailsOnlyInRelease(t *testing.T) {
	root := t.TempDir()
	writeNewrepo(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	writeNewrepo(t, root, ".github/workflows/gate.yml", newrepoGateYML)
	out, _ := runNewrepoCLI(t, 0, "check", root)
	if !strings.Contains(out, "UNKNOWN") {
		t.Fatalf("%s", out)
	}
	runNewrepoCLI(t, 1, "check", "--release", root)
}

func TestNewrepoLoadsConfigMapping(t *testing.T) {
	root := t.TempDir()
	writeNewrepo(t, root, "package.json", `{"scripts":{"gate":"x"}}`)
	writeNewrepo(t, root, ".github/workflows/gate.yml", newrepoGateYML)
	writeNewrepo(t, root, layout.Config, `version: 1
newrepo:
  gate:
    deploys: false
    no_deploy_reason: "Vercel deploys main after the merge gate"
    merge_gate: "gate.yml:gate"
`)
	out, _ := runNewrepoCLI(t, 0, "check", root)
	if !strings.Contains(out, "declared no deploys") {
		t.Fatalf("%s", out)
	}
}

func TestNewrepoInvalidConfig(t *testing.T) {
	root := t.TempDir()
	writeNewrepo(t, root, layout.Config, "version: 1\nnewrepo:\n  extra: 1\n")
	_, errb := runNewrepoCLI(t, exitUsage, "check", root)
	if !strings.Contains(errb, "newrepo.extra") {
		t.Fatalf("%s", errb)
	}
}

func TestNewrepoDisabledGate(t *testing.T) {
	root := t.TempDir()
	writeNewrepo(t, root, layout.Config, "version: 1\nnewrepo:\n  gate:\n    enabled: false\n  drift:\n    enabled: false\n  history:\n    enabled: false\n  keyboard_done:\n    enabled: false\n")
	out, _ := runNewrepoCLI(t, 0, "check", "--json", root)
	if !strings.Contains(out, `"results": []`) {
		t.Fatalf("%s", out)
	}
}

func TestNewrepoKeyboardDoneFromConfig(t *testing.T) {
	root := passingNewrepo(t)
	writeNewrepo(t, root, "src/Login.tsx", "export const L = () => <input name=\"a\" />\n")
	out, _ := runNewrepoCLI(t, 1, "check", root)
	if !strings.Contains(out, "FAIL    keyboard-done: web has text inputs (src/Login.tsx) but no keyboard Done or action key") ||
		!strings.Contains(out, "no web test presses the keyboard action key") {
		t.Fatalf("%s", out)
	}
	writeNewrepo(t, root, layout.Config, "version: 1\nnewrepo:\n  keyboard_done:\n    platforms: ios, android\n")
	out, _ = runNewrepoCLI(t, 0, "check", root)
	if !strings.Contains(out, "NA      keyboard-done: no text input found in ios, android") {
		t.Fatalf("%s", out)
	}
	writeNewrepo(t, root, layout.Config, "version: 1\nnewrepo:\n  keyboard_done:\n    enabled: false\n")
	out, _ = runNewrepoCLI(t, 0, "check", root)
	if strings.Contains(out, "keyboard-done") {
		t.Fatalf("%s", out)
	}
	writeNewrepo(t, root, layout.Config, "version: 1\nnewrepo:\n  keyboard_done:\n    platforms: web, tv\n")
	_, errb := runNewrepoCLI(t, exitUsage, "check", root)
	if !strings.Contains(errb, "newrepo.keyboard_done.platforms") {
		t.Fatalf("%s", errb)
	}
}

func TestNewrepoConfigDriftFromConfig(t *testing.T) {
	root := passingNewrepo(t)
	writeNewrepo(t, root, "package.json", `{"scripts":{"gate":"x"},"dependencies":{"better-auth":"1"}}`)
	out, _ := runNewrepoCLI(t, 1, "check", root)
	if !strings.Contains(out, "FAIL    config-drift: app has auth but no config-drift or auth-drift script") {
		t.Fatalf("no script: %s", out)
	}
	writeNewrepo(t, root, "tools/compare.ts", "")
	writeNewrepo(t, root, layout.Config, "version: 1\nnewrepo:\n  drift:\n    scripts: tools/compare.ts\n")
	out, _ = runNewrepoCLI(t, 0, "check", root)
	if !strings.Contains(out, "PASS    config-drift: tools/compare.ts") {
		t.Fatalf("mapped: %s", out)
	}
	writeNewrepo(t, root, layout.Config, "version: 1\nnewrepo:\n  drift:\n    enabled: false\n")
	out, _ = runNewrepoCLI(t, 0, "check", root)
	if strings.Contains(out, "config-drift") {
		t.Fatalf("disabled: %s", out)
	}
}

func TestNewrepoMobileHistoryFromConfig(t *testing.T) {
	root := passingNewrepo(t)
	writeNewrepo(t, root, "package.json", `{"scripts":{"gate":"x"},"dependencies":{"next":"16"}}`)
	out, _ := runNewrepoCLI(t, 1, "check", root)
	if !strings.Contains(out, "FAIL    mobile-history: web app has no history spec") {
		t.Fatalf("no spec: %s", out)
	}
	writeNewrepo(t, root, "tests/gestures.spec.ts", "touchCancel touchEnd goBack goForward")
	writeNewrepo(t, root, "ios/gate/history.sh", "")
	writeNewrepo(t, root, layout.Config, "version: 1\nnewrepo:\n  history:\n    web_specs: tests/gestures.spec.ts\n    ios:\n      driver: ios/gate/history.sh\n")
	out, _ = runNewrepoCLI(t, 0, "check", root)
	if !strings.Contains(out, "PASS    mobile-history: web spec tests/gestures.spec.ts, ios driver") {
		t.Fatalf("mapped: %s", out)
	}
	writeNewrepo(t, root, layout.Config, "version: 1\nnewrepo:\n  history:\n    enabled: false\n")
	out, _ = runNewrepoCLI(t, 0, "check", root)
	if strings.Contains(out, "mobile-history") {
		t.Fatalf("disabled: %s", out)
	}
}
