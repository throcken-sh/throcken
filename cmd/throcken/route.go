// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/route"
)

const routeUsage = `Usage: throcken route --kind K [--exclude ID]... [--plans FILE] [--readings FILE] [--json]
  Print which plan should take a job of kind K now, and why every other plan was skipped.
  Exit 0 with a route, 1 with none, 2 when a file is missing or unreadable.

Flags:
  --kind K          job kind, such as build or review
  --exclude ID      plan id or model id that must not take the job; repeatable
  --plans FILE      plan registry; default throcken/plans.json in the user config directory
  --readings FILE   usage readings, one JSON line each; default throcken/readings.jsonl in the user state directory
  --json            print the decision as one JSON object`

// routeNow is the clock of the decision, replaced in tests.
var routeNow = func() int64 { return time.Now().Unix() }

// routePlansPath is the plan registry: the flag, else throcken/plans.json in
// the user config directory. It is never looked for in the repository.
func routePlansPath(flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("no --plans given and no user config directory: %v", err)
	}
	return filepath.Join(dir, "throcken", "plans.json"), nil
}

// routeReadingsPath is the readings file: the flag, else
// throcken/readings.jsonl in the user state directory, which is
// XDG_STATE_HOME when that is an absolute path, else ~/.local/state, the
// directory the hook's bypass log already uses.
func routeReadingsPath(flagVal string, getenv func(string) string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	state := getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(state) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("no --readings given and no home directory: %v", err)
		}
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "throcken", "readings.jsonl"), nil
}

// routeLoadPlans reads the plan registry named by the flag, else the default
// one. On failure it says why on stderr and returns false. The path is the
// file it read.
func routeLoadPlans(flagVal string, stderr io.Writer) (route.Registry, string, bool) {
	plansPath, err := routePlansPath(flagVal)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return route.Registry{}, "", false
	}
	data, err := os.ReadFile(plansPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(stderr, "no plan file at %s\n", clean(plansPath))
			fmt.Fprintln(stderr, "list your plans there, or name a file with --plans; the file format is in docs/harness.md, section Route")
		} else {
			fmt.Fprintf(stderr, "cannot read the plan file: %s\n", clean(err.Error()))
		}
		return route.Registry{}, "", false
	}
	reg, err := route.ParseRegistry(data)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %s\n", clean(plansPath), clean(err.Error()))
		return route.Registry{}, "", false
	}
	return reg, plansPath, true
}

// routeLoadReadings reads the readings file named by the flag, else the
// default one. The default file is absent until something writes the first
// reading: that is no error, there are no readings and noFile is true. A
// file named by the flag has to exist. On failure it says why on stderr and
// returns false.
func routeLoadReadings(flagVal string, getenv func(string) string, stderr io.Writer) (readings []route.Reading, path string, noFile, ok bool) {
	path, err := routeReadingsPath(flagVal, getenv)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, "", false, false
	}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if readings, err = route.ParseReadings(data); err != nil {
			fmt.Fprintf(stderr, "%s: %s\n", clean(path), clean(err.Error()))
			return nil, path, false, false
		}
	case os.IsNotExist(err) && flagVal == "":
		noFile = true
	case os.IsNotExist(err):
		fmt.Fprintf(stderr, "no readings file at %s\n", clean(path))
		return nil, path, false, false
	default:
		fmt.Fprintf(stderr, "cannot read the readings file: %s\n", clean(err.Error()))
		return nil, path, false, false
	}
	return readings, path, noFile, true
}

// runRoute implements `throcken route`. It reads two files, asks
// internal/route for the decision and prints it. It starts nothing.
func runRoute(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 || args[0] == "help" {
		fmt.Fprintln(stdout, routeUsage)
		if len(args) == 0 {
			return exitUsage
		}
		return 0
	}
	fs := flag.NewFlagSet("route", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	kind := fs.String("kind", "", "job kind")
	plansFlag := fs.String("plans", "", "plan registry")
	readingsFlag := fs.String("readings", "", "usage readings")
	asJSON := fs.Bool("json", false, "print JSON")
	var exclude repeatFlag
	fs.Var(&exclude, "exclude", "plan id or model id that must not take the job")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, routeUsage)
			return 0
		}
		fmt.Fprintln(stderr, clean(err.Error()))
		fmt.Fprintln(stderr, routeUsage)
		return exitUsage
	}
	*kind = strings.TrimSpace(*kind)
	if fs.NArg() != 0 || *kind == "" {
		fmt.Fprintln(stderr, routeUsage)
		return exitUsage
	}

	reg, _, ok := routeLoadPlans(*plansFlag, stderr)
	if !ok {
		return exitUsage
	}

	readings, readingsPath, noFile, ok := routeLoadReadings(*readingsFlag, getenv, stderr)
	if !ok {
		return exitUsage
	}

	now := routeNow()
	d := route.Decide(reg, readings, route.Request{Kind: *kind, Exclude: exclude, Now: now})
	if *asJSON {
		if err := json.NewEncoder(stdout).Encode(d); err != nil {
			fmt.Fprintln(stderr, err)
			return exitUsage
		}
	} else {
		printRoute(stdout, d)
	}
	if noFile {
		fmt.Fprintf(stderr, "no readings file at %s: every plan is unknown until it has a reading\n", clean(readingsPath))
		id := reg.Plans[0].ID
		fmt.Fprintf(stderr, "type one in: throcken usage set %s --window weekly --used 40 --reset +4d\n", id)
		fmt.Fprintln(stderr, "or give each plan a reader in the plan file and run: throcken usage read")
		fmt.Fprintf(stderr, "a reading of %s counts for %d minutes; the file format is in docs/harness.md, section Route\n", id, reg.Plans[0].FreshFor()/60)
	}
	if len(d.Routes) == 0 {
		return 1
	}
	return 0
}

// printRoute writes the decision as text: the route a launch starts on, then
// every other route in order, then every skipped plan with its reason.
func printRoute(w io.Writer, d route.Decision) {
	first, ok := d.First()
	if ok {
		fmt.Fprintln(w, "route "+routeLine(first))
	} else {
		fmt.Fprintf(w, "no route for %s\n", clean(d.Kind))
	}
	for _, r := range d.Routes {
		if r.Plan != first.Plan {
			fmt.Fprintln(w, "next  "+routeLine(r))
		}
	}
	for _, s := range d.Skipped {
		// Some reasons already start with their state; it is printed once.
		reason := strings.TrimPrefix(s.Reason, s.State+": ")
		line := fmt.Sprintf("skip  %s: %s: %s", clean(s.Plan), clean(s.State), clean(reason))
		if s.Until > 0 {
			line += " until " + time.Unix(s.Until, 0).UTC().Format(time.RFC3339)
		}
		fmt.Fprintln(w, line)
	}
}

// routeLine describes one route: the plan, its model and provider, the
// points left under the headroom and the pace with its reason.
func routeLine(r route.Route) string {
	on := clean(r.Model)
	if r.Provider != "" {
		on += " on " + clean(r.Provider)
	}
	return fmt.Sprintf("%s: %s, %.1f points left, pace %s (%s)", clean(r.Plan), on, r.Remaining, clean(r.Pace.State), clean(r.Pace.Why))
}
