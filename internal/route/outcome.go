// SPDX-License-Identifier: Apache-2.0

package route

import (
	"sort"
)

// The constants of the outcome scorer, in seconds and percentage points.
const (
	// HitEarly is how long before the target time a plan may fill and
	// still count as a hit.
	HitEarly = 3600
	// HitUnused is the most points a plan may leave and still count as a hit.
	HitUnused = 5
	// OutcomeCover is how close to the reset the last reading must be for
	// the unused points to be scored.
	OutcomeCover = 2 * 3600
	// EarlyReset is how much later a meter must move a reset, before the
	// old one came, for the old one to count as reset early.
	EarlyReset = 3600
)

// The results of a finished reset.
const (
	HitTarget   = "hit target"
	RanOutEarly = "ran out early"
	LeftUnused  = "left unused"
	Unmeasured  = "unmeasured"
	ResetEarly  = "early reset"
)

// Outcome is the score of one finished reset of one window.
type Outcome struct {
	// Reset is the reset that was scored, in Unix seconds.
	Reset  int64  `json:"reset"`
	Result string `json:"result"`
	// Readings is how many readings of that reset the score had.
	Readings int `json:"readings"`
	// Used is the last reading before the reset. Nil with no reading.
	Used *float64 `json:"used,omitempty"`
	// AgeMin is how many minutes before the reset the last reading was
	// taken. For an early reset it counts to the reading that showed the move.
	AgeMin *int64 `json:"age_min,omitempty"`
	// FullAt is the first reading that showed the window full, for a hit
	// by filling and for ran out early.
	FullAt int64 `json:"full_at,omitempty"`
	// IdleHours is how long the plan sat full before the reset, counted
	// from FullAt, so it is a lower bound. Ran out early only.
	IdleHours *float64 `json:"idle_hours,omitempty"`
	// Unused is the points under the headroom left at the last reading.
	// Left unused, and a hit by leaving 5 points or fewer.
	Unused *float64 `json:"unused_pp,omitempty"`
	// LastAt is the last reading before the reset, when the score rests on it.
	LastAt int64 `json:"last_reading_at,omitempty"`
	// SeenAt is the reading that showed an early reset.
	SeenAt int64 `json:"seen_at,omitempty"`
	// GapMin is set when a reset is unmeasured because the readings were
	// too sparse to say when the window filled: the minutes between the
	// first full reading, FullAt, and the reading before it. Nil when the
	// first full reading is the first reading of all.
	GapMin *int64 `json:"gap_min,omitempty"`
	// Late is how many readings were taken after the reset and still named
	// it. They are left out of the score.
	Late int `json:"late_readings,omitempty"`
}

// oneReset reports whether two reset times are one reset, within tol seconds.
func oneReset(a, b, tol int64) bool {
	d := a - b
	return d <= tol && d >= -tol
}

// Score scores one finished reset from the readings of it alone. points are
// the readings that showed this reset. headroom is the points kept free.
// ok is false while the reset is still to come.
//
// The window filled, and the first full reading is over 75 minutes before
// the reset (the target time, TargetLead before the reset, and an hour):
// ran out early, with the idle hours counted from that reading, a lower
// bound. The first full reading is inside those 75 minutes: a hit, but only
// when the reading before it is inside them too and so shows the window was
// not yet full. With an older reading before it, or none, the window may
// have filled at any time in between, so the reset is unmeasured and GapMin
// says how wide the gap was.
//
// The window never filled: left unused, or a hit with 5 points or fewer
// left, but only when the last reading is within 2 hours of the reset.
// Otherwise the reset is unmeasured, because nobody saw how it ended.
//
// A reading taken after the reset that still names it, as a cached meter
// gives, says nothing about how the window ended. It is left out and
// counted in Late, so the age of the last reading is never negative.
//
// early scores a reset the meter moved later before it came: nothing is
// judged, and now is the time of the reading that showed the move.
func Score(points []Point, reset, now int64, headroom float64, early bool) (Outcome, bool) {
	if now < reset && !early {
		return Outcome{}, false
	}
	out := Outcome{Reset: reset}
	var pts []Point
	for _, p := range points {
		if !early && p.At > reset {
			out.Late++
			continue
		}
		pts = append(pts, p)
	}
	sort.SliceStable(pts, func(i, j int) bool { return pts[i].At < pts[j].At })
	out.Readings = len(pts)
	if len(pts) == 0 {
		out.Result = Unmeasured
		return out, true
	}
	last := pts[len(pts)-1]
	used := last.Used
	out.Used = &used
	end := reset
	if early {
		end = now
	}
	age := int64(round(float64(end-last.At)/60, 0))
	out.AgeMin = &age
	if early {
		out.Result, out.LastAt = ResetEarly, last.At
		return out, true
	}
	limit := 100 - headroom
	for i, p := range pts {
		if p.Used < limit {
			continue
		}
		out.FullAt = p.At
		idle := reset - p.At
		switch {
		case idle > TargetLead+HitEarly:
			h := round(float64(idle)/3600, 1)
			out.Result, out.IdleHours = RanOutEarly, &h
		case i > 0 && reset-pts[i-1].At <= TargetLead+HitEarly:
			out.Result = HitTarget
		default:
			out.Result = Unmeasured
			if i > 0 {
				gap := int64(round(float64(p.At-pts[i-1].At)/60, 0))
				out.GapMin = &gap
			}
		}
		return out, true
	}
	out.LastAt = last.At
	if reset-last.At > OutcomeCover {
		out.Result = Unmeasured
		return out, true
	}
	unused := round(limit-last.Used, 1)
	out.Unused = &unused
	if unused <= HitUnused {
		out.Result = HitTarget
	} else {
		out.Result = LeftUnused
	}
	return out, true
}

// Outcomes scores every reset of one window that has finished and is not
// in scored, oldest first, from the stored readings alone. A reset has
// finished when its time has passed, or when the meter moved it more than
// an hour later before it came. scored lists resets already scored, so a
// caller that keeps scores does not score one twice. It changes nothing.
func Outcomes(points []Point, now int64, headroom float64, scored []int64) []Outcome {
	pts := append([]Point(nil), points...)
	sort.SliceStable(pts, func(i, j int) bool { return pts[i].At < pts[j].At })
	done := append([]int64(nil), scored...)
	fresh := func(reset int64) bool {
		for _, r := range done {
			if oneReset(reset, r, EarlyReset) {
				return false
			}
		}
		return true
	}
	var out []Outcome
	for i := 0; i+1 < len(pts); i++ {
		a, b := pts[i], pts[i+1]
		if !(b.Reset-a.Reset > EarlyReset && a.Reset > b.At) || !fresh(a.Reset) {
			continue
		}
		var old []Point
		for _, p := range pts {
			if p.At <= a.At && oneReset(p.Reset, a.Reset, EarlyReset) {
				old = append(old, p)
			}
		}
		got, _ := Score(old, a.Reset, b.At, headroom, true)
		got.SeenAt = b.At
		out, done = append(out, got), append(done, a.Reset)
	}
	var resets []int64
	seen := map[int64]bool{}
	for _, p := range pts {
		if p.Reset <= now && !seen[p.Reset] {
			seen[p.Reset] = true
			resets = append(resets, p.Reset)
		}
	}
	sort.Slice(resets, func(i, j int) bool { return resets[i] < resets[j] })
	for _, r := range resets {
		var cohort []Point
		for _, p := range pts {
			if oneReset(p.Reset, r, EarlyReset) {
				cohort = append(cohort, p)
			}
		}
		// The cohort's reset is the one its latest reading showed.
		latest := cohort[0]
		for _, p := range cohort[1:] {
			if p.At > latest.At {
				latest = p
			}
		}
		if latest.Reset > now || !fresh(latest.Reset) {
			continue
		}
		if got, ok := Score(cohort, latest.Reset, now, headroom, false); ok {
			out, done = append(out, got), append(done, latest.Reset)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Reset < out[j].Reset })
	return out
}
