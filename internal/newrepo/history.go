// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// webDeps are the dependencies that mean the repo has a web UI.
var webDeps = []string{"next", "vite", "react", "react-dom", "vue", "svelte", "astro"}

var historySpecName = regexp.MustCompile(`history\.spec\.`)

// defaultNativeDriver is where the scaffold keeps the native history driver.
const defaultNativeDriver = "scripts/gate/native-history.sh"

// platforms is what the repo ships, read from the tree and package.json.
type platforms struct {
	web, ios, android bool
}

func detectPlatforms(root string) platforms {
	pkg := loadPackage(root)
	var p platforms
	for _, d := range webDeps {
		if _, ok := pkg.Deps[d]; ok {
			p.web = true
		}
	}
	p.ios = isDir(filepath.Join(root, "ios"))
	if !p.ios {
		if entries, err := os.ReadDir(root); err == nil {
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".xcodeproj") {
					p.ios = true
				}
			}
		}
	}
	p.android = isDir(filepath.Join(root, "android"))
	return p
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// findFiles lists regular files under root with one of the suffixes, as
// slash paths relative to root, in path order. Skipped directories are not
// entered.
func findFiles(root string, suffixes map[string]struct{}, exclude []string) []string {
	var out []string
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
			if rel, err := filepath.Rel(walkRoot, path); err == nil && slices.Contains(exclude, filepath.ToSlash(rel)) {
				return filepath.SkipDir
			}
			return nil
		}
		if _, ok := skipDirs[d.Name()]; ok {
			return nil
		}
		if _, ok := suffixes[pySuffix(d.Name())]; !ok {
			return nil
		}
		if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
			return nil
		}
		if rel, err := filepath.Rel(walkRoot, path); err == nil {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

func slashClean(p string) string { return filepath.ToSlash(filepath.Clean(p)) }

// checkMobileHistory ports check_mobile_history from l19-hq harness/newrepo.py:
// canceled edge drags keep state, committed ones move once, and Back and
// Forward work. A repo with no web UI and no ios/ or android/ shell is NA, and
// each native platform the repo lacks is skipped.
func checkMobileHistory(root string, release bool, cfg Config) Result {
	const name = "mobile-history"
	pl := detectPlatforms(root)
	if !pl.web && !pl.ios && !pl.android {
		return result(name, "NA", "no web UI and no ios/ or android/ shell")
	}
	hcfg := cfg.History
	var problems, parts []string
	if pl.web {
		var specs []string
		if len(hcfg.WebSpecs) > 0 {
			for _, p := range hcfg.WebSpecs {
				if exists(filepath.Join(root, p)) {
					specs = append(specs, slashClean(p))
				}
			}
		} else {
			for _, p := range findFiles(root, map[string]struct{}{".ts": {}, ".js": {}, ".mjs": {}}, cfg.sourceExcludes()) {
				if historySpecName.MatchString(filepath.Base(p)) {
					specs = append(specs, p)
				}
			}
		}
		var texts []string
		for _, p := range specs {
			texts = append(texts, readFile(filepath.Join(root, p)))
		}
		text := strings.Join(texts, "\n")
		need := []struct{ key, desc string }{
			{"touchCancel", "a canceled touch"}, {"touchEnd", "a completed touch"},
			{"goBack", "browser Back"}, {"goForward", "browser Forward"},
		}
		var missing []string
		for _, n := range need {
			if !strings.Contains(text, n.key) {
				missing = append(missing, n.desc)
			}
		}
		switch {
		case len(specs) == 0:
			problems = append(problems, "web app has no history spec: reverse edge drags from both edges, then Back and Forward")
		case len(missing) > 0:
			problems = append(problems, "history spec "+specs[0]+" lacks "+strings.Join(missing, ", "))
		default:
			parts = append(parts, "web spec "+specs[0])
		}
	}
	for _, np := range []struct {
		name string
		on   bool
		cfg  NativeHistory
	}{{"ios", pl.ios, hcfg.IOS}, {"android", pl.android, hcfg.Android}} {
		if !np.on {
			continue
		}
		driver := np.cfg.Driver
		if driver == "" {
			driver = defaultNativeDriver
		}
		driver = slashClean(driver)
		if !exists(filepath.Join(root, driver)) {
			problems = append(problems, np.name+"/ shell has no native history driver ("+driver+")")
			continue
		}
		if release {
			trace := np.cfg.Trace
			if trace == "" {
				trace = evidenceDir + "/native-history-" + np.name + ".json"
			}
			trace = slashClean(trace)
			dec := json.NewDecoder(bytes.NewReader([]byte(readFile(filepath.Join(root, trace)))))
			dec.UseNumber()
			var data any
			// Python's json.loads wants end of input after the value, so a
			// second Decode must hit EOF: More alone misses a stray ] or }.
			if err := dec.Decode(&data); err != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
				problems = append(problems, trace+" missing or not JSON")
				continue
			}
			commit := ""
			if m, ok := data.(map[string]any); ok {
				commit = pyStr(m["commit"], m["commit"] != nil || hasKey(m, "commit"))
			}
			if !evidenceCurrent(root, commit) {
				problems = append(problems, np.name+": trace commit is not HEAD or evidence-only behind it")
				continue
			}
			if msg := nativeHistoryError(data, np.name); msg != "" {
				problems = append(problems, np.name+": "+msg)
				continue
			}
		}
		part := np.name + " driver"
		if release {
			part += " and observed trace"
		}
		parts = append(parts, part)
	}
	if len(problems) > 0 {
		return result(name, "FAIL", strings.Join(problems, "; "))
	}
	return result(name, "PASS", strings.Join(parts, ", "))
}

func hasKey(m map[string]any, k string) bool { _, ok := m[k]; return ok }

// pyStr mirrors str(v) closely enough for the commit comparison: strings
// pass through, numbers keep their literal and everything else gets a
// value that is never a commit prefix.
func pyStr(v any, present bool) string {
	if !present {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	}
	return "\x00"
}

// pyNum reports whether v equals n the way Python's == does: numbers by
// value and booleans as 0 and 1.
func pyNum(v any, n int) bool {
	switch x := v.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(x.String(), 64)
		return err == nil && f == float64(n)
	case bool:
		return (x && n == 1) || (!x && n == 0)
	}
	return false
}

// nativeHistoryError has the contract of the scaffold's native-history.ts.
// It returns the error text, or "" when the trace is sound.
func nativeHistoryError(data any, platform string) string {
	m, ok := data.(map[string]any)
	if !ok || m["platform"] != platform {
		return "wrong or missing platform"
	}
	for _, side := range []string{"left", "right"} {
		edge, ok := m[side].(map[string]any)
		if !ok {
			return side + " edge evidence missing"
		}
		for _, k := range []string{"preview", "reversed", "committed"} {
			switch edge[k].(type) {
			case string, map[string]any:
			default:
				return side + " edge evidence missing"
			}
		}
		want := "previous"
		if platform == "ios" && side == "right" {
			want = "next"
		}
		rev, rok := edge["reversed"].(map[string]any)
		com, cok := edge["committed"].(map[string]any)
		if !rok || !cok {
			return side + " edge evidence missing"
		}
		if edge["preview"] != want || com["route"] != want {
			return side + " preview or destination is not " + want
		}
		if rev["route"] != "current" || rev["draftRetained"] != true || !pyNum(rev["transitions"], 0) || !pyNum(rev["refreshes"], 0) {
			return side + " reversed drag did not keep the page, draft and zero transitions"
		}
		if !pyNum(com["transitions"], 1) {
			return side + " committed drag did not move exactly once"
		}
	}
	fwd, ok := m["forward"].(map[string]any)
	if !ok || !nonBlankName(fwd) || fwd["route"] != "current" || !pyNum(fwd["transitions"], 1) {
		return "accessible Forward control evidence missing"
	}
	return ""
}

// nonBlankName is str(v.get("accessibleName", "")).strip() != "": a missing
// key is blank, a string is blank when only whitespace, and any other JSON
// value (null, number, list) stringifies to something nonblank.
func nonBlankName(fwd map[string]any) bool {
	v, ok := fwd["accessibleName"]
	if !ok {
		return false
	}
	if s, isStr := v.(string); isStr {
		return strings.TrimSpace(s) != ""
	}
	return true
}
