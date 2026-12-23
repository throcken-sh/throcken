// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/comb"
)

// DefaultMaxPerHolder is the default for claims.max_per_holder.
const DefaultMaxPerHolder = 5

// ErrHolderCap is returned by CheckHolderCap.
var ErrHolderCap = errors.New("holder is at the claim limit")

// Claim is one held claim in a snapshot.
type Claim struct {
	Key, Holder string
	Paths       []string
	ScopedAt    time.Time
	Hive        bool
}

// ClaimOf builds a Claim from a new-kind record.
func ClaimOf(r Record) Claim {
	return Claim{Key: r.Key, Holder: r.Holder, Paths: slices.Clone(r.Paths), ScopedAt: r.ScopedAt}
}

// HiveClaimOf builds a Claim from a hive lease comb already decoded.
func HiveClaimOf(l comb.Lease) (Claim, error) {
	ref, err := comb.RefName(l.TicketID)
	if err != nil {
		return Claim{}, bad("ticket_id", "not a ticket id")
	}
	return Claim{Key: strings.TrimPrefix(ref, comb.ClaimRefPrefix), Holder: l.KeeperID,
		Paths: slices.Clone(l.Directories), Hive: true}, nil
}

// HeldClaims lists the claims held at now, sorted by key in byte order. A new
// kind record is held while live or in grace. A hive lease is held while its
// ExpiresAt is after now, with no grace. A lease that cannot be keyed is
// skipped.
func HeldClaims(now time.Time, recs []Record, leases []comb.Lease) []Claim {
	var out []Claim
	for _, r := range recs {
		if r.StateAt(now).Held() {
			out = append(out, ClaimOf(r))
		}
	}
	for _, l := range leases {
		if !l.ExpiresAt.After(now) {
			continue
		}
		if c, err := HiveClaimOf(l); err == nil {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Claim) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// PathsOverlap returns the first pair, in sorted order, that overlaps on a
// segment boundary after ASCII case folding. An empty list never overlaps.
func PathsOverlap(a, b []string) (pa, pb string, ok bool) {
	sa, sb := slices.Clone(a), slices.Clone(b)
	slices.Sort(sa)
	slices.Sort(sb)
	for _, x := range sa {
		fx := asciiLower(x)
		for _, y := range sb {
			if comb.DirsOverlap(fx, asciiLower(y)) {
				return x, y, true
			}
		}
	}
	return "", "", false
}

// Beats reports whether a wins an overlap against b. A hive claim beats a
// new-kind claim, two hive claims never beat each other, and between two
// new-kind claims the smaller ScopedAt wins, then the smaller key. It is never
// true for the same key.
func Beats(a, b Claim) bool {
	if a.Key == b.Key || (a.Hive && b.Hive) {
		return false
	}
	if a.Hive != b.Hive {
		return a.Hive
	}
	if !a.ScopedAt.Equal(b.ScopedAt) {
		return a.ScopedAt.Before(b.ScopedAt)
	}
	return a.Key < b.Key
}

// Conflict is one held claim that overlaps.
type Conflict struct {
	Other           Claim
	Path, OtherPath string
	OtherWins       bool
}

// Overlaps returns every claim in held, other than me by key, whose paths
// overlap me.Paths, sorted by key.
func Overlaps(me Claim, held []Claim) []Conflict {
	var out []Conflict
	for _, o := range held {
		if o.Key == me.Key {
			continue
		}
		if p, op, ok := PathsOverlap(me.Paths, o.Paths); ok {
			out = append(out, Conflict{Other: o, Path: p, OtherPath: op, OtherWins: Beats(o, me)})
		}
	}
	slices.SortFunc(out, func(a, b Conflict) int { return strings.Compare(a.Other.Key, b.Other.Key) })
	return out
}

// Loses reports whether any conflict is won by the other claim.
func Loses(cs []Conflict) bool {
	return slices.ContainsFunc(cs, func(c Conflict) bool { return c.OtherWins })
}

// covered reports whether p equals or lies inside any of old.
func covered(p string, old []string) bool {
	fp := asciiLower(p)
	for _, o := range old {
		fo := asciiLower(o)
		if fp == fo || strings.HasPrefix(fp, fo+"/") {
			return true
		}
	}
	return false
}

// Scoped returns a copy of r with normalized paths and scoped_at set by the
// scope rule: set to now when paths go from empty to non-empty, kept when
// every new path is covered by an old one, reset to now when any is not, and
// cleared when paths are cleared. On error r is returned unchanged.
func Scoped(r Record, paths []string, now time.Time) (Record, error) {
	norm, err := NormalizePaths(paths)
	if err != nil {
		return r, err
	}
	out := r
	out.Workers = slices.Clone(r.Workers)
	out.Paths = norm
	now = now.UTC().Truncate(time.Second)
	switch {
	case len(norm) == 0:
		out.ScopedAt = time.Time{}
	case len(r.Paths) == 0 || r.ScopedAt.IsZero():
		out.ScopedAt = now
	default:
		for _, p := range norm {
			if !covered(p, r.Paths) {
				out.ScopedAt = now
				break
			}
		}
	}
	return out, nil
}

// HolderCounts counts held new-kind claims per holder, holder lower-cased.
func HolderCounts(recs []Record, now time.Time) map[string]int {
	m := map[string]int{}
	for _, r := range recs {
		if r.StateAt(now).Held() {
			m[asciiLower(r.Holder)]++
		}
	}
	return m
}

// CheckHolderCap returns ErrHolderCap when the holder already holds max claims
// other than key. max <= 0 means DefaultMaxPerHolder. The error carries the
// count and the limit, never a login.
func CheckHolderCap(recs []Record, holder, key string, now time.Time, max int) error {
	if max <= 0 {
		max = DefaultMaxPerHolder
	}
	h := asciiLower(holder)
	n := 0
	for _, r := range recs {
		if r.Key != key && asciiLower(r.Holder) == h && r.StateAt(now).Held() {
			n++
		}
	}
	if n >= max {
		return fmt.Errorf("%w: %d held, limit %d", ErrHolderCap, n, max)
	}
	return nil
}
