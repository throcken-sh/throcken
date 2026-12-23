// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/hook"
)

var hookNow = time.Now

const defaultAuditLimit = 50

type auditEventJSON struct {
	Time   string `json:"time"`
	TS     int64  `json:"ts"`
	Action string `json:"action"`
	Rule   string `json:"rule"`
}

func runHookAudit(args []string, out, errs io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("hook audit", flag.ContinueOnError)
	fs.SetOutput(errs)
	root := fs.String("repo", "", "repository root")
	action := fs.String("action", "", "only block or override events")
	rule := fs.String("rule", "", "only events for this rule")
	since := fs.String("since", "", "only events at or after this time: an age such as 24h or 7d, a date, RFC 3339, or epoch seconds")
	until := fs.String("until", "", "only events before this time, same forms as --since")
	limit := fs.Int("limit", defaultAuditLimit, "most events to list, 0 for all")
	asJSON := fs.Bool("json", false, "print one JSON object")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}
	if fs.NArg() != 0 || *limit < 0 || (*action != "" && *action != "block" && *action != "override") {
		fmt.Fprintln(errs, hookUsage)
		return exitUsage
	}
	f := hook.Filter{Action: *action, Rule: *rule}
	var err error
	if f.Since, err = parseAuditTime(*since); err == nil {
		f.Until, err = parseAuditTime(*until)
	}
	if err != nil {
		fmt.Fprintln(errs, err)
		return exitUsage
	}
	log, _, err := hookSettings(root, getenv("XDG_STATE_HOME"))
	if err != nil {
		fmt.Fprintln(errs, err)
		return 1
	}
	report, err := hook.Audit(log, f)
	if err != nil {
		fmt.Fprintln(errs, err)
		return 1
	}
	shown := report.Events
	if *limit > 0 && len(shown) > *limit {
		shown = shown[:*limit]
	}
	if *asJSON {
		events := make([]auditEventJSON, 0, len(shown))
		for _, e := range shown {
			events = append(events, auditEventJSON{time.Unix(e.TS, 0).UTC().Format(time.RFC3339), e.TS, e.Action, e.Rule})
		}
		doc := map[string]any{"log": log, "blocks": report.Blocks, "overrides": report.Overrides, "by_rule": report.ByRule, "malformed": report.Malformed, "events": events}
		if err := json.NewEncoder(out).Encode(doc); err != nil {
			fmt.Fprintln(errs, err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(out, "log: %s\n", log)
	fmt.Fprintf(out, "blocks: %d\noverrides: %d\n", report.Blocks, report.Overrides)
	if report.Malformed > 0 {
		fmt.Fprintf(out, "skipped %d malformed lines\n", report.Malformed)
	}
	if len(report.Events) == 0 {
		fmt.Fprintln(out, "no events")
		return 0
	}
	rules := make([]string, 0, len(report.ByRule))
	for r := range report.ByRule {
		rules = append(rules, r)
	}
	sort.Slice(rules, func(i, j int) bool {
		if report.ByRule[rules[i]] != report.ByRule[rules[j]] {
			return report.ByRule[rules[i]] > report.ByRule[rules[j]]
		}
		return rules[i] < rules[j]
	})
	fmt.Fprintln(out, "\nby rule:")
	for _, r := range rules {
		fmt.Fprintf(out, "  %d  %s\n", report.ByRule[r], r)
	}
	fmt.Fprintln(out, "\nnewest first:")
	for _, e := range shown {
		fmt.Fprintf(out, "  %s  %-8s  %s\n", time.Unix(e.TS, 0).UTC().Format(time.RFC3339), e.Action, e.Rule)
	}
	if len(shown) < len(report.Events) {
		fmt.Fprintf(out, "  ... %d more, raise --limit\n", len(report.Events)-len(shown))
	}
	return 0
}

// parseAuditTime reads an age (Go duration or Nd for days), a date, an RFC
// 3339 time or epoch seconds. An empty string is no bound (nil).
func parseAuditTime(s string) (*int64, error) {
	if s == "" {
		return nil, nil
	}
	at := func(n int64) (*int64, error) { return &n, nil }
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return at(n)
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n >= 0 && fmt.Sprint(n) == days {
			return at(hookNow().Add(-time.Duration(n) * 24 * time.Hour).Unix())
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d >= 0 {
		return at(hookNow().Add(-d).Unix())
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return at(t.Unix())
		}
	}
	return nil, fmt.Errorf("invalid time %q: use an age like 24h or 7d, a date like 2026-12-01, RFC 3339, or epoch seconds", s)
}
