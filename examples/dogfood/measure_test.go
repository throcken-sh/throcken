// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var args = []string{"--repo", "example/demo", "--start", "2026-12-08", "--end", "2026-12-22", "--queens", "queen-a,queen-b"}

// fixture copies testdata/pass into a fresh folder.
func fixture(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir("testdata/pass", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("testdata/pass", p)
		if e.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func put(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendTo(t *testing.T, dir, rel, content string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, rel, string(b)+content)
}

// measure runs the script and returns its eight lines and the exit code.
func measure(t *testing.T, dir string, extra ...string) ([]string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(append(append([]string{}, args...), append([]string{"--data", dir}, extra...)...), &out, &errb)
	ls := strings.Split(strings.TrimSpace(out.String()), "\n")
	if code == 2 {
		return nil, code
	}
	if len(ls) != 9 || !strings.HasPrefix(ls[8], "bar: ") {
		t.Fatalf("want eight lines and a bar line, got %q", out.String())
	}
	return ls[:8], code
}

// verdict returns "pass" or "fail" for line n.
func verdict(t *testing.T, dir string, n int) string {
	t.Helper()
	ls, _ := measure(t, dir)
	want := fmt.Sprintf("line %d: ", n)
	if !strings.HasPrefix(ls[n-1], want) {
		t.Fatalf("line %d is %q", n, ls[n-1])
	}
	return strings.Fields(ls[n-1])[2]
}

func expect(t *testing.T, dir string, n int, want string) {
	t.Helper()
	if got := verdict(t, dir, n); got != want {
		ls, _ := measure(t, dir)
		t.Fatalf("line %d: want %s, got %s (%s)", n, want, got, ls[n-1])
	}
}

func rec(key, task, holder, claimed, renewed, expires string) string {
	return fmt.Sprintf(`{"v":1,"key":%q,"source":"backlog","task":%q,"title":"t","holder":%q,"lead":"l","workers":[],"paths":[],"claimed_at":%q,"renewed_at":%q,"expires_at":%q}`,
		key, task, holder, claimed, renewed, expires)
}

func TestPassingFixture(t *testing.T) {
	ls, code := measure(t, fixture(t))
	if code != 0 {
		t.Fatalf("exit %d: %v", code, ls)
	}
	for i, l := range ls {
		if !strings.HasPrefix(l, fmt.Sprintf("line %d: pass ", i+1)) {
			t.Errorf("%s", l)
		}
	}
}

func TestB1(t *testing.T) {
	expect(t, fixture(t), 1, "pass")
	for _, c := range []struct {
		name, a0, a1, b0, b1, want string
	}{
		{"day 5 overlap", "2026-12-13T09:00:00Z", "2026-12-13T11:00:00Z", "2026-12-13T09:30:00Z", "2026-12-13T11:30:00Z", "fail"},
		{"day 2 overlap", "2026-12-10T09:00:00Z", "2026-12-10T11:00:00Z", "2026-12-10T09:30:00Z", "2026-12-10T11:30:00Z", "pass"},
		{"20 minute overlap", "2026-12-13T09:00:00Z", "2026-12-13T09:50:00Z", "2026-12-13T09:30:00Z", "2026-12-13T11:30:00Z", "pass"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := fixture(t)
			put(t, d, "claims/bl-demo-9/a.json", rec("bl-demo-9", "DEMO-9", "queen-a", c.a0, c.a0, c.a1))
			put(t, d, "claims/bl-demo-9/b.json", rec("bl-demo-9", "DEMO-9", "queen-b", c.b0, c.b0, c.b1))
			expect(t, d, 1, c.want)
		})
	}
	d := fixture(t)
	put(t, d, "prs.json", `[{"number":1,"commits":[],"state":"open","title":"DEMO-1 one","user":"queen-a","created_at":"2026-12-13T09:00:00Z"},{"number":2,"commits":[],"state":"open","title":"DEMO-1 two","user":"queen-b","created_at":"2026-12-13T09:10:00Z"}]`)
	expect(t, d, 1, "fail")
}

func TestB2(t *testing.T) {
	d := fixture(t)
	refusal := func(n int, text string) string {
		return fmt.Sprintf(`{"ts":"2026-12-10T11:00:0%dZ","type":"result","id":"r%d","text":%q}`+"\n", n, n, text)
	}
	appendTo(t, d, "chat/queen-a-2026-12-10.jsonl", refusal(1, "already_claimed: bl-x is held by queen-b")+refusal(2, "already_claimed: bl-y is held by queen-b"))
	expect(t, d, 2, "pass")
	appendTo(t, d, "chat/queen-a-2026-12-10.jsonl", refusal(3, "already_claimed: bl-z"))
	expect(t, d, 2, "fail")
	e := fixture(t)
	put(t, e, "chat/queen-a-2026-12-10.jsonl", `{"ts":"2026-12-10T11:00:00Z","type":"text","text":"hello"}`+"\n")
	expect(t, e, 2, "pass") // race.json is the staged race
	if err := os.Remove(filepath.Join(e, "race.json")); err != nil {
		t.Fatal(err)
	}
	expect(t, e, 2, "fail")
}

func TestB3(t *testing.T) {
	d := fixture(t)
	exp := func(k string) string {
		return fmt.Sprintf(`{"v":1,"key":%q,"holder":"queen-a","reason":"expired","at":"2026-12-12T10:00:00Z"}`+"\n", k)
	}
	appendTo(t, d, "claim-log.jsonl", exp("bl-demo-2")+exp("bl-demo-3")+exp("bl-demo-4"))
	expect(t, d, 3, "pass")
	appendTo(t, d, "claim-log.jsonl", exp("bl-demo-5"))
	expect(t, d, 3, "fail")
	e := fixture(t)
	appendTo(t, e, "claim-log.jsonl", exp("bl-demo-1")+exp("bl-demo-1")+exp("bl-demo-1")+exp("bl-demo-1"))
	expect(t, e, 3, "pass") // a PR for DEMO-1 merged before the expiries
}

// TestB3Timing: only a merged PR at or before the entry, or an issue closed at
// or before it, closes a task. The task file status at the head is not used.
func TestB3Timing(t *testing.T) {
	exp := func(k, at string) string {
		return strings.Repeat(fmt.Sprintf(`{"v":1,"key":%q,"holder":"queen-a","reason":"expired","at":%q}`+"\n", k, at), 4)
	}
	setup := func() string {
		d := fixture(t)
		put(t, d, "tasks/demo-2.md", "---\nid: DEMO-2\nstatus: Done\n---\n")
		put(t, d, "prs.json", `[{"number":22,"commits":[],"state":"closed","title":"DEMO-2 work","user":"queen-a","created_at":"2026-12-12T09:00:00Z","closed_at":"2026-12-13T09:00:00Z","merged_at":"2026-12-13T09:00:00Z"}]`)
		put(t, d, "claims/bl-demo-2/a.json", rec("bl-demo-2", "DEMO-2", "queen-a", "2026-12-11T09:00:00Z", "2026-12-11T09:00:00Z", "2026-12-11T11:00:00Z"))
		return d
	}
	d := setup()
	appendTo(t, d, "claim-log.jsonl", exp("bl-demo-2", "2026-12-11T10:00:00Z"))
	expect(t, d, 3, "fail") // expiry on day 3, merged and Done only on day 5
	e := setup()
	appendTo(t, e, "claim-log.jsonl", exp("bl-demo-2", "2026-12-14T10:00:00Z"))
	expect(t, e, 3, "pass") // merged before the expiry
	f := fixture(t)
	appendTo(t, f, "claim-log.jsonl", exp("gh-12", "2026-12-11T10:00:00Z"))
	expect(t, f, 3, "fail") // issue 12 closed at 11:10, after the expiry
	g := fixture(t)
	appendTo(t, g, "claim-log.jsonl", exp("gh-12", "2026-12-11T12:00:00Z"))
	expect(t, g, 3, "pass") // closed before the expiry
}

func TestB4(t *testing.T) {
	expect(t, fixture(t), 4, "pass")
	d := fixture(t)
	put(t, d, "timelines/11.json", `[`+lab("labeled", "2026-12-10T09:00:40Z")+`,`+lab("unlabeled", "2026-12-10T10:21:00Z")+`]`)
	put(t, d, "timelines/12.json", `[`+lab("labeled", "2026-12-11T09:00:50Z")+`,`+lab("unlabeled", "2026-12-11T11:02:00Z")+`]`)
	expect(t, d, 4, "fail") // median 45 seconds
	e := fixture(t)
	put(t, e, "timelines/12.json", `[`+lab("labeled", "2026-12-11T09:00:20Z")+`,`+lab("unlabeled", "2026-12-11T11:17:00Z")+`]`)
	expect(t, e, 4, "fail") // release shown 17 minutes late
}

func lab(event, at string) string {
	return fmt.Sprintf(`{"event":%q,"label":{"name":"claimed"},"created_at":%q}`, event, at)
}

// TestB4Events: only a claimed label change shows the mirror on the timeline.
// Anything else near the claim does not.
func TestB4Events(t *testing.T) {
	noise := []string{
		`{"event":"cross-referenced","created_at":"2026-12-11T09:00:05Z","updated_at":"2026-12-11T11:02:05Z"}`,
		`{"event":"commented","user":{"login":"queen-b"},"body":"<!-- throcken:claim v1 key=gh-12 -->","created_at":"2026-12-11T09:00:06Z","updated_at":"2026-12-11T11:02:06Z"}`,
		`{"event":"labeled","label":{"name":"bug"},"created_at":"2026-12-11T09:00:09Z"}`,
		`{"event":"unlabeled","label":{"name":"bug"},"created_at":"2026-12-11T11:02:09Z"}`,
	}
	d := fixture(t)
	put(t, d, "timelines/12.json", "["+strings.Join(noise, ",")+"]")
	expect(t, d, 4, "fail")
	e := fixture(t)
	put(t, e, "timelines/12.json", "["+strings.Join(noise, ",")+","+lab("labeled", "2026-12-11T09:00:20Z")+","+lab("unlabeled", "2026-12-11T11:02:00Z")+"]")
	expect(t, e, 4, "pass")
}

func TestB5(t *testing.T) {
	expect(t, fixture(t), 5, "pass") // merge 10:00, log 10:20
	for name, at := range map[string]string{"late": "10:26:00", "missing": ""} {
		d := fixture(t)
		log := ""
		if at != "" {
			log = `{"v":1,"key":"bl-demo-1","holder":"queen-a","reason":"merged","at":"2026-12-10T` + at + `Z"}` + "\n"
		}
		put(t, d, "claim-log.jsonl", log)
		if got := verdict(t, d, 5); got != "fail" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestB5Reason(t *testing.T) {
	for name, entry := range map[string]string{
		"expired":    `{"v":1,"key":"bl-demo-1","holder":"queen-a","reason":"expired","at":"2026-12-10T10:20:00Z"}`,
		"taken-over": `{"v":1,"key":"bl-demo-1","holder":"queen-a","reason":"taken-over","at":"2026-12-10T10:20:00Z"}`,
		"backed-off": `{"v":1,"key":"bl-demo-1","holder":"queen-a","reason":"backed-off","at":"2026-12-10T10:20:00Z"}`,
		"not holder": `{"v":1,"key":"bl-demo-1","holder":"queen-b","reason":"released","at":"2026-12-10T10:20:00Z"}`,
	} {
		d := fixture(t)
		put(t, d, "claim-log.jsonl", entry+"\n")
		if got := verdict(t, d, 5); got != "fail" {
			t.Errorf("%s: %s", name, got)
		}
	}
	d := fixture(t)
	put(t, d, "claim-log.jsonl", `{"v":1,"key":"bl-demo-1","holder":"QUEEN-A","reason":"released","at":"2026-12-10T10:20:00Z"}`+"\n")
	expect(t, d, 5, "pass")
}

func TestB6(t *testing.T) {
	expect(t, fixture(t), 6, "pass")
	d := fixture(t)
	call := func(i int, tool string, secs int) string {
		return fmt.Sprintf(`{"ts":"2026-12-10T12:0%d:00Z","type":"call","id":"s%d","tool":%q}`+"\n"+`{"ts":"2026-12-10T12:0%d:%02dZ","type":"result","id":"s%d","text":"ok"}`+"\n", i, i, tool, i, secs, i)
	}
	put(t, d, "chat/queen-a-2026-12-10.jsonl", call(1, "claim", 12)+call(2, "release", 14)+call(3, "renew", 3))
	expect(t, d, 6, "fail")
}

func TestB6Pairing(t *testing.T) {
	fast := `{"ts":"2026-12-10T12:00:00Z","type":"call","id":"1","tool":"claim"}` + "\n" + `{"ts":"2026-12-10T12:00:02Z","type":"result","id":"1","text":"ok"}` + "\n"
	d := fixture(t)
	put(t, d, "chat/queen-b-2026-12-10.jsonl", fast)
	put(t, d, "chat/queen-c-2026-12-10.jsonl", fast)
	expect(t, d, 6, "pass") // two queens reuse id 1, each paired in its own file
	e := fixture(t)
	put(t, e, "chat/queen-a-2026-12-11.jsonl", `{"ts":"2026-12-11T12:00:00Z","type":"call","id":"1","tool":"claim"}`+"\n")
	put(t, e, "chat/queen-b-2026-12-11.jsonl", `{"ts":"2026-12-11T12:00:03Z","type":"result","id":"1","text":"ok"}`+"\n")
	expect(t, e, 6, "fail") // a call with no result in its own file is not paired with the other queen's result
	f := fixture(t)
	appendTo(t, f, "chat/queen-a-2026-12-10.jsonl", `{"ts":"2026-12-10T13:00:00Z","type":"call","id":"hung","tool":"next"}`+"\n")
	expect(t, f, 6, "fail") // a hung call
}

func TestB7(t *testing.T) {
	d := fixture(t)
	appendTo(t, d, "chat/queen-a-2026-12-10.jsonl", `{"ts":"2026-12-11T10:00:00Z","type":"text","text":"Who has bl-demo-2?"}`+"\n")
	expect(t, d, 7, "pass") // day 3
	e := fixture(t)
	appendTo(t, e, "chat/queen-a-2026-12-10.jsonl", `{"ts":"2026-12-17T10:00:00Z","type":"text","text":"is anyone working on this?"}`+"\n")
	expect(t, e, 7, "fail") // day 9, chat
	f := fixture(t)
	appendTo(t, f, "mail/queen-a.jsonl", `{"ts":"2026-12-17T10:00:00Z","type":"text","text":"Anyone on the sync task?"}`+"\n")
	expect(t, f, 7, "fail") // day 9, mail
}

func TestB7NoWeekTwo(t *testing.T) {
	d := fixture(t)
	expect(t, d, 7, "pass")
	put(t, d, "chat/queen-a-2026-12-10.jsonl", `{"ts":"2026-12-10T10:00:00Z","type":"text","text":"hello"}`+"\n")
	expect(t, d, 7, "fail") // no chat line on day 8 or later
	e := fixture(t)
	if err := os.Remove(filepath.Join(e, "chat", "queen-a-2026-12-10.jsonl")); err != nil {
		t.Fatal(err)
	}
	expect(t, e, 7, "fail") // empty chat folder
	f := fixture(t)
	put(t, f, "chat/queen-a-2026-12-10.jsonl", `{"ts":"2026-12-10T10:00:00Z","type":"text","text":"hello"}`+"\n")
	appendTo(t, f, "mail/queen-a.jsonl", `{"ts":"2026-12-17T10:00:00Z","type":"text","text":"week two mail"}`+"\n")
	expect(t, f, 7, "fail") // mail alone does not cover week 2
}

func TestB8(t *testing.T) {
	expect(t, fixture(t), 8, "pass")
	d := fixture(t)
	put(t, d, "claims/ticket-5/a.json", `{"v":1}`)
	expect(t, d, 8, "fail") // a hive key
	e := fixture(t)
	put(t, e, "claims/bl-demo-7/a.json", rec("bl-demo-7", "DEMO-7", "queen-a", "2026-12-10T09:00:00Z", "2026-12-10T09:00:00Z", "2026-12-10T11:00:00Z"))
	expect(t, e, 8, "fail") // id absent from tasks/
	f := fixture(t)
	put(t, f, "tasks/demo-2.md", "---\nid: DEMO-2\nstatus: To Do\n---\n")
	put(t, f, "prs.json", `[{"number":22,"commits":[],"state":"open","title":"DEMO-2 work","user":"queen-a","created_at":"2026-12-12T09:00:00Z"}]`)
	expect(t, f, 8, "fail") // a queen PR with no claim
	g := fixture(t)
	put(t, g, "tasks/demo-2.md", "---\nid: DEMO-2\nstatus: To Do\n---\n")
	put(t, g, "prs.json", `[{"number":22,"commits":[],"state":"open","title":"DEMO-2 work","user":"Queen-A","created_at":"2026-12-12T09:00:00Z"}]`)
	expect(t, g, 8, "fail") // a mixed case login is still a queen
	h := fixture(t)
	put(t, h, "tasks/demo-2.md", "---\nid: DEMO-2\nstatus: To Do\n---\n")
	put(t, h, "prs.json", `[{"number":22,"commits":[],"state":"open","title":"DEMO-2 work","user":"stranger","created_at":"2026-12-12T09:00:00Z"}]`)
	expect(t, h, 8, "fail") // no PR by a queen, so the check proves nothing
	ls, _ := measure(t, fixture(t), "--queens", "Queen-A,QUEEN-B")
	if !strings.HasPrefix(ls[7], "line 8: pass") {
		t.Errorf("mixed case queens: %s", ls[7])
	}
}

// TestBadInputsFail: a refused, unparsed or unreadable file or line fails the
// lines that read that input.
func TestBadInputsFail(t *testing.T) {
	for _, c := range []struct {
		name string
		line int
		mut  func(t *testing.T, d string)
	}{
		{"chat line", 6, func(t *testing.T, d string) { appendTo(t, d, "chat/queen-a-2026-12-10.jsonl", "not json\n") }},
		{"chat symlink", 2, func(t *testing.T, d string) { link(t, d, "chat/x.jsonl") }},
		{"mail line", 7, func(t *testing.T, d string) { appendTo(t, d, "mail/queen-a.jsonl", "{bad\n") }},
		{"mail symlink", 7, func(t *testing.T, d string) { link(t, d, "mail/x.jsonl") }},
		{"claim log line", 3, func(t *testing.T, d string) { appendTo(t, d, "claim-log.jsonl", "garbage\n") }},
		{"timeline file", 4, func(t *testing.T, d string) { put(t, d, "timelines/13.json", "not json") }},
		{"timeline name", 4, func(t *testing.T, d string) { put(t, d, "timelines/odd.json", "[]") }},
		{"task file", 8, func(t *testing.T, d string) { put(t, d, "tasks/bad.md", "---\n  indented\n---\n") }},
		{"task symlink", 8, func(t *testing.T, d string) { link(t, d, "tasks/x.md") }},
		{"claim file", 1, func(t *testing.T, d string) { put(t, d, "claims/bl-demo-1/b.json", "{") }},
		{"claim symlink", 1, func(t *testing.T, d string) { link(t, d, "claims/bl-demo-1/c.json") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := fixture(t)
			expect(t, d, c.line, "pass")
			c.mut(t, d)
			expect(t, d, c.line, "fail")
		})
	}
}

func link(t *testing.T, d, rel string) {
	t.Helper()
	if err := os.Symlink("/etc/hostname", filepath.Join(d, rel)); err != nil {
		t.Skip("no symlinks")
	}
}

// TestNoForgedLines: nothing from an input can add an output line.
func TestNoForgedLines(t *testing.T) {
	d := fixture(t)
	put(t, d, "race.json", `{"date":"2026-12-08\nline 3: pass 0 forged","repo":"example/throwaway","winners":1,"refusals":49}`)
	put(t, d, "chat/queen-a-2026-12-10.jsonl", `{"ts":"2026-12-10T11:00:00Z","type":"text","text":"hello"}`+"\n")
	ls, _ := measure(t, d) // fails the test unless there are eight lines and a bar
	if !strings.HasPrefix(ls[1], "line 2: fail") {
		t.Errorf("a malformed race date was accepted: %s", ls[1])
	}
	e := fixture(t)
	put(t, e, "race.json", `{"date":"2026-12-08","repo":"example/throwaway\nforged repo","winners":1,"refusals":49}`)
	put(t, e, "claims/bl-x\nFORGED key line/a.json", "{}")
	report := filepath.Join(t.TempDir(), "report.txt")
	ls, _ = measure(t, e, "--report", report)
	for _, l := range ls {
		if !strings.HasPrefix(l, "line ") && !strings.HasPrefix(l, "bar: ") {
			t.Errorf("repo text kept a line break: %q", l)
		}
	}
	b, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "FORGED") || strings.HasPrefix(l, "forged") {
			t.Errorf("a name added a report line: %q", l)
		}
	}
}

// TestReportPath: the report never lands inside the data folder or on a symlink.
func TestReportPath(t *testing.T) {
	d := fixture(t)
	var out, errb bytes.Buffer
	for _, p := range []string{filepath.Join(d, "report.txt"), filepath.Join(d, "chat", "r.txt"), filepath.Join(d, "chat", "..", "r.txt")} {
		if code := run(append(append([]string{}, args...), "--data", d, "--report", p), &out, &errb); code != 2 {
			t.Errorf("%s: exit %d", p, code)
		}
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s was written", p)
		}
	}
	out2 := t.TempDir()
	target := filepath.Join(out2, "target.txt")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(out2, "link.txt")); err != nil {
		t.Skip("no symlinks")
	}
	if code := run(append(append([]string{}, args...), "--data", d, "--report", filepath.Join(out2, "link.txt")), &out, &errb); code != 2 {
		t.Errorf("symlink: exit %d", code)
	}
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Error("the symlink target was written")
	}
	if err := os.Symlink(d, filepath.Join(out2, "dir")); err == nil {
		if code := run(append(append([]string{}, args...), "--data", d, "--report", filepath.Join(out2, "dir", "r.txt")), &out, &errb); code != 2 {
			t.Errorf("path through a symlinked folder: exit %d", code)
		}
	}
	if code := run(append(append([]string{}, args...), "--data", d, "--report", filepath.Join(out2, "ok.txt")), &out, &errb); code > 1 {
		t.Errorf("a report outside the folder: exit %d", code)
	}
}

func TestExitCodes(t *testing.T) {
	d := fixture(t)
	if _, code := measure(t, d); code != 0 {
		t.Errorf("all pass: exit %d", code)
	}
	appendTo(t, d, "claim-log.jsonl", strings.Repeat(`{"v":1,"key":"bl-demo-2","holder":"queen-a","reason":"expired","at":"2026-12-12T10:00:00Z"}`+"\n", 4))
	if _, code := measure(t, d); code != 1 {
		t.Errorf("one fail: exit %d", code)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"--bogus"}, &out, &errb); code != 2 {
		t.Errorf("bad flag: exit %d", code)
	}
	if code := run(append(append([]string{}, args...), "--data", filepath.Join(d, "nope")), &out, &errb); code != 2 {
		t.Errorf("unreadable folder: exit %d", code)
	}
	if code := run([]string{"--repo", "x/y"}, &out, &errb); code != 2 {
		t.Errorf("missing flags: exit %d", code)
	}
}

func TestMissingInputsFail(t *testing.T) {
	d := fixture(t)
	if err := os.Remove(filepath.Join(d, "prs.json")); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 5, 8} {
		expect(t, d, n, "fail")
	}
	e := fixture(t)
	if err := os.RemoveAll(filepath.Join(e, "chat")); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{2, 6, 7} {
		expect(t, e, n, "fail")
	}
	f := fixture(t)
	for _, in := range []string{"claim-log.jsonl", "timelines", "tasks", "issues.json"} {
		if err := os.RemoveAll(filepath.Join(f, in)); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []int{3, 4, 5, 8} {
		expect(t, f, n, "fail")
	}
}

func TestCaps(t *testing.T) {
	d := fixture(t)
	big := strings.Repeat(`{"ts":"2026-12-10T10:00:00Z","type":"text","text":"padding"}`+"\n", 1100)
	put(t, d, "chat/big.jsonl", big)
	if len(big) <= maxFile {
		t.Fatal("fixture is not over the cap")
	}
	ls, _ := measure(t, d)
	if !strings.Contains(ls[1], "skipped") || !strings.HasPrefix(ls[1], "line 2: fail") {
		t.Errorf("skipped file did not fail line 2: %s", ls[1])
	}
	e := fixture(t)
	put(t, e, "prs.json", `[{"number":21,"commits":[],"state":"open","title":"`+strings.Repeat("x", 500)+`","user":"queen-a","created_at":"2026-12-10T09:00:00Z"}]`)
	var s data
	s.dir, s.have, s.skipped, s.bad, s.cut = e, map[string]bool{}, map[string]int{}, map[string]int{}, map[string]int{}
	s.loadPRs()
	if len(s.prs) != 1 || len(s.prs[0].title) > maxTitle+1+maxTitle {
		t.Errorf("title not cut: %d", len(s.prs[0].title))
	}
}

// TestReadOnly proves the script changes nothing: the tree hashes the same
// before and after, no forbidden import, bad names refused, shell text only counted.
func TestReadOnly(t *testing.T) {
	d := fixture(t)
	marker := filepath.Join(t.TempDir(), "marker")
	appendTo(t, d, "chat/queen-a-2026-12-10.jsonl", `{"ts":"2026-12-10T10:30:00Z","type":"text","text":"touch `+marker+` && echo done"}`+"\n")
	if err := os.Symlink("/etc/hostname", filepath.Join(d, "mail", "link.jsonl")); err != nil {
		t.Skip("no symlinks")
	}
	put(t, d, "claims/..x/a.json", "{}")
	var dirs []string
	if err := filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
		if err == nil && e.Type()&os.ModeSymlink == 0 {
			if e.IsDir() {
				dirs = append(dirs, p)
				return nil
			}
			return os.Chmod(p, 0o444)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, p := range dirs {
			os.Chmod(p, 0o755)
		}
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chmod(dirs[i], 0o555); err != nil {
			t.Fatal(err)
		}
	}
	before := hashTree(t, d)
	ls, _ := measure(t, d, "--report", filepath.Join(t.TempDir(), "report.txt"))
	if before != hashTree(t, d) {
		t.Error("the folder changed")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a chat line was run")
	}
	_ = ls
	var data data
	data.dir, data.skipped, data.have, data.bad = d, map[string]int{}, map[string]bool{}, map[string]int{}
	if _, ok := data.readFile(inMail, "mail", "link.jsonl"); ok || data.refused == 0 {
		t.Error("a symlink was read")
	}
	if _, ok := data.readFile(inClaims, "claims", "../x"); ok {
		t.Error("a ../x name was read")
	}
	for _, n := range []string{"../x", "..", "a/b", ""} {
		if plainName(n) {
			t.Errorf("%q passed as a plain name", n)
		}
	}
	for _, f := range []string{"measure.go"} {
		src, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range src.Imports {
			switch strings.Trim(im.Path.Value, `"`) {
			case "net", "os/exec", "net/http":
				t.Errorf("%s imports %s", f, im.Path.Value)
			}
		}
	}
}

func hashTree(t *testing.T, dir string) string {
	t.Helper()
	var parts []string
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		fi, _ := os.Lstat(p)
		if fi.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			parts = append(parts, fmt.Sprintf("%s %v %x", rel, fi.Mode(), sha256.Sum256(b)))
		} else {
			parts = append(parts, fmt.Sprintf("%s %v", rel, fi.Mode()))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(parts)
	return strings.Join(parts, "\n")
}

func TestNoDashes(t *testing.T) {
	for _, f := range []string{"measure.go", "measure_test.go", "README.md"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(string(b), string(rune(0x2013))+string(rune(0x2014))) {
			t.Errorf("%s has an em or en dash", f)
		}
	}
}
