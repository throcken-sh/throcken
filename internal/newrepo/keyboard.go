// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// keyboardPlatforms are the platforms keyboard-done knows, in report order.
var keyboardPlatforms = []string{"web", "ios", "android"}

// Python's str patterns are Unicode aware and Go's are not, so the patterns
// below spell out what \s and \b mean in Python: every character
// str.isspace accepts, and a word edge decided by letters, digits and _.
const (
	pyS      = `[\t\n\v\f\r\x{1c}-\x{1f} \x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]`
	wordEdge = `(?:^|[^\p{L}\p{N}_])` // \b before a word character
	wordEnd  = `(?:[^\p{L}\p{N}_]|$)` // \b after a word character
)

// ci spells s so that it matches the way Python's re.I does: i also matches
// the dotted and dotless capital and small I, s the long s and k the Kelvin
// sign. Other characters are matched as written.
func ci(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case 'i', 'I':
			b.WriteString("[iIıİ]")
		case 's', 'S':
			b.WriteString("[sSſ]")
		case 'k', 'K':
			b.WriteString("[kKK]")
		default:
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				b.WriteString("[" + string(r|0x20) + string(r&^0x20) + "]")
			} else {
				b.WriteString(regexp.QuoteMeta(string(r)))
			}
		}
	}
	return b.String()
}

func ciAlt(words ...string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = ci(w)
	}
	return "(?:" + strings.Join(out, "|") + ")"
}

var (
	// textInputRe is TEXT_INPUT without its <input alternative.
	textInputRe = regexp.MustCompile(`<textarea` + wordEnd +
		`|` + wordEdge + `(?:TextField|SecureField|TextEditor)` + pyS + `*\(` +
		`|` + wordEdge + `(?:UITextField|UITextView|EditText)` + wordEnd +
		`|<(?:TextInput|Input|Textarea)` + wordEnd)
	// inputSkipRe is the negative lookahead of <input\b(?!...), tried on the
	// text after "<input". A match means the input is not a text field.
	inputSkipRe = regexp.MustCompile(`^[^>]*type=["'](?:checkbox|radio|button|submit|hidden|range|file)["']`)

	doneRe = map[string]*regexp.Regexp{
		"web": regexp.MustCompile(ci("enterkeyhint") + pyS + `*=` + pyS + `*["'{]*` + ciAlt("done", "go", "send", "search", "next", "enter") +
			`|` + ci("returnKeyType") + pyS + `*=` + pyS + `*["'{]+` + ciAlt("done", "go", "send", "search") +
			`|` + ci("InputAccessoryView")),
		"ios": regexp.MustCompile(`ToolbarItemGroup\(` + pyS + `*placement:` + pyS + `*\.keyboard|inputAccessoryView|\.submitLabel\(` + pyS + `*\.(?:done|go|send|search)` +
			`|returnKeyType` + pyS + `*=` + pyS + `*\.(?:done|go|send|search)`),
		"android": regexp.MustCompile(`imeOptions` + pyS + `*=` + pyS + `*["']action(?:Done|Go|Send|Search)|android:imeOptions="action(?:Done|Go|Send|Search)"|ImeAction\.(?:Done|Go|Send|Search)`),
	}
	doneTestSuffix = map[string]map[string]struct{}{
		"web":     {".ts": {}, ".js": {}, ".mjs": {}, ".tsx": {}},
		"ios":     {".swift": {}},
		"android": {".kt": {}, ".java": {}},
	}
	doneTestRe = map[string]*regexp.Regexp{
		"web":     regexp.MustCompile(`\.press\(` + pyS + `*['"]Enter['"]|keyboard\.press\(` + pyS + `*['"]Enter['"]|` + wordEdge + `submitWithEnter` + wordEnd),
		"ios":     regexp.MustCompile(`keyboards[^\n]*buttons\[[^\]]*(?:Done|Return|Go|Send|Search)|KeyboardDone|typeText\([^)]*\\n`),
		"android": regexp.MustCompile(`pressImeActionButton|ImeAction|KEYCODE_ENTER`),
	}
	testPathRe = regexp.MustCompile(`(?i)test|spec`)
	importRe   = regexp.MustCompile(`(?:from` + pyS + `+|import` + pyS + `*\(?` + pyS + `*|require\(` + pyS + `*)["']([^"']+)["']`)
)

func hasTextInput(text string) bool {
	if textInputRe.MatchString(text) {
		return true
	}
	// <input\b(?!...)>: the word edge and the lookahead are checked by hand
	// because RE2 has neither.
	for off := 0; ; {
		i := strings.Index(text[off:], "<input")
		if i < 0 {
			return false
		}
		rest := text[off+i+len("<input"):]
		off += i + 1
		if r, _ := utf8.DecodeRuneInString(rest); rest != "" && (r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)) {
			continue
		}
		if !inputSkipRe.MatchString(rest) {
			return true
		}
	}
}

// pySuffix is pathlib's suffix: a leading dot alone does not start one.
func pySuffix(name string) string {
	i := strings.LastIndex(name, ".")
	if i > 0 && i < len(name)-1 {
		return name[i:]
	}
	return ""
}

// readText is Path.read_text(errors="replace"): invalid bytes become U+FFFD,
// CRLF and a lone CR read as LF, and an unreadable file is empty.
func readText(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	s := strings.ToValidUTF8(string(b), "�")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

var webExts = []string{".ts", ".tsx", ".js", ".mjs", ".jsx"}

var webSet = map[string]struct{}{".ts": {}, ".tsx": {}, ".js": {}, ".mjs": {}, ".jsx": {}}

var keyboardSuffixes = map[string]struct{}{
	".tsx": {}, ".jsx": {}, ".vue": {}, ".svelte": {}, ".html": {},
	".swift": {}, ".kt": {}, ".xml": {}, ".java": {}, ".ts": {}, ".js": {}, ".mjs": {},
}

func inSet(set map[string]struct{}, k string) bool { _, ok := set[k]; return ok }

func hasPart(rel string, f func(string) bool) bool {
	for _, p := range strings.Split(rel, "/") {
		if f(p) {
			return true
		}
	}
	return false
}

// pyResolve is Path.resolve() for an absolute path: symlinks are followed,
// .. steps up from the resolved prefix and missing components are kept.
func pyResolve(p string) string {
	pending := strings.Split(p, "/")
	resolved := ""
	links := 0
	for len(pending) > 0 {
		name := pending[0]
		pending = pending[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			if i := strings.LastIndex(resolved, "/"); i >= 0 {
				resolved = resolved[:i]
			}
			continue
		}
		next := resolved + "/" + name
		if target, err := os.Readlink(next); err == nil {
			if links++; links > 255 {
				return next + "/" + strings.Join(pending, "/")
			}
			if strings.HasPrefix(target, "/") {
				resolved = ""
			}
			pending = append(strings.Split(target, "/"), pending...)
			continue
		}
		resolved = next
	}
	if resolved == "" {
		return "/"
	}
	return resolved
}

// pyJoin is Path / str: an absolute right side replaces the left.
func pyJoin(base, rel string) string {
	if strings.HasPrefix(rel, "/") {
		return rel
	}
	return base + "/" + rel
}

// webHelpers returns the web code files that a web test imports by path, so a
// shared e2e helper carries the action key. Imports are resolved by path only
// and stay within the web family, as in the Python check.
func webHelpers(real string, tests, code []string, read func(string) string) []string {
	isTest := map[string]struct{}{}
	for _, t := range tests {
		isTest[t] = struct{}{}
	}
	web := map[string]string{}
	for _, p := range code {
		if inSet(webSet, pySuffix(filepath.Base(p))) {
			web[pyResolve(real+"/"+p)] = p
		}
	}
	var found []string
	have := map[string]struct{}{}
	for _, t := range tests {
		if !inSet(webSet, pySuffix(filepath.Base(t))) {
			continue
		}
		dir := real
		if i := strings.LastIndex(t, "/"); i >= 0 {
			dir = real + "/" + t[:i]
		}
		for _, m := range importRe.FindAllStringSubmatch(read(t), -1) {
			spec := m[1]
			var bases []string
			switch {
			case strings.HasPrefix(spec, "."):
				bases = append(bases, pyResolve(pyJoin(dir, spec)))
			case strings.HasPrefix(spec, "@/") || strings.HasPrefix(spec, "~/"):
				bases = append(bases, pyResolve(pyJoin(real+"/src", spec[2:])), pyResolve(pyJoin(real, spec[2:])))
			}
			for _, base := range bases {
				cands := []string{base}
				for _, e := range webExts {
					cands = append(cands, base+e)
				}
				for _, e := range webExts {
					cands = append(cands, base+"/index"+e)
				}
				for _, c := range cands {
					p, ok := web[c]
					if !ok {
						continue
					}
					if _, dup := isTest[p]; dup {
						continue
					}
					if _, dup := have[p]; dup {
						continue
					}
					have[p] = struct{}{}
					found = append(found, p)
				}
			}
		}
	}
	return found
}

// checkKeyboardDone ports check_keyboard_done from l19-hq harness/newrepo.py:
// an app with a text input gives the keyboard a visible Done or action key,
// and a test on the same platform presses it. A platform with no text input,
// or one the config leaves out, is skipped, and a repo with none is NA.
func checkKeyboardDone(root string, release bool, cfg Config) Result {
	const name = "keyboard-done"
	on := map[string]bool{}
	for _, p := range keyboardPlatforms {
		on[p] = len(cfg.Keyboard.Platforms) == 0
	}
	for _, p := range cfg.Keyboard.Platforms {
		on[p] = true
	}
	real := root
	if r, err := filepath.EvalSymlinks(root); err == nil {
		real = r
	}
	if abs, err := filepath.Abs(real); err == nil {
		real = abs
	}
	texts := map[string]string{}
	read := func(rel string) string {
		if s, ok := texts[rel]; ok {
			return s
		}
		s := readText(filepath.Join(real, filepath.FromSlash(rel)))
		texts[rel] = s
		return s
	}
	all := findFiles(root, keyboardSuffixes, cfg.sourceExcludes())
	surfaces := map[string][]string{}
	var code []string
	for _, p := range all {
		ext := pySuffix(filepath.Base(p))
		if !inSet(keyboardSuffixes, ext) {
			continue
		}
		switch ext {
		case ".tsx", ".jsx", ".vue", ".svelte", ".html":
			surfaces["web"] = append(surfaces["web"], p)
		case ".swift":
			if !hasPart(p, func(s string) bool { return strings.Contains(s, "Tests") }) {
				surfaces["ios"] = append(surfaces["ios"], p)
			}
		}
		switch ext {
		case ".kt", ".xml", ".java":
			if !hasPart(p, func(s string) bool { return strings.Contains(strings.ToLower(s), "test") }) {
				surfaces["android"] = append(surfaces["android"], p)
			}
		}
		switch ext {
		case ".swift", ".ts", ".js", ".mjs", ".tsx", ".kt", ".java":
			code = append(code, p)
		}
	}
	withInputs := map[string][]string{}
	found0 := false
	for _, plat := range keyboardPlatforms {
		if !on[plat] {
			continue
		}
		for _, p := range surfaces[plat] {
			if hasTextInput(read(p)) {
				withInputs[plat] = append(withInputs[plat], p)
				found0 = true
			}
		}
	}
	if !found0 {
		if len(cfg.Keyboard.Platforms) > 0 {
			return result(name, "NA", "no text input found in "+strings.Join(cfg.Keyboard.Platforms, ", "))
		}
		return result(name, "NA", "no text input found")
	}
	var tests []string
	for _, p := range code {
		if testPathRe.MatchString(p) {
			tests = append(tests, p)
		}
	}
	tests = append(tests, webHelpers(real, tests, code, read)...)
	var problems, parts []string
	for _, plat := range keyboardPlatforms {
		srcs := withInputs[plat]
		if len(srcs) == 0 {
			continue
		}
		var joined []string
		for _, p := range surfaces[plat] {
			joined = append(joined, read(p))
		}
		if doneRe[plat].MatchString(strings.Join(joined, "\n")) {
			parts = append(parts, plat+" affordance")
		} else {
			problems = append(problems, plat+" has text inputs ("+srcs[0]+") but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions)")
		}
		found := false
		for _, p := range tests {
			if inSet(doneTestSuffix[plat], pySuffix(filepath.Base(p))) && doneTestRe[plat].MatchString(read(p)) {
				found = true
				break
			}
		}
		if found {
			parts = append(parts, plat+" test")
		} else {
			problems = append(problems, "no "+plat+" test presses the keyboard action key")
		}
	}
	if len(problems) > 0 {
		return result(name, "FAIL", strings.Join(problems, "; "))
	}
	return result(name, "PASS", strings.Join(parts, ", "))
}
