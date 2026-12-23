// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/comb"
)

func nc(key string, scoped string, paths ...string) Claim {
	return Claim{Key: key, Holder: "h", Paths: paths, ScopedAt: mustT(scoped)}
}

func hc(key string, paths ...string) Claim {
	return Claim{Key: key, Holder: "keeper", Paths: paths, Hive: true}
}

func TestO1HiveWins(t *testing.T) {
	h := hc("ticket-1", "internal/claims")
	n := nc("bl-a", "2020-01-01T00:00:00Z", "internal/claims/x")
	if !Beats(h, n) || Beats(n, h) {
		t.Fatal("hive must beat new-kind")
	}
	cs := Overlaps(n, []Claim{h})
	if len(cs) != 1 || !cs[0].OtherWins || !Loses(cs) {
		t.Fatalf("conflicts = %+v", cs)
	}
	if Beats(h, hc("ticket-2", "x")) || Beats(hc("ticket-2", "x"), h) {
		t.Fatal("hive claims never beat each other")
	}
}

func TestO2EarliestThenKey(t *testing.T) {
	a := nc("bl-b", "2026-01-01T00:00:00Z", "p")
	b := nc("bl-a", "2026-01-02T00:00:00Z", "p")
	if !Beats(a, b) || Beats(b, a) {
		t.Fatal("smaller scoped_at wins")
	}
	x := nc("bl-a", "2026-01-01T00:00:00Z", "p")
	y := nc("bl-b", "2026-01-01T00:00:00Z", "p")
	if !Beats(x, y) || Beats(y, x) || Beats(x, x) {
		t.Fatal("key tie-break")
	}
	held := []Claim{
		nc("bl-e", "2026-01-03T00:00:00Z", "p"), nc("bl-d", "2026-01-01T00:00:00Z", "p"),
		nc("bl-c", "2026-01-01T00:00:00Z", "p"), nc("bl-b", "2026-01-02T00:00:00Z", "p"),
		nc("bl-a", "2026-01-03T00:00:00Z", "p"),
	}
	winner := func(h []Claim) string {
		for _, c := range h {
			beaten := false
			for _, o := range h {
				if o.Key != c.Key && Beats(o, c) {
					beaten = true
				}
			}
			if !beaten {
				return c.Key
			}
		}
		return ""
	}
	n := 0
	var perm func(k int)
	perm = func(k int) {
		if k == len(held) {
			n++
			if w := winner(held); w != "bl-c" {
				t.Fatalf("winner %q for %v", w, held)
			}
			return
		}
		for i := k; i < len(held); i++ {
			held[k], held[i] = held[i], held[k]
			perm(k + 1)
			held[k], held[i] = held[i], held[k]
		}
	}
	perm(0)
	if n != 120 {
		t.Fatalf("permutations = %d", n)
	}
}

func TestO3SegmentAndCase(t *testing.T) {
	rows := []struct {
		a, b []string
		want bool
	}{
		{[]string{"internal/comb"}, []string{"internal/comb/x"}, true},
		{[]string{"internal/comb"}, []string{"internal/combx"}, false},
		{[]string{"Internal/Comb"}, []string{"internal/comb"}, true},
		{[]string{"a"}, []string{"a/b"}, true},
		{[]string{"a/b"}, []string{"a"}, true},
		{nil, nil, false},
		{[]string{}, []string{"a"}, false},
		{[]string{"\xc4\xb0"}, []string{"i"}, false},
	}
	for _, r := range rows {
		_, _, ok := PathsOverlap(r.a, r.b)
		if ok != r.want {
			t.Errorf("PathsOverlap(%q, %q) = %v", r.a, r.b, ok)
		}
		fold := func(l []string) []string {
			var o []string
			for _, s := range l {
				o = append(o, asciiLower(s))
			}
			return o
		}
		want := false
		for _, x := range fold(r.a) {
			for _, y := range fold(r.b) {
				want = want || comb.DirsOverlap(x, y)
			}
		}
		if ok != want {
			t.Errorf("disagrees with comb.DirsOverlap for %q, %q", r.a, r.b)
		}
	}
	pa, pb, ok := PathsOverlap([]string{"z", "a/b"}, []string{"A", "z/q"})
	if !ok || pa != "a/b" || pb != "A" {
		t.Errorf("first pair = %q %q %v", pa, pb, ok)
	}
}

func TestO4SelfAndSnapshot(t *testing.T) {
	me := Claim{Key: "bl-me", Paths: []string{"a"}}
	held := []Claim{
		nc("bl-z", "2026-01-01T00:00:00Z", "a/b"),
		nc("bl-me", "2026-01-01T00:00:00Z", "a"),
		nc("bl-empty", "2026-01-01T00:00:00Z"),
		nc("bl-y", "2026-01-01T00:00:00Z", "a"),
		nc("bl-other", "2026-01-01T00:00:00Z", "b"),
	}
	cs := Overlaps(me, held)
	if len(cs) != 2 || cs[0].Other.Key != "bl-y" || cs[1].Other.Key != "bl-z" {
		t.Fatalf("conflicts = %+v", cs)
	}
	if cs[0].Path != "a" || cs[1].OtherPath != "a/b" {
		t.Fatalf("paths = %+v", cs)
	}
	if Loses(cs) != false {
		t.Fatal("me has zero scoped_at so it wins both")
	}
}

func TestO5HeldClaims(t *testing.T) {
	now := mustT("2026-12-01T12:00:00Z")
	rec := func(key string, exp time.Time) Record {
		r := goldenRecord()
		r.Key = key
		r.RenewedAt = exp.Add(-time.Hour)
		r.ClaimedAt = r.RenewedAt
		r.ScopedAt = r.RenewedAt
		r.ExpiresAt = exp
		return r
	}
	recs := []Record{
		rec("bl-live", now.Add(time.Hour)),
		rec("bl-grace", now.Add(-5*time.Minute)),
		rec("bl-dead", now.Add(-10*time.Minute)),
	}
	leases := []comb.Lease{
		{TicketID: "T-009", KeeperID: "k", Directories: []string{"x"}, ExpiresAt: now.Add(time.Second)},
		{TicketID: "T-008", KeeperID: "k", Directories: []string{"y"}, ExpiresAt: now.Add(-time.Second)},
		{TicketID: "junk", KeeperID: "k", Directories: []string{"z"}, ExpiresAt: now.Add(time.Hour)},
	}
	got := HeldClaims(now, recs, leases)
	var keys []string
	for _, c := range got {
		keys = append(keys, c.Key)
	}
	if want := []string{"bl-grace", "bl-live", "ticket-9"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("keys = %v", keys)
	}
	if !got[2].Hive || got[2].Holder != "k" || !got[2].ScopedAt.IsZero() {
		t.Fatalf("hive claim = %+v", got[2])
	}
	if _, err := HiveClaimOf(comb.Lease{TicketID: "nope"}); err == nil {
		t.Fatal("bad ticket id must fail")
	}
}

func TestO6Scoped(t *testing.T) {
	now := mustT("2026-12-02T00:00:00Z")
	old := mustT("2026-12-01T09:20:00Z")
	base := goldenRecord()
	base.Paths, base.ScopedAt = []string{"a"}, old
	rows := []struct {
		from  []string
		to    []string
		want  time.Time
		paths []string
	}{
		{nil, []string{"a"}, now, []string{"a"}},
		{[]string{"a"}, []string{"a/b"}, old, []string{"a/b"}},
		{[]string{"a"}, []string{"a"}, old, []string{"a"}},
		{[]string{"a"}, []string{"c", "a"}, now, []string{"a", "c"}},
		{[]string{"a"}, []string{}, time.Time{}, []string{}},
		{[]string{"a"}, []string{"A/B"}, old, []string{"A/B"}},
	}
	for _, r := range rows {
		rec := base
		rec.Paths = r.from
		if len(r.from) == 0 {
			rec.ScopedAt = time.Time{}
		}
		got, err := Scoped(rec, r.to, now)
		if err != nil || !got.ScopedAt.Equal(r.want) || !reflect.DeepEqual(got.Paths, r.paths) {
			t.Errorf("%v -> %v: %+v, %v", r.from, r.to, got, err)
		}
	}
	for _, bad := range [][]string{{".throcken/x"}, {"a", "b", "c", "d", "e", "f"}} {
		got, err := Scoped(base, bad, now)
		if err == nil || !reflect.DeepEqual(got, base) {
			t.Errorf("%v: err %v, record changed", bad, err)
		}
	}
	got, _ := Scoped(base, []string{"a/b"}, now)
	got.Paths[0] = "zzz"
	got.Workers[0] = "zzz"
	if base.Paths[0] != "a" || base.Workers[0] != "w1" {
		t.Fatal("receiver mutated")
	}
}

func TestC1HolderCap(t *testing.T) {
	now := mustT("2026-12-01T12:00:00Z")
	mk := func(key, holder string, exp time.Time) Record {
		r := goldenRecord()
		r.Key, r.Holder = key, holder
		r.RenewedAt = exp.Add(-time.Hour)
		r.ClaimedAt, r.ScopedAt, r.ExpiresAt = r.RenewedAt, r.RenewedAt, exp
		return r
	}
	live := now.Add(time.Hour)
	recs := []Record{
		mk("bl-1", "Alice", live), mk("bl-2", "Alice", live), mk("bl-3", "alice", live),
		mk("bl-4", "Alice", now.Add(-time.Minute)), mk("bl-5", "ALICE", live),
		mk("bl-x", "Alice", now.Add(-time.Hour)), mk("bl-y", "bob", live),
	}
	err := CheckHolderCap(recs, "Alice", "bl-new", now, 0)
	if !errors.Is(err, ErrHolderCap) || !strings.Contains(err.Error(), "5") || strings.Contains(strings.ToLower(err.Error()), "alice") {
		t.Fatalf("err = %v", err)
	}
	if err := CheckHolderCap(recs, "Alice", "bl-1", now, 0); err != nil {
		t.Fatalf("renewing a held key: %v", err)
	}
	if err := CheckHolderCap(recs, "bob", "bl-new", now, 0); err != nil {
		t.Fatalf("bob: %v", err)
	}
	if err := CheckHolderCap(recs, "bob", "bl-new", now, 1); !errors.Is(err, ErrHolderCap) {
		t.Fatalf("max 1: %v", err)
	}
	if err := CheckHolderCap(recs[:2], "Alice", "bl-new", now, 2); !errors.Is(err, ErrHolderCap) {
		t.Fatalf("max 2: %v", err)
	}
	if err := CheckHolderCap(recs[:1], "Alice", "bl-new", now, 2); err != nil {
		t.Fatalf("one of two: %v", err)
	}
	if got := HolderCounts(recs, now); !reflect.DeepEqual(got, map[string]int{"alice": 5, "bob": 1}) {
		t.Fatalf("counts = %v", got)
	}
}
