// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/claims"
)

// G16
func TestReadLog(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	ctx := context.Background()
	s := newStore(t, remote, t0)
	if items, err := s.ReadLog(ctx, 10); err != nil || len(items) != 0 {
		t.Fatalf("absent log: %v, %v", items, err)
	}
	for _, step := range []struct{ task, as, reason string }{
		{"one", "alice", "released"}, {"two", "bob", "merged"}, {"three", "carol", "backed-off"},
	} {
		c, err := s.Create(ctx, recFor(step.task, step.as, t0))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Release(ctx, c, step.as, step.reason); err != nil {
			t.Fatal(err)
		}
	}
	old := recFor("four", "dave", t0)
	prev, err := s.Create(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	late := old.EffectiveExpiry().Add(claims.Grace)
	taker := newStore(t, remote, late)
	if _, err := taker.List(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := taker.Takeover(ctx, prev, recFor("four", "erin", late)); err != nil {
		t.Fatal(err)
	}
	reader := newStore(t, remote, t0) // a clone that holds none of the log commits
	items, err := reader.ReadLog(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		got = append(got, it.Entry.Key+" "+it.Entry.Reason)
	}
	want := []string{"bl-four taken-over", "bl-three backed-off", "bl-two merged", "bl-one released"}
	if !slices.Equal(got, want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
	if items[0].Entry.Holder != "dave" || items[0].Entry.Oid != prev.OID || items[0].OID != g(t, remote, "", "rev-parse", LogRef) {
		t.Fatalf("newest entry %+v", items[0])
	}
	if two, err := reader.ReadLog(ctx, 2); err != nil || len(two) != 2 || two[1].Entry.Key != "bl-three" {
		t.Fatalf("max 2: %v, %v", two, err)
	}
	plant(t, remote, LogRef, logFile, []byte("PLANTED-MARKER"), g(t, remote, "", "rev-parse", LogRef))
	after, err := reader.ReadLog(ctx, 10)
	if err != nil || len(after) != 4 || after[0].Entry.Reason != "taken-over" {
		t.Fatalf("with an unreadable entry on top: %v, %v", after, err)
	}
}

func TestMemo(t *testing.T) {
	var m memo
	data, _ := recFor("a", "alice", t0).Render()
	e1 := m.parse("bl-a", oidA, data)
	e2 := m.parse("bl-a", oidA, data)
	if e1.rule != "" || e1.rec.Holder != "alice" || e2.rec.Holder != "alice" || m.parses != 1 {
		t.Fatalf("parses = %d, entries %+v %+v", m.parses, e1, e2)
	}
	m.prune(map[string]string{"bl-a": oidA})
	if _, ok := m.get("bl-a", oidA); !ok {
		t.Fatal("a listed oid was pruned")
	}
	m.prune(map[string]string{"bl-a": oidB})
	if _, ok := m.get("bl-a", oidA); ok {
		t.Fatal("an oid absent from the listing stayed in the memo")
	}
	m.parse("bl-a", oidA, data)
	if m.parses != 2 {
		t.Fatalf("parses = %d after the prune, want 2", m.parses)
	}
	if e := m.parse("bl-a", oidB, []byte("PLANTED-MARKER")); e.rule == "" || strings.Contains(e.rule, "PLANTED") {
		t.Fatalf("bad entry %+v", e)
	}
}

func TestListRoundTrip(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	w, r := newStore(t, remote, t0), newStore(t, remote, t0)
	ctx := context.Background()
	want := recFor("a", "alice", t0)
	c, err := w.Create(ctx, want)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := r.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Claims) != 1 || snap.Hive != 0 || snap.LogOID != "" || len(snap.Bad) != 0 {
		t.Fatalf("snapshot %+v", snap)
	}
	got := snap.Claims[0]
	if got.OID != c.OID || got.Key != "bl-a" || got.Ref != c.Ref || got.Record.Holder != "alice" ||
		!got.Record.ExpiresAt.Equal(want.ExpiresAt) || got.Record.Task != "a" {
		t.Fatalf("claim %+v", got)
	}
}

func TestListCache(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	w, r := newStore(t, remote, t0), newStore(t, remote, t0)
	ctx := context.Background()
	for _, task := range []string{"one", "two"} {
		if _, err := w.Create(ctx, recFor(task, "alice", t0)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.List(ctx); err != nil {
		t.Fatal(err)
	}
	if r.fetches.Load() != 2 || r.blobReads.Load() != 2 {
		t.Fatalf("cold listing: %d fetches, %d blob reads", r.fetches.Load(), r.blobReads.Load())
	}
	snap, err := r.List(ctx)
	if err != nil || len(snap.Claims) != 2 {
		t.Fatalf("second listing: %+v, %v", snap, err)
	}
	if r.fetches.Load() != 2 || r.blobReads.Load() != 2 {
		t.Fatalf("an unchanged listing fetched or read: %d, %d", r.fetches.Load(), r.blobReads.Load())
	}
	if _, err := w.Create(ctx, recFor("three", "alice", t0)); err != nil {
		t.Fatal(err)
	}
	if snap, err := r.List(ctx); err != nil || len(snap.Claims) != 3 {
		t.Fatalf("third listing: %+v, %v", snap, err)
	}
	if r.fetches.Load() != 3 || r.blobReads.Load() != 3 {
		t.Fatalf("one new ref cost %d fetches and %d reads in total", r.fetches.Load(), r.blobReads.Load())
	}
	if out := g(t, r.repoDir, "", "for-each-ref", "--format=%(refname)", "refs/throcken/claims-seen/"); strings.Count(out, "\n") != 2 {
		t.Fatalf("mirror refs:\n%s", out)
	}
}

func TestListHostileRemote(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	const marker = "PLANTED-MARKER"
	p := func(key, name string, data []byte) { plant(t, remote, "refs/throcken/claims/"+key, name, data, "") }
	blob := g(t, remote, marker, "hash-object", "-w", "--stdin")
	g(t, remote, "", "update-ref", "refs/throcken/claims/bl-blob", blob)
	p("bl-nofile", "other.txt", []byte(marker))
	p("bl-huge", claimFile, []byte(strings.Repeat("A", 70000)))
	p("bl-json", claimFile, []byte(marker+" not json"))
	other, _ := recFor("other", marker, t0).Render()
	p("bl-mismatch", claimFile, other)
	paths, _ := recFor("paths", "alice", t0).Render()
	p("bl-paths", claimFile, []byte(strings.Replace(string(paths), `"paths": []`, `"paths": ["../`+marker+`"]`, 1)))
	p("ticket-124", claimFile, []byte(marker))
	p("bl-nest/x", claimFile, []byte(marker))
	good, _ := recFor("good", "alice", t0).Render()
	p("bl-good", claimFile, good)

	s := newStore(t, remote, t0)
	snap, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Claims) != 1 || snap.Claims[0].Key != "bl-good" || snap.Hive != 1 {
		t.Fatalf("claims %+v, hive %d", snap.Claims, snap.Hive)
	}
	keys := ""
	for _, b := range snap.Bad {
		keys += b.Key + " "
		if b.Rule == "" || strings.Contains(b.Rule, marker) || strings.Contains(b.Rule, "alice") {
			t.Errorf("%s: rule %q", b.Key, b.Rule)
		}
	}
	if keys != "bl-blob bl-huge bl-json bl-mismatch bl-nofile bl-paths " {
		t.Fatalf("bad refs (byte order): %s", keys)
	}
	if again, err := s.List(context.Background()); err != nil || len(again.Bad) != len(snap.Bad) {
		t.Fatalf("second listing %+v, %v", again, err)
	}
}

// An oversize claim.json is judged by its size alone: no byte of it is read.
func TestListOversizeNotRead(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	plant(t, remote, "refs/throcken/claims/bl-huge", claimFile, []byte(strings.Repeat("A", 70000)), "")
	s := newStore(t, remote, t0)
	snap, err := s.List(context.Background())
	if err != nil || len(snap.Bad) != 1 || snap.Bad[0].Rule != "over size cap" {
		t.Fatalf("snapshot %+v, %v", snap, err)
	}
	if s.blobReads.Load() != 0 || s.blobBytes.Load() != 0 {
		t.Fatalf("read %d blobs, %d bytes", s.blobReads.Load(), s.blobBytes.Load())
	}
}
