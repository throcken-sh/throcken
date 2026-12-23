// SPDX-License-Identifier: Apache-2.0

package route

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

const (
	now  = int64(1800000000)
	hour = int64(3600)
	day  = 24 * hour
)

// weekly builds a plan's readings: one weekly window that went from
// used-rate*2 to used over the last two hours, so the burn rate is rate
// points an hour.
func weekly(plan string, used, rate float64, reset int64) []Reading {
	at := func(t int64, u float64) Reading {
		return Reading{Plan: plan, At: t, Windows: map[string]Window{"weekly": {Used: u, Reset: reset}}}
	}
	return []Reading{at(now-60-2*hour, used-2*rate), at(now-60, used)}
}

func plan(id string, order int) Plan {
	return Plan{ID: id, Provider: "vendor-" + id, Model: id + "-model", Kinds: []string{"*"}, Order: order}
}

func reg(plans ...Plan) Registry {
	return Registry{Version: 1, FlexibleKinds: []string{"backlog"}, Plans: plans}
}

func ids(d Decision) string {
	var out []string
	for _, r := range d.Routes {
		out = append(out, r.Plan)
	}
	return strings.Join(out, ",")
}

func skip(t *testing.T, d Decision, plan string) Skip {
	t.Helper()
	for _, s := range d.Skipped {
		if s.Plan == plan {
			return s
		}
	}
	t.Fatalf("%s was not skipped: routes %s", plan, ids(d))
	return Skip{}
}

func cat(lists ...[]Reading) []Reading {
	var out []Reading
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

func TestBehindGoesFirstAndAheadLast(t *testing.T) {
	// Each plan has 50 points and 4 days left, so the target is about 0.52 an hour.
	readings := cat(
		weekly("a", 50, 0.9, now+4*day), // ahead, but only sorted last
		weekly("b", 50, 0.5, now+4*day), // on pace
		weekly("c", 50, 0.1, now+4*day), // behind
	)
	d := Decide(reg(plan("a", 1), plan("b", 2), plan("c", 3)), readings, Request{Kind: "build", Now: now})
	if ids(d) != "c,b" {
		t.Fatalf("routes %s, want c,b: %+v", ids(d), d.Skipped)
	}
	if s := skip(t, d, "a"); s.State != SkipThrottled || !strings.Contains(s.Reason, "c is filling and goes first") {
		t.Fatalf("a: %+v", s)
	}
	if d.Routes[0].Pace.State != Behind || !d.Routes[0].Pace.Fill || d.Routes[0].Share <= d.Routes[1].Share {
		t.Fatalf("the plan behind pace should fill and take the larger share: %+v", d.Routes)
	}
}

func TestAheadPlanStillTakesFixedWorkWhenNothingFills(t *testing.T) {
	readings := cat(weekly("a", 50, 0.9, now+4*day), weekly("b", 50, 0.5, now+4*day))
	r := reg(plan("a", 1), plan("b", 2))
	if d := Decide(r, readings, Request{Kind: "build", Now: now}); ids(d) != "b,a" {
		t.Fatalf("build routes %s, want b,a", ids(d))
	}
	d := Decide(r, readings, Request{Kind: "backlog", Now: now})
	if ids(d) != "b" {
		t.Fatalf("backlog routes %s, want b", ids(d))
	}
	if s := skip(t, d, "a"); s.State != SkipThrottled || !strings.HasPrefix(s.Reason, "pace: burning 0.90 pp/h") {
		t.Fatalf("a: %+v", s)
	}
}

func TestReadingsThatCannotBeTrustedNeverRoute(t *testing.T) {
	ok := weekly("ok", 20, 0.1, now+4*day)
	stale := weekly("stale", 20, 0.1, now+4*day)
	stale[1].At = now - Fresh - 1
	future := weekly("future", 20, 0.1, now+4*day)
	future[1].At = now + Skew + 1
	billed := weekly("billed", 20, 0.1, now+4*day)
	billed[1].Billed = true
	elapsed := weekly("elapsed", 20, 0.1, now+4*day)
	elapsed[1].Windows["session"] = Window{Used: 5, Reset: now}
	invalid := weekly("invalid", 20, 0.1, now+4*day)
	invalid[1].Windows["weekly"] = Window{Used: 101, Reset: now + day}
	empty := []Reading{{Plan: "empty", At: now - 5}}
	r := reg(plan("ok", 1), plan("stale", 2), plan("future", 3), plan("billed", 4), plan("elapsed", 5),
		plan("invalid", 6), plan("empty", 7), plan("none", 8))
	d := Decide(r, cat(ok, stale, future, billed, elapsed, invalid, empty), Request{Kind: "build", Now: now})
	if ids(d) != "ok" {
		t.Fatalf("routes %s, want ok", ids(d))
	}
	want := map[string][2]string{
		"stale":   {SkipUnknown, "stale or invalid reading time"},
		"future":  {SkipUnknown, "stale or invalid reading time"},
		"billed":  {SkipBlocked, "reading reports billed usage"},
		"elapsed": {SkipUnknown, "session window: missing or elapsed reset"},
		"invalid": {SkipUnknown, "weekly window: invalid utilization"},
		"empty":   {SkipUnknown, "no included windows"},
		"none":    {SkipUnknown, "no reading"},
	}
	for id, w := range want {
		if s := skip(t, d, id); s.State != w[0] || s.Reason != w[1] {
			t.Errorf("%s: got %+v, want %v", id, s, w)
		}
	}
}

func TestAReadingJustAheadOfTheClockCounts(t *testing.T) {
	rs := weekly("a", 20, 0.1, now+4*day)
	rs[1].At = now + Skew
	d := Decide(reg(plan("a", 1)), rs, Request{Kind: "build", Now: now})
	if ids(d) != "a" || d.Routes[0].Pace.Burn == nil {
		t.Fatalf("got %+v", d)
	}
}

func TestHeadroomAndTheTightestWindow(t *testing.T) {
	a := plan("a", 1)
	a.Headroom = 2
	rs := weekly("a", 40, 0.1, now+4*day)
	rs[1].Windows["session"] = Window{Used: 98, Reset: now + hour}
	d := Decide(reg(a), rs, Request{Kind: "build", Now: now})
	s := skip(t, d, "a")
	if s.State != SkipExhausted || s.Reason != "session window full" || s.Until != now+hour {
		t.Fatalf("got %+v", s)
	}
	rs[1].Windows["session"] = Window{Used: 90, Reset: now + hour}
	d = Decide(reg(a), rs, Request{Kind: "build", Now: now})
	if ids(d) != "a" || d.Routes[0].Remaining != 8 || d.Routes[0].Pace.Window != "weekly" {
		t.Fatalf("got %+v", d)
	}
}

func TestAReviewSkipsTheAuthorsModel(t *testing.T) {
	a, b := plan("a", 1), plan("b", 2)
	a.ReviewModel = "a-review"
	readings := cat(weekly("a", 50, 0.5, now+4*day), weekly("b", 50, 0.5, now+4*day))
	d := Decide(reg(a, b), readings, Request{Kind: "review", Exclude: []string{"a-review"}, Now: now})
	if ids(d) != "b" || skip(t, d, "a").State != SkipExcluded {
		t.Fatalf("got %+v", d)
	}
	d = Decide(reg(a, b), readings, Request{Kind: "review-high-stakes", Exclude: []string{"a-model"}, Now: now})
	if ids(d) != "a,b" || d.Routes[0].Model != "a-review" {
		t.Fatalf("a reviews on its review model, which is not the author's: %+v", d)
	}
	d = Decide(reg(a, b), readings, Request{Kind: "build", Exclude: []string{"b"}, Now: now})
	if ids(d) != "a" || d.Routes[0].Model != "a-model" {
		t.Fatalf("got %+v", d)
	}
}

func TestKinds(t *testing.T) {
	a, b := plan("a", 1), plan("b", 2)
	a.Kinds = []string{"review"}
	b.Kinds = []string{"build"}
	readings := cat(weekly("a", 50, 0.5, now+4*day), weekly("b", 50, 0.5, now+4*day))
	for kind, want := range map[string]string{"review": "a", "review-high-stakes": "a", "build": "b", "design": ""} {
		if d := Decide(reg(a, b), readings, Request{Kind: kind, Now: now}); ids(d) != want {
			t.Errorf("%s: routes %q, want %q", kind, ids(d), want)
		}
	}
	d := Decide(reg(a, b), readings, Request{Kind: "design", Now: now})
	if _, ok := d.First(); ok || skip(t, d, "a").State != SkipKind {
		t.Fatalf("got %+v", d)
	}
	out, err := json.Marshal(d)
	if err != nil || !strings.Contains(string(out), `"routes":[]`) {
		t.Fatalf("an empty decision still lists routes: %s %v", out, err)
	}
}

func TestANearlyEmptyPlanGoesLast(t *testing.T) {
	// low has 2 points left and is far behind pace. It must not fill.
	readings := cat(weekly("low", 98, 0, now+4*day), weekly("b", 50, 0.9, now+4*day))
	d := Decide(reg(plan("low", 1), plan("b", 2)), readings, Request{Kind: "build", Now: now})
	if ids(d) != "b,low" {
		t.Fatalf("routes %s, want b,low: %+v", ids(d), d.Skipped)
	}
	last := d.Routes[1]
	if !last.Pace.Low || last.Pace.Fill || last.Rank < lowRank {
		t.Fatalf("low: %+v", last)
	}
	if first, _ := d.First(); first.Plan != "b" {
		t.Fatalf("first %s", first.Plan)
	}
	only := Decide(reg(plan("low", 1)), readings, Request{Kind: "build", Now: now})
	if first, ok := only.First(); !ok || first.Plan != "low" {
		t.Fatalf("a low plan still runs when it is the only one: %+v", only)
	}
}

func TestAFillingPlanTakesItsPreferredKindFirst(t *testing.T) {
	a, b := plan("a", 1), plan("b", 2)
	a.Prefers = []string{"review"}
	b.Prefers = []string{"build"}
	readings := cat(weekly("a", 50, 0.1, now+4*day), weekly("b", 50, 0.1, now+4*day))
	if d := Decide(reg(a, b), readings, Request{Kind: "build", Now: now}); ids(d) != "b,a" {
		t.Fatalf("build routes %s, want b,a", ids(d))
	}
	if d := Decide(reg(a, b), readings, Request{Kind: "review", Now: now}); ids(d) != "a,b" {
		t.Fatalf("review routes %s, want a,b", ids(d))
	}
}

func TestTiesGoByOrderThenMostLeft(t *testing.T) {
	readings := cat(weekly("a", 50, 0.5, now+4*day), weekly("b", 40, 0.6, now+4*day), weekly("c", 30, 0.7, now+4*day))
	a, b, c := plan("a", 2), plan("b", 1), plan("c", 1)
	d := Decide(reg(a, b, c), readings, Request{Kind: "build", Now: now})
	if ids(d) != "c,b,a" {
		t.Fatalf("routes %s, want c,b,a: %+v", ids(d), d.Routes)
	}
}

func TestSameInputSameDecision(t *testing.T) {
	readings := cat(weekly("a", 50, 0.9, now+4*day), weekly("b", 50, 0.5, now+4*day), weekly("c", 50, 0.1, now+4*day))
	r := reg(plan("a", 1), plan("b", 1), plan("c", 1))
	first := Decide(r, readings, Request{Kind: "build", Now: now})
	reversed := make([]Reading, len(readings))
	for i, x := range readings {
		reversed[len(readings)-1-i] = x
	}
	for i := 0; i < 20; i++ {
		if got := Decide(r, reversed, Request{Kind: "build", Now: now}); !reflect.DeepEqual(got, first) {
			t.Fatalf("run %d differs:\n%+v\n%+v", i, got, first)
		}
	}
}

func TestSprintBeforeTheReset(t *testing.T) {
	// Five hours to the reset with 30 points left and a slow burn: sprint.
	readings := cat(weekly("a", 70, 0.5, now+5*hour), weekly("b", 50, 0.1, now+4*day))
	d := Decide(reg(plan("a", 2), plan("b", 1)), readings, Request{Kind: "build", Now: now})
	if ids(d) != "a,b" || d.Routes[0].Pace.State != Sprint || d.Routes[0].Pace.Weight != 4 {
		t.Fatalf("got %s %+v", ids(d), d.Routes)
	}
}

// TestAWeekOfWork replays seven days of five-minute ticks. Every tick offers
// two flexible jobs to the first route, and each job costs a fixed number
// of points, four times what the two plans can carry in a week. With no
// pacing both plans would be full after 42 hours, 126 hours before the
// target time. Paced, they run about a quarter above the target rate all
// week, because a plan is only held back once it is 1.25 times ahead, and
// fill up 1.6 hours before the target time. The test holds that result to
// two hours. It does not show the 15 minute target being met.
func TestAWeekOfWork(t *testing.T) {
	const tick, cost = int64(300), 0.2
	start := now
	type meter struct {
		used  float64
		reset int64
		full  int64
	}
	meters := map[string]*meter{"a": {reset: start + 7*day}, "b": {reset: start + 7*day}}
	a, b := plan("a", 1), plan("b", 2)
	a.Kinds, b.Kinds = []string{"backlog"}, []string{"backlog"}
	r := reg(a, b)
	var readings []Reading
	started, refused := 0, 0
	for at := start; at < start+7*day-TargetLead; at += tick {
		for _, id := range []string{"a", "b"} {
			m := meters[id]
			readings = append(readings, Reading{Plan: id, At: at,
				Windows: map[string]Window{"weekly": {Used: m.used, Reset: m.reset}}})
		}
		// Demand is two jobs a tick, more than both plans can carry all week:
		// 2 jobs x 0.2 points x 2016 ticks is 806 points against 200.
		for job := 0; job < 2; job++ {
			d := Decide(r, readings, Request{Kind: "backlog", Now: at})
			first, ok := d.First()
			if !ok {
				refused++
				continue
			}
			started++
			m := meters[first.Plan]
			m.used += cost
			if m.used >= 100 {
				m.used = 100
				if m.full == 0 {
					m.full = at
				}
			}
			// The job shows on the meter at once, as a reading in the same tick.
			readings = append(readings, Reading{Plan: first.Plan, At: at,
				Windows: map[string]Window{"weekly": {Used: m.used, Reset: m.reset}}})
		}
		if len(readings) > 400 {
			readings = readings[len(readings)-400:]
		}
	}
	for id, m := range meters {
		target := m.reset - TargetLead
		if m.full != 0 && target-m.full > 2*hour {
			t.Errorf("plan %s ran out %.1f h before its target time", id, float64(target-m.full)/3600)
		}
		if m.used < 95 {
			t.Errorf("plan %s ended at %.1f%% used with work still waiting", id, m.used)
		}
	}
	if started == 0 || refused == 0 {
		t.Fatalf("started %d refused %d: the week should both start and hold back work", started, refused)
	}
}

func TestExampleFiles(t *testing.T) {
	plans, err := os.ReadFile("testdata/plans.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := ParseRegistry(plans)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := os.ReadFile("testdata/readings.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	readings, err := ParseReadings(lines)
	if err != nil || len(readings) != 4 {
		t.Fatalf("%d readings, %v", len(readings), err)
	}
	// alpha used 0.2 points in two hours with 4 days left: behind. beta used
	// 6 points in two hours with 2 days left and 12 to spare: ahead.
	d := Decide(r, readings, Request{Kind: "build", Now: now})
	if ids(d) != "alpha" || d.Routes[0].Pace.State != Behind {
		t.Fatalf("build: %s %+v", ids(d), d)
	}
	if s := skip(t, d, "beta"); s.State != SkipThrottled {
		t.Fatalf("beta: %+v", s)
	}
	d = Decide(r, readings, Request{Kind: "review", Exclude: []string{"a-review"}, Now: now})
	if ids(d) != "beta" || d.Routes[0].Pace.State != Ahead {
		t.Fatalf("review: %s %+v", ids(d), d)
	}
}
