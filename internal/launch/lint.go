// SPDX-License-Identifier: Apache-2.0

package launch

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var (
	attribution = regexp.MustCompile(`(?i)co-authored-by|generated with|🤖|noreply@anthropic`)
	dash        = regexp.MustCompile("[" + string(rune(0x2013)) + string(rune(0x2014)) + "]")
	acceptance  = regexp.MustCompile(`(?i)\b(check|verify|test|tests|accept|acceptance|passes|green|confirm)\b`)
	itemHeader  = regexp.MustCompile(`^Item (\d+)\.`)
	absPath     = regexp.MustCompile(`(~/[\w./@+~-]*[\w/@+~-]|/(?:[\w.@+-]+/)+[\w.@+-]*[\w@+-])`)
	relPath     = regexp.MustCompile(`((?:\./)?(?:ops|bin|docs|scripts|src|app|lib|test|tests|packages|components|pages|public|supabase|infra|prisma|\.github)/[\w./@+-]*[\w/@+-])`)
)

var (
	worktreeSelectors = []string{"new-child", "new-top-level", "current", "active"}
	worktreePrefixes  = []string{"identity:", "id:", "name:", "branch:", "issue:", "path:"}
)

// Input is one lint run. Paths are checked only when Host equals Local.
type Input struct {
	Template     *Template
	Brief        string
	Task         string
	Kind         string
	Repo         string
	Worktree     string
	Host         string
	Local        string
	Item         int
	Creates      []string
	Root         string
	FallbackRepo string
	Home         string
	Exists       func(string) bool
	IsDir        func(string) bool
}

// Result holds lint errors and warnings. Any error fails the launch.
type Result struct {
	Errors   []string
	Warnings []string
}

func (in Input) exists(path string) bool {
	if in.Exists != nil {
		return in.Exists(path)
	}
	_, err := os.Stat(path)
	return err == nil
}

func (in Input) isDir(path string) bool {
	if in.IsDir != nil {
		return in.IsDir(path)
	}
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func (in Input) expand(path string) string {
	if strings.HasPrefix(path, "~/") || path == "~" {
		home := in.Home
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		if path == "~" {
			return home
		}
		return filepath.Join(home, path[2:])
	}
	return path
}

// pyQuote matches Python's repr for the worktree strings the lint reports.
func pyQuote(s string) string {
	if !strings.Contains(s, "'") {
		return "'" + s + "'"
	}
	if !strings.Contains(s, `"`) {
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
}

func (in Input) worktreeDir(worktree string) string {
	if filepath.IsAbs(worktree) {
		return worktree
	}
	if strings.HasPrefix(worktree, "path:") {
		return in.expand(worktree[5:])
	}
	return ""
}

func knownWorktree(worktree string) bool {
	if filepath.IsAbs(worktree) {
		return true
	}
	for _, s := range worktreeSelectors {
		if worktree == s {
			return true
		}
	}
	for _, p := range worktreePrefixes {
		if strings.HasPrefix(worktree, p) {
			return true
		}
	}
	return false
}

func lookbehindOK(text string, start int) bool {
	if start == 0 {
		return true
	}
	r := rune(text[start-1])
	if r >= utf8RuneSelf {
		// The path patterns are ASCII. A non-ASCII predecessor is not in the class.
		return true
	}
	c := text[start-1]
	return !isPathPred(c)
}

const utf8RuneSelf = 0x80

func isPathPred(c byte) bool {
	if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' {
		return true
	}
	switch c {
	case '/', '.', ':', '~', '@', '-':
		return true
	}
	return false
}

func findPaths(re *regexp.Regexp, text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, loc := range re.FindAllStringIndex(text, -1) {
		if !lookbehindOK(text, loc[0]) {
			continue
		}
		m := text[loc[0]:loc[1]]
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

func exempt(path string, creates []string) bool {
	for _, c := range creates {
		if c == path {
			return true
		}
	}
	return false
}

func checkPaths(in Input, text string, bases []string) (missing, unchecked []string) {
	for _, m := range findPaths(absPath, text) {
		if exempt(m, in.Creates) {
			continue
		}
		if !in.exists(in.expand(m)) {
			missing = append(missing, m)
		}
	}
	for _, m := range findPaths(relPath, text) {
		if exempt(m, in.Creates) {
			continue
		}
		if len(bases) == 0 {
			unchecked = append(unchecked, m)
			continue
		}
		found := false
		for _, b := range bases {
			if in.exists(filepath.Join(b, m)) {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, m)
		}
	}
	return missing, unchecked
}

func blockedLine(t *Template, repo string) string {
	msg := ""
	if t != nil {
		msg = strings.TrimSpace(t.BlockedMessage)
	}
	if msg == "" {
		msg = "{repo} is blocked and needs an approver before anyone works on it"
	}
	msg = strings.ReplaceAll(msg, "{repo}", repo)
	if strings.HasPrefix(msg, "blocked-repos:") {
		return msg
	}
	return "blocked-repos: " + msg
}

// Lint checks a brief against the template. Required clauses come from kind
// and repo, never from what an assembler says it emitted.
func Lint(in Input) Result {
	var errors, warnings []string
	task := in.Task
	if utf8.RuneCountInString(strings.TrimSpace(task)) < minTask {
		errors = append(errors, "task-text: task text is too short to brief a worker")
	} else if !acceptance.MatchString(task) {
		warnings = append(warnings, "portable-jobs: the task text names no acceptance check")
	}
	if attribution.MatchString(task) {
		errors = append(errors, "no-ai-attribution: the task text contains AI attribution wording")
	}
	if dash.MatchString(task) {
		errors = append(errors, "plain-voice: the task text contains an em or en dash")
	}
	if in.Item < 1 {
		errors = append(errors, "explicit-worktree-and-item: item must be a positive number")
	}
	taskPart, clauseLines := SplitBrief(in.Brief)
	item := "?"
	if m := itemHeader.FindStringSubmatch(trimPreamble(in.Brief)); m != nil {
		item = m[1]
	} else if in.Item > 0 {
		item = fmt.Sprintf("%d", in.Item)
	}
	required := map[string]bool{}
	for _, id := range RequiredIDs(in.Template, in.Kind, in.Repo) {
		required[id] = true
	}
	for _, c := range in.Template.Clauses {
		if !required[c.ID] {
			continue
		}
		line := clauseLine(c, item)
		ok := false
		for _, got := range clauseLines {
			if got == line {
				ok = true
				break
			}
		}
		req, err := regexp.Compile(c.Require)
		if !ok || err != nil || !req.MatchString(line) {
			errors = append(errors, fmt.Sprintf("clause-missing: %s (rule %s)", c.ID, c.Rule))
		}
	}
	if !contains(in.Template.Hosts, in.Host) {
		errors = append(errors, fmt.Sprintf("host: %s is not one of %s", in.Host, strings.Join(in.Template.Hosts, ", ")))
	}
	wt := in.worktreeDir(in.Worktree)
	if !knownWorktree(in.Worktree) {
		errors = append(errors, fmt.Sprintf("explicit-worktree-and-item: unknown worktree %s", pyQuote(in.Worktree)))
	} else if strings.HasPrefix(in.Worktree, "path:") && !filepath.IsAbs(wt) {
		errors = append(errors, fmt.Sprintf("explicit-worktree-and-item: %s must be an absolute path", pyQuote(in.Worktree)))
	}
	if contains(in.Template.BlockedRepos, RepoName(in.Repo)) {
		errors = append(errors, blockedLine(in.Template, in.Repo))
	}
	local := in.Local
	if local == "" {
		local = in.Host
	}
	if in.Host != local {
		warnings = append(warnings, fmt.Sprintf("paths not checked: %s is not this host", in.Host))
		return Result{Errors: errors, Warnings: warnings}
	}
	if wt != "" && filepath.IsAbs(wt) && !in.isDir(wt) {
		errors = append(errors, fmt.Sprintf("brief-paths-exist: worktree %s does not exist on %s", wt, in.Host))
	}
	miss, _ := checkPaths(in, strings.Join(clauseLines, "\n"), []string{in.Root})
	var taskBases []string
	if wt != "" {
		if in.isDir(wt) {
			taskBases = []string{wt}
		}
	} else {
		fallback := in.FallbackRepo
		if fallback == "" && in.Root != "" {
			fallback = filepath.Base(in.Root)
		}
		if RepoName(in.Repo) == strings.ToLower(fallback) {
			taskBases = []string{in.Root}
		}
	}
	tmiss, unchecked := checkPaths(in, taskPart, taskBases)
	for _, m := range append(miss, tmiss...) {
		errors = append(errors, fmt.Sprintf("brief-paths-exist: %s does not exist on %s", m, in.Host))
	}
	if len(unchecked) > 0 {
		warnings = append(warnings, "relative paths not checked, the worktree does not exist yet: "+strings.Join(unchecked, ", "))
	}
	return Result{Errors: errors, Warnings: warnings}
}

// briefMarker is a tag line some assemblers write above the header, such as
// "NAME-LAUNCH id=0123abcd". It carries no rule text.
var briefMarker = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]* id=[0-9A-Za-z]+$`)

// trimPreamble drops blank lines and at most one marker line from the top of a
// brief, so the header is the first line left. Anything else above the header
// is kept, and then the header is not found.
func trimPreamble(brief string) string {
	marker := false
	for {
		line, rest, found := strings.Cut(brief, "\n")
		text := strings.TrimSpace(line)
		switch {
		case text == "":
		case !marker && briefMarker.MatchString(text):
			marker = true
		default:
			return brief
		}
		if !found {
			return ""
		}
		brief = rest
	}
}

// ParseHeader reads Item, Repo, Worktree, Host and Kind from an assembled brief.
// Fields are split on the header delimiters so a worktree path may contain spaces.
func ParseHeader(brief string) (item int, repo, worktree, host, kind string, ok bool) {
	line, _, _ := strings.Cut(trimPreamble(brief), "\n")
	line = strings.TrimSuffix(line, "\r")
	const (
		pItem = "Item "
		pRepo = ". Repo "
		pWT   = ". Worktree "
		pHost = ". Host "
		pKind = ". Kind "
	)
	if !strings.HasPrefix(line, pItem) || !strings.HasSuffix(line, ".") {
		return 0, "", "", "", "", false
	}
	rest := strings.TrimSuffix(line[len(pItem):], ".")
	itemText, rest, found := strings.Cut(rest, pRepo)
	if !found {
		return 0, "", "", "", "", false
	}
	n := 0
	for _, c := range itemText {
		if c < '0' || c > '9' {
			return 0, "", "", "", "", false
		}
		n = n*10 + int(c-'0')
		if n > 1_000_000_000 {
			return 0, "", "", "", "", false
		}
	}
	repo, rest, found = strings.Cut(rest, pWT)
	if !found {
		return 0, "", "", "", "", false
	}
	worktree, rest, found = strings.Cut(rest, pHost)
	if !found {
		return 0, "", "", "", "", false
	}
	host, kind, found = strings.Cut(rest, pKind)
	if !found {
		return 0, "", "", "", "", false
	}
	if n < 1 || repo == "" || worktree == "" || host == "" || kind == "" {
		return 0, "", "", "", "", false
	}
	return n, repo, worktree, host, kind, true
}

// TaskFromBrief returns the task text between the header and the marker.
func TaskFromBrief(brief string) string {
	head, _ := SplitBrief(trimPreamble(brief))
	_, rest, found := strings.Cut(head, "\n")
	if !found {
		return strings.TrimSpace(head)
	}
	return strings.TrimSpace(rest)
}
