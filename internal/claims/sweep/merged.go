// SPDX-License-Identifier: Apache-2.0

package sweep

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/store"
)

var (
	trailerPat = regexp.MustCompile(`(?im)^Throcken-Task:[ \t]*(\S+)[ \t]*\r?$`)
	closesPat  = regexp.MustCompile(`(?i)\bcloses[ \t]+#([0-9]{1,9})\b`)
)

// TaskOf is the task key a pull request body names: the last Throcken-Task
// trailer, resolved by claims.ParseTyped, else gh-<n> from the first Closes #<n>.
// It is "" when the body names none.
func TaskOf(body string) string {
	if all := trailerPat.FindAllStringSubmatch(body, -1); len(all) > 0 {
		if t, err := claims.ParseTyped(all[len(all)-1][1]); err == nil {
			return t.Key
		}
	}
	if m := closesPat.FindStringSubmatch(body); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return "gh-" + strconv.Itoa(n)
		}
	}
	return ""
}

// Since is the start of the merged-PR window: the previous run minus one hour
// when the state is usable, never earlier than now minus Lookback.
func Since(now time.Time, st State, ok bool) time.Time {
	floor := now.Add(-Lookback)
	if !ok {
		return floor
	}
	if s := st.At.Add(-time.Hour); s.After(floor) {
		return s
	}
	return floor
}

// asciiFold lower-cases ASCII letters only.
func asciiFold(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// planMerged pairs each merged PR with the claim it may close: not a hive key,
// in the snapshot and not expired by this plan, and claimed no later than the
// merge, and only for a PR authored by the claim's holder (ASCII fold) from the
// branch the claim records. One claim is paired once, with the earliest such PR.
// authors holds, per key, the first PR author who is not the holder.
func planMerged(in Input, byKey map[string]store.Claim) (pairs []Release, authors map[string]string) {
	ms := slices.Clone(in.Merged)
	slices.SortStableFunc(ms, func(a, b Merged) int {
		if c := a.MergedAt.Compare(b.MergedAt); c != 0 {
			return c
		}
		return a.Number - b.Number
	})
	authors, taken := map[string]string{}, map[string]bool{}
	for _, m := range ms {
		c, ok := byKey[m.Task]
		if !ok || claims.IsHiveKey(m.Task) || c.Record.ClaimedAt.After(m.MergedAt) {
			continue
		}
		// Release needs the holder's own PR from the branch the claim records
		// (none recorded: never). Both checks run before the duplicate slot, so
		// an ineligible earlier PR cannot block an eligible later one.
		if asciiFold(m.Author) != asciiFold(c.Record.Holder) {
			if _, seen := authors[c.Key]; !seen {
				authors[c.Key] = m.Author // a pr-not-holder report, no release
			}
			continue
		}
		if c.Record.Branch == "" || m.Branch != c.Record.Branch {
			continue
		}
		if taken[c.Key] {
			continue
		}
		taken[c.Key] = true
		represented := false
		for _, it := range in.Log {
			represented = represented || (it.Entry.Key == c.Key && !it.Entry.At.Before(m.MergedAt))
		}
		if !represented {
			pairs = append(pairs, Release{Claim: c, Reason: claims.ReasonMerged})
		}
	}
	slices.SortFunc(pairs, func(a, b Release) int { return strings.Compare(a.Claim.Key, b.Claim.Key) })
	return pairs, authors
}

// reports are the rules the sweep names and never acts on: counts and keys only.
func reports(in Input, now time.Time, authors map[string]string) []Report {
	var out []Report
	recs := make([]claims.Record, 0, len(in.Claims))
	for _, c := range in.Claims {
		recs = append(recs, c.Record)
		if c.Record.OverLong() {
			out = append(out, Report{Kind: "over-long", Key: c.Key, N: 1})
		}
		if c.Record.Skewed(now) {
			out = append(out, Report{Kind: "skewed", Key: c.Key, N: 1})
		}
		if a, ok := authors[c.Key]; ok && asciiFold(a) != asciiFold(c.Record.Holder) {
			out = append(out, Report{Kind: "pr-not-holder", Key: c.Key, N: 1})
		}
	}
	for _, n := range claims.HolderCounts(recs, now) {
		if n > claims.DefaultMaxPerHolder {
			out = append(out, Report{Kind: "over-cap", N: n})
		}
	}
	for _, b := range in.Bad {
		key := b.Key
		if !claims.ValidKey(key) {
			key = ""
		}
		out = append(out, Report{Kind: "bad-ref:" + b.Rule, Key: key, N: 1})
	}
	slices.SortFunc(out, func(a, b Report) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		if c := strings.Compare(a.Key, b.Key); c != 0 {
			return c
		}
		return b.N - a.N
	})
	return out
}
