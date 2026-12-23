// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// raceOnce starts n stores, one per repo in repos, on one barrier, all creating
// the same task. It returns the winner's oid and holder after checking that
// exactly one create won and every loser was told the winner.
func raceOnce(t *testing.T, stores []*Store, task string) (oid, holder string) {
	t.Helper()
	ctx := context.Background()
	var wg sync.WaitGroup
	start := make(chan struct{})
	res := make([]Claim, len(stores))
	errs := make([]error, len(stores))
	for i, s := range stores {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res[i], errs[i] = s.Create(ctx, recFor(task, fmt.Sprintf("user-%02d", i), t0))
		}()
	}
	close(start)
	wg.Wait()
	win := -1
	for i, err := range errs {
		if err == nil {
			if win >= 0 {
				t.Fatalf("two winners: %d and %d", win, i)
			}
			win = i
		}
	}
	if win < 0 {
		t.Fatalf("no winner: %v", errs)
	}
	for i, err := range errs {
		var he *HeldError
		if i != win && (!errors.As(err, &he) || he.Held == nil || he.Held.OID != res[win].OID ||
			he.Held.Record.Holder != fmt.Sprintf("user-%02d", win)) {
			t.Fatalf("loser %d: %v", i, err)
		}
	}
	return res[win].OID, fmt.Sprintf("user-%02d", win)
}

func TestRaceLocal(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	stores := make([]*Store, 50)
	for i := range stores {
		stores[i] = newStore(t, remote, t0)
	}
	for _, task := range []string{"race-a", "race-b", "race-c"} {
		oid, _ := raceOnce(t, stores, task)
		if got := refOID(t, remote, "refs/throcken/claims/bl-"+task); got != oid {
			t.Fatalf("%s: remote %s, winner %s", task, got, oid)
		}
	}
}

// TestRaceAgainstRemote runs the same race against a throwaway repository the
// Head Keeper names. It is skipped unless THROCKEN_CLAIMS_RACE_REMOTE is set, and
// no dispatched run sets it.
func TestRaceAgainstRemote(t *testing.T) {
	url := os.Getenv("THROCKEN_CLAIMS_RACE_REMOTE")
	if url == "" {
		t.Skip("THROCKEN_CLAIMS_RACE_REMOTE is not set")
	}
	isolate(t)
	stores := make([]*Store, 50)
	for i := range stores {
		s, err := New(Options{RepoDir: newClone(t, url), Remote: "origin", Now: func() time.Time { return t0 }})
		if err != nil {
			t.Fatal(err)
		}
		stores[i] = s
	}
	task := fmt.Sprintf("race-%d", time.Now().UnixNano())
	oid, holder := raceOnce(t, stores, task)
	t.Logf("one winner in 50: %s holds %s", holder, oid)
	key := "bl-" + task
	snap, err := stores[0].List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range snap.Claims {
		if c.Key == key {
			if err := stores[0].Release(context.Background(), c, c.Record.Holder, "released"); err != nil {
				t.Fatal(err)
			}
		}
	}
}
