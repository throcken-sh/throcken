// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/route"
)

// usageDir is a directory outside any checkout with reader scripts in it.
// Each reader leaves a mark file when it runs.
type usageDir struct {
	t   *testing.T
	dir string
}

func newUsageDir(t *testing.T) usageDir {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if repo := repoAbove(filepath.Join(dir, "plans.json")); repo != "" {
		t.Skipf("the temporary directory is inside the checkout %s", repo)
	}
	return usageDir{t, dir}
}

func (u usageDir) path(name string) string { return filepath.Join(u.dir, name) }

// reader writes a script that marks its run and then runs body.
func (u usageDir) reader(name, body string) string {
	u.t.Helper()
	p := u.path(name)
	text := "#!/bin/sh\necho ran > " + p + ".ran\n" + body + "\n"
	if err := os.WriteFile(p, []byte(text), 0o700); err != nil {
		u.t.Fatal(err)
	}
	return p
}

// good is a reader body that prints one valid line for plan.
func usageGood(plan string, used float64) string {
	return fmt.Sprintf(`printf '%%s\n' '{"plan":%q,"at":%d,"windows":{"weekly":{"used":%v,"reset":%d}}}'`, plan, routeAt-5, used, routeAt+4*86400)
}

func (u usageDir) ran(name string) bool {
	_, err := os.Stat(u.path(name) + ".ran")
	return err == nil
}

// plans writes a plan file with one plan for each reader path; "" is a plan
// with no reader.
func usagePlans(t *testing.T, file string, readers map[string]string, order ...string) {
	t.Helper()
	reg := route.Registry{Version: 1}
	for i, id := range order {
		p := route.Plan{ID: id, Provider: "vendor-" + id, Model: id + "-large", Kinds: []string{"*"}, Order: i + 1}
		if r := readers[id]; r != "" {
			p.Reader = []string{r}
		}
		reg.Plans = append(reg.Plans, p)
	}
	data, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func runUsageT(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	old := routeNow
	routeNow = func() int64 { return routeAt }
	t.Cleanup(func() { routeNow = old })
	var out, errb bytes.Buffer
	code := runUsage(args, &out, &errb, func(k string) string { return env[k] })
	return code, out.String(), errb.String()
}

func usageStored(t *testing.T, file string) []route.Reading {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	got, err := route.ParseReadings(data)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Each reader runs. A reader that fails, times out or prints anything but
// one reading line adds nothing and is reported by plan id, and the readers
// after it still run. Nothing a reader printed is shown beyond 200 bytes of
// an invalid line (T-219 acceptance 2 and 4).
func TestUsageRead(t *testing.T) {
	u := newUsageDir(t)
	readers := map[string]string{
		"fails":  u.reader("fails", "echo SECRET-OUT; echo SECRET-ERR >&2; exit 3"),
		"slow":   u.reader("slow", "sleep 30"),
		"chatty": u.reader("chatty", "echo 'Usage for you: sk-SECRET_0123456789abcdefABCDEF "+strings.Repeat("z ", 120)+"SECRET-TAIL'"),
		"two":    u.reader("two", usageGood("two", 10)+"\n"+usageGood("two", 11)),
		"other":  u.reader("other", usageGood("good", 10)),
		"good":   u.reader("good", "echo SECRET-ERR >&2\n"+usageGood("good", 37.5)),
		"last":   u.reader("last", usageGood("last", 99)),
	}
	plans, rd := u.path("plans.json"), u.path("state/readings.jsonl")
	usagePlans(t, plans, readers, "fails", "slow", "chatty", "two", "other", "hand", "good", "last")
	code, out, errs := runUsageT(t, nil, "read", "--plans", plans, "--readings", rd, "--timeout", "300ms")
	want := `fail  fails: the reader failed: exit status 3
fail  slow: the reader timed out after 300ms
fail  chatty: the reader did not print a reading line: "Usage for you: [hidden] ` + strings.Repeat("z ", 120)[:200-len("Usage for you: sk-SECRET_0123456789abcdefABCDEF ")] + `"
fail  two: the reader printed 2 lines, want one reading line: "{\"plan\":\"two\",\"at\":1799999995,\"windows\":{\"weekly\":{\"used\":10,\"reset\":1800345600}}}"
fail  other: the reading names another plan: "{\"plan\":\"good\",\"at\":1799999995,\"windows\":{\"weekly\":{\"used\":10,\"reset\":1800345600}}}"
none  hand: no reader; type a reading in with throcken usage set
read  good: weekly 37.5% used
read  last: weekly 99% used
`
	if code != 1 || out != want || errs != "" {
		t.Fatalf("exit %d stderr %q\ngot:\n%swant:\n%s", code, errs, out, want)
	}
	if strings.Contains(out+errs, "SECRET") {
		t.Errorf("reader output leaked:\n%s%s", out, errs)
	}
	for name := range readers {
		if !u.ran(name) {
			t.Errorf("reader %s did not run", name)
		}
	}
	got := usageStored(t, rd)
	if len(got) != 2 || got[0].Plan != "good" || got[0].Windows["weekly"].Used != 37.5 || got[1].Plan != "last" {
		t.Fatalf("stored: %+v", got)
	}
	// With every reader good the exit is 0, and --plan picks plans.
	code, out, errs = runUsageT(t, nil, "read", "--plans", plans, "--readings", rd, "--plan", "last", "--plan=good")
	if code != 0 || out != "read  good: weekly 37.5% used\nread  last: weekly 99% used\n" || errs != "" {
		t.Fatalf("--plan: exit %d stdout %q stderr %q", code, out, errs)
	}
	if len(usageStored(t, rd)) != 4 {
		t.Error("the second run must append two more readings")
	}
}

// A plan file inside a repository checkout is refused before any reader
// runs, also through a symlink from outside, unless --allow-repo-file is
// given. The default plan file is the user's own and is not asked (T-219
// acceptance 3).
func TestUsageReadRefusesAPlanFileInACheckout(t *testing.T) {
	u := newUsageDir(t)
	reader := u.reader("reader", usageGood("alpha", 20))
	repo := u.path("checkout")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	inRepo := filepath.Join(repo, "tools", "plans.json")
	usagePlans(t, inRepo, map[string]string{"alpha": reader}, "alpha")
	link := u.path("link.json")
	if err := os.Symlink(inRepo, link); err != nil {
		t.Fatal(err)
	}
	rd := u.path("readings.jsonl")
	for _, file := range []string{inRepo, link} {
		code, out, errs := runUsageT(t, nil, "read", "--plans", file, "--readings", rd)
		if code != 2 || out != "" || !strings.Contains(errs, "refusing to run reader commands from "+file) ||
			!strings.Contains(errs, "inside the repository checkout "+repo) || !strings.Contains(errs, "--allow-repo-file") {
			t.Fatalf("%s: exit %d stdout %q stderr %q", file, code, out, errs)
		}
		if u.ran("reader") {
			t.Fatalf("%s: the reader ran", file)
		}
	}
	if _, err := os.Stat(rd); err == nil {
		t.Fatal("a refused run wrote the readings file")
	}
	// A worktree or submodule has a .git file, not a directory.
	wt := u.path("worktree")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	usagePlans(t, filepath.Join(wt, "plans.json"), map[string]string{"alpha": reader}, "alpha")
	if code, _, _ := runUsageT(t, nil, "read", "--plans", filepath.Join(wt, "plans.json"), "--readings", rd); code != 2 || u.ran("reader") {
		t.Fatalf("worktree: exit %d, ran %v", code, u.ran("reader"))
	}

	code, out, errs := runUsageT(t, nil, "read", "--plans", inRepo, "--readings", rd, "--allow-repo-file")
	if code != 0 || out != "read  alpha: weekly 20% used\n" || errs != "" || !u.ran("reader") {
		t.Fatalf("allowed: exit %d stdout %q stderr %q", code, out, errs)
	}

	// The default file: a home directory that is itself a checkout.
	home := u.path("home")
	if err := os.MkdirAll(filepath.Join(home, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	usagePlans(t, filepath.Join(cfg, "throcken", "plans.json"), map[string]string{"alpha": reader}, "alpha")
	env := map[string]string{"XDG_STATE_HOME": filepath.Join(home, "state")}
	code, out, errs = runUsageT(t, env, "read")
	if code != 0 || out != "read  alpha: weekly 20% used\n" || errs != "" {
		t.Fatalf("default file: exit %d stdout %q stderr %q", code, out, errs)
	}
	if got := usageStored(t, filepath.Join(home, "state", "throcken", "readings.jsonl")); len(got) != 1 {
		t.Fatalf("default readings file: %+v", got)
	}
}

// usage read drops lines over 8 days old, also when no reader ran, and
// refuses to touch a readings file it cannot read (T-219 acceptance 6).
func TestUsageReadDropsOldReadings(t *testing.T) {
	u := newUsageDir(t)
	plans, rd := u.path("plans.json"), u.path("readings.jsonl")
	usagePlans(t, plans, map[string]string{"alpha": u.reader("alpha", usageGood("alpha", 20))}, "alpha", "hand")
	old := fmt.Sprintf(`{"plan":"alpha","at":%d,"windows":{"weekly":{"used":1,"reset":%d}}}`, routeAt-8*86400-1, routeAt-86400)
	kept := fmt.Sprintf(`{"plan":"alpha","at":%d,"windows":{"weekly":{"used":2,"reset":%d}}}`, routeAt-8*86400+60, routeAt+86400)
	if err := os.WriteFile(rd, []byte(old+"\n"+old+"\n"+kept+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runUsageT(t, nil, "read", "--plans", plans, "--readings", rd)
	if code != 0 || out != "read  alpha: weekly 20% used\nnone  hand: no reader; type a reading in with throcken usage set\ndropped 2 readings over 8 days old\n" || errs != "" {
		t.Fatalf("exit %d stdout %q stderr %q", code, out, errs)
	}
	if got := usageStored(t, rd); len(got) != 2 || got[0].Windows["weekly"].Used != 2 || got[1].Windows["weekly"].Used != 20 {
		t.Fatalf("stored: %+v", got)
	}
	// No plan with a reader: nothing runs, the old line still goes.
	if err := os.WriteFile(rd, []byte(old+"\n"+kept+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runUsageT(t, nil, "read", "--plans", plans, "--readings", rd, "--plan", "hand")
	if code != 0 || !strings.HasSuffix(out, "dropped 1 reading over 8 days old\n") || !strings.Contains(errs, "no plan has a reader") {
		t.Fatalf("no reader: exit %d stdout %q stderr %q", code, out, errs)
	}
	body := kept + "\nnot a reading\n"
	if err := os.WriteFile(rd, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errs = runUsageT(t, nil, "read", "--plans", plans, "--readings", rd)
	if code != 2 || !strings.Contains(errs, rd+": readings: line 2") {
		t.Fatalf("unreadable file: exit %d stderr %q", code, errs)
	}
	if data, _ := os.ReadFile(rd); string(data) != body {
		t.Fatalf("an unreadable file was changed:\n%s", data)
	}
}

func TestUsageReadCannotRun(t *testing.T) {
	u := newUsageDir(t)
	plans, rd := u.path("plans.json"), u.path("readings.jsonl")
	usagePlans(t, plans, map[string]string{"alpha": u.reader("alpha", usageGood("alpha", 20))}, "alpha")
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"unknown plan", []string{"read", "--plans", plans, "--readings", rd, "--plan", "nope"}, `no plan "nope" in the plan file`},
		{"no plan file", []string{"read", "--plans", u.path("absent"), "--readings", rd}, "no plan file at"},
		{"stray argument", []string{"read", "alpha", "--plans", plans}, "Usage: throcken usage read"},
		{"zero timeout", []string{"read", "--plans", plans, "--timeout", "0s"}, "Usage: throcken usage read"},
		{"unknown flag", []string{"read", "--shell"}, "flag provided but not defined: -shell"},
		{"no subcommand", nil, "Usage: throcken usage read"},
		{"unknown subcommand", []string{"show"}, "Usage: throcken usage read"},
	} {
		code, out, errs := runUsageT(t, nil, c.args...)
		if code != 2 || out != "" || !strings.Contains(errs, c.want) {
			t.Errorf("%s: exit %d stdout %q stderr %q", c.name, code, out, errs)
		}
	}
	if u.ran("alpha") {
		t.Error("a reader ran in a call that cannot run")
	}
}

// usage set appends one reading by hand (T-219 acceptance 5).
func TestUsageSet(t *testing.T) {
	u := newUsageDir(t)
	plans, rd := u.path("plans.json"), u.path("deep/state/readings.jsonl")
	usagePlans(t, plans, nil, "alpha", "gamma")
	code, out, errs := runUsageT(t, nil, "set", "gamma", "--window", "monthly", "--used", "12.5", "--reset", "+20d", "--plans", plans, "--readings", rd)
	if code != 0 || out != "set   gamma: monthly 12.5% used\n" || errs != "" {
		t.Fatalf("exit %d stdout %q stderr %q", code, out, errs)
	}
	// The plan may follow the flags, a percent sign is fine, and a plan
	// with two windows gives each flag twice.
	code, out, errs = runUsageT(t, nil, "set", "--window", "session", "--used", "5%", "--reset", "2027-01-15T09:00:00Z",
		"--window", "weekly", "--used", "40", "--reset", fmt.Sprint(routeAt+3600), "--plans", plans, "--readings", rd, "alpha")
	if code != 0 || out != "set   alpha: session 5% used, weekly 40% used\n" || errs != "" {
		t.Fatalf("two windows: exit %d stdout %q stderr %q", code, out, errs)
	}
	got := usageStored(t, rd)
	if len(got) != 2 || got[0].Plan != "gamma" || got[0].At != routeAt || got[0].Windows["monthly"] != (route.Window{Used: 12.5, Reset: routeAt + 20*86400}) {
		t.Fatalf("stored: %+v", got)
	}
	if w := got[1].Windows; len(w) != 2 || w["session"] != (route.Window{Used: 5, Reset: 1800003600}) || w["weekly"].Reset != routeAt+3600 {
		t.Fatalf("two windows stored: %+v", got[1])
	}
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"unknown plan", []string{"set", "nope", "--window", "w", "--used", "1", "--reset", "+1h"}, `no plan "nope" in the plan file`},
		{"no plan", []string{"set", "--window", "w", "--used", "1", "--reset", "+1h"}, "Usage: throcken usage read"},
		{"two plans", []string{"set", "alpha", "--window", "w", "--used", "1", "--reset", "+1h", "gamma"}, "Usage: throcken usage read"},
		{"no window", []string{"set", "alpha", "--used", "1", "--reset", "+1h"}, "Usage: throcken usage read"},
		{"uneven flags", []string{"set", "alpha", "--window", "a", "--window", "b", "--used", "1", "--reset", "+1h"}, "Usage: throcken usage read"},
		{"window twice", []string{"set", "alpha", "--window", "a", "--used", "1", "--reset", "+1h", "--window", "a", "--used", "1", "--reset", "+1h"}, `--window "a"`},
		{"over 100", []string{"set", "alpha", "--window", "w", "--used", "100.1", "--reset", "+1h"}, `--used "100.1": want a percentage from 0 to 100`},
		{"negative", []string{"set", "alpha", "--window", "w", "--used", "-1", "--reset", "+1h"}, `--used "-1"`},
		{"not a number", []string{"set", "alpha", "--window", "w", "--used", "NaN", "--reset", "+1h"}, `--used "NaN"`},
		{"word", []string{"set", "alpha", "--window", "w", "--used", "1", "--reset", "friday"}, `--reset "friday": want RFC 3339`},
		{"passed", []string{"set", "alpha", "--window", "w", "--used", "1", "--reset", fmt.Sprint(routeAt)}, "that time has passed"},
		{"negative span", []string{"set", "alpha", "--window", "w", "--used", "1", "--reset", "+-1h"}, `want a span from now`},
		{"zero days", []string{"set", "alpha", "--window", "w", "--used", "1", "--reset", "+0d"}, `want a number of days`},
	} {
		code, out, errs := runUsageT(t, nil, append(c.args, "--plans", plans, "--readings", rd)...)
		if code != 2 || out != "" || !strings.Contains(errs, c.want) {
			t.Errorf("%s: exit %d stdout %q stderr %q", c.name, code, out, errs)
		}
	}
	if len(usageStored(t, rd)) != 2 {
		t.Error("a refused set wrote a reading")
	}
}

// A hand-fed plan with fresh_minutes 720 is routed five hours after the
// number was typed in, by what is left and with pace unknown. Without
// fresh_minutes the same reading is stale (T-219 acceptance 8).
func TestUsageSetFeedsRouteForHours(t *testing.T) {
	u := newUsageDir(t)
	plans, rd := u.path("plans.json"), u.path("readings.jsonl")
	body := `{"version":1,"plans":[
	  {"id":"hand","model":"h-large","kinds":["*"],"order":1,"headroom":5,"fresh_minutes":720},
	  {"id":"plain","model":"p-large","kinds":["*"],"order":2,"headroom":5}]}`
	if err := os.WriteFile(plans, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"hand", "plain"} {
		if code, _, errs := runUsageT(t, nil, "set", id, "--window", "monthly", "--used", "30", "--reset", "+20d", "--plans", plans, "--readings", rd); code != 0 {
			t.Fatalf("set %s: %s", id, errs)
		}
	}
	old := routeNow
	routeNow = func() int64 { return routeAt + 5*3600 }
	defer func() { routeNow = old }()
	var out, errb bytes.Buffer
	code := runRoute([]string{"--kind", "build", "--plans", plans, "--readings", rd}, &out, &errb, func(string) string { return "" })
	want := "route hand: h-large, 65.0 points left, pace unknown (reading is 300 minutes old: routed by what is left)\n" +
		"skip  plain: unknown: stale or invalid reading time\n"
	if code != 0 || out.String() != want {
		t.Fatalf("exit %d stderr %q\ngot:\n%swant:\n%s", code, errb.String(), out.String(), want)
	}
}

func TestUsageIsWired(t *testing.T) {
	var usage bytes.Buffer
	printUsageTo(&usage)
	if !slices.Contains(commandNames, "usage") || !strings.Contains(usage.String(), "\n  usage ") {
		t.Error("usage missing from commandNames or the usage text")
	}
	for _, args := range [][]string{{"usage", "-h"}, {"usage", "help"}, {"usage", "read", "-h"}, {"usage", "set", "--help"}} {
		var out, errb bytes.Buffer
		code := runMain(args, strings.NewReader(""), &out, &errb, func(string) string { return "" })
		if code != 0 || !strings.HasPrefix(out.String(), "Usage: throcken usage read") {
			t.Errorf("%v: exit %d stdout %q stderr %q", args, code, out.String(), errb.String())
		}
	}
}
