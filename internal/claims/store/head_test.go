// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// countingGit writes a git wrapper that logs each argv to a file and returns
// the wrapper path and a function that reads the log.
func countingGit(t *testing.T) (string, func() string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	bin := filepath.Join(dir, "git")
	script := "#!/bin/sh\necho \"$@\" >> '" + log + "'\nexec git \"$@\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, func() string { b, _ := os.ReadFile(log); return string(b) }
}

func TestListHead(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	bin, calls := countingGit(t)
	s, err := New(Options{RepoDir: newClone(t, remote), Remote: "origin", GitBinary: bin, Now: func() time.Time { return t0 }})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if snap, err := s.List(ctx); err != nil || snap.Head != "" {
		t.Fatalf("no default branch: head %q, err %v", snap.Head, err)
	}
	head := plant(t, remote, "refs/heads/main", "f", []byte("x"), "")
	g(t, remote, "", "symbolic-ref", "HEAD", "refs/heads/main")
	before := strings.Count(calls(), "ls-remote")
	snap, err := s.List(ctx)
	if err != nil || snap.Head != head {
		t.Fatalf("head %q, want %q, err %v", snap.Head, head, err)
	}
	if n := strings.Count(calls(), "ls-remote") - before; n != 1 {
		t.Fatalf("List ran ls-remote %d times, want 1", n)
	}
}

func TestParseLsRemoteHead(t *testing.T) {
	good := strings.Repeat("a", 40)
	for in, want := range map[string]string{
		good + "\tHEAD\n":                    good,
		strings.Repeat("A", 40) + "\tHEAD\n": "",
		strings.Repeat("a", 64) + "\tHEAD\n": "",
		good + "x\tHEAD\n":                   "",
		good + "\trefs/heads/HEAD\n":         "",
		"junk\tHEAD\n" + good + "\tHEAD\n":   good,
	} {
		if res, err := parseLsRemote([]byte(in)); err != nil || res.Head != want {
			t.Errorf("%q: head %q, want %q, err %v", in, res.Head, want, err)
		}
	}
}

func TestFetchCommit(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	oid := plant(t, remote, "refs/heads/main", "f", []byte("x"), "")
	s := newStore(t, remote, t0)
	if _, err := gTry(s.repoDir, "cat-file", "-e", oid); err == nil {
		t.Fatal("commit present before the fetch")
	}
	if err := s.FetchCommit(context.Background(), oid); err != nil {
		t.Fatal(err)
	}
	if out, err := gTry(s.repoDir, "cat-file", "-t", oid); err != nil || out != "commit" {
		t.Fatalf("after fetch: %q, %v", out, err)
	}
	refs := g(t, s.repoDir, "", "for-each-ref", "--format=%(refname)")
	if refs != commitSeenPrefix+oid {
		t.Fatalf("local refs %q", refs)
	}
	if strings.Contains(allRefs(t, remote), claimPrefix) {
		t.Fatal("a claim ref appeared on the remote")
	}
}

// A valid claim key "commit" must not collide with the FetchCommit mirror, in
// either order.
func TestFetchCommitKeyCommit(t *testing.T) {
	data, _ := recFor("good", "alice", t0).Render()
	for _, listFirst := range []bool{true, false} {
		isolate(t)
		remote := newRemote(t)
		head := plant(t, remote, "refs/heads/main", "f", []byte("x"), "")
		plant(t, remote, "refs/throcken/claims/commit", claimFile, data, "")
		s := newStore(t, remote, t0)
		ctx := context.Background()
		if listFirst {
			if _, err := s.List(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.FetchCommit(ctx, head); err != nil {
			t.Fatalf("listFirst %v: FetchCommit: %v", listFirst, err)
		}
		snap, err := s.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range snap.Bad {
			if b.Rule == "object missing" {
				t.Fatalf("listFirst %v: key %q reported %q", listFirst, b.Key, b.Rule)
			}
		}
	}
}

// A local ref update failure is not a server refusal.
func TestFetchCommitLocalFailure(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	oid := plant(t, remote, "refs/heads/main", "f", []byte("x"), "")
	s := newStore(t, remote, t0)
	if err := s.FetchCommit(context.Background(), oid); err != nil {
		t.Fatal(err)
	}
	// A ref where the mirror directory must go makes update-ref fail locally.
	g(t, s.repoDir, "", "update-ref", "-d", commitSeenPrefix+oid)
	g(t, s.repoDir, "", "update-ref", "refs/throcken/claims-seen-commit", oid)
	err := s.FetchCommit(context.Background(), oid)
	if err == nil || errors.Is(err, ErrFetchByOID) {
		t.Fatalf("err %v, want a local failure that is not ErrFetchByOID", err)
	}
}

func TestFetchCommitRefused(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	hidden := plant(t, remote, "refs/hidden/x", "f", []byte("x"), "")
	g(t, remote, "", "config", "uploadpack.hideRefs", "refs/hidden")
	s, err := New(Options{RepoDir: newClone(t, remote), Remote: "origin", Now: func() time.Time { return t0 },
		ExtraEnv: []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=protocol.version", "GIT_CONFIG_VALUE_0=0"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FetchCommit(context.Background(), hidden); !errors.Is(err, ErrFetchByOID) {
		t.Fatalf("err %v, want ErrFetchByOID", err)
	}
}

func TestFetchCommitBadOID(t *testing.T) {
	s, _ := New(Options{RepoDir: t.TempDir(), Remote: "origin", GitBinary: "/nonexistent/git"})
	for _, oid := range []string{"", "abc", strings.Repeat("A", 40), strings.Repeat("a", 64), strings.Repeat("a", 39) + "g", "--upload-pack=x"} {
		err := s.FetchCommit(context.Background(), oid)
		if err == nil || !strings.Contains(err.Error(), "invalid object id") {
			t.Errorf("%q: err %v, want the preflight refusal", oid, err)
		}
	}
}
