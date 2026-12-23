// SPDX-License-Identifier: Apache-2.0

package sweep

import (
	"slices"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/store"
)

// Merged is a merged pull request; Task is the key it names ("" for none),
// from TaskOf.
type Merged struct {
	Number   int
	Author   string
	Branch   string // the head branch
	MergedAt time.Time
	Task     string
}

// Input is everything a plan reads.
type Input struct {
	Now     time.Time
	Claims  []store.Claim
	Bad     []store.Bad
	Hive    []claims.Claim
	State   State
	StateOK bool
	Log     []store.LogItem
	Merged  []Merged
	DryRun  bool
}

// Release is a claim to release on merge.
type Release struct {
	Claim  store.Claim
	Reason string
}

// Vanish is a claim that left no log entry; LastOID is the last oid seen.
type Vanish struct{ Key, LastOID string }

// Report is a rule name, a key and a count, never a login or a path.
type Report struct {
	Kind, Key string
	N         int
}

// Actions is what one run does. Every list is sorted by key in byte order.
type Actions struct {
	Expire   []store.Claim
	Release  []Release
	Render   []string
	Vanished []Vanish
	Next     State
	Reports  []Report
}

// Plan is pure: no git, network or clock.
func Plan(in Input) Actions {
	now := in.Now.UTC().Truncate(time.Second)
	cl := slices.Clone(in.Claims)
	slices.SortFunc(cl, func(a, b store.Claim) int { return strings.Compare(a.Key, b.Key) })
	var act Actions
	next := State{At: now, OIDs: map[string]string{}}
	var keep []string
	kept := map[string]store.Claim{}
	here := map[string]bool{}
	for _, b := range in.Bad {
		here[b.Key] = true
	}
	for _, c := range cl {
		if !claims.ValidKey(c.Key) || claims.IsHiveKey(c.Key) {
			continue
		}
		here[c.Key] = true
		if c.Record.CanTakeOver(now) && len(act.Expire) < MaxExpirePerRun {
			act.Expire = append(act.Expire, c)
			continue
		}
		keep = append(keep, c.Key)
		kept[c.Key] = c
		if len(next.OIDs) < MaxStateOIDs {
			next.OIDs[c.Key] = c.OID
		}
	}
	pairs, authors := planMerged(in, kept)
	for _, r := range pairs {
		act.Release = append(act.Release, r)
		keep = slices.DeleteFunc(keep, func(k string) bool { return k == r.Claim.Key })
		delete(next.OIDs, r.Claim.Key)
	}
	for _, h := range in.Hive {
		if claims.IsHiveKey(h.Key) {
			keep = append(keep, h.Key)
		}
	}
	slices.Sort(keep)
	act.Render = slices.Compact(keep)
	act.Next = next
	act.Reports = reports(in, now, authors)
	if in.StateOK {
		act.Vanished = vanished(in, here)
	}
	return act
}

// vanished lists the state oids whose ref is gone and which have no log entry
// at or after the state's time.
func vanished(in Input, here map[string]bool) []Vanish {
	logged := map[string]bool{}
	for _, it := range in.Log {
		if !it.Entry.At.Before(in.State.At) {
			logged[it.Entry.Key] = true
		}
	}
	keys := make([]string, 0, len(in.State.OIDs))
	for k := range in.State.OIDs {
		if !here[k] && !logged[k] && !claims.IsHiveKey(k) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []Vanish
	for _, k := range keys[:min(len(keys), MaxVanished)] {
		out = append(out, Vanish{Key: k, LastOID: in.State.OIDs[k]})
	}
	return out
}
