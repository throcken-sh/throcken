// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

func TestPreflightTakeover(t *testing.T) {
	r := recFor("a", "alice", t0)
	c := fakeClaim(r)
	exp := r.EffectiveExpiry()
	other := recFor("b", "bob", exp)
	invalid := recFor("a", "bob", exp)
	invalid.Lead = ""
	for _, tt := range []struct {
		name string
		rec  claims.Record
		now  time.Time
		want error
	}{
		{"live", recFor("a", "bob", t0), t0, ErrNotTakeable},
		{"at expires_at", recFor("a", "bob", exp), exp, ErrNotTakeable},
		{"one second short of grace", recFor("a", "bob", exp), exp.Add(claims.Grace - time.Second), ErrNotTakeable},
		{"at grace", recFor("a", "bob", exp), exp.Add(claims.Grace), nil},
	} {
		if err := preflightTakeover(c, tt.rec, tt.now); !errors.Is(err, tt.want) || (tt.want == nil && err != nil) {
			t.Errorf("%s: %v, want %v", tt.name, err, tt.want)
		}
	}
	late := exp.Add(claims.Grace)
	if preflightTakeover(c, other, late) == nil {
		t.Error("a record for another key must be refused")
	}
	var re *claims.RecordError
	if err := preflightTakeover(c, invalid, late); !errors.As(err, &re) {
		t.Errorf("invalid record: %v", err)
	}
	hive := c
	hive.Key = "ticket-124"
	if err := preflightTakeover(hive, other, late); !errors.Is(err, ErrHiveKey) {
		t.Errorf("hive key: %v", err)
	}
	s, _ := New(Options{RepoDir: t.TempDir(), Remote: "origin", GitBinary: "/nonexistent/git", Now: func() time.Time { return t0 }})
	if _, err := s.Takeover(context.Background(), c, recFor("a", "bob", t0)); !errors.Is(err, ErrNotTakeable) {
		t.Errorf("takeover of a live claim reached git: %v", err)
	}
}

// G4
func TestTakeover(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	ctx := context.Background()
	old := recFor("x", "alice", t0)
	prev, err := newStore(t, remote, t0).Create(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	late := old.EffectiveExpiry().Add(claims.Grace)
	early := newStore(t, remote, late.Add(-time.Second))
	if _, err := early.List(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := early.Takeover(ctx, prev, recFor("x", "bob", late)); !errors.Is(err, ErrNotTakeable) {
		t.Fatalf("takeover in grace: %v", err)
	}
	if refOID(t, remote, prev.Ref) != prev.OID || refOID(t, remote, LogRef) != "" {
		t.Fatal("a refused takeover changed the remote")
	}
	logins := []string{"bob", "carol"}
	var wg sync.WaitGroup
	got := make([]Claim, 2)
	errs := make([]error, 2)
	start := make(chan struct{})
	for i, login := range logins {
		s := newStore(t, remote, late)
		if _, err := s.List(ctx); err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got[i], errs[i] = s.Takeover(ctx, prev, recFor("x", login, late))
		}()
	}
	close(start)
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("want exactly one winner: %v, %v", errs[0], errs[1])
	}
	win := 0
	if errs[1] == nil {
		win = 1
	}
	if !errors.Is(errs[1-win], ErrLost) {
		t.Fatalf("loser: %v", errs[1-win])
	}
	w := got[win]
	if refOID(t, remote, prev.Ref) != w.OID || g(t, remote, "", "rev-parse", w.OID+"^") != prev.OID {
		t.Fatal("the claim is not a child of the old claim")
	}
	blob := g(t, remote, "", "show", w.OID+":"+claimFile)
	if rec, err := claims.ParseRecord([]byte(blob+"\n"), "bl-x"); err != nil || rec.Holder != logins[win] {
		t.Fatalf("stored record %+v, %v", rec, err)
	}
	if n := g(t, remote, "", "rev-list", "--count", LogRef); n != "1" {
		t.Fatalf("log has %s commits, want 1", n)
	}
	entry, err := claims.ParseLogEntry([]byte(g(t, remote, "", "show", LogRef+":"+logFile) + "\n"))
	if err != nil || entry.Reason != claims.ReasonTakenOver || entry.Holder != "alice" || entry.Oid != prev.OID || entry.Key != "bl-x" {
		t.Fatalf("log entry %+v, %v", entry, err)
	}
}
