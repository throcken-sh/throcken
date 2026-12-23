// SPDX-License-Identifier: Apache-2.0

package scaffold

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// runBlocks returns the body of every "run: |" block in a YAML text.
func runBlocks(text string) []string {
	var blocks []string
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		t := strings.TrimLeft(lines[i], " ")
		if t != "run: |" {
			continue
		}
		indent := len(lines[i]) - len(t)
		var body []string
		for i+1 < len(lines) {
			next := lines[i+1]
			if strings.TrimSpace(next) != "" && len(next)-len(strings.TrimLeft(next, " ")) <= indent {
				break
			}
			body = append(body, next)
			i++
		}
		blocks = append(blocks, strings.Join(body, "\n"))
	}
	return blocks
}

var dashes = string([]rune{0x2013, 0x2014})

func TestGateActionText(t *testing.T) {
	action := readRepoFile(t, "../../gate/action.yml")
	if !strings.HasPrefix(action, "# SPDX-License-Identifier: Apache-2.0\n") {
		t.Error("first line is not the SPDX line")
	}
	for _, s := range []string{
		"using: composite",
		"  base-sha:\n    description: Base commit of the pull request.\n    default: ${{ github.event.pull_request.base.sha }}\n",
		"  head-sha:\n    description: Head commit of the pull request.\n    default: ${{ github.event.pull_request.head.sha }}\n",
		"    default: ${{ github.token }}\n",
		"cd \"$GITHUB_ACTION_PATH/..\"",
		"go build -o \"$RUNNER_TEMP/throcken-gate/throcken\" ./cmd/throcken",
		"git fetch --prune origin '+refs/throcken/claims/*:refs/throcken/claims/*'\n",
		"cache: false",
	} {
		if !strings.Contains(action, s) {
			t.Errorf("action lacks %q", s)
		}
	}
	for _, bad := range []string{"pull_request_target", "GITHUB_WORKSPACE", "github.workspace"} {
		if strings.Contains(action, bad) {
			t.Errorf("action contains %q", bad)
		}
	}
	if strings.ContainsAny(action, dashes) {
		t.Error("action has an en or em dash")
	}
	for _, b := range runBlocks(action) {
		if strings.Contains(b, "${{") {
			t.Errorf("run block interpolates an expression:\n%s", b)
		}
		if !strings.Contains(b, "set -euo pipefail") {
			t.Errorf("run block lacks set -euo pipefail:\n%s", b)
		}
	}
	if n := strings.Count(action, "shell: bash"); n != len(runBlocks(action)) {
		t.Errorf("%d shell lines for %d run blocks", n, len(runBlocks(action)))
	}

	goLine := regexp.MustCompile(`(?m)^go (\S+)$`).FindStringSubmatch(readRepoFile(t, "../../go.mod"))
	if goLine == nil {
		t.Fatal("go.mod has no go line")
	}
	if want := `go-version: "` + goLine[1] + `"`; !strings.Contains(action, want) {
		t.Errorf("action lacks %s", want)
	}

	var build, gate string
	for _, step := range strings.Split(action, "\n    - ") {
		switch {
		case strings.Contains(step, "go build"):
			build = step
		case strings.Contains(step, "gate verify"):
			gate = step
		}
	}
	for _, s := range []string{`CGO_ENABLED: "0"`, "GOTOOLCHAIN: local", `GOPROXY: "off"`, "GOFLAGS: -mod=readonly", `GOWORK: "off"`} {
		if !strings.Contains(build, s) {
			t.Errorf("build step lacks %q", s)
		}
	}
	if build == "" || strings.Contains(build, "GITHUB_TOKEN") || strings.Contains(build, "inputs.") {
		t.Errorf("build step names the token or an input:\n%s", build)
	}
	if strings.Count(action, "inputs.token") != 1 || !strings.Contains(gate, "GITHUB_TOKEN: ${{ inputs.token }}") {
		t.Error("inputs.token must appear once, in the gate step env")
	}
	if n := strings.Count(action, "--counts"); n != 1 {
		t.Errorf("action has --counts %d times, want once (verify mode only)", n)
	}
	for _, s := range []string{
		`gate verify --base "$BASE_SHA" --head "$HEAD_SHA" --counts "$RUNNER_TEMP/throcken-gate-counts.json"`,
		`nectar gate-receipt --before "$BEFORE_SHA" --after "$AFTER_SHA" --actor "$GITHUB_ACTOR"`,
		"MODE: ${{ inputs.mode }}",
		"  mode:\n    description:",
		"    default: verify\n",
	} {
		if !strings.Contains(action, s) {
			t.Errorf("action lacks %q", s)
		}
	}

	pinned := regexp.MustCompile(`^uses: \S+@[0-9a-f]{40} # v\d`)
	for _, l := range strings.Split(action, "\n") {
		if s := strings.TrimPrefix(strings.TrimSpace(l), "- "); strings.HasPrefix(s, "uses:") && !pinned.MatchString(s) {
			t.Errorf("uses line not pinned by SHA with a version comment: %q", l)
		}
	}
}

func TestGateTemplateRules(t *testing.T) {
	temp := t.TempDir()
	bin := filepath.Join(temp, "throcken-gate", "throcken")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/throcken").CombinedOutput(); err != nil {
		t.Fatalf("build throcken: %v: %s", err, out)
	}
	old := t.TempDir()
	oldBin := filepath.Join(old, "throcken-gate", "throcken")
	put(t, old, "throcken-gate/throcken", "#!/bin/sh\necho 'Unknown subcommand \"rules\"' >&2\nexit 2\n")
	if err := os.Chmod(oldBin, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("THROCKEN_RULES_EXTRA", "")
	for _, mode := range []string{"full", "gate-only"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			o := gateOpts(dir, commitBuild(pinA))
			o.GateOnly = mode == "gate-only"
			mustInit(t, o)
			gate := get(t, dir, gateWorkflowRel)
			_, tail, ok := strings.Cut(gate, "      - name: Check Throcken rules\n")
			step, _, _ := strings.Cut(tail, "\n      - ")
			blocks := runBlocks(step)
			if !ok || len(blocks) != 1 {
				t.Fatal("missing rules check script")
			}
			check := func(runner string, exit int, want string) {
				t.Helper()
				cmd := exec.Command("bash", "-ec", blocks[0])
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "RUNNER_TEMP="+runner)
				out, err := cmd.CombinedOutput()
				if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != exit || !strings.HasPrefix(string(out), want) ||
					(exit == 0 && strings.TrimSuffix(string(out), "\n") != want) {
					t.Errorf("want exit %d and %q, got %v: %s", exit, want, err, out)
				}
			}
			check(temp, 0, "Skipping rules check: no rules registry configured (no .throcken/control/rules.json and no rules.path in .throcken/control/config.yaml)")
			const registry = ".throcken/control/rules.json"
			put(t, dir, registry, readRepoFile(t, "../rules/testdata/valid/minimal.json"))
			check(temp, 0, "")
			put(t, dir, registry, readRepoFile(t, "../rules/testdata/invalid/v03-missing-summary.json"))
			check(temp, 1, "V03")
			check(old, 0, "Skipping rules check: this throcken has no rules command")
			check(t.TempDir(), 127, "")
			put(t, dir, registry, readRepoFile(t, "../rules/testdata/loader/truncated.txt"))
			check(temp, 2, "E01")
			path := filepath.Join(dir, registry)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("missing.json", path); err != nil {
				t.Fatal(err)
			}
			check(temp, 2, "E01")

			// A registry named by rules.path is checked, and when it is missing the
			// gate fails and says which file, instead of skipping.
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			check(temp, 0, "Skipping rules check: no rules registry configured (no .throcken/control/rules.json and no rules.path in .throcken/control/config.yaml)")
			put(t, dir, ".throcken/control/config.yaml", "version: 1\nrules:\n  path: conf/rules.json\n")
			check(temp, 2, "E01 <root>: open conf/rules.json: no such file or directory")
			put(t, dir, "conf/rules.json", readRepoFile(t, "../rules/testdata/invalid/v03-missing-summary.json"))
			check(temp, 1, "V03")
			put(t, dir, "conf/rules.json", readRepoFile(t, "../rules/testdata/valid/minimal.json"))
			check(temp, 0, "")
			// rules.template alone also makes the project configured, and a missing
			// template is reported.
			put(t, dir, ".throcken/control/config.yaml", "version: 1\nrules:\n  path: conf/rules.json\n  template: conf/none.json\n")
			check(temp, 2, "E01")
		})
	}
}

// A throcken with rules but without --if-configured keeps the old behavior: the
// default registry is checked when present and skipped when absent.
func TestGateTemplateRulesWithoutIfConfigured(t *testing.T) {
	mid := t.TempDir()
	put(t, mid, "throcken-gate/throcken", "#!/bin/sh\ncase \"$*\" in\n'rules --help') echo 'Usage: throcken rules <command>'; exit 0 ;;\n'rules check --repo .') echo legacy-check-ran; exit 0 ;;\nesac\necho \"unexpected: $*\" >&2; exit 9\n")
	if err := os.Chmod(filepath.Join(mid, "throcken-gate", "throcken"), 0755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	o := gateOpts(dir, commitBuild(pinA))
	o.GateOnly = true
	mustInit(t, o)
	gate := get(t, dir, gateWorkflowRel)
	_, tail, _ := strings.Cut(gate, "      - name: Check Throcken rules\n")
	step, _, _ := strings.Cut(tail, "\n      - ")
	script := runBlocks(step)[0]
	run := func() string {
		cmd := exec.Command("bash", "-ec", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "RUNNER_TEMP="+mid)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if got := run(); got != "Skipping rules check: no .throcken/control/rules.json" {
		t.Fatal(got)
	}
	put(t, dir, ".throcken/control/rules.json", "{}")
	if got := run(); got != "legacy-check-ran" {
		t.Fatal(got)
	}
}

func TestGateTemplateAction(t *testing.T) {
	dir := t.TempDir()
	o, _ := opts(dir, "none")
	o.BuildInfo = commitBuild(pinA)
	mustInit(t, o)
	gate := get(t, dir, ".github/workflows/throcken-gate.yml")
	for _, bad := range []string{"relay-claim", "issue_comment", "for file in", "::notice file=", "pull_request_target"} {
		if strings.Contains(gate, bad) {
			t.Errorf("workflow contains %q", bad)
		}
	}
	want := "      - name: Throcken gate (Action)\n" +
		"        if: steps.src.outputs.present == 'false'\n" +
		"        uses: throcken-sh/throcken/gate@" + pinA + " # throcken.pin " + pinA + "\n" +
		"        with:\n" +
		"          base-sha: ${{ github.event.pull_request.base.sha }}\n" +
		"          head-sha: ${{ github.event.pull_request.head.sha }}\n" +
		"          token: ${{ github.token }}\n"
	upload := "\n      - name: Upload gate counts\n" +
		"        if: always()\n" +
		"        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2\n" +
		"        with:\n" +
		"          name: throcken-gate-counts\n" +
		"          path: ${{ runner.temp }}/throcken-gate-counts.json\n" +
		"          if-no-files-found: ignore\n" +
		"          retention-days: 7\n" +
		"          overwrite: true\n"
	jobs := strings.SplitN(gate, "\n  # Optional. Writes a gate-run", 2)
	if len(jobs) != 2 {
		t.Fatalf("workflow lacks the gate-receipt job:\n%s", gate)
	}
	before, after, found := strings.Cut(jobs[0], "\n      - name: Check Throcken rules\n        env:\n          BASE_SHA: ${{ github.event.pull_request.base.sha }}\n          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n        run: |\n")
	if !found || !strings.HasSuffix(before, want) || !strings.HasSuffix(after, upload) {
		t.Errorf("verify job does not end with the Action, rules check and counts upload:\n%s", jobs[0])
	}
	if !regexp.MustCompile(`uses: \S+@[0-9a-f]{40} # v\d`).MatchString(upload) || !strings.Contains(upload, "if: always()") {
		t.Error("upload step must be pinned by a 40-hex SHA and run if: always()")
	}
	// The base-built binary may predate --counts, so the flag is probed first.
	for _, s := range []string{
		`help=$("$RUNNER_TEMP/throcken-gate/throcken" gate verify --help 2>&1 || true)`,
		`*-counts*) counts=`,
		`counts=(--counts "$RUNNER_TEMP/throcken-gate-counts.json")`,
		`--head "$HEAD_SHA" "${counts[@]}"`,
	} {
		if !strings.Contains(gate, s) {
			t.Errorf("base-source gate step lacks %q", s)
		}
	}
	if strings.Contains(jobs[0], ": write") || !strings.Contains(jobs[0], "permissions:\n  contents: read\n") {
		t.Error("the verify job and the top level must stay read only")
	}
	receipt := jobs[1]
	for _, s := range []string{
		"  gate-receipt:\n    if: github.event_name == 'push' && github.ref == format('refs/heads/{0}', github.event.repository.default_branch)\n",
		"    permissions:\n      contents: write\n      pull-requests: read\n",
		"          ref: ${{ github.sha }}\n",
		"        uses: throcken-sh/throcken/gate@" + pinA + " # throcken.pin " + pinA + "\n",
		"          mode: gate-receipt\n",
	} {
		if !strings.Contains(receipt, s) {
			t.Errorf("gate-receipt job lacks %q", s)
		}
	}
	if strings.Count(gate, ": write") != 1 || strings.Contains(receipt, "pull_request.head") {
		t.Error("only the gate-receipt job may write, and it never names PR code")
	}
	if !strings.Contains(gate, "  push:\n    branches: [main]\n") {
		t.Error("workflow lacks the push trigger")
	}
	action := readRepoFile(t, "../../gate/action.yml")
	for _, k := range []string{"mode", "base-sha", "head-sha", "before", "after", "token"} {
		if !strings.Contains(action, "\n  "+k+":\n") {
			t.Errorf("action has no input %s", k)
		}
	}
	for _, s := range []string{
		"      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262 # v4.4.0\n",
		"      - uses: actions/setup-go@40f1582b2485089dde7abd97c1529aa768e1baff # v5.6.0\n",
		"throcken gate source not on base; running the pinned gate Action",
		"Repos without the gate source on base run the pinned gate Action instead.",
	} {
		if !strings.Contains(gate, s) {
			t.Errorf("workflow lacks %q", s)
		}
	}
	if strings.Contains(gate, "A release binary replaces") {
		t.Error("workflow keeps the old gate step comment")
	}
	// The pinned actions in the template and the Action carry the same SHAs.
	if !strings.Contains(action, "actions/setup-go@40f1582b2485089dde7abd97c1529aa768e1baff # v5.6.0") {
		t.Error("Action and template pin setup-go differently")
	}
	// The one token expression in the base-source gate step is untouched.
	if strings.Count(gate, "GITHUB_TOKEN: ${{ github.token }}") != 1 || strings.Count(gate, "token: ${{ github.token }}") != 2 {
		t.Error("the base-source gate step must be the only GITHUB_TOKEN env")
	}
}

// The base decides what the rules step requires. A change that removes or
// redirects rules.path or rules.template, or deletes the registry, is judged by
// the base's settings and the output says so.
func TestGateTemplateRulesJudgedByBase(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	temp := t.TempDir()
	if out, err := exec.Command("go", "build", "-o", filepath.Join(temp, "throcken-gate", "throcken"), "../../cmd/throcken").CombinedOutput(); err != nil {
		t.Fatalf("build throcken: %v: %s", err, out)
	}
	t.Setenv("THROCKEN_RULES_EXTRA", "")
	dir := t.TempDir()
	o := gateOpts(dir, commitBuild(pinA))
	o.GateOnly = true
	mustInit(t, o)
	gate := get(t, dir, gateWorkflowRel)
	_, tail, _ := strings.Cut(gate, "      - name: Check Throcken rules\n")
	step, _, _ := strings.Cut(tail, "\n      - ")
	script := runBlocks(step)[0]
	valid := readRepoFile(t, "../rules/testdata/valid/minimal.json")
	invalid := readRepoFile(t, "../rules/testdata/invalid/v03-missing-summary.json")

	const baseConfig = "version: 1\nrules:\n  path: conf/rules.json\n  template: conf/template.json\n"
	const template = `{"version":1,"clauses":[]}`
	git(t, dir, "init", "-q")
	put(t, dir, ".throcken/control/config.yaml", baseConfig)
	put(t, dir, "conf/rules.json", valid)
	put(t, dir, "conf/template.json", template)
	put(t, dir, "other/rules.json", valid)
	put(t, dir, "other/template.json", template)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	base := git(t, dir, "rev-parse", "HEAD")

	check := func(name string, exit int, wants ...string) {
		t.Helper()
		cmd := exec.Command("bash", "-ec", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "RUNNER_TEMP="+temp, "BASE_SHA="+base, "HEAD_SHA="+git(t, dir, "rev-parse", "HEAD"))
		out, _ := cmd.CombinedOutput()
		if cmd.ProcessState.ExitCode() != exit {
			t.Errorf("%s: want exit %d, got %d: %s", name, exit, cmd.ProcessState.ExitCode(), out)
		}
		for _, w := range wants {
			if !strings.Contains(string(out), w) {
				t.Errorf("%s: missing %q in %s", name, w, out)
			}
		}
	}

	// The change leaves the settings alone: checked, silent.
	check("unchanged", 0)

	// Each setting changes on its own with the original files left valid. The
	// change fails by itself, and the output says the base decided.
	for _, tc := range []struct{ name, config, key, was, now string }{
		{"remove path", "version: 1\nrules:\n  template: conf/template.json\n", "rules.path", "conf/rules.json", "not set"},
		{"redirect path", "version: 1\nrules:\n  path: other/rules.json\n  template: conf/template.json\n", "rules.path", "conf/rules.json", "other/rules.json"},
		{"remove template", "version: 1\nrules:\n  path: conf/rules.json\n", "rules.template", "conf/template.json", "not set"},
		{"redirect template", "version: 1\nrules:\n  path: conf/rules.json\n  template: other/template.json\n", "rules.template", "conf/template.json", "other/template.json"},
	} {
		put(t, dir, ".throcken/control/config.yaml", tc.config)
		check(tc.name, 1,
			"Judged by the base: "+tc.key+" is "+tc.was+" at "+base+" and "+tc.now+" here.",
			"G01: "+tc.key+" changed from "+tc.was+" to "+tc.now)
	}

	// The change also deletes the original registry: still a failure, naming it.
	put(t, dir, ".throcken/control/config.yaml", "version: 1\n")
	if err := os.Remove(filepath.Join(dir, "conf/rules.json")); err != nil {
		t.Fatal(err)
	}
	check("removed path and file", 2, "Judged by the base: rules.path", "E01", "conf/rules.json")
	put(t, dir, "conf/rules.json", invalid)
	check("removed path, bad registry", 1, "V03")

	// A base without a registry leaves the decision to the change.
	git(t, dir, "checkout", "-q", "--orphan", "bare")
	git(t, dir, "rm", "-rqf", ".")
	put(t, dir, "README.md", "x\n")
	git(t, dir, "add", "README.md")
	git(t, dir, "commit", "-qm", "bare base")
	base = git(t, dir, "rev-parse", "HEAD")
	put(t, dir, ".throcken/control/config.yaml", "version: 1\nrules:\n  path: other/rules.json\n")
	put(t, dir, "other/rules.json", invalid)
	check("added registry", 1, "V03")
	if err := os.Remove(filepath.Join(dir, ".throcken/control/config.yaml")); err != nil {
		t.Fatal(err)
	}
	check("no registry anywhere", 0, "Skipping rules check")
}
