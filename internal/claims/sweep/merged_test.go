// SPDX-License-Identifier: Apache-2.0

package sweep

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/store"
)

// M1: the trailer and Closes parse.
func TestTaskOf(t *testing.T) {
	long := strings.Repeat("x", 5000) + "\nThrocken-Task: bl-late-1\n"
	for _, c := range []struct{ name, body, want string }{
		{"typed key", "text\n\nThrocken-Task: bl-back-260\n", "bl-back-260"},
		{"backlog id", "Throcken-Task: BACK-260", "bl-back-260"},
		{"last trailer wins", "Throcken-Task: bl-a-1\nThrocken-Task: bl-b-2\n", "bl-b-2"},
		{"crlf trailer", "text\r\n\r\nThrocken-Task: bl-back-260\r\nmore\r\n", "bl-back-260"},
		{"crlf last line", "Throcken-Task: bl-a-1\r\nThrocken-Task: bl-b-2\r", "bl-b-2"},
		{"closes", "Closes #123", "gh-123"},
		{"closes lower case", "all done, closes #123.", "gh-123"},
		{"first closes wins", "Closes #5 and closes #6", "gh-5"},
		{"trailer beats closes", "Closes #5\nThrocken-Task: bl-a-1", "bl-a-1"},
		{"bad trailer falls to closes", "Throcken-Task: 123\nCloses #7", "gh-7"},
		{"zero", "Closes #0", ""},
		{"negative", "Closes #-1", ""},
		{"trailing letters", "Closes #123abc", ""},
		{"too many digits", "Closes #12345678901", ""},
		{"hive trailer", "Throcken-Task: T-9", "ticket-9"},
		{"mid-line trailer", "see Throcken-Task: bl-a-1 here", ""},
		{"past the 4096 cut", long[:4096], ""},
		{"empty", "", ""},
	} {
		if got := TaskOf(c.body); got != c.want {
			t.Errorf("%s: TaskOf = %q, want %q", c.name, got, c.want)
		}
	}
	if got := TaskOf(long); got != "bl-late-1" {
		t.Errorf("uncut body: %q", got)
	}
}

// pr is a merged PR naming c, by its holder, from the branch it records.
func pr(n int, c store.Claim, at time.Time) Merged {
	return Merged{Number: n, Author: c.Record.Holder, Branch: c.Record.Branch, MergedAt: at, Task: c.Key}
}

// planned is the keys a plan releases.
func planned(in Input) (keys []string, reports []Report) {
	act := Plan(in)
	for _, r := range act.Release {
		keys = append(keys, r.Claim.Key)
	}
	return keys, act.Reports
}

func countKind(rs []Report, kind string) (n int) {
	for _, r := range rs {
		if r.Kind == kind {
			n += r.N
		}
	}
	return n
}

// H1: only the holder's own PR (any letter case) releases, and a two-PR key is
// not blocked by an earlier PR by someone else (the check runs before the
// duplicate slot).
func TestReleaseNeedsHolderAuthor(t *testing.T) {
	c := mk("AUTH-1", t0.Add(-3*time.Hour), t0.Add(time.Hour))
	at := t0.Add(-time.Hour)
	mine, other := pr(1, c, at), pr(2, c, at.Add(time.Minute))
	mine.Author = "PLANTED-Holder"
	other.Author = "someone-else"
	earlierOther := other
	earlierOther.MergedAt = at.Add(-time.Minute)
	for _, row := range []struct {
		name      string
		merged    []Merged
		release   bool
		notHolder int
	}{
		{"holder in another case", []Merged{mine}, true, 0},
		{"anyone else", []Merged{other}, false, 1},
		{"earlier stranger then holder", []Merged{earlierOther, mine}, true, 1},
	} {
		keys, reps := planned(Input{Now: t0, Claims: []store.Claim{c}, Merged: row.merged})
		if got := len(keys) == 1; got != row.release || countKind(reps, "pr-not-holder") != row.notHolder {
			t.Errorf("%s: released %v reports %v, want release %v and %d pr-not-holder", row.name, keys, reps, row.release, row.notHolder)
		}
	}
}

// H2: only the PR from the branch the claim records releases; a claim with no
// recorded branch is never released on merge; an earlier PR from another branch
// does not block the later right one.
func TestReleaseNeedsClaimBranch(t *testing.T) {
	c := mk("PHASE-1", t0.Add(-3*time.Hour), t0.Add(time.Hour))
	c.Record.Branch = "t-2"
	at := t0.Add(-time.Hour)
	one, two := pr(1, c, at.Add(-time.Minute)), pr(2, c, at)
	one.Branch, two.Branch = "t-1", "t-2"
	bare := c
	bare.Record.Branch = ""
	for _, row := range []struct {
		name    string
		claim   store.Claim
		merged  []Merged
		release bool
	}{
		{"earlier phase branch", c, []Merged{one}, false},
		{"claim's branch", c, []Merged{two}, true},
		{"earlier phase then claim's", c, []Merged{one, two}, true},
		{"no recorded branch", bare, []Merged{pr(3, bare, at)}, false},
		{"no recorded branch, PR with none", bare, []Merged{{Number: 4, Author: bare.Record.Holder, MergedAt: at, Task: bare.Key}}, false},
	} {
		keys, _ := planned(Input{Now: t0, Claims: []store.Claim{row.claim}, Merged: row.merged})
		if got := len(keys) == 1; got != row.release {
			t.Errorf("%s: released %v, want %v", row.name, keys, row.release)
		}
	}
}

// H3: a PR whose body names a key held by someone else releases nothing,
// whatever it says, and is reported.
func TestEditedBodyReleasesNothing(t *testing.T) {
	c := mk("VICTIM-1", t0.Add(-3*time.Hour), t0.Add(time.Hour))
	m := pr(1, c, t0.Add(-time.Hour))
	m.Author = "attacker"
	keys, reps := planned(Input{Now: t0, Claims: []store.Claim{c}, Merged: []Merged{m}})
	if len(keys) != 0 || countKind(reps, "pr-not-holder") != 1 {
		t.Errorf("released %v reports %v", keys, reps)
	}
}

// M2: what a merged PR releases.
func TestPlanReleaseOnMerge(t *testing.T) {
	held := mk("HELD-1", t0.Add(-3*time.Hour), t0.Add(time.Hour))
	late := mk("LATE-1", t0.Add(-time.Minute), t0.Add(time.Hour)) // claimed after the merge below
	logged := mk("LOGGED-1", t0.Add(-3*time.Hour), t0.Add(time.Hour))
	older := mk("OLDER-1", t0.Add(-3*time.Hour), t0.Add(time.Hour))
	gone := mk("GONE-1", t0.Add(-6*time.Hour), t0.Add(-4*time.Hour)) // expired by this plan
	hive := mk("HIVE-1", t0.Add(-3*time.Hour), t0.Add(time.Hour))
	hive.Key = "ticket-9"
	mergedAt := t0.Add(-time.Hour)
	entry := func(c store.Claim, at time.Time) store.LogItem {
		return store.LogItem{OID: oidFor("log" + c.Key), Entry: claims.LogEntry{V: 1, Key: c.Key, Holder: "x", Reason: "released", At: at}}
	}
	in := Input{Now: t0, Claims: []store.Claim{held, late, logged, older, gone, hive},
		Log: []store.LogItem{entry(logged, mergedAt), entry(older, mergedAt.Add(-time.Second))},
		Merged: []Merged{
			pr(1, held, mergedAt),
			pr(2, late, mergedAt),
			pr(3, logged, mergedAt),
			pr(4, older, mergedAt),
			pr(5, gone, mergedAt),
			{Number: 6, Author: "planted-holder", MergedAt: mergedAt, Task: "ticket-9"},
			{Number: 7, Author: "planted-holder", MergedAt: mergedAt, Task: "bl-unknown-1"},
			{Number: 8, Author: "planted-holder", MergedAt: mergedAt},
		}}
	act := Plan(in)
	var got []string
	for _, r := range act.Release {
		if r.Reason != claims.ReasonMerged {
			t.Errorf("reason %q", r.Reason)
		}
		got = append(got, r.Claim.Key)
	}
	if want := []string{held.Key, older.Key}; !slices.Equal(got, want) {
		t.Fatalf("Release = %v, want %v", got, want)
	}
	if k := keysOf(act.Expire); !slices.Equal(k, []string{gone.Key}) {
		t.Fatalf("Expire = %v", k)
	}
	// A released claim is neither rendered nor remembered.
	if slices.Contains(act.Render, held.Key) || act.Next.OIDs[held.Key] != "" || !slices.Contains(act.Render, late.Key) {
		t.Fatalf("Render %v Next %v", act.Render, act.Next.OIDs)
	}
}

// M3: the lookback window.
func TestSince(t *testing.T) {
	for _, c := range []struct {
		name string
		at   time.Time
		ok   bool
		want time.Time
	}{
		{"usable state", t0.Add(-3 * time.Hour), true, t0.Add(-4 * time.Hour)},
		{"older than the lookback", t0.Add(-30 * time.Hour), true, t0.Add(-Lookback)},
		{"damaged or missing", t0.Add(-3 * time.Hour), false, t0.Add(-Lookback)},
	} {
		if got := Since(t0, State{At: c.at}, c.ok); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRunMergedLookback(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		f, _, live := scenario()
		if damaged {
			f.state = []byte("{nope")
		}
		var since []time.Time
		d := f.deps(&bytes.Buffer{})
		d.Merged = func(_ context.Context, s time.Time) ([]Merged, error) {
			since = append(since, s)
			return []Merged{pr(3, live, t0.Add(-30*time.Minute))}, nil
		}
		res, err := Run(context.Background(), d, false)
		want := t0.Add(-2 * time.Hour)
		if damaged {
			want = t0.Add(-Lookback)
		}
		if err != nil || len(since) != 1 || !since[0].Equal(want) || res.Released != 1 {
			t.Fatalf("damaged %v: since %v res %+v err %v", damaged, since, res, err)
		}
		if !slices.Contains(f.calls, "release:"+live.Key+":merged") || !slices.Contains(f.calls, "clear:"+live.Key+":merged") || !slices.Contains(f.calls, "readlog") {
			t.Fatalf("calls %v", f.calls)
		}
	}
}

// A failed lister or a failed log read releases nothing and warns.
func TestRunMergedFailures(t *testing.T) {
	f, _, live := scenario()
	d := f.deps(&bytes.Buffer{})
	d.Merged = func(context.Context, time.Time) ([]Merged, error) { return nil, fmt.Errorf("down") }
	res, err := Run(context.Background(), d, false)
	if err != nil || res.Released != 0 || len(res.Warnings) != 1 || !res.StateWritten {
		t.Fatalf("%+v %v", res, err)
	}
	if slices.Contains(f.calls, "release:"+live.Key+":merged") {
		t.Fatalf("released: %v", f.calls)
	}
}

// M4c: a truncated list is still used, and the run warns about it once.
func TestRunMergedTruncated(t *testing.T) {
	f, _, live := scenario()
	d := f.deps(&bytes.Buffer{})
	d.Merged = func(context.Context, time.Time) ([]Merged, error) {
		return []Merged{pr(3, live, t0.Add(-30*time.Minute))}, ErrTruncated
	}
	res, err := Run(context.Background(), d, false)
	if err != nil || res.Released != 1 || !slices.Equal(res.Warnings, []string{"merged pull request list truncated"}) {
		t.Fatalf("%+v %v", res, err)
	}
	if !slices.Contains(f.calls, "release:"+live.Key+":merged") {
		t.Fatalf("not released: %v", f.calls)
	}
}

// T1: the reports hold rule names, keys and counts, never a login, and change
// nothing.
func TestReports(t *testing.T) {
	var cl []store.Claim
	for i := 1; i <= 6; i++ {
		cl = append(cl, mk(fmt.Sprintf("CAP-%d", i), t0.Add(-time.Hour), t0.Add(time.Hour)))
	}
	long := mk("LONG-1", t0.Add(-time.Hour), t0.Add(30*time.Hour))
	skew := mk("SKEW-1", t0.Add(time.Hour), t0.Add(2*time.Hour))
	cl = append(cl, long, skew)
	in := Input{Now: t0, Claims: cl, Bad: []store.Bad{{Key: "bl-bad-1", OID: oidFor("bad"), Rule: "claim.json"}}}
	got := map[string]int{}
	for _, r := range Plan(in).Reports {
		got[r.Kind+" "+r.Key] += r.N
		if strings.Contains(r.Kind+r.Key, "planted-holder") {
			t.Errorf("report names the holder: %+v", r)
		}
	}
	want := map[string]int{"over-cap ": 8, "over-long " + long.Key: 1, "skewed " + skew.Key: 1, "bad-ref:claim.json bl-bad-1": 1}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("reports %v, want %v", got, want)
	}

	// pr-not-holder: another login reports, the same login in another case does not.
	for author, n := range map[string]int{"someone-else": 1, "PLANTED-Holder": 0} {
		in := Input{Now: t0, Claims: cl[:1], Merged: []Merged{{Number: 1, Author: author, MergedAt: t0.Add(-time.Hour), Task: cl[0].Key}}}
		count := 0
		for _, r := range Plan(in).Reports {
			if r.Kind == "pr-not-holder" {
				count += r.N
			}
		}
		if count != n {
			t.Errorf("author %q: %d pr-not-holder reports, want %d", author, count, n)
		}
	}

	// Through Run: lines in the log and the result, no mirror or store call beyond a plain run.
	f := &fake{snap: store.Snapshot{Claims: cl, Bad: in.Bad}}
	var log bytes.Buffer
	res, err := Run(context.Background(), f.deps(&log), false)
	if err != nil || len(res.Reports) != 4 || !strings.Contains(log.String(), "report over-cap - 8\n") {
		t.Fatalf("%+v %v log %q", res, err, log.String())
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "release") || strings.HasPrefix(c, "clear") || strings.HasPrefix(c, "vanished") {
			t.Fatalf("a report acted: %v", f.calls)
		}
	}
	for _, secret := range []string{"planted-holder", "secret/path"} {
		if strings.Contains(log.String(), secret) {
			t.Fatalf("log carries %q", secret)
		}
	}
}
