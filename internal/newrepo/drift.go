// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// skipDirs are never searched for drift scripts. Source scans for the keyboard
// and history checks read every folder unless newrepo.exclude names it.
var skipDirs = map[string]struct{}{
	"node_modules": {}, ".git": {}, "dist": {}, "build": {}, ".next": {},
	"out": {}, "Pods": {}, ".dashboard": {},
}

var driftSuffixes = map[string]struct{}{".ts": {}, ".mjs": {}, ".js": {}, ".py": {}, ".sh": {}}

var (
	driftName     = regexp.MustCompile(`(config|auth)-drift`)
	driftTestName = regexp.MustCompile(`\.test\.|test_`)
)

// authDeps are the dependencies that mean the app has accounts.
var authDeps = []string{"better-auth", "@supabase/supabase-js", "@supabase/ssr", "next-auth", "firebase"}

// driftRow is the gate report row the release report must carry.
const driftRow = "config drift check"

func hasAuth(pkg pkgInfo) bool {
	for _, d := range authDeps {
		if _, ok := pkg.Deps[d]; ok {
			return true
		}
	}
	return false
}

// driftCandidates returns the configured scripts that exist, then every
// non-test file named config-drift or auth-drift, in path order.
func driftCandidates(root string, scripts []string) []string {
	var out []string
	for _, p := range scripts {
		if exists(filepath.Join(root, p)) {
			out = append(out, filepath.ToSlash(filepath.Clean(p)))
		}
	}
	// WalkDir does not follow a symlinked root, but Python's rglob does.
	walkRoot := root
	if real, err := filepath.EvalSymlinks(root); err == nil {
		walkRoot = real
	}
	_ = filepath.WalkDir(walkRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if _, skip := skipDirs[d.Name()]; skip && path != walkRoot {
				return filepath.SkipDir
			}
			return nil
		}
		if _, ok := driftSuffixes[filepath.Ext(d.Name())]; !ok {
			return nil
		}
		if !driftName.MatchString(d.Name()) || driftTestName.MatchString(d.Name()) {
			return nil
		}
		if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(walkRoot, path)
		if err == nil {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

// checkConfigDrift ports check_config_drift from l19-hq harness/newrepo.py.
// A repo with no auth dependency has nothing to compare, so it is NA.
func checkConfigDrift(root string, release bool, cfg Config) Result {
	const name = "config-drift"
	if !hasAuth(loadPackage(root)) {
		return result(name, "NA", "no auth dependency in package.json")
	}
	cands := driftCandidates(root, cfg.Drift.Scripts)
	if len(cands) == 0 {
		return result(name, "FAIL", "app has auth but no config-drift or auth-drift script comparing production with staging")
	}
	if release {
		rep, why := releaseReport(root)
		if rep == nil {
			return result(name, "FAIL", "release evidence: "+why)
		}
		if rep.rows[driftRow] != "PASS" {
			return result(name, "FAIL", strings.TrimSpace(filepath.Base(rep.path))+" (release, HEAD) has no PASS config drift row")
		}
	}
	return result(name, "PASS", cands[0])
}
