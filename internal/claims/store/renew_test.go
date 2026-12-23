// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

// P9: the who-and-how-many rules run before git does.
func TestRenewPreflight(t *testing.T) {
	s, _ := New(Options{RepoDir: t.TempDir(), Remote: "origin", GitBinary: "/nonexistent/git", Now: func() time.Time { return t0 }})
	ctx := context.Background()
	bobs := fakeClaim(recFor("b", "bob", t0))
	res, err := s.RenewMany(ctx, "alice", time.Hour, []Claim{bobs})
	if err != nil || len(res.Renewed) != 0 || !reflect.DeepEqual(res.Lost, []Lost{{"bl-b", LostNotHolder}}) {
		t.Fatalf("other holder: %+v, %v", res, err)
	}
	if res, err := s.RenewMany(ctx, "alice", time.Hour, nil); err != nil || len(res.Lost) != 0 {
		t.Fatalf("empty: %+v, %v", res, err)
	}
	many := make([]Claim, MaxRenewBatch+1)
	if _, err := s.RenewMany(ctx, "alice", time.Hour, many); !errors.Is(err, ErrTooMany) {
		t.Fatalf("101 claims: %v", err)
	}
	if _, err := s.RenewMany(ctx, "alice", time.Hour, []Claim{bobs, bobs}); err == nil {
		t.Fatal("a claim listed twice must be refused")
	}
	mine, lost, err := preflightRenew("ALICE", []Claim{fakeClaim(recFor("a", "alice", t0)), bobs})
	if err != nil || len(mine) != 1 || mine[0].Key != "bl-a" || len(lost) != 1 {
		t.Fatalf("split: %v %v %v", mine, lost, err)
	}
	// A claim of mine reaches git: the bad binary is the only thing that stops it.
	if _, err := s.RenewMany(ctx, "alice", time.Hour, mine); err == nil {
		t.Fatal("own claim must reach git")
	}
}

// listed creates one claim per (task, holder) with w and lists them with r.
func listed(t *testing.T, w, r *Store, who map[string]string, tasks ...string) []Claim {
	t.Helper()
	ctx := context.Background()
	for _, task := range tasks {
		if _, err := w.Create(ctx, recFor(task, who[task], t0)); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := r.List(ctx)
	if err != nil || len(snap.Claims) != len(tasks) {
		t.Fatalf("list: %+v, %v", snap, err)
	}
	return snap.Claims
}

// G14
func TestRenewMany(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	later := t0.Add(30 * time.Minute)
	r := newStore(t, remote, later)
	held := listed(t, newStore(t, remote, t0), r,
		map[string]string{"a": "alice", "b": "alice", "c": "alice", "d": "bob"}, "a", "b", "c", "d")
	res, err := r.RenewMany(context.Background(), "alice", time.Hour, held)
	if err != nil {
		t.Fatal(err)
	}
	if r.pushes.Load() != 1 {
		t.Fatalf("pushes = %d, want 1", r.pushes.Load())
	}
	if len(res.Renewed) != 3 || !reflect.DeepEqual(res.Lost, []Lost{{"bl-d", LostNotHolder}}) {
		t.Fatalf("result %+v", res)
	}
	for i, n := range res.Renewed {
		old := held[i]
		if got := refOID(t, remote, n.Ref); got != n.OID {
			t.Fatalf("%s: remote %s, renewed %s", n.Key, got, n.OID)
		}
		if parent := g(t, remote, "", "rev-parse", n.OID+"^"); parent != old.OID {
			t.Fatalf("%s: parent %s, want %s", n.Key, parent, old.OID)
		}
		want := old.Record
		want.RenewedAt, want.ExpiresAt = later, claims.ClampExpiry(later, time.Hour)
		if !reflect.DeepEqual(n.Record, want) {
			t.Fatalf("%s: record %+v, want %+v", n.Key, n.Record, want)
		}
		blob := g(t, remote, "", "show", n.OID+":"+claimFile)
		if parsed, err := claims.ParseRecord([]byte(blob+"\n"), n.Key); err != nil || !parsed.ExpiresAt.Equal(want.ExpiresAt) || !parsed.ClaimedAt.Equal(old.Record.ClaimedAt) {
			t.Fatalf("%s: stored record %+v, %v", n.Key, parsed, err)
		}
	}
	if refOID(t, remote, held[3].Ref) != held[3].OID {
		t.Fatal("another login's claim was touched")
	}
}

// G15
func TestRenewMovedAndGone(t *testing.T) {
	isolate(t)
	ctx := context.Background()
	later := t0.Add(30 * time.Minute)
	late := t0.Add(3 * time.Hour) // past expiry plus grace
	for _, gone := range []bool{false, true} {
		remote := newRemote(t)
		r := newStore(t, remote, later)
		held := listed(t, newStore(t, remote, t0), r, map[string]string{"a": "alice", "b": "alice", "c": "alice"}, "a", "b", "c")
		var takenOID, wantCause string
		if gone {
			wantCause = LostGone
			g(t, remote, "", "update-ref", "-d", held[1].Ref)
		} else {
			wantCause = LostMoved
			taker := newStore(t, remote, late)
			if _, err := taker.List(ctx); err != nil {
				t.Fatal(err)
			}
			n, err := taker.Takeover(ctx, held[1], recFor("b", "bob", late))
			if err != nil {
				t.Fatal(err)
			}
			takenOID = n.OID
		}
		res, err := r.RenewMany(ctx, "alice", time.Hour, held)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Renewed) != 2 || res.Renewed[0].Key != "bl-a" || res.Renewed[1].Key != "bl-c" ||
			!reflect.DeepEqual(res.Lost, []Lost{{"bl-b", wantCause}}) {
			t.Fatalf("gone=%v: result %+v", gone, res)
		}
		if r.pushes.Load() > 2 {
			t.Fatalf("gone=%v: %d pushes, want at most 2", gone, r.pushes.Load())
		}
		for _, n := range res.Renewed {
			if refOID(t, remote, n.Ref) != n.OID {
				t.Fatalf("gone=%v: %s did not advance", gone, n.Key)
			}
		}
		if got := refOID(t, remote, held[1].Ref); got != takenOID {
			t.Fatalf("gone=%v: bl-b is %q, want %q", gone, got, takenOID)
		}
	}
}
