// SPDX-License-Identifier: Apache-2.0

package route

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// outcomeCase is one row of testdata/outcome.json. The file was produced by
// running the reference scorer this code was ported from over synthetic
// readings, so the test fails on any difference from it. SPEC.md says how
// the rows were chosen.
type outcomeCase struct {
	Points   []Point   `json:"points"`
	Now      int64     `json:"now"`
	Headroom float64   `json:"headroom"`
	Scored   []int64   `json:"scored"`
	Want     []Outcome `json:"want"`
}

func outcomeCases(t *testing.T, name string) []outcomeCase {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []outcomeCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	return file.Cases
}

// sparseFill reports whether got is the one result this package gives that
// the reference does not: the reference calls a reset a hit when the first
// full reading is inside the last 75 minutes, whatever came before, and this
// package calls it unmeasured when the reading before that one is older
// than the 75 minutes, or missing, since the window may have filled in the
// gap. Everything but the result and the gap must still agree.
func sparseFill(c outcomeCase, got, want Outcome) bool {
	if want.Result != HitTarget || want.FullAt == 0 || got.Result != Unmeasured || got.FullAt != want.FullAt {
		return false
	}
	// The gap is checked against the readings themselves, not the code.
	var before *Point
	for i, p := range c.Points {
		if oneReset(p.Reset, want.Reset, EarlyReset) && p.At < want.FullAt && p.At <= want.Reset && (before == nil || p.At > before.At) {
			before = &c.Points[i]
		}
	}
	if before != nil && want.Reset-before.At <= TargetLead+HitEarly {
		return false
	}
	if (before == nil) != (got.GapMin == nil) {
		return false
	}
	got.Result, got.GapMin = want.Result, nil
	return reflect.DeepEqual(got, want)
}

// lateReading reports whether got differs from the reference only because
// the history holds a reading taken after the reset that still names it.
// The reference scores it as the last reading, with an age under zero that
// rounds to 0 or goes negative. This package leaves it out and counts it.
func lateReading(c outcomeCase, got, want Outcome) bool {
	late := 0
	for _, p := range c.Points {
		if oneReset(p.Reset, want.Reset, EarlyReset) && p.At > want.Reset {
			late++
		}
	}
	return late > 0 && got.Late == late && got.Reset == want.Reset && got.Readings == want.Readings-late &&
		(got.AgeMin == nil || *got.AgeMin >= 0) && want.Result != ResetEarly
}

func TestOutcomesMatchReference(t *testing.T) {
	cases := outcomeCases(t, "outcome.json")
	if len(cases) < 250 {
		t.Fatalf("only %d cases", len(cases))
	}
	results := map[string]int{}
	sparse, late := 0, 0
	for i, c := range cases {
		before := append([]Point(nil), c.Points...)
		got := Outcomes(c.Points, c.Now, c.Headroom, c.Scored)
		if len(before) > 0 && !reflect.DeepEqual(c.Points, before) {
			t.Fatalf("case %d: Outcomes changed its readings", i)
		}
		if len(got) != len(c.Want) {
			t.Errorf("case %d: %d outcomes, want %d", i, len(got), len(c.Want))
			continue
		}
		for j := range got {
			results[got[j].Result]++
			if sparseFill(c, got[j], c.Want[j]) {
				sparse++
				continue
			}
			if lateReading(c, got[j], c.Want[j]) {
				late++
				continue
			}
			g, _ := json.Marshal(got[j])
			w, _ := json.Marshal(c.Want[j])
			if string(g) != string(w) {
				t.Errorf("case %d outcome %d:\n got %s\nwant %s", i, j, g, w)
			}
		}
	}
	for _, r := range []string{HitTarget, RanOutEarly, LeftUnused, Unmeasured, ResetEarly} {
		if results[r] < 10 {
			t.Errorf("only %d cases of %q, want at least 10", results[r], r)
		}
	}
	t.Logf("%d outcomes differ from the reference by the sparse fill rule and %d by the late reading rule: %v", sparse, late, results)
	if sparse == 0 {
		t.Error("no reference case meets the sparse fill rule: the fixture no longer covers it")
	}
}

// testdata/outcome_rules.json holds the two rules this package adds to the
// reference, with results written by hand: a fill seen through sparse
// readings is unmeasured, and a reading taken after the reset is left out.
func TestOutcomeRulesFixture(t *testing.T) {
	cases := outcomeCases(t, "outcome_rules.json")
	if len(cases) < 15 {
		t.Fatalf("only %d cases", len(cases))
	}
	for i, c := range cases {
		got := Outcomes(c.Points, c.Now, c.Headroom, c.Scored)
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(c.Want)
		if string(g) != string(w) {
			t.Errorf("case %d:\n got %s\nwant %s", i, g, w)
		}
		for _, o := range got {
			if o.AgeMin != nil && *o.AgeMin < 0 {
				t.Errorf("case %d: negative age %d", i, *o.AgeMin)
			}
		}
	}
}

// The rules of one reset, by hand, at their edges.
func TestScoreByHand(t *testing.T) {
	reset := now - 60
	at := func(before int64, used float64) Point { return Point{At: reset - before, Used: used, Reset: reset} }
	for _, c := range []struct {
		name     string
		points   []Point
		headroom float64
		want     string
	}{
		{"full 75 minutes before the reset, not full just before", []Point{at(TargetLead+HitEarly, 50), at(TargetLead+HitEarly, 100)}, 0, HitTarget},
		{"full inside the 75 minutes, the reading before a day old", []Point{at(day, 50), at(600, 100)}, 0, Unmeasured},
		{"full inside the 75 minutes, no reading before", []Point{at(600, 100)}, 0, Unmeasured},
		{"only a reading after the reset", []Point{at(-30, 100)}, 0, Unmeasured},
		{"full a second earlier", []Point{at(day, 50), at(TargetLead+HitEarly+1, 100)}, 0, RanOutEarly},
		{"full under the headroom", []Point{at(3*hour, 98)}, 2, RanOutEarly},
		{"5 points left", []Point{at(60, 95)}, 0, HitTarget},
		{"5.1 points left", []Point{at(60, 94.9)}, 0, LeftUnused},
		{"last reading 2 hours before", []Point{at(OutcomeCover, 50)}, 0, LeftUnused},
		{"last reading a second earlier", []Point{at(OutcomeCover+1, 50)}, 0, Unmeasured},
		{"no reading", nil, 0, Unmeasured},
	} {
		got, ok := Score(c.points, reset, now, c.headroom, false)
		if !ok || got.Result != c.want {
			t.Errorf("%s: %+v %v, want %s", c.name, got, ok, c.want)
		}
	}
	if _, ok := Score([]Point{at(60, 95)}, now+1, now, 0, false); ok {
		t.Error("a reset still to come has no score")
	}
	got, _ := Score([]Point{at(day, 50), at(26*hour+1800, 100), at(hour, 100)}, reset, now, 0, false)
	if got.Result != RanOutEarly || *got.IdleHours != 26.5 || got.FullAt != reset-26*hour-1800 || *got.Used != 100 || *got.AgeMin != 60 {
		t.Errorf("idle hours count from the first full reading: %+v", got)
	}
	got, _ = Score([]Point{at(30*60, 60)}, reset, now, 2, false)
	if got.Result != LeftUnused || *got.Unused != 38 || got.LastAt != reset-30*60 {
		t.Errorf("unused points are under the headroom: %+v", got)
	}
}

// A reset the meter moved later before it came is an early reset, scored
// once, and the reset that replaced it is scored when its own time comes.
func TestOutcomesEarlyResetAndScored(t *testing.T) {
	old, moved := now-2*day, now+5*day
	pts := []Point{
		{At: old - 3*day, Used: 40, Reset: old},
		{At: old - 2*hour, Used: 70, Reset: old},
		{At: old - hour, Used: 1, Reset: moved},
	}
	got := Outcomes(pts, now, 0, nil)
	if len(got) != 1 || got[0].Result != ResetEarly || got[0].Reset != old || *got[0].Used != 70 || got[0].SeenAt != old-hour || *got[0].AgeMin != 60 {
		t.Fatalf("%+v", got)
	}
	if again := Outcomes(pts, now, 0, []int64{old + 30}); len(again) != 0 {
		t.Fatalf("a scored reset was scored again: %+v", again)
	}
	later := Outcomes(append(pts, Point{At: moved - 600, Used: 97, Reset: moved}), moved+1, 0, []int64{old})
	if len(later) != 1 || later[0].Result != HitTarget || later[0].Reset != moved || *later[0].Unused != 3 {
		t.Fatalf("%+v", later)
	}
}
