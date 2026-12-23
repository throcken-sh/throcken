// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestUpdatePreflight(t *testing.T) {
	s, _ := New(Options{RepoDir: t.TempDir(), Remote: "origin", GitBinary: "/nonexistent/git", Now: func() time.Time { return t0 }})
	ctx := context.Background()
	prev := fakeClaim(recFor("a", "alice", t0))

	other := recFor("b", "alice", t0)
	if _, err := s.Update(ctx, prev, other); err == nil {
		t.Fatal("key mismatch must be refused")
	}
	if _, err := s.Update(ctx, prev, recFor("a", "bob", t0)); !errors.Is(err, ErrNotHolder) {
		t.Fatalf("holder mismatch: %v", err)
	}
	bad := recFor("a", "alice", t0)
	bad.Paths = []string{"x"} // no scoped_at
	if _, err := s.Update(ctx, prev, bad); err == nil {
		t.Fatal("an invalid record must be refused")
	}
	late, _ := New(Options{RepoDir: t.TempDir(), Remote: "origin", GitBinary: "/nonexistent/git", Now: func() time.Time { return t0.Add(24 * time.Hour) }})
	if _, err := late.Update(ctx, prev, recFor("a", "alice", t0)); !errors.Is(err, ErrLost) {
		t.Fatalf("expired prev: %v", err)
	}
	// A valid update with the same holder in another case reaches git: the bad
	// binary is the only thing that stops it, and the errors above did not.
	_, err := s.Update(ctx, prev, recFor("a", "ALICE", t0))
	if err == nil || errors.Is(err, ErrNotHolder) || errors.Is(err, ErrLost) {
		t.Fatalf("valid update must reach git: %v", err)
	}
	if s.pushes.Load() != 0 {
		t.Fatal("no push may have run")
	}
}

func TestUpdate(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	w := newStore(t, remote, t0)
	ctx := context.Background()
	held := listed(t, w, w, map[string]string{"a": "alice"}, "a")[0]

	rec := held.Record
	rec.Paths, rec.ScopedAt = []string{"internal/x"}, t0
	next, err := w.Update(ctx, held, rec)
	if err != nil {
		t.Fatal(err)
	}
	if got := refOID(t, remote, held.Ref); got != next.OID || got == held.OID {
		t.Fatalf("remote %s, update %s, old %s", got, next.OID, held.OID)
	}
	if parent := g(t, remote, "", "rev-parse", next.OID+"^"); parent != held.OID {
		t.Fatalf("parent %s, want %s", parent, held.OID)
	}
	snap, err := w.List(ctx)
	if err != nil || len(snap.Claims) != 1 || !reflect.DeepEqual(snap.Claims[0].Record, rec) {
		t.Fatalf("list: %+v, %v", snap, err)
	}
	if w.pushes.Load() != 2 { // listed's Create, then the update
		t.Fatalf("pushes = %d, want 2", w.pushes.Load())
	}
	if g(t, remote, "", "for-each-ref", "refs/throcken/claim-log") != "" {
		t.Fatal("Update must not write a log entry")
	}
}

func TestUpdateMoved(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	w := newStore(t, remote, t0)
	r := newStore(t, remote, t0.Add(time.Minute))
	held := listed(t, w, r, map[string]string{"a": "alice"}, "a")[0]

	// The holder renews from another clone first, so held is stale.
	res, err := r.RenewMany(context.Background(), "alice", time.Hour, []Claim{held})
	if err != nil || len(res.Renewed) != 1 {
		t.Fatalf("renew: %+v, %v", res, err)
	}
	before := allRefs(t, remote)
	rec := held.Record
	rec.Paths, rec.ScopedAt = []string{"internal/x"}, t0
	if _, err := w.Update(context.Background(), held, rec); !errors.Is(err, ErrLost) {
		t.Fatalf("moved claim: %v", err)
	}
	if after := allRefs(t, remote); after != before {
		t.Fatalf("remote changed:\n%s\n%s", before, after)
	}
	if w.pushes.Load() != 2 { // Create and the one failed update, no retry
		t.Fatalf("pushes = %d, want 2", w.pushes.Load())
	}
	// A gone claim is ErrLost too.
	g(t, remote, "", "update-ref", "-d", held.Ref)
	if _, err := w.Update(context.Background(), held, rec); !errors.Is(err, ErrLost) {
		t.Fatalf("gone claim: %v", err)
	}
}

func TestUpdatePushArgv(t *testing.T) {
	prev := fakeClaim(recFor("a", "alice", t0))
	argv, err := pushArgv("origin", []refWrite{{Ref: prev.Ref, New: oidB, Expected: prev.OID}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"push", "--atomic", "--porcelain", "--no-verify",
		"--force-with-lease=" + prev.Ref + ":" + prev.OID, "origin", oidB + ":" + prev.Ref}
	if !slices.Equal(argv, want) {
		t.Fatalf("argv %v, want %v", argv, want)
	}
}
