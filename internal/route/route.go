// SPDX-License-Identifier: Apache-2.0

package route

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Request is one job that needs a plan.
type Request struct {
	// Kind is the job kind, such as "build" or "review".
	Kind string
	// Exclude lists plan ids and model ids that must not take the job. A
	// review passes the model that wrote the change.
	Exclude []string
	// Now is the time of the decision, in Unix seconds.
	Now int64
}

// Route is one plan that can take the job now.
type Route struct {
	Plan     string `json:"plan"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model"`
	// Remaining is the points left under the headroom in the tightest window.
	Remaining float64 `json:"remaining_pp"`
	Pace      Pace    `json:"pace"`
	// Rank is the sort key: lower is tried first.
	Rank float64 `json:"rank"`
	// Share is the fraction of new work this plan should get.
	Share float64 `json:"share"`
}

// The states of a skipped plan.
const (
	SkipBlocked   = "blocked"   // billed usage
	SkipExhausted = "exhausted" // a window is full
	SkipThrottled = "throttled" // ahead of pace
	SkipUnknown   = "unknown"   // no usable reading
	SkipExcluded  = "excluded"  // named in the request
	SkipKind      = "kind"      // does not take this kind
)

// Skip says why a plan is not in the routes.
type Skip struct {
	Plan   string `json:"plan"`
	State  string `json:"state"`
	Reason string `json:"reason"`
	// Until is when an exhausted plan resets, else 0.
	Until int64 `json:"until,omitempty"`
}

// Decision is the ordered routes for one request and every skipped plan.
type Decision struct {
	Kind    string  `json:"kind"`
	At      int64   `json:"at"`
	Routes  []Route `json:"routes"`
	Skipped []Skip  `json:"skipped"`
}

// lowRank puts a nearly empty plan after every other admitted plan.
const lowRank = 10

var paceRank = map[string]float64{Sprint: 0, Behind: 1, OnPace: 2, Unknown: 2, Ahead: 3, Exhausted: 4}

// current picks a plan's newest reading and checks that it can be trusted.
// fresh is how long a reading of the plan counts, in seconds. It returns the
// reading with its time capped at now, or a skip.
func current(readings []Reading, plan string, now, fresh int64) (Reading, []Reading, *Skip) {
	var own []Reading
	newest := -1
	for _, r := range readings {
		if r.Plan != plan {
			continue
		}
		own = append(own, r)
		if newest < 0 || r.At >= own[newest].At {
			newest = len(own) - 1
		}
	}
	unknown := func(reason string) *Skip { return &Skip{Plan: plan, State: SkipUnknown, Reason: reason} }
	if newest < 0 {
		return Reading{}, nil, unknown("no reading")
	}
	got := own[newest]
	if age := now - got.At; age > fresh || age < -Skew {
		return Reading{}, nil, unknown("stale or invalid reading time")
	}
	if got.At > now {
		got.At = now
		own[newest] = got
	}
	if got.Billed {
		return Reading{}, nil, &Skip{Plan: plan, State: SkipBlocked, Reason: "reading reports billed usage"}
	}
	if len(got.Windows) == 0 {
		return Reading{}, nil, unknown("no included windows")
	}
	names := make([]string, 0, len(got.Windows))
	for name := range got.Windows {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		w := got.Windows[name]
		if !(w.Used >= 0 && w.Used <= 100) {
			return Reading{}, nil, unknown(name + " window: invalid utilization")
		}
		if w.Reset <= now {
			return Reading{}, nil, unknown(name + " window: missing or elapsed reset")
		}
	}
	return got, own, nil
}

// Decide orders the plans that can take the request now. Plans are judged
// in registry order, so the same inputs always give the same decision.
//
// A plan is skipped when it does not take the kind, is named in Exclude,
// has no fresh reading, reports billed usage, has a window with less than
// its headroom left, or is ahead of pace on a flexible kind. A plan that is
// filling pushes every throttled plan aside. The rest sort by pace
// (sprint, behind, on pace or unknown, ahead), then Order, then most left.
func Decide(reg Registry, readings []Reading, req Request) Decision {
	d := Decision{Kind: req.Kind, At: req.Now, Routes: []Route{}, Skipped: []Skip{}}
	order := map[string]int{}
	index := map[string]int{}
	for i, p := range reg.Plans {
		order[p.ID], index[p.ID] = p.Order, i
		if !p.runs(req.Kind) {
			d.Skipped = append(d.Skipped, Skip{Plan: p.ID, State: SkipKind, Reason: "does not take " + req.Kind})
			continue
		}
		model := p.modelFor(req.Kind)
		if contains(req.Exclude, p.ID) || contains(req.Exclude, model) {
			d.Skipped = append(d.Skipped, Skip{Plan: p.ID, State: SkipExcluded,
				Reason: fmt.Sprintf("excluded: plan %s runs %s", p.ID, model)})
			continue
		}
		got, own, skip := current(readings, p.ID, req.Now, p.FreshFor())
		if skip != nil {
			d.Skipped = append(d.Skipped, *skip)
			continue
		}
		limit := 100 - p.Headroom
		remaining, until := math.Inf(1), int64(0)
		var full []string
		for name, w := range got.Windows {
			if w.Used >= limit {
				full = append(full, name)
				if w.Reset > until {
					until = w.Reset
				}
			}
			remaining = math.Min(remaining, limit-w.Used)
		}
		if len(full) > 0 {
			sort.Strings(full)
			d.Skipped = append(d.Skipped, Skip{Plan: p.ID, State: SkipExhausted,
				Reason: strings.Join(full, ", ") + " window full", Until: until})
			continue
		}
		pace := paceOf(p, got, own, req.Now)
		if pace.Throttle && contains(reg.FlexibleKinds, req.Kind) {
			d.Skipped = append(d.Skipped, Skip{Plan: p.ID, State: SkipThrottled, Reason: "pace: " + pace.Why})
			continue
		}
		rank := paceRank[pace.State]
		if pace.Low {
			// A nearly empty plan never fills and goes last whatever its
			// pace, so small jobs can finish it when nothing else is free.
			pace.Fill = false
			rank += lowRank
		} else if pace.Fill && len(p.Prefers) > 0 && !contains(p.Prefers, req.Kind) {
			rank += 0.5
		}
		d.Routes = append(d.Routes, Route{Plan: p.ID, Provider: p.Provider, Model: model,
			Remaining: round(remaining, 1), Pace: pace, Rank: rank})
	}
	filling := ""
	for _, r := range d.Routes {
		if r.Pace.Fill {
			filling = r.Plan
			break
		}
	}
	if filling != "" {
		kept := d.Routes[:0]
		for _, r := range d.Routes {
			if r.Pace.Throttle {
				d.Skipped = append(d.Skipped, Skip{Plan: r.Plan, State: SkipThrottled,
					Reason: fmt.Sprintf("pace: %s; %s is filling and goes first", r.Pace.Why, filling)})
				continue
			}
			kept = append(kept, r)
		}
		d.Routes = kept
	}
	sort.SliceStable(d.Routes, func(i, j int) bool {
		a, b := d.Routes[i], d.Routes[j]
		if a.Rank != b.Rank {
			return a.Rank < b.Rank
		}
		if order[a.Plan] != order[b.Plan] {
			return order[a.Plan] < order[b.Plan]
		}
		if a.Remaining != b.Remaining {
			return a.Remaining > b.Remaining
		}
		return index[a.Plan] < index[b.Plan]
	})
	total := 0.0
	for _, r := range d.Routes {
		total += r.Pace.Weight
	}
	for i := range d.Routes {
		if total > 0 {
			d.Routes[i].Share = round(d.Routes[i].Pace.Weight/total, 3)
		}
	}
	return d
}

// First is the route a launch starts on: the first that is neither
// throttled nor nearly empty, else the first. ok is false with no route.
func (d Decision) First() (Route, bool) {
	if len(d.Routes) == 0 {
		return Route{}, false
	}
	for _, r := range d.Routes {
		if !r.Pace.Throttle && !r.Pace.Low {
			return r, true
		}
	}
	return d.Routes[0], true
}

// paceOf is the pace of a plan from its trusted newest reading and its own
// readings. A reading over Fresh old counts only because the plan's
// fresh_minutes lets it. It is too old to show a pace, so the plan is then
// unknown: routed by what is left, and it never fills or throttles.
func paceOf(p Plan, got Reading, own []Reading, now int64) Pace {
	name, _, _ := PlanWindow(got.Windows)
	var history []Point
	for _, r := range own {
		if w, ok := r.Windows[name]; ok {
			history = append(history, Point{At: r.At, Used: w.Used, Reset: w.Reset})
		}
	}
	pace := Control(got.Windows, history, now, p.Headroom)
	if age := now - got.At; age > Fresh {
		pace = Pace{State: Unknown, Weight: 1, Low: pace.Low, Window: pace.Window, Reset: pace.Reset,
			Available: pace.Available, Target: pace.Target,
			Why: fmt.Sprintf("reading is %d minutes old: routed by what is left", age/60)}
	}
	return pace
}

// Open is the state of a plan's paced window now.
type Open struct {
	Window string `json:"window"`
	// Used is the percentage of the window spent at the newest reading.
	Used  float64 `json:"used"`
	Reset int64   `json:"reset"`
	// At is the time of the newest reading.
	At   int64 `json:"at"`
	Pace Pace  `json:"pace"`
	// Unused is the points the plan would leave at the target time at its
	// present burn rate. Nil when no burn rate is known or it would fill.
	Unused *float64 `json:"projected_unused_pp,omitempty"`
}

// Status is the open window of one plan: how much is used, the burn and
// target rates, and where the present burn leads, hours full before the
// target time (Pace.IdleHours) or points unused. ok is false, with the
// reason, when the plan has no reading that can be trusted.
func Status(p Plan, readings []Reading, now int64) (open Open, reason string, ok bool) {
	got, own, skip := current(readings, p.ID, now, p.FreshFor())
	if skip != nil {
		return Open{}, skip.Reason, false
	}
	name, w, _ := PlanWindow(got.Windows)
	open = Open{Window: name, Used: w.Used, Reset: w.Reset, At: got.At, Pace: paceOf(p, got, own, now)}
	if b := open.Pace.Burn; b != nil {
		toTarget := float64(w.Reset - TargetLead - now)
		if left := open.Pace.Available - *b*toTarget/3600; toTarget > 0 && left > 0 {
			left = round(left, 1)
			open.Unused = &left
		}
	}
	return open, "", true
}

// Scored returns the new outcomes of a plan: every finished reset of its
// paced window that is not in scored. The paced window is the one with the
// latest reset in the plan's newest reading.
func Scored(p Plan, readings []Reading, now int64, scored []int64) (window string, out []Outcome) {
	newest := -1
	var own []Reading
	for _, r := range readings {
		if r.Plan != p.ID {
			continue
		}
		own = append(own, r)
		if newest < 0 || r.At >= own[newest].At {
			newest = len(own) - 1
		}
	}
	if newest < 0 {
		return "", nil
	}
	window, _, ok := PlanWindow(own[newest].Windows)
	if !ok {
		return "", nil
	}
	var points []Point
	for _, r := range own {
		if w, ok := r.Windows[window]; ok && w.Reset > 0 && !math.IsNaN(w.Used) {
			points = append(points, Point{At: r.At, Used: w.Used, Reset: w.Reset})
		}
	}
	return window, Outcomes(points, now, p.Headroom, scored)
}
