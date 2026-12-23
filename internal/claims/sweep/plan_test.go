// SPDX-License-Identifier: Apache-2.0

package sweep

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/store"
)

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func oidFor(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// mk is a store claim for task id, renewed at renewed and expiring at expires.
func mk(id string, renewed, expires time.Time) store.Claim {
	key, _ := claims.KeyFor(claims.SourceBacklog, id)
	ref, _ := claims.RefName(key)
	rec := claims.Record{V: 1, Key: key, Source: claims.SourceBacklog, Task: id, Title: "t", Holder: "planted-holder", Branch: "br-" + id,
		Lead: "lead", Workers: []string{}, Paths: []string{"secret/path"}, ClaimedAt: renewed, RenewedAt: renewed, ExpiresAt: expires}
	return store.Claim{Key: key, Ref: ref, OID: oidFor(key), Record: rec}
}

func keysOf(cs []store.Claim) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Key)
	}
	return out
}

func TestPlanExpiryTable(t *testing.T) {
	g := claims.Grace
	live := mk("LIVE-1", t0.Add(-time.Hour), t0.Add(time.Hour))
	skew := mk("SKEW-1", t0.Add(time.Hour), t0.Add(3*time.Hour))
	atExp := mk("AT-1", t0.Add(-2*time.Hour), t0)
	inGrace := mk("GRACE-1", t0.Add(-2*time.Hour), t0.Add(-g+time.Second))
	past := mk("PAST-1", t0.Add(-3*time.Hour), t0.Add(-g))
	capped := mk("CAP-1", t0.Add(-25*time.Hour), t0.Add(5*time.Hour)) // 30h lease, capped to 24h
	hive := mk("HIVE-1", t0.Add(-3*time.Hour), t0.Add(-2*time.Hour))
	hive.Key = "ticket-9"
	in := Input{Now: t0, Claims: []store.Claim{live, skew, atExp, inGrace, past, capped, hive},
		Bad: []store.Bad{{Key: "bl-bad-1", OID: oidFor("bad"), Rule: "claim.json"}}}
	got := keysOf(Plan(in).Expire)
	if want := []string{capped.Key, past.Key}; !slices.Equal(got, want) {
		t.Fatalf("Expire = %v, want %v", got, want)
	}
	if !skew.Record.Skewed(t0) || skew.Record.CanTakeOver(t0) {
		t.Fatal("fixture: the skewed claim must be skewed and live")
	}

	var many []store.Claim
	for i := 13; i >= 0; i-- {
		many = append(many, mk(fmt.Sprintf("X-%02d", i), t0.Add(-5*time.Hour), t0.Add(-3*time.Hour)))
	}
	act := Plan(Input{Now: t0, Claims: many})
	var want []string
	for i := 0; i < MaxExpirePerRun; i++ {
		want = append(want, fmt.Sprintf("bl-x-%02d", i))
	}
	if got := keysOf(act.Expire); !slices.Equal(got, want) {
		t.Fatalf("14 expired gave %v", got)
	}
	// The four left over are still rendered and remembered.
	if len(act.Render) != 4 || len(act.Next.OIDs) != 4 {
		t.Fatalf("leftover render %v next %v", act.Render, act.Next.OIDs)
	}
}

func TestPlanVanishedTable(t *testing.T) {
	st := State{At: t0.Add(-time.Hour), OIDs: map[string]string{
		"bl-gone-1": oidFor("g1"), "bl-logged-1": oidFor("l1"), "bl-old-1": oidFor("o1"),
		"bl-moved-1": oidFor("m-old"), "bl-exp-1": oidFor("bl-exp-1"),
	}}
	moved := mk("MOVED-1", t0.Add(-time.Hour), t0.Add(time.Hour))
	fresh := mk("FRESH-1", t0.Add(-time.Hour), t0.Add(time.Hour))
	exp := mk("EXP-1", t0.Add(-5*time.Hour), t0.Add(-3*time.Hour))
	logAt := func(key string, at time.Time) store.LogItem {
		return store.LogItem{Entry: claims.LogEntry{V: 1, Key: key, Holder: "h", Reason: "released", At: at}}
	}
	in := Input{Now: t0, State: st, StateOK: true, Claims: []store.Claim{moved, fresh, exp},
		Log: []store.LogItem{logAt("bl-logged-1", st.At), logAt("bl-old-1", st.At.Add(-time.Second))}}
	act := Plan(in)
	var got []string
	for _, v := range act.Vanished {
		got = append(got, v.Key+" "+v.LastOID)
	}
	want := []string{"bl-gone-1 " + oidFor("g1"), "bl-old-1 " + oidFor("o1")}
	if !slices.Equal(got, want) {
		t.Fatalf("Vanished = %v, want %v", got, want)
	}
	if got := keysOf(act.Expire); !slices.Equal(got, []string{exp.Key}) {
		t.Fatalf("Expire = %v", got)
	}
	if _, ok := act.Next.OIDs[exp.Key]; ok {
		t.Fatal("an expired key is in Next")
	}
	if _, ok := act.Next.OIDs[fresh.Key]; !ok {
		t.Fatal("a new key is missing from Next")
	}

	in.StateOK = false
	if v := Plan(in).Vanished; len(v) != 0 {
		t.Fatalf("damaged state announced %v", v)
	}

	big := State{At: st.At, OIDs: map[string]string{}}
	for i := 0; i < 60; i++ {
		big.OIDs[fmt.Sprintf("bl-v-%02d", i)] = oidFor(fmt.Sprint(i))
	}
	v := Plan(Input{Now: t0, State: big, StateOK: true}).Vanished
	if len(v) != MaxVanished || v[0].Key != "bl-v-00" || v[MaxVanished-1].Key != "bl-v-49" {
		t.Fatalf("cap: %d vanished", len(v))
	}
}

func TestPlanNextState(t *testing.T) {
	a := mk("A-1", t0.Add(-time.Hour), t0.Add(time.Hour))
	gone := mk("B-1", t0.Add(-5*time.Hour), t0.Add(-3*time.Hour))
	hive := claims.Claim{Key: "ticket-7", Holder: "x", Hive: true}
	act := Plan(Input{Now: t0.Add(500 * time.Millisecond), Claims: []store.Claim{a, gone}, Hive: []claims.Claim{hive}})
	if !act.Next.At.Equal(t0) || len(act.Next.OIDs) != 1 || act.Next.OIDs[a.Key] != a.OID {
		t.Fatalf("Next = %+v", act.Next)
	}
	var many []store.Claim
	for i := 0; i < MaxStateOIDs+5; i++ {
		many = append(many, mk(fmt.Sprintf("N-%04d", i), t0.Add(-time.Hour), t0.Add(time.Hour)))
	}
	if n := len(Plan(Input{Now: t0, Claims: many}).Next.OIDs); n != MaxStateOIDs {
		t.Fatalf("cap: %d", n)
	}
}

func TestPlanRenderSet(t *testing.T) {
	a := mk("A-1", t0.Add(-time.Hour), t0.Add(time.Hour))
	inGrace := mk("G-1", t0.Add(-2*time.Hour), t0.Add(-time.Minute))
	gone := mk("E-1", t0.Add(-5*time.Hour), t0.Add(-3*time.Hour))
	hive := claims.Claim{Key: "ticket-7", Holder: "x", Hive: true}
	act := Plan(Input{Now: t0, Claims: []store.Claim{gone, inGrace, a}, Hive: []claims.Claim{hive}})
	if want := []string{a.Key, inGrace.Key, "ticket-7"}; !slices.Equal(act.Render, want) {
		t.Fatalf("Render = %v, want %v", act.Render, want)
	}
}
