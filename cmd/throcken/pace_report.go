// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/throcken-sh/throcken/internal/route"
	"github.com/throcken-sh/throcken/internal/route/readings"
)

const paceReportUsage = `Usage: throcken pace report [--json] [--plans FILE] [--readings FILE]
  For each plan, print its open usage window (used, burn rate, target rate, and where the burn
  leads) and the last scored resets: hit target, ran out early, left unused, unmeasured or early reset.
  New scores are kept in scores.json next to the readings file, 12 for each plan.
  Exit 0 printed, 2 when a file is missing or unreadable.

Flags:
  --json            print one JSON object
  --plans FILE      plan registry; default throcken/plans.json in the user config directory
  --readings FILE   readings file; default throcken/readings.jsonl in the user state directory`

// paceScore scores every finished reset that the scores file does not have
// yet, from the readings, stores the new scores and returns the file as it
// then stands. With nothing new it writes nothing.
func paceScore(reg route.Registry, rs []route.Reading, readingsPath string, now int64) (readings.Scores, error) {
	path := readings.ScoresPath(readingsPath)
	scores, err := readings.LoadScores(path)
	if err != nil {
		return scores, fmt.Errorf("%s: %w", path, err)
	}
	add := map[string][]readings.Score{}
	for _, p := range reg.Plans {
		window, outs := route.Scored(p, rs, now, scores.Resets(p.ID))
		for _, o := range outs {
			add[p.ID] = append(add[p.ID], readings.Score{Window: window, Outcome: o})
		}
	}
	if len(add) == 0 {
		return scores, nil
	}
	if scores, err = readings.AddScores(path, add); err != nil {
		return scores, fmt.Errorf("%s: %w", path, err)
	}
	return scores, nil
}

// pacePlan is one plan of the report.
type pacePlan struct {
	Plan string `json:"plan"`
	// Open is the open window, nil when the plan has no usable reading.
	Open *route.Open `json:"open"`
	// Reason says why there is no open window.
	Reason string `json:"reason,omitempty"`
	// Scores are the last scored resets, oldest first.
	Scores []readings.Score `json:"scores"`
}

type paceReport struct {
	At    int64      `json:"at"`
	Plans []pacePlan `json:"plans"`
}

// runPaceReport implements `throcken pace report`.
func runPaceReport(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("pace report", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	plansFlag := fs.String("plans", "", "plan registry")
	readingsFlag := fs.String("readings", "", "readings file")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, paceReportUsage)
			return 0
		}
		fmt.Fprintln(stderr, clean(err.Error()))
		fmt.Fprintln(stderr, paceReportUsage)
		return exitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, paceReportUsage)
		return exitUsage
	}
	reg, _, ok := routeLoadPlans(*plansFlag, stderr)
	if !ok {
		return exitUsage
	}
	rs, readingsPath, _, ok := routeLoadReadings(*readingsFlag, getenv, stderr)
	if !ok {
		return exitUsage
	}
	now := routeNow()
	scores, err := paceScore(reg, rs, readingsPath, now)
	if err != nil {
		fmt.Fprintln(stderr, clean(err.Error()))
		return exitUsage
	}
	report := paceReport{At: now, Plans: []pacePlan{}}
	for _, p := range reg.Plans {
		row := pacePlan{Plan: p.ID, Scores: scores.Plans[p.ID]}
		if row.Scores == nil {
			row.Scores = []readings.Score{}
		}
		if open, reason, ok := route.Status(p, rs, now); ok {
			row.Open = &open
		} else {
			row.Reason = reason
		}
		report.Plans = append(report.Plans, row)
	}
	if *asJSON {
		if err := json.NewEncoder(stdout).Encode(report); err != nil {
			fmt.Fprintln(stderr, err)
			return exitUsage
		}
		return 0
	}
	for _, row := range report.Plans {
		printPacePlan(stdout, row)
	}
	return 0
}

func paceTime(t int64) string { return time.Unix(t, 0).UTC().Format(time.RFC3339) }

func paceNum(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

// printPacePlan writes one plan: its open window, where the present burn
// leads, and one line for each scored reset.
func printPacePlan(w io.Writer, row pacePlan) {
	if o := row.Open; o == nil {
		fmt.Fprintf(w, "%s: no open window (%s)\n", clean(row.Plan), clean(row.Reason))
	} else {
		fmt.Fprintf(w, "%s: %s window %s%% used, resets %s, pace %s\n", clean(row.Plan), clean(o.Window), paceNum(o.Used), paceTime(o.Reset), clean(o.Pace.State))
		target := fmt.Sprintf("target %s points an hour", paceNum(o.Pace.Target))
		switch {
		case o.Pace.Burn == nil:
			fmt.Fprintf(w, "  burn unknown, %s (%s)\n", target, clean(o.Pace.Why))
		case o.Pace.IdleHours != nil && *o.Pace.IdleHours > 0:
			fmt.Fprintf(w, "  burn %s points an hour, %s, projected to fill %s hours before the target time\n", paceNum(*o.Pace.Burn), target, paceNum(*o.Pace.IdleHours))
		case o.Unused != nil:
			fmt.Fprintf(w, "  burn %s points an hour, %s, projected to leave %s points unused\n", paceNum(*o.Pace.Burn), target, paceNum(*o.Unused))
		default:
			fmt.Fprintf(w, "  burn %s points an hour, %s, projected to fill at the target time\n", paceNum(*o.Pace.Burn), target)
		}
	}
	if len(row.Scores) == 0 {
		fmt.Fprintln(w, "  no reset scored yet")
	}
	for _, s := range row.Scores {
		fmt.Fprintf(w, "  %s %s: %s\n", paceTime(s.Reset), clean(s.Window), paceScoreText(s.Outcome))
	}
}

// paceOpt prints a number a score may lack. A scores file edited by hand can
// hold a result without its figure, and that must not stop the report.
func paceOpt(x *float64) string {
	if x == nil {
		return "an unknown number of"
	}
	return paceNum(*x)
}

// paceScoreText describes one score.
func paceScoreText(o route.Outcome) string {
	used := "no usage figure"
	if o.Used != nil {
		used = paceNum(*o.Used) + "% used"
	}
	text := ""
	switch {
	case o.Result == route.RanOutEarly:
		text = fmt.Sprintf("%s, full for %s hours before the reset, since %s", o.Result, paceOpt(o.IdleHours), paceTime(o.FullAt))
	case o.Result == route.LeftUnused:
		text = fmt.Sprintf("%s, %s points, %s", o.Result, paceOpt(o.Unused), used)
	case o.Result == route.HitTarget && o.Unused != nil:
		text = fmt.Sprintf("%s, %s points left", o.Result, paceNum(*o.Unused))
	case o.Result == route.HitTarget:
		text = fmt.Sprintf("%s, full at %s", o.Result, paceTime(o.FullAt))
	case o.Result == route.ResetEarly:
		text = fmt.Sprintf("%s, the meter moved it at %s, %s", o.Result, paceTime(o.SeenAt), used)
	case o.FullAt != 0 && o.GapMin != nil:
		// Full near the reset, but it may have filled long before.
		text = fmt.Sprintf("%s, first seen full at %s, and the reading before that was %d minutes earlier", clean(o.Result), paceTime(o.FullAt), *o.GapMin)
	case o.FullAt != 0:
		text = fmt.Sprintf("%s, first seen full at %s, with no reading before that", clean(o.Result), paceTime(o.FullAt))
	case o.AgeMin == nil:
		text = clean(o.Result) + ", no reading of this reset"
	default:
		text = fmt.Sprintf("%s, the last reading was %d minutes before the reset, %s", clean(o.Result), *o.AgeMin, used)
	}
	if o.Late == 1 {
		text += " (1 reading taken after the reset was left out)"
	} else if o.Late > 1 {
		text += fmt.Sprintf(" (%d readings taken after the reset were left out)", o.Late)
	}
	return text
}
