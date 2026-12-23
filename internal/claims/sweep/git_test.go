// SPDX-License-Identifier: Apache-2.0

package sweep

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/store"
)

func isolate(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range scrubbedGitEnv {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "fx", "GIT_AUTHOR_EMAIL": "fx@localhost",
		"GIT_COMMITTER_NAME": "fx", "GIT_COMMITTER_EMAIL": "fx@localhost"} {
		t.Setenv(k, v)
	}
}

func g(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRemote(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return dir
}

func newClone(t *testing.T, remote string) string {
	t.Helper()
	dir := t.TempDir()
	g(t, dir, "", "init", "-q")
	g(t, dir, "", "remote", "add", "origin", remote)
	return dir
}

func refOID(t *testing.T, remote, ref string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", remote, "rev-parse", "--verify", "-q", ref).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// plant points ref in the bare remote at a commit holding one file.
func plant(t *testing.T, remote, ref, name string, data []byte) string {
	t.Helper()
	blob := g(t, remote, string(data), "hash-object", "-w", "--stdin")
	tree := g(t, remote, "100644 blob "+blob+"\t"+name+"\n", "mktree")
	oid := g(t, remote, "", "commit-tree", tree, "-m", "planted")
	g(t, remote, "", "update-ref", ref, oid)
	return oid
}

func newState(t *testing.T, remote string) StateStore {
	t.Helper()
	s, err := NewGitState(newClone(t, remote), "origin", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStateRefRoundTrip(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	s := newState(t, remote)
	ctx := context.Background()
	if data, oid, err := s.Read(ctx); data != nil || oid != "" || err != nil {
		t.Fatalf("empty Read: %q %q %v", data, oid, err)
	}
	oid1, err := s.Write(ctx, []byte("one\n"), "")
	if err != nil || refOID(t, remote, StateRef) != oid1 {
		t.Fatalf("create: %q %v", oid1, err)
	}
	if files := g(t, remote, "", "ls-tree", "-r", "--name-only", oid1); files != "state.json" {
		t.Fatalf("tree: %q", files)
	}
	if who := g(t, remote, "", "log", "-1", "--format=%an <%ae> %cn <%ce>", oid1); who != "throcken <throcken@localhost> throcken <throcken@localhost>" {
		t.Fatalf("identity: %q", who)
	}
	oid2, err := s.Write(ctx, []byte("two\n"), oid1)
	if err != nil || oid2 == oid1 || refOID(t, remote, StateRef) != oid2 {
		t.Fatalf("advance: %q %v", oid2, err)
	}
	if _, err := s.Write(ctx, []byte("three\n"), oid1); !errors.Is(err, ErrStateLost) || refOID(t, remote, StateRef) != oid2 {
		t.Fatalf("stale write: %v", err)
	}
	if _, err := s.Write(ctx, []byte("four\n"), ""); err == nil || refOID(t, remote, StateRef) != oid2 {
		t.Fatalf("create over an existing ref: %v", err)
	}
	if data, oid, err := s.Read(ctx); string(data) != "two\n" || oid != oid2 || err != nil {
		t.Fatalf("Read: %q %q %v", data, oid, err)
	}
}

func TestPushArgv(t *testing.T) {
	old, nw := oidFor("old"), oidFor("new")
	for _, expect := range []string{"", old} {
		args, err := pushArgv("origin", nw, expect)
		if err != nil {
			t.Fatal(err)
		}
		lease := "--force-with-lease=" + StateRef + ":" + expect
		for _, want := range []string{"--atomic", "--porcelain", "--no-verify", lease} {
			if !slices.Contains(args, want) {
				t.Errorf("%v lacks %s", args, want)
			}
		}
		if n := len(args); args[n-2] != "origin" || args[n-1] != nw+":"+StateRef {
			t.Errorf("tail: %v", args)
		}
		for _, a := range args {
			if strings.HasPrefix(a, "+") || strings.Contains(a, "--force=") || a == "--force" || a == "--mirror" || a == "--prune" || a == "--delete" ||
				(strings.Contains(a, "refs/") && !strings.Contains(a, StateRef)) {
				t.Errorf("forbidden %q in %v", a, args)
			}
		}
	}
	for _, remote := range []string{"-x", "--upload-pack=x", "", "a b"} {
		if _, err := pushArgv(remote, nw, ""); err == nil {
			t.Errorf("remote %q accepted", remote)
		}
		if _, err := NewGitState(t.TempDir(), remote, "", nil); err == nil {
			t.Errorf("NewGitState accepted %q", remote)
		}
	}
	if _, err := pushArgv("origin", "zz", ""); err == nil {
		t.Error("bad oid accepted")
	}
	if _, err := pushArgv("origin", nw, "zz"); err == nil {
		t.Error("bad lease accepted")
	}
}

func TestHostileStateRef(t *testing.T) {
	isolate(t)
	blobData := "not a commit"
	cases := map[string]func(t *testing.T, remote string) (oid string){
		"blob": func(t *testing.T, remote string) string {
			oid := g(t, remote, blobData, "hash-object", "-w", "--stdin")
			g(t, remote, "", "update-ref", StateRef, oid)
			return oid
		},
		"no state.json": func(t *testing.T, remote string) string { return plant(t, remote, StateRef, "other", []byte("x")) },
		"70000 bytes": func(t *testing.T, remote string) string {
			return plant(t, remote, StateRef, "state.json", bytes.Repeat([]byte("a"), 70000))
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			remote := newRemote(t)
			want := mk(t, remote)
			s := newState(t, remote)
			data, oid, err := s.Read(context.Background())
			if !errors.Is(err, ErrDamaged) || data != nil || oid != want {
				t.Fatalf("Read: %q %q %v", data, oid, err)
			}
			if _, err := s.Write(context.Background(), []byte("ok\n"), oid); err != nil {
				t.Fatalf("Write after damage: %v", err)
			}
		})
	}
	t.Run("invalid json", func(t *testing.T) {
		remote := newRemote(t)
		want := plant(t, remote, StateRef, "state.json", []byte("{nope"))
		data, oid, err := newState(t, remote).Read(context.Background())
		if err != nil || oid != want {
			t.Fatalf("Read: %v %q", err, oid)
		}
		if _, err := ParseState(data, t0); err == nil {
			t.Fatal("invalid state parsed")
		}
	})
}

// e2e is the G4 fixture: a bare remote with claims made through store.Create.
type e2e struct {
	remote string
	dir    string
	st     *store.Store
	gs     StateStore
	mirror *fake
	log    bytes.Buffer
	merged func(context.Context, time.Time) ([]Merged, error)
	exp    store.Claim
	grace  store.Claim
	live   store.Claim
}

func newE2E(t *testing.T) *e2e {
	t.Helper()
	isolate(t)
	e := &e2e{remote: newRemote(t), mirror: &fake{}}
	now := func() time.Time { return t0 }
	writer, err := store.New(store.Options{RepoDir: newClone(t, e.remote), Remote: "origin", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	mkClaim := func(id string, expires time.Time) store.Claim {
		c := mk(id, expires.Add(-2*time.Hour), expires)
		c.Record.Paths = []string{}
		got, err := writer.Create(context.Background(), c.Record)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	e.exp = mkClaim("EXP-1", t0.Add(-time.Hour))
	e.grace = mkClaim("GRACE-1", t0.Add(-5*time.Minute))
	e.live = mkClaim("LIVE-1", t0.Add(time.Hour))
	plant(t, e.remote, "refs/throcken/claims/ticket-9", "lease.json", []byte("{}"))
	plant(t, e.remote, "refs/throcken/other/x", "x", []byte("x"))
	e.dir = newClone(t, e.remote)
	if e.st, err = store.New(store.Options{RepoDir: e.dir, Remote: "origin", Now: now}); err != nil {
		t.Fatal(err)
	}
	if e.gs, err = NewGitState(e.dir, "origin", "", nil); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *e2e) run(t *testing.T) Result {
	t.Helper()
	res, err := Run(context.Background(), Deps{Claims: e.st, Mirror: e.mirror, State: e.gs, Now: func() time.Time { return t0 }, Log: &e.log, Merged: e.merged}, false)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (e *e2e) count(prefix string) int {
	n := 0
	for _, c := range e.mirror.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func TestEndToEndLocal(t *testing.T) {
	e := newE2E(t)
	sentinels := map[string]string{}
	for _, ref := range []string{"refs/throcken/claims/ticket-9", "refs/throcken/other/x", e.grace.Ref, e.live.Ref} {
		sentinels[ref] = refOID(t, e.remote, ref)
	}
	if res := e.run(t); res.Expired != 1 || !res.StateWritten {
		t.Fatalf("first run %+v", res)
	}
	if refOID(t, e.remote, e.exp.Ref) != "" {
		t.Fatal("the expired claim ref is still there")
	}
	items, err := e.st.ReadLog(context.Background(), 10)
	if err != nil || len(items) != 1 || items[0].Entry.Reason != claims.ReasonExpired || items[0].Entry.Key != e.exp.Key || items[0].Entry.Oid != e.exp.OID {
		t.Fatalf("log %+v %v", items, err)
	}
	for ref, oid := range sentinels {
		if refOID(t, e.remote, ref) != oid {
			t.Errorf("%s moved", ref)
		}
	}
	data, _, err := e.gs.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st, err := ParseState(data, t0)
	if err != nil || len(st.OIDs) != 2 || st.OIDs[e.grace.Key] != e.grace.OID || st.OIDs[e.live.Key] != e.live.OID {
		t.Fatalf("state %+v %v", st, err)
	}

	e.run(t) // nothing changes
	if items, _ := e.st.ReadLog(context.Background(), 10); len(items) != 1 || e.count("clear:") != 1 {
		t.Fatalf("second run changed things: %d log entries, %d clears", len(items), e.count("clear:"))
	}

	g(t, e.remote, "", "update-ref", "-d", e.live.Ref)
	if res := e.run(t); res.Vanished != 1 {
		t.Fatalf("third run %+v", res)
	}
	if got := e.count("vanished:"); got != 1 || e.mirror.calls[slices.IndexFunc(e.mirror.calls, func(c string) bool { return strings.HasPrefix(c, "vanished:") })] != "vanished:"+e.live.Key+":"+e.live.OID {
		t.Fatalf("vanished calls %v", e.mirror.calls)
	}
	e.run(t)
	if e.count("vanished:") != 1 {
		t.Fatal("the notice repeated")
	}
}

func TestNothingElseWritten(t *testing.T) {
	e := newE2E(t)
	e.run(t)
	for _, ref := range strings.Fields(g(t, e.remote, "", "for-each-ref", "--format=%(refname)")) {
		if !strings.HasPrefix(ref, "refs/throcken/claims/") && ref != "refs/throcken/claim-log" && ref != StateRef && ref != "refs/throcken/other/x" {
			t.Errorf("unexpected ref %s", ref)
		}
	}
	if got := g(t, e.dir, "", "for-each-ref", "refs/throcken/claims/"); got != "" {
		t.Errorf("the local clone has claim refs: %s", got)
	}
}

// G6: a merged PR naming the live claim releases it with reason merged and the
// holder in the log; a second run changes nothing.
func TestEndToEndMergeRelease(t *testing.T) {
	e := newE2E(t)
	var since []time.Time
	e.merged = func(_ context.Context, s time.Time) ([]Merged, error) {
		since = append(since, s)
		return []Merged{pr(5, e.live, t0.Add(-time.Minute))}, nil
	}
	res := e.run(t)
	if res.Released != 1 || refOID(t, e.remote, e.live.Ref) != "" {
		t.Fatalf("first run %+v, live ref %q", res, refOID(t, e.remote, e.live.Ref))
	}
	items, err := e.st.ReadLog(context.Background(), 10)
	var merged []store.LogItem
	for _, it := range items {
		if it.Entry.Reason == claims.ReasonMerged {
			merged = append(merged, it)
		}
	}
	if err != nil || len(merged) != 1 || merged[0].Entry.Key != e.live.Key || merged[0].Entry.Holder != e.live.Record.Holder || merged[0].Entry.Oid != e.live.OID {
		t.Fatalf("log %+v %v", items, err)
	}
	if e.count("clear:"+e.live.Key+":merged") != 1 {
		t.Fatalf("mirror calls %v", e.mirror.calls)
	}
	n := len(items)
	if res := e.run(t); res.Released != 0 {
		t.Fatalf("second run %+v", res)
	}
	if items, _ := e.st.ReadLog(context.Background(), 10); len(items) != n {
		t.Fatalf("second run wrote log entries: %d, was %d", len(items), n)
	}
	if len(since) != 2 || !since[0].Equal(t0.Add(-Lookback)) || !since[1].Equal(t0.Add(-time.Hour)) {
		t.Fatalf("since %v", since)
	}
}

// The state commit is dated by the run's clock, not the wall clock.
func TestStateCommitUsesInjectedClock(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	s := newState(t, remote)
	past := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	f := &fake{}
	d := f.deps(&bytes.Buffer{})
	d.State, d.Now = s, func() time.Time { return past }
	if _, err := Run(context.Background(), d, false); err != nil {
		t.Fatal(err)
	}
	if got := g(t, remote, "", "log", "-1", "--format=%aI %cI", StateRef); got != "2001-02-03T04:05:06Z 2001-02-03T04:05:06Z" {
		t.Fatalf("commit dates %q", got)
	}
}
