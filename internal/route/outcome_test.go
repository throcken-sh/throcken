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

func TestOutcomesMatchReference(t *testing.T) {
	data, err := os.ReadFile("testdata/outcome.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []outcomeCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) < 250 {
		t.Fatalf("only %d cases", len(file.Cases))
	}
	results := map[string]int{}
	for i, c := range file.Cases {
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
		{"full 75 minutes before the reset", []Point{at(day, 50), at(TargetLead+HitEarly, 100)}, 0, HitTarget},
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
