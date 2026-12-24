// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/route/readings"
)

const pacePlans = `{"version":1,"plans":[
  {"id":"alpha","provider":"vendor-a","model":"a-large","kinds":["*"],"order":1,"headroom":2},
  {"id":"beta","provider":"vendor-b","model":"b-large","kinds":["*"],"order":2,"headroom":0},
  {"id":"gamma","provider":"vendor-c","model":"c-small","kinds":["*"],"order":3,"headroom":0}]}`

// paceLine is one weekly reading taken at routeAt+at with a reset at routeAt+reset.
func paceLine(plan string, at int64, used float64, reset int64) string {
	return fmt.Sprintf(`{"plan":%q,"at":%d,"windows":{"weekly":{"used":%v,"reset":%d}}}`+"\n", plan, routeAt+at, used, routeAt+reset)
}

const (
	paceHour = int64(3600)
	paceDay  = 24 * paceHour
)

// paceHistory is three weeks of alpha and one unseen week of beta: alpha ran
// out two days early, then left 38 points, and is now 11% into an open week.
func paceHistory() string {
	return paceLine("alpha", -12*paceDay, 60, -9*paceDay) +
		paceLine("alpha", -11*paceDay, 98, -9*paceDay) +
		paceLine("alpha", -5*paceDay, 40, -2*paceDay) +
		paceLine("alpha", -2*paceDay-1800, 60, -2*paceDay) +
		paceLine("alpha", -2*paceHour, 10, 5*paceDay) +
		paceLine("alpha", -60, 11, 5*paceDay) +
		paceLine("beta", -4*paceDay, 55, -3*paceDay)
}

func runPaceReportT(t *testing.T, at int64, args ...string) (int, string, string) {
	t.Helper()
	old := routeNow
	routeNow = func() int64 { return at }
	t.Cleanup(func() { routeNow = old })
	var out, errb bytes.Buffer
	code := runMain(append([]string{"pace", "report"}, args...), strings.NewReader(""), &out, &errb, func(string) string { return "" })
	return code, out.String(), errb.String()
}

// The report shows each open window and the last scored resets, keeps the
// scores in a file next to the readings, and still shows them when the
// readings they came from are gone (T-220 acceptance 3 and 4).
func TestPaceReport(t *testing.T) {
	plans, rd := routeFiles(t, pacePlans, paceHistory())
	code, out, errs := runPaceReportT(t, routeAt, "--plans", plans, "--readings", rd)
	want := `alpha: weekly window 11% used, resets 2027-01-20T08:00:00Z, pace behind
  burn 0.5 points an hour, target 0.73 points an hour, projected to leave 27.1 points unused
  2027-01-06T08:00:00Z weekly: ran out early, full for 48 hours before the reset, since 2027-01-04T08:00:00Z
  2027-01-13T08:00:00Z weekly: left unused, 38 points, 60% used
beta: no open window (stale or invalid reading time)
  2027-01-12T08:00:00Z weekly: unmeasured, the last reading was 1440 minutes before the reset, 55% used
gamma: no open window (no reading)
  no reset scored yet
`
	if code != 0 || out != want || errs != "" {
		t.Fatalf("exit %d stderr %q\ngot:\n%swant:\n%s", code, errs, out, want)
	}
	scoresFile := filepath.Join(filepath.Dir(rd), "scores.json")
	first, err := os.ReadFile(scoresFile)
	if err != nil {
		t.Fatal(err)
	}
	// A second run scores nothing twice and leaves the file alone.
	if _, again, _ := runPaceReportT(t, routeAt, "--plans", plans, "--readings", rd); again != want {
		t.Fatalf("second run:\n%s", again)
	}
	if second, _ := os.ReadFile(scoresFile); string(second) != string(first) {
		t.Fatal("the second run changed the scores file")
	}
	// The old readings are gone. The scores are not.
	if err := os.WriteFile(rd, []byte(paceLine("alpha", -60, 11, 5*paceDay)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, out, _ = runPaceReportT(t, routeAt, "--plans", plans, "--readings", rd)
	for _, line := range []string{"ran out early, full for 48 hours", "left unused, 38 points", "unmeasured, the last reading was 1440 minutes"} {
		if !strings.Contains(out, line) {
			t.Errorf("after the readings were dropped the report lacks %q:\n%s", line, out)
		}
	}
	if !strings.Contains(out, "burn unknown, target 0.73 points an hour (burn rate unknown: needs fresh readings 30 minutes apart)") {
		t.Errorf("one reading shows no burn:\n%s", out)
	}
}

// A plan burning fast is projected to fill early, one that filled at the
// right time is a hit, and a reset the meter moved is an early reset.
func TestPaceReportProjectsEarlyAndHits(t *testing.T) {
	body := paceLine("alpha", -8*paceDay, 50, -paceDay) +
		paceLine("alpha", -paceDay-3000, 90, -paceDay) +
		paceLine("alpha", -paceDay-1200, 98, -paceDay) +
		paceLine("alpha", -2*paceHour, 40, 6*paceDay) +
		paceLine("alpha", -60, 50, 6*paceDay) +
		paceLine("beta", -9*paceDay, 20, -2*paceDay) +
		paceLine("beta", -3*paceDay, 3, 4*paceDay) // the meter moved the reset before it came
	plans, rd := routeFiles(t, pacePlans, body)
	code, out, errs := runPaceReportT(t, routeAt, "--plans", plans, "--readings", rd)
	want := `alpha: weekly window 50% used, resets 2027-01-21T08:00:00Z, pace ahead
  burn 5.04 points an hour, target 0.33 points an hour, projected to fill 134.2 hours before the target time
  2027-01-14T08:00:00Z weekly: hit target, full at 2027-01-14T07:40:00Z
beta: no open window (stale or invalid reading time)
  2027-01-13T08:00:00Z weekly: early reset, the meter moved it at 2027-01-12T08:00:00Z, 20% used
gamma: no open window (no reading)
  no reset scored yet
`
	if code != 0 || out != want || errs != "" {
		t.Fatalf("exit %d stderr %q\ngot:\n%swant:\n%s", code, errs, out, want)
	}
}

// The scores file keeps 12 resets for a plan (T-220 acceptance 4).
func TestPaceReportKeepsTwelve(t *testing.T) {
	var body string
	for week := int64(20); week >= 1; week-- {
		body += paceLine("alpha", -week*7*paceDay-600, 97, -week*7*paceDay)
	}
	plans, rd := routeFiles(t, pacePlans, body)
	_, out, _ := runPaceReportT(t, routeAt, "--plans", plans, "--readings", rd)
	if n := strings.Count(out, "weekly: hit target, 1 points left"); n != readings.KeepScores {
		t.Fatalf("%d scores shown, want %d:\n%s", n, readings.KeepScores, out)
	}
	s, err := readings.LoadScores(readings.ScoresPath(rd))
	if err != nil || len(s.Plans["alpha"]) != readings.KeepScores || s.Plans["alpha"][11].Reset != routeAt-7*paceDay {
		t.Fatalf("%+v %v", s.Resets("alpha"), err)
	}
}

// usage set and usage read score a finished reset before they drop the
// readings it was made from, so no run of pace report is needed in time.
func TestUsageScoresBeforeItDropsReadings(t *testing.T) {
	old := paceLine("alpha", -8*paceDay-600, 60, -8*paceDay+3000)
	plans, rd := routeFiles(t, pacePlans, old)
	saved := routeNow
	routeNow = func() int64 { return routeAt }
	defer func() { routeNow = saved }()
	var out, errb bytes.Buffer
	code := runUsage([]string{"set", "alpha", "--window", "weekly", "--used", "5", "--reset", "+6d", "--plans", plans, "--readings", rd}, &out, &errb, func(string) string { return "" })
	if code != 0 || !strings.Contains(out.String(), "dropped 1 reading over 8 days old") || errb.String() != "" {
		t.Fatalf("exit %d stdout %q stderr %q", code, out.String(), errb.String())
	}
	if data, _ := os.ReadFile(rd); strings.Count(string(data), "\n") != 1 {
		t.Fatalf("the old reading must be gone:\n%s", data)
	}
	_, report, _ := runPaceReportT(t, routeAt, "--plans", plans, "--readings", rd)
	if !strings.Contains(report, "weekly: left unused, 38 points, 60% used") {
		t.Fatalf("the reset was not scored before its reading was dropped:\n%s", report)
	}
}

// A scoring failure never costs a reading. With a scores file that cannot be
// read, usage set and usage read store the new reading, drop nothing and
// say so. Once the file is repaired the reset is scored first and only then
// are its readings dropped.
func TestUsageKeepsReadingsWhenScoringFails(t *testing.T) {
	old := paceLine("alpha", -8*paceDay-600, 60, -8*paceDay+3000)
	plans, rd := routeFiles(t, pacePlans, old)
	scoresFile := filepath.Join(filepath.Dir(rd), "scores.json")
	if err := os.WriteFile(scoresFile, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved := routeNow
	routeNow = func() int64 { return routeAt }
	defer func() { routeNow = saved }()
	set := func(used string) (int, string, string) {
		var out, errb bytes.Buffer
		code := runUsage([]string{"set", "alpha", "--window", "weekly", "--used", used, "--reset", "+6d", "--plans", plans, "--readings", rd}, &out, &errb, func(string) string { return "" })
		return code, out.String(), errb.String()
	}
	code, out, errs := set("5")
	if code != 0 || out != "set   alpha: weekly 5% used\n" {
		t.Fatalf("exit %d stdout %q stderr %q", code, out, errs)
	}
	for _, want := range []string{"warning: finished resets could not be scored", "scores.json: scores:", "no reading was dropped"} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errs)
		}
	}
	data, _ := os.ReadFile(rd)
	if lines := strings.Split(strings.TrimSpace(string(data)), "\n"); len(lines) != 2 || lines[0]+"\n" != old {
		t.Fatalf("the unscored old reading must stay and the new one must be stored:\n%s", data)
	}
	if broken, _ := os.ReadFile(scoresFile); string(broken) != "{broken" {
		t.Fatalf("the scores file was changed: %q", broken)
	}
	// usage read, with no reader to run, takes the same path.
	var rout, rerr bytes.Buffer
	if code := runUsage([]string{"read", "--plans", plans, "--readings", rd}, &rout, &rerr, func(string) string { return "" }); code != 0 || strings.Contains(rout.String(), "dropped") || !strings.Contains(rerr.String(), "no reading was dropped") {
		t.Fatalf("usage read: exit %d stdout %q stderr %q", code, rout.String(), rerr.String())
	}
	if data, _ = os.ReadFile(rd); !strings.HasPrefix(string(data), old) {
		t.Fatalf("usage read dropped the unscored reading:\n%s", data)
	}
	// The file is repaired: now the reset is scored, and then dropped.
	if err := os.Remove(scoresFile); err != nil {
		t.Fatal(err)
	}
	code, out, errs = set("6")
	if code != 0 || !strings.Contains(out, "dropped 1 reading over 8 days old") || errs != "" {
		t.Fatalf("repaired: exit %d stdout %q stderr %q", code, out, errs)
	}
	_, report, _ := runPaceReportT(t, routeAt, "--plans", plans, "--readings", rd)
	if !strings.Contains(report, "weekly: left unused, 38 points, 60% used") {
		t.Fatalf("the reset was not scored once the file was repaired:\n%s", report)
	}
}

// Readings too sparse to say when a window filled give an unmeasured reset
// that says so, a reading taken after the reset is left out and named, and
// a scores file edited by hand that lacks a figure does not stop the report.
func TestPaceReportSparseLateAndHandEdited(t *testing.T) {
	body := paceLine("alpha", -4*paceDay, 50, -paceDay) +
		paceLine("alpha", -paceDay-1800, 98, -paceDay) + // full 30 minutes before, last seen 3 days earlier
		paceLine("beta", -2*paceDay-1800, 100, -2*paceDay-600) + // full with no reading before
		paceLine("gamma", -2*paceDay-1800, 60, -2*paceDay) +
		paceLine("gamma", -2*paceDay+30, 61, -2*paceDay) // taken 30 seconds after the reset
	plans, rd := routeFiles(t, pacePlans, body)
	code, out, errs := runPaceReportT(t, routeAt, "--plans", plans, "--readings", rd)
	want := `alpha: no open window (stale or invalid reading time)
  2027-01-14T08:00:00Z weekly: unmeasured, first seen full at 2027-01-14T07:30:00Z, and the reading before that was 4290 minutes earlier
beta: no open window (stale or invalid reading time)
  2027-01-13T07:50:00Z weekly: unmeasured, first seen full at 2027-01-13T07:30:00Z, with no reading before that
gamma: no open window (stale or invalid reading time)
  2027-01-13T08:00:00Z weekly: left unused, 40 points, 60% used (1 reading taken after the reset was left out)
`
	if code != 0 || out != want || errs != "" {
		t.Fatalf("exit %d stderr %q\ngot:\n%swant:\n%s", code, errs, out, want)
	}
	edited := `{"version":1,"plans":{"alpha":[
	  {"window":"weekly","reset":1799000000,"result":"ran out early","readings":1},
	  {"window":"weekly","reset":1799100000,"result":"left unused","readings":1},
	  {"window":"weekly","reset":1799200000,"result":"hit target","readings":1},
	  {"window":"weekly","reset":1799300000,"result":"early reset","readings":1},
	  {"window":"weekly","reset":1799400000,"result":"something new","readings":1}]}}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(rd), "scores.json"), []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runPaceReportT(t, routeAt, "--plans", plans, "--readings", rd)
	if code != 0 || strings.Count(out, " weekly: ") < 7 || !strings.Contains(out, "ran out early, full for an unknown number of hours") || !strings.Contains(out, "left unused, an unknown number of points, no usage figure") {
		t.Fatalf("hand-edited scores: exit %d stderr %q\n%s", code, errs, out)
	}
}

func TestPaceReportCannotRun(t *testing.T) {
	plans, rd := routeFiles(t, pacePlans, paceHistory())
	missing := filepath.Join(t.TempDir(), "absent")
	bad := filepath.Join(t.TempDir(), "readings.jsonl")
	if err := os.WriteFile(bad, []byte("nope\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"no plan file", []string{"--plans", missing, "--readings", rd}, "no plan file at"},
		{"named readings missing", []string{"--plans", plans, "--readings", missing}, "no readings file at"},
		{"readings unreadable", []string{"--plans", plans, "--readings", bad}, "readings: line 1"},
		{"stray argument", []string{"alpha", "--plans", plans}, "Usage: throcken pace report"},
		{"unknown flag", []string{"--week"}, "flag provided but not defined: -week"},
	} {
		code, out, errs := runPaceReportT(t, routeAt, c.args...)
		if code != 2 || out != "" || !strings.Contains(errs, c.want) {
			t.Errorf("%s: exit %d stdout %q stderr %q", c.name, code, out, errs)
		}
	}
	// A scores file that cannot be read stops the report and is left alone.
	scoresFile := filepath.Join(filepath.Dir(rd), "scores.json")
	if err := os.WriteFile(scoresFile, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errs := runPaceReportT(t, routeAt, "--plans", plans, "--readings", rd)
	if data, _ := os.ReadFile(scoresFile); code != 2 || !strings.Contains(errs, "scores.json: scores:") || string(data) != "{broken" {
		t.Fatalf("broken scores: exit %d stderr %q file %q", code, errs, data)
	}
	if code, out, _ := runPaceReportT(t, routeAt, "-h"); code != 0 || !strings.HasPrefix(out, "Usage: throcken pace report") {
		t.Errorf("help: exit %d %q", code, out)
	}
}
