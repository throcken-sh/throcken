// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/route"
	"github.com/throcken-sh/throcken/internal/route/readings"
)

const usageUsage = `Usage: throcken usage read [--plan ID]... [--timeout D] [--plans FILE] [--readings FILE] [--allow-repo-file]
       throcken usage set PLAN --window NAME --used N --reset TIME [--plans FILE] [--readings FILE]
  read runs the reader command of each plan and appends the one reading line it prints to the readings file.
  set appends one reading that you type in.
  Both drop readings over 8 days old. Exit 0 done, 1 when a reader failed, 2 cannot run.

Flags of read:
  --plan ID          read only this plan; repeatable
  --timeout D        how long one reader may run; default 30s
  --allow-repo-file  take reader commands from a plan file that sits inside a repository checkout

Flags of set:
  --window NAME      usage window, such as weekly
  --used N           percentage of the window spent, 0 to 100
  --reset TIME       when the window starts again: RFC 3339, Unix seconds, or from now as +36h or +4d
                     for a plan with more windows, give --window, --used and --reset once for each

Flags of both:
  --plans FILE       plan registry; default throcken/plans.json in the user config directory
  --readings FILE    readings file; default throcken/readings.jsonl in the user state directory`

// runUsage implements `throcken usage read` and `throcken usage set`, the two
// ways a reading reaches the file `throcken route` decides from.
func runUsage(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usageUsage)
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, usageUsage)
		return 0
	case "read":
		return runUsageRead(args[1:], stdout, stderr, getenv)
	case "set":
		return runUsageSet(args[1:], stdout, stderr, getenv)
	}
	fmt.Fprintln(stderr, usageUsage)
	return exitUsage
}

// usageFlags parses the flags of one usage subcommand. done is true when the
// caller should return code now: help was asked for, or the flags were wrong.
func usageFlags(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) (code int, done bool) {
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, usageUsage)
			return 0, true
		}
		fmt.Fprintln(stderr, clean(err.Error()))
		fmt.Fprintln(stderr, usageUsage)
		return exitUsage, true
	}
	return 0, false
}

// repoAbove returns the nearest directory at or above the file that holds a
// .git entry, or "" when the file is in no checkout. Symlinks are followed
// first, so a link from outside into a checkout counts as inside.
func repoAbove(file string) string {
	abs, err := filepath.Abs(file)
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	for dir := filepath.Dir(abs); ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		if filepath.Dir(dir) == dir {
			return ""
		}
	}
}

// usageWindows describes the windows of a reading: "session 12% used, weekly 40% used".
func usageWindows(r route.Reading) string {
	names := make([]string, 0, len(r.Windows))
	for name := range r.Windows {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names)+1)
	for _, name := range names {
		parts = append(parts, fmt.Sprintf("%s %s%% used", clean(name), strconv.FormatFloat(r.Windows[name].Used, 'f', -1, 64)))
	}
	if r.Billed {
		parts = append(parts, "billed")
	}
	return strings.Join(parts, ", ")
}

// usageAppend stores the readings. Before it drops any reading over 8 days
// old it scores the resets that have finished, so a score outlives the
// readings it was made from. When the scoring fails, for one a scores file
// that cannot be read, nothing is dropped: the new readings are stored, the
// old ones stay, and a warning says why. A reading is never dropped before
// the reset it belongs to had its chance to be scored.
func usageAppend(reg route.Registry, path string, add []route.Reading, now int64, stdout, stderr io.Writer) bool {
	var scoreErr error
	if data, err := os.ReadFile(path); err == nil {
		// A file that is not a readings file is reported by the append below.
		if old, err := route.ParseReadings(data); err == nil {
			_, scoreErr = paceScore(reg, old, path, now)
		}
	}
	if scoreErr != nil {
		fmt.Fprintf(stderr, "warning: finished resets could not be scored: %s\n", clean(scoreErr.Error()))
		fmt.Fprintln(stderr, "warning: no reading was dropped, so nothing is lost; readings over 8 days old stay in the file until the scoring works again")
		if err := readings.AppendOnly(path, add, now); err != nil {
			fmt.Fprintf(stderr, "%s: %s\n", clean(path), clean(err.Error()))
			return false
		}
		return true
	}
	dropped, err := readings.Append(path, add, now)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %s\n", clean(path), clean(err.Error()))
		return false
	}
	if dropped == 1 {
		fmt.Fprintln(stdout, "dropped 1 reading over 8 days old")
	} else if dropped > 1 {
		fmt.Fprintf(stdout, "dropped %d readings over 8 days old\n", dropped)
	}
	return true
}

func runUsageRead(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("usage read", flag.ContinueOnError)
	plansFlag := fs.String("plans", "", "plan registry")
	readingsFlag := fs.String("readings", "", "readings file")
	timeout := fs.Duration("timeout", readings.DefaultTimeout, "how long one reader may run")
	allowRepo := fs.Bool("allow-repo-file", false, "take reader commands from a plan file inside a checkout")
	var only repeatFlag
	fs.Var(&only, "plan", "read only this plan")
	if code, done := usageFlags(fs, args, stdout, stderr); done {
		return code
	}
	if fs.NArg() != 0 || *timeout <= 0 {
		fmt.Fprintln(stderr, usageUsage)
		return exitUsage
	}
	// A plan file names commands to run. One that arrives with a checkout
	// was written by whoever wrote the repository, so it is refused unless
	// the user says it is theirs. The default file is the user's own.
	if *plansFlag != "" && !*allowRepo {
		if repo := repoAbove(*plansFlag); repo != "" {
			fmt.Fprintf(stderr, "refusing to run reader commands from %s: it is inside the repository checkout %s\n", clean(*plansFlag), clean(repo))
			fmt.Fprintln(stderr, "a plan file names commands to run, so keep it outside any repository, or pass --allow-repo-file if you wrote this one")
			return exitUsage
		}
	}
	reg, _, ok := routeLoadPlans(*plansFlag, stderr)
	if !ok {
		return exitUsage
	}
	known := map[string]bool{}
	for _, p := range reg.Plans {
		known[p.ID] = true
	}
	for _, id := range only {
		if !known[id] {
			fmt.Fprintf(stderr, "no plan %q in the plan file\n", clean(id))
			return exitUsage
		}
	}
	readingsPath, err := routeReadingsPath(*readingsFlag, getenv)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUsage
	}

	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	var got []route.Reading
	failed, ran := 0, 0
	for _, p := range reg.Plans {
		if len(only) > 0 && !contains(only, p.ID) {
			continue
		}
		if len(p.Reader) == 0 {
			fmt.Fprintf(stdout, "none  %s: no reader; type a reading in with throcken usage set\n", clean(p.ID))
			continue
		}
		if ctx.Err() != nil {
			break
		}
		ran++
		r, err := readings.Run(ctx, p.Reader, p.ID, *timeout, routeNow)
		if err != nil {
			failed++
			fmt.Fprintf(stdout, "fail  %s: %s\n", clean(p.ID), clean(err.Error()))
			continue
		}
		got = append(got, r)
		fmt.Fprintf(stdout, "read  %s: %s\n", clean(p.ID), usageWindows(r))
	}
	if ran == 0 {
		fmt.Fprintln(stderr, "no plan has a reader: add \"reader\" to a plan in the plan file, or use throcken usage set")
	}
	// One bad reader does not cost the others their readings.
	if !usageAppend(reg, readingsPath, got, routeNow(), stdout, stderr) {
		return exitUsage
	}
	if failed > 0 || ctx.Err() != nil {
		return 1
	}
	return 0
}

// contains reports whether list holds s.
func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// usageReset reads a reset time: Unix seconds, RFC 3339, or a span from now
// written as +36h, +90m or +4d.
func usageReset(s string, now int64) (int64, error) {
	if rest, ok := strings.CutPrefix(s, "+"); ok {
		if days, ok := strings.CutSuffix(rest, "d"); ok {
			n, err := strconv.ParseFloat(days, 64)
			if err != nil || !(n > 0 && n <= 366) {
				return 0, fmt.Errorf("--reset %q: want a number of days, as +4d", s)
			}
			return now + int64(n*24*3600), nil
		}
		d, err := time.ParseDuration(rest)
		if err != nil || d <= 0 {
			return 0, fmt.Errorf("--reset %q: want a span from now, as +36h or +4d", s)
		}
		return now + int64(d/time.Second), nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0, fmt.Errorf("--reset %q: want RFC 3339 (2027-01-19T08:00:00Z), Unix seconds, or a span from now as +36h or +4d", s)
	}
	return t.Unix(), nil
}

func runUsageSet(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	// The plan may come before the flags, as the usage line writes it.
	plan := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		plan, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("usage set", flag.ContinueOnError)
	plansFlag := fs.String("plans", "", "plan registry")
	readingsFlag := fs.String("readings", "", "readings file")
	var windows, useds, resets repeatFlag
	fs.Var(&windows, "window", "usage window")
	fs.Var(&useds, "used", "percentage spent")
	fs.Var(&resets, "reset", "when the window starts again")
	if code, done := usageFlags(fs, args, stdout, stderr); done {
		return code
	}
	if plan == "" && fs.NArg() == 1 {
		plan = fs.Arg(0)
	} else if fs.NArg() != 0 {
		plan = ""
	}
	if plan == "" || len(windows) == 0 || len(windows) != len(useds) || len(windows) != len(resets) {
		fmt.Fprintln(stderr, usageUsage)
		return exitUsage
	}
	reg, _, ok := routeLoadPlans(*plansFlag, stderr)
	if !ok {
		return exitUsage
	}
	found := false
	for _, p := range reg.Plans {
		found = found || p.ID == plan
	}
	if !found {
		fmt.Fprintf(stderr, "no plan %q in the plan file\n", clean(plan))
		return exitUsage
	}
	now := routeNow()
	r := route.Reading{Plan: plan, At: now, Windows: map[string]route.Window{}}
	for i, name := range windows {
		name = strings.TrimSpace(name)
		if _, twice := r.Windows[name]; name == "" || twice {
			fmt.Fprintf(stderr, "--window %q: want a name, given once\n", clean(name))
			return exitUsage
		}
		used, err := strconv.ParseFloat(strings.TrimSuffix(useds[i], "%"), 64)
		if err != nil || !(used >= 0 && used <= 100) {
			fmt.Fprintf(stderr, "--used %q: want a percentage from 0 to 100\n", clean(useds[i]))
			return exitUsage
		}
		reset, err := usageReset(resets[i], now)
		if err != nil {
			fmt.Fprintln(stderr, clean(err.Error()))
			return exitUsage
		}
		if reset <= now {
			fmt.Fprintf(stderr, "--reset %q: that time has passed\n", clean(resets[i]))
			return exitUsage
		}
		r.Windows[name] = route.Window{Used: used, Reset: reset}
	}
	if err := readings.Check(r, plan, now); err != nil {
		fmt.Fprintln(stderr, clean(err.Error()))
		return exitUsage
	}
	readingsPath, err := routeReadingsPath(*readingsFlag, getenv)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUsage
	}
	if !usageAppend(reg, readingsPath, []route.Reading{r}, now, stdout, stderr) {
		return exitUsage
	}
	fmt.Fprintf(stdout, "set   %s: %s\n", clean(plan), usageWindows(r))
	return 0
}
