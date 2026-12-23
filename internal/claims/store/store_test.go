// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

var t0 = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

// isolate skips without git and keeps every child away from the user's config.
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

// g runs git in dir and returns trimmed stdout.
func g(t *testing.T, dir string, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// gTry is g that reports failure instead of failing the test.
func gTry(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func newRemote(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return dir
}

// newClone is a writer repository whose origin is remote.
func newClone(t *testing.T, remote string) string {
	t.Helper()
	dir := t.TempDir()
	g(t, dir, "", "init", "-q")
	g(t, dir, "", "remote", "add", "origin", remote)
	return dir
}

func newStore(t *testing.T, remote string, now time.Time) *Store {
	t.Helper()
	s, err := New(Options{RepoDir: newClone(t, remote), Remote: "origin", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// recFor is a valid backlog claim record for task, held by holder from at.
func recFor(task, holder string, at time.Time) claims.Record {
	key, _ := claims.KeyFor(claims.SourceBacklog, task)
	return claims.Record{V: 1, Key: key, Source: claims.SourceBacklog, Task: task, Title: "t",
		Holder: holder, Lead: "lead", Workers: []string{}, Paths: []string{},
		ClaimedAt: at, RenewedAt: at, ExpiresAt: at.Add(2 * time.Hour)}
}

func refOID(t *testing.T, remote, ref string) string {
	t.Helper()
	out, err := gTry(remote, "rev-parse", "--verify", "-q", ref)
	if err != nil {
		return ""
	}
	return out
}

func allRefs(t *testing.T, remote string) string {
	t.Helper()
	return g(t, remote, "", "for-each-ref", "--format=%(refname) %(objectname)")
}

// plant writes a commit with one file into the bare remote and points ref at it.
func plant(t *testing.T, remote, ref, name string, data []byte, parent string) string {
	t.Helper()
	blob := g(t, remote, string(data), "hash-object", "-w", "--stdin")
	tree := g(t, remote, "100644 blob "+blob+"\t"+name+"\n", "mktree")
	args := []string{"commit-tree", tree, "-m", "planted"}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	oid := g(t, remote, "", args...)
	g(t, remote, "", "update-ref", ref, oid)
	return oid
}

func TestNewOptions(t *testing.T) {
	for _, o := range []Options{{Remote: "origin"}, {RepoDir: "x"}, {RepoDir: "x", Remote: "-x"},
		{RepoDir: "x", Remote: "a b"}, {RepoDir: "x", Remote: ""}} {
		if _, err := New(o); err == nil {
			t.Errorf("%+v: want an error", o)
		}
	}
	s, err := New(Options{RepoDir: "x", Remote: "origin", GitBinary: "/nonexistent/git"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.List(context.Background()); err == nil {
		t.Fatal("New must not have started git, and List must")
	}
}

func fakeClaim(r claims.Record) Claim {
	ref, _ := claims.RefName(r.Key)
	return Claim{Key: r.Key, Ref: ref, OID: oidA, Record: r}
}

func TestPreflight(t *testing.T) {
	r := recFor("a", "alice", t0)
	c := fakeClaim(r)
	exp := r.EffectiveExpiry()
	for _, tt := range []struct {
		name       string
		as, reason string
		now        time.Time
		want       error
	}{
		{"other login", "bob", "released", t0, ErrNotHolder},
		{"same login other case", "ALICE", "released", t0, nil},
		{"merged by holder", "alice", "merged", t0, nil},
		{"backed-off by other", "bob", "backed-off", t0, ErrNotHolder},
		{"taken-over is not a release", "alice", "taken-over", t0, ErrReason},
		{"unknown reason", "alice", "gone", t0, ErrReason},
		{"expired on a live claim", "bob", "expired", t0, ErrNotTakeable},
		{"expired at expires_at", "bob", "expired", exp, ErrNotTakeable},
		{"expired one second short of grace", "bob", "expired", exp.Add(claims.Grace - time.Second), ErrNotTakeable},
		{"expired at grace", "bob", "expired", exp.Add(claims.Grace), nil},
	} {
		err := preflightRelease(c, tt.as, tt.reason, tt.now)
		if !errors.Is(err, tt.want) || (tt.want == nil && err != nil) {
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
		}
		if tt.want != nil && strings.Contains(err.Error(), "alice") {
			t.Errorf("%s: error carries a login: %v", tt.name, err)
		}
	}
	bad := c
	bad.Ref = "refs/throcken/claims/other"
	if preflightRelease(bad, "alice", "released", t0) == nil {
		t.Error("a Claim whose Ref is not its key's ref must be refused")
	}
}

// With a git binary that does not exist, each refusal is its typed error and
// not an exec error: the check ran before git did.
func TestRefusalsRunNoGit(t *testing.T) {
	s, _ := New(Options{RepoDir: t.TempDir(), Remote: "origin", GitBinary: "/nonexistent/git", Now: func() time.Time { return t0 }})
	ctx := context.Background()
	r := recFor("a", "alice", t0)
	hive := r
	hive.Key = "ticket-124"
	invalid := r
	invalid.Lead = ""
	var re *claims.RecordError
	if _, err := s.Create(ctx, hive); !errors.Is(err, ErrHiveKey) {
		t.Errorf("hive create: %v", err)
	}
	if _, err := s.Create(ctx, invalid); !errors.As(err, &re) {
		t.Errorf("invalid record: %v", err)
	}
	if err := s.Release(ctx, fakeClaim(r), "bob", "released"); !errors.Is(err, ErrNotHolder) {
		t.Errorf("release as other: %v", err)
	}
	if err := s.Release(ctx, fakeClaim(r), "alice", "taken-over"); !errors.Is(err, ErrReason) {
		t.Errorf("taken-over: %v", err)
	}
	if err := s.Release(ctx, fakeClaim(r), "alice", "expired"); !errors.Is(err, ErrNotTakeable) {
		t.Errorf("expired live: %v", err)
	}
}

func TestCreateTwice(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	a, b := newStore(t, remote, t0), newStore(t, remote, t0)
	ctx := context.Background()
	first, err := a.Create(ctx, recFor("x", "alice", t0))
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.Create(ctx, recFor("x", "bob", t0))
	var he *HeldError
	if !errors.As(err, &he) || !errors.Is(err, ErrExists) {
		t.Fatalf("second create: %v", err)
	}
	if he.Held == nil || he.Held.Record.Holder != "alice" || he.Held.OID != first.OID {
		t.Fatalf("held = %+v", he.Held)
	}
	if strings.Contains(err.Error(), "alice") {
		t.Fatalf("error text carries the holder: %v", err)
	}
	if got := refOID(t, remote, first.Ref); got != first.OID {
		t.Fatalf("remote oid %s, want the first holder's %s", got, first.OID)
	}
}

func TestRelease(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	s := newStore(t, remote, t0)
	ctx := context.Background()
	c, err := s.Create(ctx, recFor("x", "alice", t0))
	if err != nil {
		t.Fatal(err)
	}
	before := allRefs(t, remote)
	if err := s.Release(ctx, c, "bob", "released"); !errors.Is(err, ErrNotHolder) {
		t.Fatalf("release as bob: %v", err)
	}
	if allRefs(t, remote) != before {
		t.Fatal("a refused release changed the remote")
	}
	if err := s.Release(ctx, c, "alice", "released"); err != nil {
		t.Fatal(err)
	}
	if refOID(t, remote, c.Ref) != "" {
		t.Fatal("the claim ref survived the release")
	}
	tip := refOID(t, remote, LogRef)
	e, err := claims.ParseLogEntry([]byte(g(t, remote, "", "cat-file", "blob", tip+":entry.json")))
	if err != nil || e.Key != "bl-x" || e.Holder != "alice" || e.Reason != "released" || !e.At.Equal(t0) || e.Oid != c.OID {
		t.Fatalf("entry %+v, %v", e, err)
	}
	if err := s.Release(ctx, c, "alice", "released"); !errors.Is(err, ErrLost) {
		t.Fatalf("second release: %v", err)
	}
	if refOID(t, remote, LogRef) != tip {
		t.Fatal("a lost release appended to the log")
	}
}

// A claim renewed from elsewhere is ErrLost; the ref and the log are intact.
func TestReleaseMovedClaim(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	s := newStore(t, remote, t0)
	ctx := context.Background()
	c, err := s.Create(ctx, recFor("x", "alice", t0))
	if err != nil {
		t.Fatal(err)
	}
	renewed, _ := recFor("x", "alice", t0).Renewed(t0.Add(time.Hour), 0).Render()
	moved := plant(t, remote, c.Ref, claimFile, renewed, c.OID)
	if err := s.Release(ctx, c, "alice", "released"); !errors.Is(err, ErrLost) {
		t.Fatalf("release of a moved claim: %v", err)
	}
	if refOID(t, remote, c.Ref) != moved || refOID(t, remote, LogRef) != "" {
		t.Fatal("a lost release changed the remote")
	}
}

// The release push is atomic: a stale lease on the claim leaves the log alone.
func TestPushIsAtomic(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	s := newStore(t, remote, t0)
	ctx := context.Background()
	c, err := s.Create(ctx, recFor("x", "alice", t0))
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := claims.LogEntry{V: 1, Key: "bl-x", Holder: "alice", Reason: "released", At: t0}.Render()
	logOID, err := s.writeCommit(ctx, []file{{logFile, entry}}, "", "log")
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.pushWrites(ctx, []refWrite{{c.Ref, "", oidB}, {LogRef, logOID, ""}}) // stale lease on the claim
	if err == nil || len(parsePorcelain(out)) == 0 {
		t.Fatalf("want a rejection, got %v\n%s", err, out)
	}
	if refOID(t, remote, c.Ref) != c.OID || refOID(t, remote, LogRef) != "" {
		t.Fatal("a rejected atomic push moved a ref")
	}
}

func TestLogTipRace(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	a, b := newStore(t, remote, t0), newStore(t, remote, t0)
	ctx := context.Background()
	ca, err := a.Create(ctx, recFor("one", "alice", t0))
	if err != nil {
		t.Fatal(err)
	}
	cb, err := b.Create(ctx, recFor("two", "bob", t0))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i, f := range []func() error{
		func() error { return a.Release(ctx, ca, "alice", "released") },
		func() error { return b.Release(ctx, cb, "bob", "merged") },
	} {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; errs[i] = f() }()
	}
	close(start)
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("releases: %v, %v", errs[0], errs[1])
	}
	if n := g(t, remote, "", "rev-list", "--count", LogRef); n != "2" {
		t.Fatalf("log has %s commits, want one chain of 2", n)
	}
	log := g(t, remote, "", "log", "--format=%s", LogRef)
	if !strings.Contains(log, "log bl-one released") || !strings.Contains(log, "log bl-two merged") {
		t.Fatalf("log:\n%s", log)
	}
	if a.pushes.Load() > maxRounds+1 || b.pushes.Load() > maxRounds+1 {
		t.Fatal("a release pushed more than the round limit")
	}
}

func TestNothingElseWritten(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	sent := plant(t, remote, "refs/heads/sentinel", "f", []byte("x"), "")
	hive := plant(t, remote, "refs/throcken/claims/ticket-9", "f", []byte("x"), "")
	other := plant(t, remote, "refs/throcken/other/x", "f", []byte("x"), "")
	s := newStore(t, remote, t0)
	ctx := context.Background()
	c1, _ := s.Create(ctx, recFor("one", "alice", t0))
	c2, _ := s.Create(ctx, recFor("two", "alice", t0))
	if _, err := s.Create(ctx, recFor("one", "bob", t0)); err == nil {
		t.Fatal("want a lost create")
	}
	if err := s.Release(ctx, c1, "alice", "released"); err != nil {
		t.Fatal(err)
	}
	snap, err := s.List(ctx)
	if err != nil || len(snap.Claims) != 1 || snap.Claims[0].Key != "bl-two" || snap.Hive != 1 {
		t.Fatalf("snapshot %+v, %v", snap, err)
	}
	for _, line := range strings.Split(allRefs(t, remote), "\n") {
		ref, oid, _ := strings.Cut(line, " ")
		switch ref {
		case "refs/heads/sentinel":
			if oid != sent {
				t.Error("sentinel branch moved")
			}
		case "refs/throcken/claims/ticket-9":
			if oid != hive {
				t.Error("hive ref moved")
			}
		case "refs/throcken/other/x":
			if oid != other {
				t.Error("unrelated ref moved")
			}
		case LogRef, c2.Ref:
		default:
			t.Errorf("unexpected ref %s", ref)
		}
	}
	if out := g(t, s.repoDir, "", "for-each-ref", "refs/throcken/claims/"); out != "" {
		t.Fatalf("the local clone has claim refs:\n%s", out)
	}
}

func TestCancelledContext(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	s := newStore(t, remote, t0)
	live, err := s.Create(context.Background(), recFor("one", "alice", t0))
	if err != nil {
		t.Fatal(err)
	}
	before := allRefs(t, remote)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Create(ctx, recFor("two", "alice", t0)); !errors.Is(err, context.Canceled) {
		t.Errorf("Create: %v", err)
	}
	if err := s.Release(ctx, live, "alice", "released"); !errors.Is(err, context.Canceled) {
		t.Errorf("Release: %v", err)
	}
	if _, err := s.List(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("List: %v", err)
	}
	if allRefs(t, remote) != before {
		t.Fatal("a cancelled call changed the remote")
	}
}

// The store may run git (os/exec) and import internal/claims, nothing else.
func TestImportAllowList(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no source files", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range af.Imports {
			p := strings.Trim(im.Path.Value, `"`)
			first, _, _ := strings.Cut(p, "/")
			std := !strings.Contains(first, ".")
			if p == "net" || strings.HasPrefix(p, "net/") || p == "syscall" ||
				(!std && p != "github.com/throcken-sh/throcken/internal/claims") {
				t.Errorf("%s imports %s", f, p)
			}
		}
	}
}
