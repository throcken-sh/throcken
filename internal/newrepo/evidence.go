// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const evidenceDir = "docs/gate"

var (
	reportCommit   = regexp.MustCompile("(?m)^- Commit: `([0-9a-f]{7,40})`")
	reportMode     = regexp.MustCompile(`(?m)^- Mode: (\w+)`)
	reportFinished = regexp.MustCompile(`(?m)^- Finished: (\S+)`)
	reportRow      = regexp.MustCompile(`(?m)^\|\s*([^|]+?)\s*\|\s*(PASS|FAIL)\s*\|`)
)

type gateReport struct {
	path     string
	commit   string
	mode     string
	finished string
	pass     bool
	rows     map[string]string
}

func readFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

func git(root string, args ...string) (string, int) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	code := 0
	if err != nil {
		code = 1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	return strings.TrimSpace(string(out)), code
}

func headOf(root string) string {
	out, _ := git(root, "rev-parse", "HEAD")
	return out
}

// evidenceCurrent reports whether commit is HEAD, or an ancestor of HEAD
// with only docs/gate/ changes since. A report is committed after the run
// it records, so HEAD moves past the commit it names.
func evidenceCurrent(root, commit string) bool {
	head := headOf(root)
	if head == "" || commit == "" {
		return false
	}
	if strings.HasPrefix(head, commit) || strings.HasPrefix(commit, head) {
		return true
	}
	if _, code := git(root, "merge-base", "--is-ancestor", commit, head); code != 0 {
		return false
	}
	changed, _ := git(root, "diff", "--name-only", commit+".."+head)
	if changed == "" {
		return false
	}
	for _, p := range strings.Fields(changed) {
		if !strings.HasPrefix(p, evidenceDir+"/") {
			return false
		}
	}
	return true
}

func parseReport(path string) gateReport {
	text := readFile(path)
	r := gateReport{path: path, rows: map[string]string{}}
	if m := reportCommit.FindStringSubmatch(text); m != nil {
		r.commit = m[1]
	}
	if m := reportMode.FindStringSubmatch(text); m != nil {
		r.mode = m[1]
	}
	if m := reportFinished.FindStringSubmatch(text); m != nil {
		r.finished = m[1]
	}
	r.pass = strings.Contains(text, "**Result: PASS**")
	for _, m := range reportRow.FindAllStringSubmatch(text, -1) {
		r.rows[m[1]] = m[2]
	}
	return r
}

// releaseReport returns the newest PASS report in release mode whose commit
// is HEAD or evidence-only behind it. Local-mode and stale reports never
// qualify.
func releaseReport(root string) (*gateReport, string) {
	dir := filepath.Join(root, evidenceDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, "no " + evidenceDir + "/*.md report"
	}
	var reports []gateReport
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		reports = append(reports, parseReport(filepath.Join(dir, e.Name())))
	}
	if len(reports) == 0 {
		return nil, "no " + evidenceDir + "/*.md report"
	}
	var release []gateReport
	for _, r := range reports {
		if strings.ToLower(r.mode) == "release" {
			release = append(release, r)
		}
	}
	if len(release) == 0 {
		return nil, "no release-mode report (local reports compare fixtures, not staging and production)"
	}
	var current []gateReport
	for _, r := range release {
		if evidenceCurrent(root, r.commit) {
			current = append(current, r)
		}
	}
	if len(current) == 0 {
		return nil, "no release-mode report for HEAD (stale, or code changed after the run)"
	}
	best := current[0]
	for _, r := range current[1:] {
		if r.finished > best.finished || (r.finished == best.finished && r.path > best.path) {
			best = r
		}
	}
	if !best.pass {
		return nil, "newest release report " + filepath.Base(best.path) + " does not say PASS"
	}
	return &best, ""
}
