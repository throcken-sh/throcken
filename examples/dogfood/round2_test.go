// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const window11 = `[{"number":11,"state":"closed","title":"w","closed_at":"2026-12-10T10:30:00Z","user":"%s","body":%q},{"number":12,"state":"closed","title":"t","closed_at":"2026-12-11T11:10:00Z","user":"x","body":""}]`

// TestB4Backlog: a Backlog.md claim is judged through its window issue, found by
// the body marker. A claim whose issue cannot be resolved fails, never skipped.
func TestB4Backlog(t *testing.T) {
	expect(t, fixture(t), 4, "pass") // the record carries no issue field
	for name, issues := range map[string]string{
		"no marker":      fmt.Sprintf(window11, "queen-a", "no marker here"),
		"stranger":       fmt.Sprintf(window11, "stranger", "<!-- throcken:task key=bl-demo-1 -->"),
		"other key":      fmt.Sprintf(window11, "queen-a", "<!-- throcken:task key=bl-demo-9 -->"),
		"sticky marker":  fmt.Sprintf(window11, "queen-a", "<!-- throcken:claim v1 key=bl-demo-1 -->"),
		"marker line 2":  fmt.Sprintf(window11, "queen-a", "intro\n<!-- throcken:task key=bl-demo-1 -->"),
		"over 200 bytes": fmt.Sprintf(window11, "queen-a", "<!-- throcken:task key=bl-demo-1 -->"+strings.Repeat(" ", 200)),
	} {
		d := fixture(t)
		put(t, d, "issues.json", issues)
		t.Log(name)
		expect(t, d, 4, "fail") // also: only the first line, cut at 200 bytes, is read
	}
	d := fixture(t)
	put(t, d, "claims/bl-demo-1/a1.json", strings.Replace(rec("bl-demo-1", "DEMO-1", "queen-a", "2026-12-10T09:00:00Z", "2026-12-10T09:30:00Z", "2026-12-10T11:30:00Z"), `"expires_at"`, `"issue":11,"expires_at"`, 1))
	put(t, d, "issues.json", fmt.Sprintf(window11, "queen-a", "no marker here"))
	expect(t, d, 4, "fail") // a hand-set issue field on a backlog record is not used
	e := fixture(t)
	put(t, e, "issues.json", strings.Replace(fmt.Sprintf(window11, "queen-a", "<!-- throcken:task key=bl-demo-1 -->"), `{"number":12,`, `{"number":13,"state":"open","title":"w","user":"queen-b","body":"<!-- throcken:task key=bl-demo-1 -->"},{"number":12,`, 1))
	expect(t, e, 4, "fail") // two window issues of one key
}

func sticky(login, key string, more bool, edits ...string) string {
	return fmt.Sprintf(`[{"login":%q,"body":"<!-- throcken:claim v1 key=%s -->\nbody","more":%v,"edits":[%s]}]`, login, key, more, strings.Join(edits, ","))
}

func edit(created, edited string) string {
	if edited == "" {
		return fmt.Sprintf(`{"editor":"queen-a","createdAt":%q,"editedAt":null}`, created)
	}
	return fmt.Sprintf(`{"editor":"queen-a","createdAt":%q,"editedAt":%q}`, created, edited)
}

// TestB4ScopeEdits: a scope shows as an edit of the sticky comment within 16
// minutes of scoped_at; later edits (renewals, the release) do not stand in.
func TestB4ScopeEdits(t *testing.T) {
	later := edit("2026-12-10T10:21:00Z", "")
	for name, c := range map[string]struct{ edits, want string }{
		"15 minutes then hours later":  {sticky("queen-a", "bl-demo-1", false, later, edit("2026-12-10T09:25:00Z", "")), "pass"},
		"17 minutes then hours later":  {sticky("queen-a", "bl-demo-1", false, later, edit("2026-12-10T09:27:00Z", "")), "fail"},
		"only the release edit":        {sticky("queen-a", "bl-demo-1", false, later), "fail"},
		"no edit":                      {sticky("queen-a", "bl-demo-1", false), "fail"},
		"edit before the scope":        {sticky("queen-a", "bl-demo-1", false, later, edit("2026-12-10T09:05:00Z", "")), "fail"},
		"editedAt wins over createdAt": {sticky("queen-a", "bl-demo-1", false, later, edit("2026-12-10T10:00:00Z", "2026-12-10T09:12:00Z")), "pass"},
		"stranger edits":               {sticky("stranger", "bl-demo-1", false, later, edit("2026-12-10T09:12:00Z", "")), "fail"},
		"other key":                    {sticky("queen-a", "bl-demo-9", false, later, edit("2026-12-10T09:12:00Z", "")), "fail"},
		"human edits":                  {sticky("queen-a", "bl-demo-1", false, later, strings.Replace(edit("2026-12-10T09:12:00Z", ""), "queen-a", "stranger", 1)), "fail"},
		"history cut short":            {sticky("queen-a", "bl-demo-1", true, later, edit("2026-12-10T09:12:00Z", "")), "fail"},
		"edit without a time":          {sticky("queen-a", "bl-demo-1", false, later, `{"createdAt":null,"editedAt":null}`), "fail"},
	} {
		t.Run(name, func(t *testing.T) {
			d := fixture(t)
			put(t, d, "edits/11.json", c.edits)
			expect(t, d, 4, c.want)
		})
	}
}

// TestB4ScopesNotMasked: two scopes of one claim each need their own edit.
func TestB4ScopesNotMasked(t *testing.T) {
	d := fixture(t)
	first := rec("bl-demo-1", "DEMO-1", "queen-a", "2026-12-10T09:00:00Z", "2026-12-10T09:10:00Z", "2026-12-10T11:00:00Z")
	second := strings.Replace(rec("bl-demo-1", "DEMO-1", "queen-a", "2026-12-10T09:00:00Z", "2026-12-10T10:00:00Z", "2026-12-10T12:00:00Z"), `"expires_at"`, `"scoped_at":"2026-12-10T10:00:00Z","expires_at"`, 1)
	second = strings.Replace(second, `"paths":[]`, `"paths":["src"]`, 1)
	first = strings.Replace(strings.Replace(first, `"expires_at"`, `"scoped_at":"2026-12-10T09:10:00Z","expires_at"`, 1), `"paths":[]`, `"paths":["src"]`, 1)
	put(t, d, "claims/bl-demo-1/a1.json", first)
	put(t, d, "claims/bl-demo-1/a2.json", second)
	put(t, d, "edits/11.json", sticky("queen-a", "bl-demo-1", false, edit("2026-12-10T09:11:00Z", ""), edit("2026-12-10T10:21:00Z", "")))
	expect(t, d, 4, "fail") // the second scope has no edit within 16 minutes
	put(t, d, "edits/11.json", sticky("queen-a", "bl-demo-1", false, edit("2026-12-10T09:11:00Z", ""), edit("2026-12-10T10:05:00Z", ""), edit("2026-12-10T10:21:00Z", "")))
	expect(t, d, 4, "pass")
}

// TestB4NeedsEveryInput: line 4 fails when the log, the edits, the timelines or
// the issues are missing or bad, not only when claims are.
func TestB4NeedsEveryInput(t *testing.T) {
	for _, c := range []struct {
		name string
		mut  func(t *testing.T, d string)
	}{
		{"missing log", func(t *testing.T, d string) { os.Remove(filepath.Join(d, "claim-log.jsonl")) }},
		{"bad log line", func(t *testing.T, d string) { appendTo(t, d, "claim-log.jsonl", "garbage\n") }},
		{"missing edits", func(t *testing.T, d string) { os.RemoveAll(filepath.Join(d, "edits")) }},
		{"bad edits file", func(t *testing.T, d string) { put(t, d, "edits/13.json", "nope") }},
		{"odd edits name", func(t *testing.T, d string) { put(t, d, "edits/x.json", "[]") }},
		{"missing issues", func(t *testing.T, d string) { os.Remove(filepath.Join(d, "issues.json")) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := fixture(t)
			c.mut(t, d)
			expect(t, d, 4, "fail")
		})
	}
}

// TestB1Clip: only the part of an overlap from day 3 on is judged.
func TestB1Clip(t *testing.T) {
	d := fixture(t)
	for day := 10; day <= 22; day++ { // renewed daily, so held from day 2 to day 14
		for _, h := range []string{"a", "b"} {
			at := fmt.Sprintf("2026-12-%02dT09:00:00Z", day)
			end := fmt.Sprintf("2026-12-%02dT20:00:00Z", day)
			put(t, d, fmt.Sprintf("claims/bl-demo-9/%s%d.json", h, day), rec("bl-demo-9", "DEMO-9", "queen-"+h, "2026-12-10T09:00:00Z", at, end))
		}
	}
	expect(t, d, 1, "fail")
	e := fixture(t)
	put(t, e, "claims/bl-demo-9/a.json", rec("bl-demo-9", "DEMO-9", "queen-a", "2026-12-10T20:00:00Z", "2026-12-10T20:00:00Z", "2026-12-11T00:20:00Z"))
	put(t, e, "claims/bl-demo-9/b.json", rec("bl-demo-9", "DEMO-9", "queen-b", "2026-12-10T20:30:00Z", "2026-12-10T20:30:00Z", "2026-12-11T04:00:00Z"))
	expect(t, e, 1, "pass") // 20 minutes of overlap left after day 3 starts
	put(t, e, "claims/bl-demo-9/a.json", rec("bl-demo-9", "DEMO-9", "queen-a", "2026-12-10T20:00:00Z", "2026-12-10T20:00:00Z", "2026-12-11T04:00:00Z"))
	expect(t, e, 1, "fail") // 4 hours left
	f := fixture(t)
	put(t, f, "prs.json", `[{"number":1,"commits":[],"state":"closed","title":"DEMO-1 one","user":"queen-a","created_at":"2026-12-13T09:00:00Z","closed_at":"2026-12-13T09:10:00Z"},{"number":2,"commits":[],"state":"closed","title":"DEMO-1 two","user":"queen-b","created_at":"2026-12-13T09:05:00Z","closed_at":"2026-12-13T09:15:00Z"}]`)
	expect(t, f, 1, "fail") // pull requests count at any length
}

func prs(body, commit string) string {
	return fmt.Sprintf(`[{"number":31,"state":"closed","title":"Fix the sample sync","user":"queen-a","head":"work","created_at":"2026-12-10T09:20:00Z","closed_at":"2026-12-10T10:00:00Z","merged_at":"2026-12-10T10:00:00Z","body":%q,"commits":[%q]}]`, body, commit)
}

// TestTrailers: a pull request names its task by trailer or Closes in its body
// or commit messages, as well as by title and branch.
func TestTrailers(t *testing.T) {
	d := fixture(t)
	put(t, d, "prs.json", prs("Fixes the sync.\n\nThrocken-Task: bl-demo-1", ""))
	expect(t, d, 5, "pass") // merged 10:00, released 10:20
	put(t, d, "claim-log.jsonl", `{"v":1,"key":"bl-demo-1","holder":"queen-a","reason":"merged","at":"2026-12-10T10:26:00Z"}`+"\n")
	expect(t, d, 5, "fail") // and counted: released late
	e := fixture(t)
	put(t, e, "prs.json", prs("", "Fix\n\nthrocken-task: BL-DEMO-1\n"))
	expect(t, e, 5, "pass") // commit message trailer, case folded
	f := fixture(t)
	put(t, f, "prs.json", `[{"number":31,"state":"closed","title":"Fix","user":"queen-b","created_at":"2026-12-11T09:20:00Z","merged_at":"2026-12-11T10:50:00Z","commits":["Fix\n\nCloses #12"]}]`)
	expect(t, f, 5, "pass") // issue 12 released at 11:00
	g := fixture(t)
	put(t, g, "prs.json", prs("", "Fix\n\nThrocken-Task: bl-demo-9"))
	expect(t, g, 8, "fail") // a queen PR naming an unclaimed task by trailer
	h := fixture(t)
	put(t, h, "prs.json", prs("see DEMO-9 and bl-demo-9 for context", "mentions bl-demo-9"))
	expect(t, h, 8, "pass") // prose is not a trailer
	i := fixture(t)
	put(t, i, "prs.json", prs(strings.Repeat("x", maxText), ""))
	for _, n := range []int{1, 5, 8} {
		expect(t, i, n, "fail") // a body over the cap may hide a trailer
	}
}

// TestTrailerLastParagraph: a trailer counts only in the last paragraph of the
// body or of a commit message, so on line 3 a mid-body example excuses nothing
// and a final-paragraph trailer does.
func TestTrailerLastParagraph(t *testing.T) {
	for name, c := range map[string]struct{ body, commit, want string }{
		"plain body":         {"Docs.\n\nThrocken-Task: bl-demo-1\n", "", "pass"},
		"plain commit":       {"", "Docs\n\nThrocken-Task: bl-demo-1", "pass"},
		"mid-body example":   {"Docs.\n\nThrocken-Task: bl-demo-1\n\nMore prose.\n", "", "fail"},
		"tilde fence":        {"Docs.\n\n~~~\nThrocken-Task: bl-demo-1\n~~~\n\nMore prose.", "", "fail"},
		"nested fence":       {"Docs.\n\n````md\n```\nThrocken-Task: bl-demo-1\n```\n````\n\nMore prose.", "", "fail"},
		"mid-commit example": {"", "Docs\n\nThrocken-Task: bl-demo-1\n\nMore prose.", "fail"},
		"unclosed fence":     {"Docs.\n\n```\nunclosed", "Docs\n\nThrocken-Task: bl-demo-1", "pass"},
		"crlf body":          {"Docs.\r\n\r\nThrocken-Task: bl-demo-1\r\n", "", "pass"},
		"trailing blanks":    {"Docs.\n\nThrocken-Task: bl-demo-1  \n \n\n", "", "pass"},
		"no blank line":      {"Throcken-Task: bl-demo-1", "", "pass"},
	} {
		t.Run(name, func(t *testing.T) {
			d := fixture(t)
			put(t, d, "prs.json", prs(c.body, c.commit))
			appendTo(t, d, "claim-log.jsonl", strings.Repeat(`{"v":1,"key":"bl-demo-1","holder":"queen-a","reason":"expired","at":"2026-12-12T10:00:00Z"}`+"\n", 4))
			expect(t, d, 3, c.want)
		})
	}
}

// TestCommitsFetched: a PR row with no commits list, or null, or 250 commits,
// may hide a trailer, so the lines that need PRs fail.
func TestCommitsFetched(t *testing.T) {
	row := func(commits string) string {
		return `[{"number":31,"state":"closed","title":"DEMO-1 Fix","user":"queen-a","created_at":"2026-12-10T09:20:00Z","closed_at":"2026-12-10T10:00:00Z","merged_at":"2026-12-10T10:00:00Z"` + commits + `}]`
	}
	for name, c := range map[string]struct{ json, want string }{
		"missing": {row(""), "fail"},
		"null":    {row(`,"commits":null`), "fail"},
		"empty":   {row(`,"commits":[]`), "pass"},
		"249":     {row(`,"commits":[` + strings.TrimSuffix(strings.Repeat(`"c",`, 249), ",") + `]`), "pass"},
		"250":     {row(`,"commits":[` + strings.TrimSuffix(strings.Repeat(`"c",`, 250), ",") + `]`), "fail"},
	} {
		t.Run(name, func(t *testing.T) {
			d := fixture(t)
			put(t, d, "prs.json", c.json)
			expect(t, d, 5, c.want)
		})
	}
}

// TestPRsFile: one JSON array; two arrays back to back are refused, and
// prs.json may be larger than 64 KiB.
func TestPRsFile(t *testing.T) {
	d := fixture(t)
	b, _ := os.ReadFile(filepath.Join(d, "prs.json"))
	put(t, d, "prs.json", string(b)+string(b))
	expect(t, d, 5, "fail")
	e := fixture(t)
	pad := strings.Repeat(`{"number":%d,"commits":[],"state":"open","title":"pad","user":"z","created_at":"2026-12-10T09:20:00Z"},`, 1)
	var sb strings.Builder
	sb.WriteString("[")
	for n := 100; sb.Len() < 200<<10; n++ {
		fmt.Fprintf(&sb, pad, n)
	}
	sb.WriteString(strings.TrimSuffix(strings.TrimSpace(string(b)), "]")[1:] + "]")
	put(t, e, "prs.json", sb.String())
	expect(t, e, 5, "pass")
}

// TestReportThroughLink: "link/../x.md" means the parent of the link target.
func TestReportThroughLink(t *testing.T) {
	d := fixture(t)
	out := t.TempDir()
	if err := os.Mkdir(filepath.Join(d, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(d, "sub"), filepath.Join(out, "link")); err != nil {
		t.Skip("no symlinks")
	}
	var so, se strings.Builder
	if code := run(append(append([]string{}, args...), "--data", d, "--report", filepath.Join(out, "link")+"/../x.md"), &so, &se); code != 2 {
		t.Errorf("exit %d", code)
	}
	if so.Len() != 0 {
		t.Errorf("printed before refusing: %q", so.String())
	}
	if _, err := os.Lstat(filepath.Join(d, "x.md")); err == nil {
		t.Error("the report landed in the data folder")
	}
	// A hard link to a file in the folder is refused and not truncated.
	h := filepath.Join(out, "hard.txt")
	if err := os.Link(filepath.Join(d, "race.json"), h); err != nil {
		t.Skip("no hard links")
	}
	before, _ := os.ReadFile(h)
	if code := run(append(append([]string{}, args...), "--data", d, "--report", h), &so, &se); code != 2 {
		t.Errorf("hard link: exit %d", code)
	}
	if after, _ := os.ReadFile(h); string(after) != string(before) {
		t.Error("the linked file was written")
	}
	if code := run(append(append([]string{}, args...), "--data", d, "--report", out+"/fresh.md"), &so, &se); code > 1 {
		t.Errorf("a plain report: exit %d", code)
	}
}

func TestNits(t *testing.T) {
	// line 2 fails on a race.json of the wrong shape
	d := fixture(t)
	put(t, d, "chat/queen-a-2026-12-10.jsonl", `{"ts":"2026-12-10T11:00:00Z","type":"text","text":"hello"}`+"\n")
	expect(t, d, 2, "pass")
	put(t, d, "race.json", `{"date":"2026-12-08","repo":"example/throwaway","winners":1,"refusals":49,"loser_text":7}`)
	expect(t, d, 2, "fail")
	// line 6: a call with no id is unpaired
	e := fixture(t)
	appendTo(t, e, "chat/queen-a-2026-12-10.jsonl", `{"ts":"2026-12-10T13:00:00Z","type":"call","tool":"claim"}`+"\n")
	expect(t, e, 6, "fail")
	// line 7: the curly apostrophe
	f := fixture(t)
	appendTo(t, f, "chat/queen-a-2026-12-10.jsonl", "{\"ts\":\"2026-12-17T10:00:00Z\",\"type\":\"text\",\"text\":\"who’s working on this?\"}\n")
	expect(t, f, 7, "fail")
	// line 3: a merge before the claim began does not close the task
	g := fixture(t)
	put(t, g, "claims/bl-demo-1/b.json", rec("bl-demo-1", "DEMO-1", "queen-b", "2026-12-12T09:00:00Z", "2026-12-12T09:00:00Z", "2026-12-12T11:00:00Z"))
	appendTo(t, g, "claim-log.jsonl", strings.Repeat(`{"v":1,"key":"bl-demo-1","holder":"queen-b","reason":"expired","at":"2026-12-12T12:00:00Z"}`+"\n", 4))
	expect(t, g, 3, "fail") // PR 21 merged on 12-10, before queen-b's claim
	// --queens
	for _, q := range []string{",", " , ", ""} {
		var so, se strings.Builder
		if code := run([]string{"--repo", "a/b", "--start", "2026-12-08", "--end", "2026-12-22", "--queens", q, "--data", fixture(t)}, &so, &se); code != 2 {
			t.Errorf("queens %q: exit %d", q, code)
		}
	}
	ls, code := measure(t, fixture(t), "--queens", "queen-a,,queen-b,")
	if code != 0 {
		t.Errorf("empty entries are skipped: exit %d %v", code, ls)
	}
	h := fixture(t)
	b, _ := os.ReadFile(filepath.Join(h, "prs.json"))
	put(t, h, "prs.json", strings.TrimSuffix(strings.TrimSpace(string(b)), "]")+`,{"number":31,"commits":[],"state":"open","title":"DEMO-9 work","created_at":"2026-12-12T09:00:00Z"}]`)
	put(t, h, "tasks/demo-9.md", "---\nid: DEMO-9\nstatus: To Do\n---\n")
	var so, se strings.Builder
	run(append(append([]string{}, args[:len(args)-2]...), "--queens", "queen-a,,", "--data", h), &so, &se)
	if !strings.Contains(so.String(), "line 8: pass") {
		t.Errorf("a PR with no user counted as a queen PR: %s", so.String())
	}
}
