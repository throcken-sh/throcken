// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

var defaultEntries = []string{
	"scripts/gate/run.ts",
	"scripts/gate/run.mjs",
	"scripts/gate/run.sh",
	"scripts/gate/run.py",
}

type pkgInfo struct {
	Scripts map[string]string
	// Deps holds dependencies and devDependencies names.
	Deps map[string]struct{}
}

func loadPackage(root string) pkgInfo {
	var raw struct {
		Scripts      map[string]any `json:"scripts"`
		Dependencies map[string]any `json:"dependencies"`
		DevDeps      map[string]any `json:"devDependencies"`
	}
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return pkgInfo{}
	}
	if json.Unmarshal(data, &raw) != nil {
		return pkgInfo{}
	}
	scripts := map[string]string{}
	for k := range raw.Scripts {
		scripts[k] = ""
	}
	deps := map[string]struct{}{}
	for k := range raw.Dependencies {
		deps[k] = struct{}{}
	}
	for k := range raw.DevDeps {
		deps[k] = struct{}{}
	}
	return pkgInfo{Scripts: scripts, Deps: deps}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func workflowFiles(root string) []string {
	dir := filepath.Join(root, ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml") {
			out = append(out, filepath.Join(dir, name))
		}
	}
	sort.Strings(out)
	return out
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func setDiff(need map[string]struct{}, have map[string]struct{}) []string {
	var out []string
	for k := range need {
		if _, ok := have[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// checkGate reports whether a gate entry exists and every deploy job needs
// a gate job, matching harness/newrepo.py check_gate.
func checkGate(root string, release bool, cfg Config) Result {
	name := "gate"
	gcfg := cfg.Gate
	pkg := loadPackage(root)
	var problems, unknown []string

	entryOK := false
	for _, p := range defaultEntries {
		if exists(filepath.Join(root, p)) {
			entryOK = true
			break
		}
	}
	if _, ok := pkg.Scripts["gate"]; ok {
		entryOK = true
	}
	for _, e := range gcfg.Entry {
		if strings.HasPrefix(e, "npm:") {
			if _, ok := pkg.Scripts[e[4:]]; ok {
				entryOK = true
			}
			continue
		}
		if exists(filepath.Join(root, e)) {
			entryOK = true
		}
	}
	if !entryOK {
		problems = append(problems, "no gate entry: add scripts/gate/run.* or an npm `gate` script (or map it in the config)")
	}

	wfFiles := workflowFiles(root)
	if len(wfFiles) == 0 {
		problems = append(problems, "no .github/workflows: nothing runs the gate before a deploy")
	}
	for _, key := range sortedKeys(gcfg.Exempt) {
		if strings.TrimSpace(gcfg.Exempt[key]) == "" {
			problems = append(problems, "exempt "+key+" has no reason")
		}
	}

	deploys := 0
	for _, wf := range wfFiles {
		text := normalizeNewlines(readFile(wf))
		base := filepath.Base(wf)
		if hasYAMLRedirect(text) {
			problems = append(problems, base+": YAML anchors or aliases are not supported, so deploy jobs cannot be checked")
			continue
		}
		jobs := jobsOf(text)
		called := map[string]struct{}{}
		for j, b := range jobs {
			if localGateUse.MatchString(b) {
				called[j] = struct{}{}
			}
		}
		requiredList := gcfg.Jobs[base]
		required := map[string]struct{}{}
		for _, j := range requiredList {
			required[j] = struct{}{}
		}
		gateIDs := map[string]struct{}{}
		for j := range called {
			gateIDs[j] = struct{}{}
		}
		for j := range required {
			gateIDs[j] = struct{}{}
		}
		var missingMapped []string
		for j := range required {
			if _, ok := jobs[j]; !ok {
				missingMapped = append(missingMapped, j)
			}
		}
		sort.Strings(missingMapped)
		for _, j := range missingMapped {
			problems = append(problems, base+": mapped gate job "+j+" does not exist")
		}

		declared := map[string]struct{}{}
		for _, j := range gcfg.DeployJobs[base] {
			declared[j] = struct{}{}
		}

		for _, job := range jobOrder(text) {
			block := jobs[job]
			_, isGate := gateIDs[job]
			_, isDeclared := declared[job]
			if isGate || !(isDeclared || deploySignal.MatchString(block)) {
				continue
			}
			key := base + ":" + job
			if _, ok := gcfg.Exempt[key]; ok {
				continue
			}
			deploys++
			seen := map[string]struct{}{}
			todo := append([]string{}, needsOf(block)...)
			for len(todo) > 0 {
				n := todo[0]
				todo = todo[1:]
				if _, ok := seen[n]; ok {
					continue
				}
				seen[n] = struct{}{}
				todo = append(todo, needsOf(jobs[n])...)
			}
			if len(required) > 0 {
				absent := setDiff(required, seen)
				if len(absent) > 0 {
					problems = append(problems, fmt.Sprintf("%s: job %s deploys but does not need every mapped gate job (missing %s)", base, job, strings.Join(absent, ", ")))
					continue
				}
			} else {
				hit := false
				for j := range seen {
					if _, ok := called[j]; ok {
						hit = true
						break
					}
				}
				if !hit {
					problems = append(problems, fmt.Sprintf("%s: job %s deploys but does not need a job that calls %s", base, job, localGate))
					continue
				}
			}
			chain := append([]string{job}, sortedKeys(seen)...)
			for _, j := range chain {
				for _, cond := range conditions(jobs[j]) {
					if cond.indent == 4 && unsafeIf.MatchString(cond.text) {
						problems = append(problems, fmt.Sprintf("%s: the if on %s (%s) can run after a failed or skipped gate", base, j, clip(cond.text, 60)))
					}
				}
			}
			for _, step := range stepsOf(block) {
				if deploySignal.MatchString(step) {
					for _, cond := range conditions(step) {
						if unsafeIf.MatchString(cond.text) {
							problems = append(problems, fmt.Sprintf("%s: a deploy step in %s runs under `%s`, past a failed earlier step", base, job, clip(cond.text, 60)))
						}
					}
				}
			}
		}
	}

	if gcfg.Deploys != nil && !*gcfg.Deploys {
		why := strings.TrimSpace(gcfg.NoDeployReason)
		if why == "" {
			problems = append(problems, "gate.deploys is false but no_deploy_reason is empty")
		}
		if deploys > 0 {
			problems = append(problems, fmt.Sprintf("gate.deploys is false but %d deploy job(s) were detected", deploys))
		}
		if gcfg.MergeGate != "" {
			wfName, job, _ := strings.Cut(gcfg.MergeGate, ":")
			text := normalizeNewlines(readFile(filepath.Join(root, ".github", "workflows", wfName)))
			_, hasJob := jobsOf(text)[job]
			if !hasJob || !prOn.MatchString(text) {
				problems = append(problems, "merge gate "+gcfg.MergeGate+" is missing or not run on pull requests")
			}
		} else {
			unknown = append(unknown, "gate.deploys is false but no merge_gate names the pull-request job that protects production, so coverage is unverified")
		}
	} else if deploys == 0 && len(wfFiles) > 0 {
		unknown = append(unknown, "no deploy job detected, so what the gate protects is unknown. Declare gate.deploys false with a reason if the repo does not deploy from Actions")
	}

	if release {
		rep, why := releaseReport(root)
		if rep == nil && gcfg.ReleaseEvidence != "external" {
			problems = append(problems, "release evidence: "+why)
		}
	}

	if len(problems) > 0 {
		return result(name, "FAIL", strings.Join(problems, "; "))
	}
	if len(unknown) > 0 {
		return result(name, "UNKNOWN", strings.Join(unknown, "; "))
	}
	tail := fmt.Sprintf("%d deploy job(s) need a gate job", deploys)
	if gcfg.Deploys != nil && !*gcfg.Deploys {
		tail = "declared no deploys: " + gcfg.NoDeployReason
	}
	detail := "gate entry present, " + tail
	if release {
		detail += ", release report for HEAD"
	}
	return result(name, "PASS", detail)
}
