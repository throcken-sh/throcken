// SPDX-License-Identifier: Apache-2.0

package route

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"
)

// The constants of the pace controller. The times are seconds and the
// usage figures are percentage points of a window.
const (
	// Fresh is how old the newest reading may be before it stops counting.
	Fresh = 600
	// Skew is how far in the future a reading time may be, since a meter
	// read can finish just after the caller took its own time.
	Skew = 120
	// TargetLead is how long before a reset a plan should reach full use.
	TargetLead = 900
	// rateLookback and rateMinSpan bound the readings a burn rate is taken from.
	rateLookback = 6 * 3600
	rateMinSpan  = 30 * 60
	// A plan burning above aheadRatio times its target rate is ahead of
	// pace, and one under behindRatio times it is behind.
	aheadRatio  = 1.25
	behindRatio = 0.8
	// sprintSpan is the final stretch before the target time.
	sprintSpan = 6 * 3600
	// LowPoints is the balance under which a plan never fills and sorts last.
	LowPoints = 3
	// throttleEarly is how early a plan must be projected to run out before
	// flexible work skips it.
	throttleEarly = 3600
	maxWeight     = 4.0
	minWeight     = 0.25
	// sameReset is how far two readings of one reset time may differ.
	sameReset = 60
)

// The pace states.
const (
	Sprint    = "sprint"
	Behind    = "behind"
	OnPace    = "on pace"
	Ahead     = "ahead"
	Exhausted = "exhausted"
	Unknown   = "unknown"
)

// Point is one earlier reading of the window being paced.
type Point struct {
	At    int64
	Used  float64
	Reset int64
}

// Pace is the state of one plan against its target: full use TargetLead
// seconds before the reset.
type Pace struct {
	State string `json:"state"`
	// Weight scales the plan's share of new work. 1 is neutral.
	Weight float64 `json:"weight"`
	// Fill means more ready work should go to this plan.
	Fill bool `json:"fill"`
	// Throttle means flexible work should skip this plan.
	Throttle bool `json:"throttle"`
	// Low means under LowPoints points are left.
	Low bool `json:"low,omitempty"`
	// Why is one sentence a person can read.
	Why string `json:"why"`
	// Window is the paced window: the one with the latest reset.
	Window string `json:"window,omitempty"`
	Reset  int64  `json:"reset,omitempty"`
	// Available is the points left under the headroom.
	Available float64 `json:"available_pp"`
	// Target is the points per hour that reach full use at the target
	// time, and 0 when it was not computed.
	Target float64 `json:"target_pp_hour,omitempty"`
	// Burn is the observed points per hour, and nil when unknown.
	Burn *float64 `json:"burn_pp_hour,omitempty"`
	// IdleHours is how long before the target time the plan would run out
	// at its present burn, and nil when the burn is unknown or zero.
	IdleHours *float64 `json:"projected_idle_hours,omitempty"`
}

// PlanWindow picks the window that is paced: the one with the latest reset.
// On equal resets the name that sorts first wins.
func PlanWindow(windows map[string]Window) (string, Window, bool) {
	names := make([]string, 0, len(windows))
	for name := range windows {
		names = append(names, name)
	}
	sort.Strings(names)
	best, found := "", false
	for _, name := range names {
		if !found || windows[name].Reset > windows[best].Reset {
			best, found = name, true
		}
	}
	return best, windows[best], found
}

// burnRate is the points per hour between the first and last point of this
// reset inside the lookback. The last point must be fresh and the points
// must span rateMinSpan. A falling meter reads as zero burn.
func burnRate(history []Point, reset, now int64) (float64, bool) {
	var pts []Point
	for _, h := range history {
		d := h.Reset - reset
		if d < 0 {
			d = -d
		}
		if d <= sameReset && h.At >= now-rateLookback && h.At <= now {
			pts = append(pts, h)
		}
	}
	sort.SliceStable(pts, func(i, j int) bool { return pts[i].At < pts[j].At })
	if len(pts) < 2 {
		return 0, false
	}
	first, last := pts[0], pts[len(pts)-1]
	if last.At-first.At < rateMinSpan || now-last.At > Fresh {
		return 0, false
	}
	return math.Max(0, (last.Used-first.Used)*3600/float64(last.At-first.At)), true
}

// round rounds to n decimal places the way a decimal printer does.
func round(x float64, n int) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', n, 64), 64)
	return v
}

func utc(t int64) string {
	return time.Unix(t, 0).UTC().Format("2006-01-02T15:04:05+00:00")
}

// Control gives the pace of one plan from its current windows and earlier
// points of the paced window. headroom is the points kept free. An unknown
// pace is neutral: it never adds work.
func Control(windows map[string]Window, history []Point, now int64, headroom float64) Pace {
	name, w, ok := PlanWindow(windows)
	if !ok {
		return Pace{State: Unknown, Weight: 1, Why: "no current plan window"}
	}
	limit := 100 - headroom
	left := float64(w.Reset - now)
	available := math.Max(0, limit-w.Used)
	out := Pace{Window: name, Reset: w.Reset, Available: available, Low: available < LowPoints}
	if left <= 0 {
		out.State, out.Weight, out.Why = Unknown, 1, "reset elapsed"
		return out
	}
	if available <= 0 {
		out.State, out.Why = Exhausted, fmt.Sprintf("%s window full until %s", name, utc(w.Reset))
		return out
	}
	toTarget := left - TargetLead
	span := toTarget
	if span <= 0 {
		span = left
	}
	target := available * 3600 / span
	out.Target = round(target, 2)
	rate, known := burnRate(history, w.Reset, now)
	idle := 0.0
	if known {
		b := round(rate, 2)
		out.Burn = &b
		if rate > 0 {
			idle = math.Max(0, toTarget-available*3600/rate)
			h := round(idle/3600, 1)
			out.IdleHours = &h
		}
	}
	if toTarget <= sprintSpan && available >= LowPoints && (!known || rate*left/3600 < available) {
		out.State, out.Weight, out.Fill = Sprint, maxWeight, true
		out.Why = fmt.Sprintf("final %.1f h to target with %.0f points left", math.Max(0, toTarget)/3600, available)
		return out
	}
	if !known {
		out.State, out.Weight = Unknown, 1
		out.Why = "burn rate unknown: needs fresh readings 30 minutes apart"
		return out
	}
	against := fmt.Sprintf("burning %.2f pp/h against a target of %.2f", rate, target)
	switch {
	case rate > target*aheadRatio:
		out.State, out.Weight = Ahead, math.Max(minWeight, target/rate)
		out.Throttle = idle >= throttleEarly
		out.Why = fmt.Sprintf("%s; runs out %.1f h before the target time", against, idle/3600)
	case rate < target*behindRatio:
		out.State, out.Weight, out.Fill = Behind, maxWeight, true
		if rate > 0 {
			out.Weight = math.Min(maxWeight, target/rate)
		}
		out.Why = against
	default:
		out.State, out.Weight, out.Why = OnPace, 1, against
	}
	return out
}
