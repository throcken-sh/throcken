// SPDX-License-Identifier: Apache-2.0

package route

import (
	"strings"
	"testing"
)

func TestParseRegistryReaderAndFresh(t *testing.T) {
	good := `{"version":1,"plans":[{"id":"a","model":"m","kinds":["*"],"reader":["/bin/meter","--plan","a"],"fresh_minutes":720}]}`
	r, err := ParseRegistry([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	p := r.Plans[0]
	if len(p.Reader) != 3 || p.Reader[0] != "/bin/meter" || p.FreshFor() != 720*60 {
		t.Fatalf("%+v", p)
	}
	if (Plan{}).FreshFor() != Fresh {
		t.Fatal("a plan with no fresh_minutes uses Fresh")
	}
	for want, text := range map[string]string{
		"reader has no command":  strings.Replace(good, `["/bin/meter","--plan","a"]`, `[]`, 1),
		"reader has no command ": strings.Replace(good, `"/bin/meter"`, `" "`, 1),
		"NUL byte":               strings.Replace(good, `"--plan"`, `"a\u0000b"`, 1),
		"fresh_minutes -1":       strings.Replace(good, `720`, `-1`, 1),
		"fresh_minutes 10081":    strings.Replace(good, `720`, `10081`, 1),
		// A reader is an argument list. A string would need a shell.
		"cannot unmarshal string": strings.Replace(good, `["/bin/meter","--plan","a"]`, `"/bin/meter --plan a"`, 1),
	} {
		if _, err := ParseRegistry([]byte(text)); err == nil || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Errorf("%s: got %v", want, err)
		}
	}
}

// A plan uses its own fresh_minutes in place of the fixed 10 minutes
// (T-219 acceptance 1).
func TestFreshMinutesReplacesTheFixedWindow(t *testing.T) {
	old := []Reading{{Plan: "a", At: now - 11*60, Windows: map[string]Window{"weekly": {Used: 20, Reset: now + 4*day}}}}
	a := plan("a", 1)
	d := Decide(reg(a), old, Request{Kind: "build", Now: now})
	if s := skip(t, d, "a"); s.State != SkipUnknown {
		t.Fatalf("11 minutes old with the default: %+v", s)
	}
	a.FreshMinutes = 12
	if d = Decide(reg(a), old, Request{Kind: "build", Now: now}); ids(d) != "a" {
		t.Fatalf("11 minutes old with fresh_minutes 12 must route: %+v", d.Skipped)
	}
	a.FreshMinutes = 5
	fresh := []Reading{{Plan: "a", At: now - 6*60, Windows: map[string]Window{"weekly": {Used: 20, Reset: now + 4*day}}}}
	d = Decide(reg(a), fresh, Request{Kind: "build", Now: now})
	if s := skip(t, d, "a"); s.State != SkipUnknown {
		t.Fatalf("6 minutes old with fresh_minutes 5 is stale: %+v", s)
	}
}

// A hand-fed plan with fresh_minutes 720 is routed by what is left and its
// pace is unknown, also close to the reset, where a fresh reading would
// sprint, and also when two old readings would give a burn rate (T-219
// acceptance 8).
func TestHandFedPlanIsRoutedByWhatIsLeft(t *testing.T) {
	hand := func(id string, used float64, age, reset int64) Reading {
		return Reading{Plan: id, At: now - age, Windows: map[string]Window{"monthly": {Used: used, Reset: reset}}}
	}
	a, b, c := plan("a", 1), plan("b", 1), plan("c", 1)
	a.FreshMinutes, b.FreshMinutes, c.FreshMinutes = 720, 720, 720
	readings := []Reading{
		hand("a", 70, 5*hour, now+2*hour), // near its reset: a fresh reading would sprint
		hand("b", 10, 9*hour, now+9*day),
		hand("b", 30, 5*hour, now+9*day), // two readings: still no pace
		hand("c", 99, 5*hour, now+9*day), // nearly empty
	}
	d := Decide(reg(a, b, c), readings, Request{Kind: "build", Now: now})
	if ids(d) != "b,a,c" {
		t.Fatalf("routes %s, want b,a,c (most left first, nearly empty last): %+v", ids(d), d.Skipped)
	}
	for _, r := range d.Routes {
		if r.Pace.State != Unknown || r.Pace.Fill || r.Pace.Throttle || r.Pace.Burn != nil || r.Pace.Weight != 1 {
			t.Errorf("%s: pace %+v, want a neutral unknown", r.Plan, r.Pace)
		}
		if !strings.Contains(r.Pace.Why, "300 minutes old: routed by what is left") {
			t.Errorf("%s: why %q", r.Plan, r.Pace.Why)
		}
	}
	if d.Routes[0].Remaining != 70 || !d.Routes[2].Pace.Low {
		t.Errorf("remaining and low must survive: %+v", d.Routes)
	}
	// The same plan with a reading inside the standard 10 minutes keeps its pace.
	d = Decide(reg(a), []Reading{hand("a", 70, 60, now+2*hour)}, Request{Kind: "build", Now: now})
	if d.Routes[0].Pace.State != Sprint {
		t.Errorf("a fresh reading near the reset sprints: %+v", d.Routes[0].Pace)
	}
	// Past 720 minutes the plan is unknown again.
	d = Decide(reg(a), []Reading{hand("a", 70, 721*60, now+2*day)}, Request{Kind: "build", Now: now})
	if s := skip(t, d, "a"); s.State != SkipUnknown {
		t.Errorf("721 minutes old: %+v", s)
	}
}
