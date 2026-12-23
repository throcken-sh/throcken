// SPDX-License-Identifier: Apache-2.0

package store

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

func TestBuildFiles(t *testing.T) {
	r := recFor("a", "alice", t0)
	want, _ := r.Render()
	fs, err := buildClaimFiles(r)
	if err != nil || len(fs) != 1 || fs[0].Name != "claim.json" || !bytes.Equal(fs[0].Data, want) {
		t.Fatalf("claim files %+v, %v", fs, err)
	}
	e := claims.LogEntry{V: 1, Key: "bl-a", Holder: "alice", Reason: "released", At: t0}
	wantLog, _ := e.Render()
	ls, err := buildLogFiles(e)
	if err != nil || len(ls) != 1 || ls[0].Name != "entry.json" || !bytes.Equal(ls[0].Data, wantLog) {
		t.Fatalf("log files %+v, %v", ls, err)
	}
	r.Lead = ""
	if _, err := buildClaimFiles(r); err == nil {
		t.Fatal("an invalid record must not build")
	}
}

func TestCommitArgs(t *testing.T) {
	now := time.Unix(1700000000, 0)
	args, env := commitArgs(oidA, oidB, "claim bl-a", now)
	if !slices.Contains(args, "--no-gpg-sign") || !slices.Contains(args, "-p") || args[len(args)-1] != "claim bl-a" {
		t.Fatalf("args %v", args)
	}
	for _, kv := range []string{"GIT_AUTHOR_NAME=throcken", "GIT_AUTHOR_EMAIL=throcken@localhost",
		"GIT_COMMITTER_NAME=throcken", "GIT_COMMITTER_EMAIL=throcken@localhost",
		"GIT_AUTHOR_DATE=@1700000000 +0000", "GIT_COMMITTER_DATE=@1700000000 +0000"} {
		if !slices.Contains(env, kv) {
			t.Errorf("env lacks %s", kv)
		}
	}
	if args2, env2 := commitArgs(oidA, oidB, "claim bl-a", now); !slices.Equal(args, args2) || !slices.Equal(env, env2) {
		t.Fatal("same inputs must give the same argv and env")
	}
	if args, _ := commitArgs(oidA, "", "m", now); slices.Contains(args, "-p") {
		t.Fatal("no parent, no -p")
	}
}

func TestCreateCommitShape(t *testing.T) {
	isolate(t)
	remote := newRemote(t)
	s := newStore(t, remote, t0)
	r := recFor("a", "alice", t0)
	c, err := s.Create(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if got := g(t, remote, "", "for-each-ref", "--format=%(refname)", "refs/throcken/claims/"); got != "refs/throcken/claims/bl-a" {
		t.Fatalf("refs: %q", got)
	}
	if got := refOID(t, remote, c.Ref); got != c.OID {
		t.Fatalf("remote %s, claim %s", got, c.OID)
	}
	if got := g(t, remote, "", "rev-list", "--parents", "-n1", c.OID); got != c.OID {
		t.Fatalf("a create commit has no parent: %q", got)
	}
	if got := g(t, remote, "", "ls-tree", c.OID); !strings.HasSuffix(got, "\tclaim.json") || strings.Count(got, "\n") != 0 || !strings.HasPrefix(got, "100644 blob ") {
		t.Fatalf("tree: %q", got)
	}
	want, _ := r.Render()
	if got := g(t, remote, "", "cat-file", "blob", c.OID+":claim.json"); got+"\n" != string(want) {
		t.Fatalf("claim.json:\n%s", got)
	}
	if got := g(t, remote, "", "log", "-1", "--format=%an <%ae>|%cn <%ce>|%at|%ct|%s|%G?", c.OID); got != "throcken <throcken@localhost>|throcken <throcken@localhost>|1795176000|1795176000|claim bl-a|N" {
		t.Fatalf("commit: %q", got)
	}
}
