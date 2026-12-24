// SPDX-License-Identifier: Apache-2.0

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

// routeAt is the fixed clock of the route tests.
const routeAt = int64(1800000000)

const routePlans = `{
  "version": 1,
  "flexible_kinds": ["backlog"],
  "plans": [
    {"id": "alpha", "provider": "vendor-a", "model": "a-large", "review_model": "a-review",
     "kinds": ["*"], "prefers": ["build"], "order": 1, "headroom": 2},
    {"id": "beta", "provider": "vendor-b", "model": "b-large",
     "kinds": ["build", "review"], "order": 2, "headroom": 5},
    {"id": "gamma", "model": "c-small", "kinds": ["build"], "order": 3, "headroom": 0},
    {"id": "delta", "provider": "vendor-d", "model": "d-small", "kinds": ["backlog"], "order": 4, "headroom": 0},
    {"id": "eps", "provider": "vendor-e", "model": "e-large", "kinds": ["build"], "order": 5, "headroom": 10}
  ]
}
`

// routeReadingLine is one reading taken a minute before routeAt.
func routeReadingLine(plan string, used float64, resetIn int64) string {
	return fmt.Sprintf(`{"plan":%q,"at":%d,"windows":{"weekly":{"used":%v,"reset":%d}}}`+"\n", plan, routeAt-60, used, routeAt+resetIn)
}

// routeFiles writes a plan file and a readings file and returns their paths.
func routeFiles(t *testing.T, plans, readings string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	p, r := filepath.Join(dir, "plans.json"), filepath.Join(dir, "readings.jsonl")
	for path, body := range map[string]string{p: plans, r: readings} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p, r
}

// runRouteT runs the command with the fixed clock and no environment.
func runRouteT(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	old := routeNow
	routeNow = func() int64 { return routeAt }
	t.Cleanup(func() { routeNow = old })
	var out, errb bytes.Buffer
	code := runRoute(args, &out, &errb, func(k string) string { return env[k] })
	return code, out.String(), errb.String()
}

// The first route, the other routes in order and every skipped plan each get
// one line, and a route exits 0 (T-218 acceptance 1 and 3).
func TestRouteText(t *testing.T) {
	week := int64(4 * 24 * 3600)
	readings := routeReadingLine("alpha", 40, week) + "\n" +
		routeReadingLine("beta", 20, week) +
		routeReadingLine("eps", 95, week)
	plans, rd := routeFiles(t, routePlans, readings)
	code, out, errs := runRouteT(t, nil, "--kind", "build", "--plans", plans, "--readings", rd)
	want := `route alpha: a-large on vendor-a, 58.0 points left, pace unknown (burn rate unknown: needs fresh readings 30 minutes apart)
next  beta: b-large on vendor-b, 75.0 points left, pace unknown (burn rate unknown: needs fresh readings 30 minutes apart)
skip  gamma: unknown: no reading
skip  delta: kind: does not take build
skip  eps: exhausted: weekly window full until 2027-01-19T08:00:00Z
`
	if code != 0 || out != want || errs != "" {
		t.Fatalf("exit %d stderr %q\ngot:\n%swant:\n%s", code, errs, out, want)
	}
}

// --exclude repeats and takes a plan id or a model id. A review kind is
// matched against the review model. With no route left the exit is 1.
func TestRouteExclude(t *testing.T) {
	week := int64(4 * 24 * 3600)
	plans, rd := routeFiles(t, routePlans, routeReadingLine("alpha", 40, week)+routeReadingLine("beta", 20, week))
	code, out, errs := runRouteT(t, nil, "--kind", "review", "--exclude", "a-review", "--plans", plans, "--readings", rd)
	if code != 0 || !strings.HasPrefix(out, "route beta: b-large on vendor-b") ||
		!strings.Contains(out, "skip  alpha: excluded: plan alpha runs a-review\n") {
		t.Fatalf("one exclude: exit %d stderr %q\n%s", code, errs, out)
	}
	code, out, errs = runRouteT(t, nil, "--kind", "review", "--exclude", "a-review", "--exclude=beta", "--plans", plans, "--readings", rd)
	want := `no route for review
skip  alpha: excluded: plan alpha runs a-review
skip  beta: excluded: plan beta runs b-large
skip  gamma: kind: does not take review
skip  delta: kind: does not take review
skip  eps: kind: does not take review
`
	if code != 1 || out != want || errs != "" {
		t.Fatalf("two excludes: exit %d stderr %q\ngot:\n%swant:\n%s", code, errs, out, want)
	}
}

// The default files live in the user config and state directories. A missing
// plan file is exit 2. A missing default readings file is not an error: every
// plan is unknown, the exit is 1 and the message says how to produce a reading
// (T-218 acceptance 2 and 3).
func TestRouteDefaultFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("AppData", filepath.Join(home, "config"))
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	plans := filepath.Join(cfg, "throcken", "plans.json")
	state := filepath.Join(home, "state")
	env := map[string]string{"XDG_STATE_HOME": state}
	readings := filepath.Join(state, "throcken", "readings.jsonl")

	code, out, errs := runRouteT(t, env, "--kind", "build")
	if code != 2 || out != "" || !strings.Contains(errs, "no plan file at "+plans) {
		t.Fatalf("no plan file: exit %d stdout %q stderr %q", code, out, errs)
	}

	if err := os.MkdirAll(filepath.Dir(plans), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plans, []byte(routePlans), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runRouteT(t, env, "--kind", "build")
	if code != 1 || !strings.HasPrefix(out, "no route for build\nskip  alpha: unknown: no reading\n") {
		t.Fatalf("no readings file: exit %d stderr %q\n%s", code, errs, out)
	}
	if strings.Count(out, "unknown: no reading") != 4 {
		t.Errorf("every plan that takes the kind must be unknown:\n%s", out)
	}
	for _, want := range []string{"no readings file at " + readings, "throcken usage read", "a reading of alpha counts for 10 minutes"} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errs)
		}
	}
	// The command the message suggests works as printed, on the default files.
	var hinted []string
	for _, l := range strings.Split(errs, "\n") {
		if rest, ok := strings.CutPrefix(l, "type one in: throcken usage "); ok {
			hinted = strings.Fields(rest)
		}
	}
	if len(hinted) == 0 {
		t.Fatalf("stderr suggests no usage set command:\n%s", errs)
	}
	var setOut, setErr bytes.Buffer
	if code := runUsage(hinted, &setOut, &setErr, func(k string) string { return env[k] }); code != 0 || setOut.String() != "set   alpha: weekly 40% used\n" {
		t.Fatalf("%v: exit %d stdout %q stderr %q", hinted, code, setOut.String(), setErr.String())
	}
	code, out, errs = runRouteT(t, env, "--kind", "build")
	if code != 0 || !strings.HasPrefix(out, "route alpha: a-large on vendor-a, 58.0 points left") || errs != "" {
		t.Fatalf("default files: exit %d stderr %q\n%s", code, errs, out)
	}

	// Without XDG_STATE_HOME the readings sit under ~/.local/state.
	_, _, errs = runRouteT(t, map[string]string{"XDG_STATE_HOME": "relative"}, "--kind", "build")
	if want := filepath.Join(home, ".local", "state", "throcken", "readings.jsonl"); !strings.Contains(errs, want) {
		t.Errorf("stderr lacks %q:\n%s", want, errs)
	}
}

// A file that is missing or cannot be read as what it should be is exit 2,
// and so is a call the command cannot understand. Nothing is printed to
// stdout (T-218 acceptance 3).
func TestRouteCannotRun(t *testing.T) {
	plans, rd := routeFiles(t, routePlans, routeReadingLine("alpha", 40, 3600))
	badPlans, badReadings := routeFiles(t, `{"version": 1, "plans": [], "extra": true}`, routeReadingLine("alpha", 40, 3600)+"not json\n")
	missing := filepath.Join(t.TempDir(), "absent")
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"named plan file missing", []string{"--kind", "build", "--plans", missing, "--readings", rd}, "no plan file at " + missing},
		{"named readings file missing", []string{"--kind", "build", "--plans", plans, "--readings", missing}, "no readings file at " + missing},
		{"plan file is a directory", []string{"--kind", "build", "--plans", filepath.Dir(plans), "--readings", rd}, "cannot read the plan file"},
		{"plan file not a registry", []string{"--kind", "build", "--plans", badPlans, "--readings", rd}, badPlans + ": registry: "},
		{"readings line unreadable", []string{"--kind", "build", "--plans", plans, "--readings", badReadings}, badReadings + ": readings: line 2: "},
		{"no kind", []string{"--plans", plans, "--readings", rd}, "Usage: throcken route"},
		{"blank kind", []string{"--kind", " ", "--plans", plans, "--readings", rd}, "Usage: throcken route"},
		{"stray argument", []string{"--kind", "build", "extra", "--plans", plans}, "Usage: throcken route"},
		{"unknown flag", []string{"--kind", "build", "--start"}, "flag provided but not defined: -start"},
	} {
		code, out, errs := runRouteT(t, nil, c.args...)
		if code != 2 || out != "" || !strings.Contains(errs, c.want) {
			t.Errorf("%s: exit %d stdout %q stderr %q, want exit 2 and %q", c.name, code, out, errs, c.want)
		}
	}
}

// Text from the two files cannot move the cursor or start a line of its own.
func TestRouteCleansFileText(t *testing.T) {
	plans := `{"version": 1, "plans": [{"id": "alpha", "provider": "v\u001b[2J", "model": "m\nroute forged: x", "kinds": ["*"], "order": 1, "headroom": 0}]}`
	readings := fmt.Sprintf(`{"plan":"alpha","at":%d,"windows":{"w\nskip  forged":{"used":100,"reset":%d}}}`+"\n", routeAt, routeAt+3600)
	p, r := routeFiles(t, plans, readings)
	_, out, _ := runRouteT(t, nil, "--kind", "build", "--plans", p, "--readings", r)
	if strings.Count(out, "\n") != 2 || strings.ContainsRune(out, 0x1b) {
		t.Errorf("an exhausted plan must print two clean lines:\n%q", out)
	}
	p, r = routeFiles(t, plans, fmt.Sprintf(`{"plan":"alpha","at":%d,"windows":{"w":{"used":1,"reset":%d}}}`+"\n", routeAt, routeAt+3600))
	code, out, _ := runRouteT(t, nil, "--kind", "build", "--plans", p, "--readings", r)
	if code != 0 || strings.Count(out, "\n") != 1 || strings.ContainsRune(out, 0x1b) {
		t.Errorf("exit %d, a route must print one clean line:\n%q", code, out)
	}
}

// --json prints the decision as internal/route returns it, whether or not a
// plan can take the job (T-218 acceptance 4; the golden is in TestJSONGolden).
func TestRouteJSONIsTheDecision(t *testing.T) {
	week := int64(4 * 24 * 3600)
	readings := routeReadingLine("alpha", 40, week) + routeReadingLine("beta", 20, week)
	plans, rd := routeFiles(t, routePlans, readings)
	reg, err := route.ParseRegistry([]byte(routePlans))
	if err != nil {
		t.Fatal(err)
	}
	rs, err := route.ParseReadings([]byte(readings))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kind    string
		exclude []string
		exit    int
	}{
		{"build", []string{"beta"}, 0},
		{"review", []string{"beta", "a-review"}, 1},
	} {
		args := []string{"--kind", c.kind, "--plans", plans, "--readings", rd, "--json"}
		for _, e := range c.exclude {
			args = append(args, "--exclude", e)
		}
		code, out, errs := runRouteT(t, nil, args...)
		want, err := json.Marshal(route.Decide(reg, rs, route.Request{Kind: c.kind, Exclude: c.exclude, Now: routeAt}))
		if err != nil {
			t.Fatal(err)
		}
		if code != c.exit || out != string(want)+"\n" || errs != "" {
			t.Errorf("%s: exit %d stderr %q\ngot  %swant %s", c.kind, code, errs, out, want)
		}
	}
}

// The command is reachable from main, listed in the usage and offered as a
// near match, and its help exits 0.
func TestRouteIsWired(t *testing.T) {
	var usage bytes.Buffer
	printUsageTo(&usage)
	if !slices.Contains(commandNames, "route") || !strings.Contains(usage.String(), "\n  route ") {
		t.Error("route missing from commandNames or the usage text")
	}
	if got := nearCommand("rout"); got != "route" {
		t.Errorf("rout suggests %q", got)
	}
	for _, args := range [][]string{{"route", "-h"}, {"route", "--help"}, {"route", "help"}} {
		var out, errb bytes.Buffer
		code := runMain(args, strings.NewReader(""), &out, &errb, func(string) string { return "" })
		if code != 0 || !strings.HasPrefix(out.String(), "Usage: throcken route --kind K") {
			t.Errorf("%v: exit %d stdout %q stderr %q", args, code, out.String(), errb.String())
		}
	}
	var out, errb bytes.Buffer
	if code := runMain([]string{"route"}, strings.NewReader(""), &out, &errb, func(string) string { return "" }); code != 2 {
		t.Errorf("bare route: exit %d", code)
	}
}
