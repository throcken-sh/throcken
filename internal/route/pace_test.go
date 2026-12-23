// SPDX-License-Identifier: Apache-2.0

package route

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

// controlCase is one row of testdata/control.json. The file was produced by
// running the reference controller this package was ported from over
// synthetic windows and histories, so the test fails on any difference
// from it. SPEC.md says how the rows were chosen.
type controlCase struct {
	Windows  map[string]Window `json:"windows"`
	History  []Point           `json:"history"`
	Headroom float64           `json:"headroom"`
	Want     struct {
		State     string   `json:"state"`
		Weight    float64  `json:"weight"`
		Fill      bool     `json:"fill"`
		Throttle  bool     `json:"throttle"`
		Low       bool     `json:"low"`
		Why       string   `json:"why"`
		Window    *string  `json:"window"`
		Reset     *int64   `json:"reset"`
		Remaining *float64 `json:"remaining_pp"`
		Target    *float64 `json:"target_pp_hour"`
		Burn      *float64 `json:"burn_pp_hour"`
		Idle      *float64 `json:"projected_idle_hours"`
	} `json:"want"`
}

func same(a *float64, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return math.Abs(*a-*b) < 1e-9
}

func TestControlMatchesReference(t *testing.T) {
	data, err := os.ReadFile("testdata/control.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Now   int64         `json:"now"`
		Cases []controlCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) < 300 {
		t.Fatalf("only %d cases", len(file.Cases))
	}
	states := map[string]int{}
	for i, c := range file.Cases {
		got := Control(c.Windows, c.History, file.Now, c.Headroom)
		w := c.Want
		states[got.State]++
		if got.State != w.State || got.Fill != w.Fill || got.Throttle != w.Throttle || got.Why != w.Why ||
			math.Abs(got.Weight-w.Weight) > 1e-9 || got.Low != w.Low {
			t.Errorf("case %d: got %s weight %v fill %v throttle %v low %v %q, want %s weight %v fill %v throttle %v low %v %q",
				i, got.State, got.Weight, got.Fill, got.Throttle, got.Low, got.Why,
				w.State, w.Weight, w.Fill, w.Throttle, w.Low, w.Why)
			continue
		}
		if w.Window == nil {
			if got.Window != "" {
				t.Errorf("case %d: window %q, want none", i, got.Window)
			}
			continue
		}
		rem := round(got.Available, 1)
		var target *float64
		if got.Target != 0 {
			target = &got.Target
		}
		if got.Window != *w.Window || got.Reset != *w.Reset || !same(&rem, w.Remaining) ||
			!same(target, w.Target) || !same(got.Burn, w.Burn) || !same(got.IdleHours, w.Idle) {
			t.Errorf("case %d (%s): numbers differ: got %+v", i, w.Why, got)
		}
	}
	for _, s := range []string{Sprint, Behind, OnPace, Ahead, Exhausted, Unknown} {
		if states[s] < 10 {
			t.Errorf("only %d %s cases", states[s], s)
		}
	}
}

func TestPlanWindowTakesLatestReset(t *testing.T) {
	name, w, ok := PlanWindow(map[string]Window{
		"session": {Used: 90, Reset: 100}, "weekly": {Used: 10, Reset: 900}, "monthly": {Used: 5, Reset: 900}})
	if !ok || name != "monthly" || w.Used != 5 {
		t.Fatalf("got %q %+v %v", name, w, ok)
	}
	if _, _, ok := PlanWindow(nil); ok {
		t.Fatal("a plan with no window has no plan window")
	}
}
