// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/mirror"
	"github.com/throcken-sh/throcken/internal/claims/source"
	"github.com/throcken-sh/throcken/internal/claims/store"
)

// mirrorRec stands in for the issue mirror: it records each event, the deadline
// of its context and the state of the world at the moment of the call.
type mirrorRec struct {
	mu        sync.Mutex
	evs       []mirror.Event
	warns     []string
	onApply   func(mirror.Event)
	deadlines []time.Duration
	opened    int
}

func (m *mirrorRec) Apply(ctx context.Context, ev mirror.Event) mirror.Result {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.evs = append(m.evs, ev)
	if d, ok := ctx.Deadline(); ok {
		m.deadlines = append(m.deadlines, time.Until(d))
	}
	if m.onApply != nil {
		m.onApply(ev)
	}
	return mirror.Result{Warnings: m.warns}
}

// take returns the events since the last call and clears them.
func (m *mirrorRec) take() []mirror.Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.evs
	m.evs = nil
	return out
}

// useMirror replaces the one package variable with a function that returns m
// (nil for no mirror at all).
func useMirror(t *testing.T, m *mirrorRec) {
	t.Helper()
	old := mirrorFor
	mirrorFor = func(context.Context, string, string) mirrorApplier {
		if m == nil {
			return nil
		}
		m.opened++
		return m
	}
	t.Cleanup(func() { mirrorFor = old })
}

func kinds(evs []mirror.Event) []mirror.Kind {
	var out []mirror.Kind
	for _, e := range evs {
		out = append(out, e.Kind)
	}
	return out
}

func wantKinds(t *testing.T, what string, evs []mirror.Event, want ...mirror.Kind) {
	t.Helper()
	got := kinds(evs)
	if len(got) != len(want) {
		t.Fatalf("%s: events %v, want %v", what, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s: events %v, want %v", what, got, want)
		}
	}
}

// C1: the call sits after the claim is final and only there.
func TestHookPlacement(t *testing.T) {
	base := clIsolate(t)
	m := &mirrorRec{}
	useMirror(t, m)

	t.Run("claim and refusals", func(t *testing.T) {
		remote := clRemote(t)
		repo := clClone(t, remote)
		var heldAtCall string
		m.onApply = func(ev mirror.Event) { heldAtCall = clOID(t, remote, "refs/throcken/claims/"+ev.Rec.Key) }
		defer func() { m.onApply = nil }()
		if exit, _, errb := clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 {
			t.Fatal(errb)
		}
		evs := m.take()
		wantKinds(t, "claim", evs, mirror.Claimed)
		if heldAtCall == "" || evs[0].OID != heldAtCall || evs[0].Rec.Holder != "alice" || evs[0].Rec.Key != "bl-back-1" || !evs[0].Now.Equal(base) {
			t.Fatalf("at the call the ref was %q; event %+v", heldAtCall, evs[0])
		}
		if exit, _, _ := clRun(runClaim, "BACK-1", "--owner", "bob", "--repo", clClone(t, remote)); exit != 4 {
			t.Fatalf("second clone exit %d", exit)
		}
		wantKinds(t, "already_claimed", m.take())
		if exit, _, _ := clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 {
			t.Fatal("already held failed")
		}
		wantKinds(t, "already_held", m.take())

		for i := 2; i <= 5; i++ {
			if exit, _, errb := clRun(runClaim, "BACK-"+string(rune('0'+i)), "--owner", "alice", "--repo", repo); exit != 0 {
				t.Fatal(errb)
			}
		}
		m.take()
		if exit, _, _ := clRun(runClaim, "BACK-6", "--owner", "alice", "--repo", repo); exit != 4 {
			t.Fatalf("holder cap exit %d", exit)
		}
		wantKinds(t, "holder_cap", m.take())
	})

	t.Run("overlap", func(t *testing.T) {
		remote := clRemote(t)
		repo := clClone(t, remote)
		other := clStore(t, remote, base.Add(-time.Hour))
		if _, err := other.Create(context.Background(), clRec("a", "alice", base.Add(-time.Hour), "src/x")); err != nil {
			t.Fatal(err)
		}
		if exit, _, _ := clRun(runClaim, "BACK-2", "--paths", "src/x/y", "--owner", "bob", "--repo", repo); exit != 4 {
			t.Fatalf("refused overlap exit %d", exit)
		}
		wantKinds(t, "overlap refused", m.take())

		afterWrite = func() {
			afterWrite = nil
			if _, err := other.Create(context.Background(), clRec("c", "carol", base.Add(-30*time.Minute), "src/q")); err != nil {
				t.Error(err)
			}
		}
		if exit, _, _ := clRun(runClaim, "BACK-3", "--paths", "src/q/z", "--owner", "bob", "--repo", repo); exit != 4 {
			t.Fatalf("back-off exit %d", exit)
		}
		evs := m.take()
		wantKinds(t, "back-off", evs, mirror.BackedOff)
		if evs[0].Reason != claims.ReasonBackedOff || evs[0].Rec.Key != "bl-back-3" {
			t.Fatalf("back-off event %+v", evs[0])
		}
	})

	t.Run("release", func(t *testing.T) {
		remote := clRemote(t)
		repo := clClone(t, remote)
		for _, k := range []string{"BACK-1", "BACK-2", "BACK-3"} {
			if exit, _, errb := clRun(runClaim, k, "--owner", "alice", "--repo", repo); exit != 0 {
				t.Fatal(errb)
			}
		}
		m.take()
		if exit, _, _ := clRun(runTaskRelease, "BACK-1", "--owner", "bob", "--repo", repo); exit != 4 {
			t.Fatalf("not_holder exit %d", exit)
		}
		wantKinds(t, "not_holder", m.take())
		if exit, _, _ := clRun(runTaskRelease, "BACK-9", "--owner", "alice", "--repo", repo); exit != 0 {
			t.Fatalf("no_claim exit %d", exit)
		}
		wantKinds(t, "no_claim", m.take())
		if exit, _, _ := clRun(runTaskRelease, "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 {
			t.Fatal("release failed")
		}
		evs := m.take()
		wantKinds(t, "release", evs, mirror.Released)
		if evs[0].Reason != claims.ReasonReleased || evs[0].Rec.Key != "bl-back-1" || evs[0].Rec.Holder != "alice" {
			t.Fatalf("release event %+v", evs[0])
		}
		if exit, _, _ := clRun(runTaskRelease, "BACK-2", "--merged", "--owner", "alice", "--repo", repo); exit != 0 {
			t.Fatal("merged release failed")
		}
		evs = m.take()
		wantKinds(t, "merged", evs, mirror.Released)
		if evs[0].Reason != claims.ReasonMerged {
			t.Fatalf("merged event %+v", evs[0])
		}
	})
}

// The scope, renew and takeover verbs call the mirror once per change.
func TestHookScopeRenewTakeover(t *testing.T) {
	base := clIsolate(t)
	m := &mirrorRec{}
	useMirror(t, m)
	remote := clRemote(t)
	repo := clClone(t, remote)
	if exit, _, errb := clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 {
		t.Fatal(errb)
	}
	m.take()

	clockSet(t, base.Add(time.Minute))
	if exit, _, errb := clRun(runScope, "BACK-1", "--paths", "a", "--owner", "alice", "--repo", repo); exit != 0 {
		t.Fatal(errb)
	}
	evs := m.take()
	wantKinds(t, "scope", evs, mirror.Scoped)
	if len(evs[0].Rec.Paths) != 1 || evs[0].Rec.Paths[0] != "a" {
		t.Fatalf("scope event %+v", evs[0])
	}
	if exit, _, _ := clRun(runScope, "BACK-1", "--paths", "x", "--owner", "bob", "--repo", repo); exit != 4 {
		t.Fatal("scope by a stranger")
	}
	wantKinds(t, "scope refused", m.take())

	clockSet(t, base.Add(30*time.Minute))
	if exit, _, errb := clRun(runRenew, "--mine", "--owner", "alice", "--repo", repo); exit != 0 {
		t.Fatal(errb)
	}
	evs = m.take()
	wantKinds(t, "renew", evs, mirror.Renewed)
	if evs[0].Prev == nil || !evs[0].Rec.RenewedAt.After(evs[0].Prev.RenewedAt) {
		t.Fatalf("renew event %+v", evs[0])
	}

	clockSet(t, base.Add(10*time.Hour))
	if exit, _, errb := clRun(runClaim, "BACK-1", "--owner", "bob", "--repo", repo); exit != 0 {
		t.Fatal(errb)
	}
	evs = m.take()
	wantKinds(t, "takeover", evs, mirror.TakenOver)
	if evs[0].Prev == nil || evs[0].Prev.Holder != "alice" || evs[0].Rec.Holder != "bob" {
		t.Fatalf("takeover event %+v", evs[0])
	}
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	fn()
	os.Stderr = old
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

// C2: a mirror with warnings changes neither the exit, nor the output, nor the
// remote, and a hostile warning reaches the terminal clean.
func TestHookCannotFail(t *testing.T) {
	clIsolate(t)
	run := func(m *mirrorRec) (exit int, out, errb, stderr, record string) {
		useMirror(t, m)
		remote := clRemote(t)
		repo := clClone(t, remote)
		stderr = captureStderr(t, func() { exit, out, errb = clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", repo) })
		return exit, out, errb, stderr, clGit(t, remote, "", "show", "refs/throcken/claims/bl-back-1:claim.json")
	}
	e0, o0, b0, s0, r0 := run(nil)
	m := &mirrorRec{warns: []string{"edit the comment failed", "\x1b[31mred\x07 ‮"}}
	e1, o1, b1, s1, r1 := run(m)
	if e0 != 0 || e1 != e0 || o1 != o0 || b1 != b0 || r1 != r0 {
		t.Fatalf("a mirror changed the claim: exit %d/%d out %q/%q err %q/%q record %q/%q", e0, e1, o0, o1, b0, b1, r0, r1)
	}
	if s0 != "" {
		t.Fatalf("no mirror printed %q", s0)
	}
	if s1 != "mirror: edit the comment failed\nmirror: [31mred \n" {
		t.Fatalf("warnings on stderr: %q", s1)
	}
	if len(m.deadlines) != 1 || m.deadlines[0] <= 0 || m.deadlines[0] > mirrorTimeout {
		t.Fatalf("deadlines %v", m.deadlines)
	}
	if mirrorTimeout != 20*time.Second {
		t.Fatalf("deadline %v", mirrorTimeout)
	}
}

// C2: a mirror that blocks until its deadline cannot hold up or change a claim.
func TestHookBlockingMirror(t *testing.T) {
	clIsolate(t)
	const short = 200 * time.Millisecond
	old := mirrorTimeout
	mirrorTimeout = short
	t.Cleanup(func() { mirrorTimeout = old })

	useMirror(t, nil)
	remote0 := clRemote(t)
	e0, o0, b0 := clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", clClone(t, remote0))
	r0 := clGit(t, remote0, "", "show", "refs/throcken/claims/bl-back-1:claim.json")

	block := &blockingMirror{}
	oldFor := mirrorFor
	mirrorFor = func(context.Context, string, string) mirrorApplier { return block }
	t.Cleanup(func() { mirrorFor = oldFor })

	remote := clRemote(t)
	repo := clClone(t, remote)
	start := time.Now()
	e1, o1, b1 := clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", repo)
	took := time.Since(start)
	r1 := clGit(t, remote, "", "show", "refs/throcken/claims/bl-back-1:claim.json")

	if !block.blocked || !block.released {
		t.Fatalf("mirror blocked %v, released by its deadline %v", block.blocked, block.released)
	}
	if e0 != 0 || e1 != e0 || o1 != o0 || b1 != b0 || r1 != r0 {
		t.Fatalf("a blocking mirror changed the claim: exit %d/%d out %q/%q err %q/%q record %q/%q", e0, e1, o0, o1, b0, b1, r0, r1)
	}
	if took > 10*short {
		t.Fatalf("claim took %v with a %v mirror deadline", took, short)
	}
}

// blockingMirror waits for its context to end, as a hung GitHub call would.
type blockingMirror struct{ blocked, released bool }

func (b *blockingMirror) Apply(ctx context.Context, _ mirror.Event) mirror.Result {
	b.blocked = true
	<-ctx.Done()
	b.released = true
	return mirror.Result{}
}

// C3: off github.com there is no mirror, no output and no GitHub call.
func TestNoMirrorOffGitHub(t *testing.T) {
	clIsolate(t)
	t.Setenv("GITHUB_TOKEN", "")
	remote := clRemote(t)
	repo := clClone(t, remote)
	var exit int
	var errb string
	stderr := captureStderr(t, func() { exit, _, errb = clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", repo) })
	if exit != 0 || stderr != "" || errb != "" {
		t.Fatalf("exit %d stderr %q %q", exit, stderr, errb)
	}
	if m, w := openMirror(repo, "origin"); m != nil || w != "" {
		t.Fatalf("openMirror on a local remote: %v %q", m, w)
	}
	if m, w := openMirror(repo, "nowhere"); m != nil || w != "" {
		t.Fatalf("openMirror on a missing remote: %v %q", m, w)
	}
}

// C4: github.com with no auth warns once, with a token builds a writer, and a
// hive key never asks for one.
func TestMirrorFor(t *testing.T) {
	clIsolate(t)
	repo := clClone(t, clRemote(t))
	clGit(t, repo, "", "remote", "set-url", "origin", "https://github.com/o/r")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	bin := t.TempDir() // a PATH with git and no gh
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("GITHUB_TOKEN", "")
	m, w := openMirror(repo, "origin")
	if m != nil || w != "skipped, no GitHub auth (gh login or GITHUB_TOKEN)" {
		t.Fatalf("no auth: %v %q", m, w)
	}
	t.Setenv("GITHUB_TOKEN", "ghp_notarealtoken")
	if m, w := openMirror(repo, "origin"); m == nil || w != "" {
		t.Fatalf("with a token: %v %q", m, w)
	}

	calls := 0
	old := mirrorFor
	mirrorFor = func(context.Context, string, string) mirrorApplier { calls++; return nil }
	t.Cleanup(func() { mirrorFor = old })
	env := &claimEnv{Now: time.Now}
	mirrorAfter(context.Background(), env, mirror.Event{Kind: mirror.Claimed, Rec: claims.Record{Key: "ticket-9"}})
	if calls != 0 {
		t.Fatal("a hive key reached mirrorFor")
	}
	for i := 0; i < 2; i++ {
		mirrorAfter(context.Background(), env, mirror.Event{Kind: mirror.Claimed, Rec: claims.Record{Key: "bl-back-1"}})
	}
	if calls != 1 {
		t.Fatalf("mirrorFor called %d times for one command", calls)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	mirrorAfter(ctx, &claimEnv{Now: time.Now}, mirror.Event{Kind: mirror.Claimed, Rec: claims.Record{Key: "bl-back-1"}})
	if calls != 1 {
		t.Fatal("a cancelled command still opened the mirror")
	}
}

const taskFile = "---\nid: BACK-260\ntitle: A task\nstatus: %s\nreferences:\n  - https://github.com/o/r/issues/9\n  - docs/x.md\n---\n%s\n"

// C5: a window reads the task file at the default branch head, never the
// working tree, and fetches the head when this clone lacks it.
func TestWindowSourceBuilt(t *testing.T) {
	clIsolate(t)
	remote := clRemote(t)
	clGit(t, remote, "", "symbolic-ref", "HEAD", "refs/heads/main")
	repo := clClone(t, remote)
	clGit(t, repo, "", "checkout", "-q", "-b", "main")
	path := filepath.Join(repo, "backlog", "tasks", "back-260 - A task.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(fmt.Sprintf(taskFile, "In Progress", "pushed body")), 0o644); err != nil {
		t.Fatal(err)
	}
	clGit(t, repo, "", "add", "backlog")
	clGit(t, repo, "", "commit", "-q", "-m", "task")
	clGit(t, repo, "", "push", "-q", "origin", "main")
	if err := os.WriteFile(path, []byte(fmt.Sprintf(taskFile, "Done", "working tree body")), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := claims.Record{Key: "bl-back-260", Task: "BACK-260"}
	for name, dir := range map[string]string{"this clone": repo, "a clone without the head": clClone(t, remote)} {
		st, err := store.New(store.Options{RepoDir: dir, Remote: "origin"})
		if err != nil {
			t.Fatal(err)
		}
		got, err := (&headTasks{repo: dir, remote: "origin", store: st}).Task(context.Background(), rec)
		if err != nil || got.Body != "pushed body\n" || got.Last || got.Gone || got.Path != "backlog/tasks/back-260 - A task.md" || len(got.SHA) != 40 {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
	}

	tree := source.MapTree{"backlog/tasks/back-260 - A task.md": fmt.Sprintf(taskFile, "Done", "b"), "backlog/tasks/back-261 - Other.md": "---\nid: BACK-261\n---\n"}
	got, err := readWindowTask(tree, rec, "o/r")
	if err != nil || !got.Last || !slices.Equal(got.References, []string{"#9", "docs/x.md"}) {
		t.Fatalf("%+v %v", got, err)
	}
	if got, _ := readWindowTask(tree, claims.Record{Task: "BACK-999"}, "o/r"); !got.Gone {
		t.Fatalf("missing file is not gone: %+v", got)
	}
}

// failDir is a Tree whose ReadDir fails for one directory.
type failDir struct {
	source.Tree
	dir string
	err error
}

func (f failDir) ReadDir(dir string) ([]source.Entry, error) {
	if dir == f.dir {
		return nil, f.err
	}
	return f.Tree.ReadDir(dir)
}

func TestReadWindowTask(t *testing.T) {
	rec := claims.Record{Key: "bl-back-260", Task: "BACK-260"}
	file := "backlog/tasks/back-260 - A task.md"
	t.Run("found", func(t *testing.T) {
		tree := source.MapTree{file: fmt.Sprintf(taskFile, "In Progress", "the body")}
		got, err := readWindowTask(tree, rec, "o/r")
		if err != nil || got.Gone || got.Last || got.Path != file || got.Body != "the body\n" ||
			!slices.Equal(got.References, []string{"#9", "docs/x.md"}) {
			t.Fatalf("%+v %v", got, err)
		}
	})
	t.Run("last status", func(t *testing.T) {
		tree := source.MapTree{file: fmt.Sprintf(taskFile, "Done", "b")}
		if got, err := readWindowTask(tree, rec, "o/r"); err != nil || !got.Last {
			t.Fatalf("%+v %v", got, err)
		}
	})
	t.Run("no tasks folder", func(t *testing.T) {
		tree := source.MapTree{"backlog/config.yml": "project_name: x\n"}
		if got, err := readWindowTask(tree, rec, "o/r"); err != nil || !got.Gone {
			t.Fatalf("%+v %v", got, err)
		}
	})
	t.Run("no file with the id", func(t *testing.T) {
		tree := source.MapTree{"backlog/tasks/back-261 - Other.md": "---\nid: BACK-261\n---\n"}
		if got, err := readWindowTask(tree, rec, "o/r"); err != nil || !got.Gone {
			t.Fatalf("%+v %v", got, err)
		}
	})
	t.Run("read error is not gone", func(t *testing.T) {
		boom := errors.New("boom")
		tree := failDir{Tree: source.MapTree{file: fmt.Sprintf(taskFile, "Done", "b")}, dir: "backlog/tasks", err: boom}
		got, err := readWindowTask(tree, rec, "o/r")
		if !errors.Is(err, boom) || got.Gone {
			t.Fatalf("%+v %v", got, err)
		}
	})
	t.Run("no leading rule", func(t *testing.T) {
		tree := source.MapTree{file: "id: BACK-260\nstatus: Done\n"}
		got, err := readWindowTask(tree, rec, "o/r")
		if err != nil || got.Body != "" {
			t.Fatalf("%+v %v", got, err)
		}
	})
}

// failRead is a Tree whose Read fails.
type failRead struct {
	source.Tree
	err error
}

func (f failRead) Read(source.Entry) ([]byte, error) { return nil, f.err }

// C1: the hive branch reads .throcken/hive/tasks/T-<n>.md with no Backlog.md folder.
func TestReadWindowTaskHive(t *testing.T) {
	rec := claims.Record{Key: "ticket-7", Task: "T-7"}
	const file = ".throcken/hive/tasks/T-7.md"
	doc := func(stage string) string { return "# T-7: The title\n\n- **Stage:** " + stage + "\n\nbody\n" }
	for _, c := range []struct {
		name, text string
		last       bool
	}{
		{"backlog", doc("backlog"), false},
		{"ready", doc("ready"), false},
		{"in-progress", doc("in-progress"), false},
		{"done", doc("done"), true},
		{"unknown stage", doc("finished"), false},
		{"done with a trailing space", doc("done "), false},
		{"no stage line", "# T-7: The title\n", false},
		{"repeated stage", doc("done") + "- **Stage:** done\n", false},
		{"done then ready", doc("done") + "- **Stage:** ready\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := readWindowTask(source.MapTree{file: c.text}, rec, "o/r")
			if err != nil || got.Gone || got.Last != c.last || got.Path != file || got.Body != c.text || len(got.References) != 0 {
				t.Fatalf("%+v %v", got, err)
			}
		})
	}
	t.Run("title", func(t *testing.T) {
		for text, want := range map[string]string{
			doc("ready"): "The title",
			"```\n# T-7: In a fence\n```\n# T-7: Outside\n- **Stage:** ready\n": "Outside",
			"~~~~\n# T-7: In a fence\n```\n# T-7: Still in\n~~~~\n# T-7: Out\n": "Out",
			"# T-8: Other ticket\n# T-7: Second\n":                              "",
			"# Plain\n":                                                         "",
		} {
			if got, err := readWindowTask(source.MapTree{file: text}, rec, "o/r"); err != nil || got.Title != want {
				t.Fatalf("%q: title %q %v", text, got.Title, err)
			}
		}
	})
	t.Run("missing", func(t *testing.T) {
		for name, tree := range map[string]source.MapTree{
			"no tasks dir": {"README.md": "x"},
			"other task":   {".throcken/hive/tasks/T-8.md": doc("ready")},
		} {
			if got, err := readWindowTask(tree, rec, "o/r"); err != nil || !got.Gone {
				t.Fatalf("%s: %+v %v", name, got, err)
			}
		}
	})
	t.Run("errors are not gone", func(t *testing.T) {
		boom := errors.New("boom")
		tree := source.MapTree{file: doc("done")}
		for name, tr := range map[string]source.Tree{
			"readdir": failDir{Tree: tree, dir: ".throcken/hive/tasks", err: boom},
			"read":    failRead{Tree: tree, err: boom},
		} {
			if got, err := readWindowTask(tr, rec, "o/r"); !errors.Is(err, boom) || got.Gone || got.Last {
				t.Fatalf("%s: %+v %v", name, got, err)
			}
		}
	})
}
