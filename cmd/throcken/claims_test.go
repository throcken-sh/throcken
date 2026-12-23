// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/store"
)

func TestClaimsRouteLegacyArgs(t *testing.T) {
	legacy := [][]string{{"T-32"}, {"32"}, {"T-032"}, {"T-1"}, {"T-999999"}, {"t-1"}, {"T-"}, {"1a"}, {"x"}, {"../x"},
		{"ticket-5"}, {"ticket-007"}, {""}, {"-h"}, {"--dirs"}, nil, {"--json", "T-32"}, {"--dirs", "a", "T-32", "-h"},
		{"--json", "BACK-260"}, {"h-"}, {"bl-"}, {"ab"}, {"a-1"}}
	for _, a := range legacy {
		if _, ok := claimsRoute(a); ok {
			t.Errorf("claimsRoute(%q) = true, want false", a)
		}
	}
	routed := []string{"BACK-260", "task-4.1", "#123", "gh-9", "bl-back-260", "h-" + strings.Repeat("a", 20)}
	for _, a := range routed {
		got, ok := claimsRoute([]string{a, "--paths", "x"})
		if !ok || len(got) != 3 || got[0] != a {
			t.Errorf("claimsRoute(%q) = %q, %v, want true and the same args", a, got, ok)
		}
	}
}

// clIsolate keeps every git child away from the user's config and fixes the
// clock of the claims commands.
func clIsolate(t *testing.T) time.Time {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, kv := range gitEnv[2:] {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	base := time.Now().UTC().Truncate(time.Second)
	clockSet(t, base)
	t.Cleanup(func() { afterWrite = nil })
	return base
}

func clockSet(t *testing.T, at time.Time) {
	t.Helper()
	claimNow = func() time.Time { return at }
	t.Cleanup(func() { claimNow = time.Now })
}

func clGit(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func clRemote(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return dir
}

func clClone(t *testing.T, remote string) string {
	t.Helper()
	dir := t.TempDir()
	clGit(t, dir, "", "init", "-q")
	clGit(t, dir, "", "remote", "add", "origin", remote)
	return dir
}

type verb func([]string, io.Writer, io.Writer) int

func clRun(fn verb, args ...string) (exit int, out, errb string) {
	var o, e bytes.Buffer
	exit = fn(args, &o, &e)
	return exit, o.String(), e.String()
}

type clJSON struct {
	OK      bool   `json:"ok"`
	Outcome string `json:"outcome"`
	Error   struct {
		Code    string `json:"code"`
		Exit    int    `json:"exit"`
		Message string `json:"message"`
	} `json:"error"`
	Claim  claimRowJSON   `json:"claim"`
	Claims []claimRowJSON `json:"claims"`
	Hive   []claimRowJSON `json:"hive"`
	Bad    []claimBadJSON `json:"bad"`
}

// clJ runs fn with --json and decodes the one object it printed.
func clJ(t *testing.T, fn verb, args ...string) (int, clJSON) {
	t.Helper()
	exit, out, _ := clRun(fn, append(args, "--json")...)
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("want exactly one JSON line, got %q", out)
	}
	var r clJSON
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	return exit, r
}

func clRefs(t *testing.T, remote string) string {
	t.Helper()
	return clGit(t, remote, "", "for-each-ref", "--format=%(refname) %(objectname)")
}

func clOID(t *testing.T, remote, ref string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", remote, "rev-parse", "--verify", "-q", ref).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// clOnlyClaims fails when the remote holds a ref outside the claims namespace
// other than the allowed ones.
func clOnlyClaims(t *testing.T, remote string, allowed ...string) {
	t.Helper()
	for _, l := range strings.Split(clRefs(t, remote), "\n") {
		ref, _, _ := strings.Cut(l, " ")
		ok := ref == "" || strings.HasPrefix(ref, "refs/throcken/claims/") || ref == "refs/throcken/claim-log"
		for _, a := range allowed {
			ok = ok || ref == a
		}
		if !ok {
			t.Errorf("unexpected ref on the remote: %s", ref)
		}
	}
}

func clStore(t *testing.T, remote string, now time.Time) *store.Store {
	t.Helper()
	s, err := store.New(store.Options{RepoDir: clClone(t, remote), Remote: "origin", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// clRec is a valid backlog record for task held by holder from at.
func clRec(task, holder string, at time.Time, paths ...string) claims.Record {
	key, _ := claims.KeyFor(claims.SourceBacklog, task)
	r := claims.Record{V: 1, Key: key, Source: claims.SourceBacklog, Task: task, Holder: holder, Lead: "lead",
		Workers: []string{}, Paths: []string{}, ClaimedAt: at, RenewedAt: at, ExpiresAt: at.Add(2 * time.Hour)}
	if len(paths) > 0 {
		r.Paths, r.ScopedAt = paths, at
	}
	return r
}

func clBody(t *testing.T, remote, key string) claims.Record {
	t.Helper()
	data := clGit(t, remote, "", "show", "refs/throcken/claims/"+key+":claim.json")
	r, err := claims.ParseRecord([]byte(data), key)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLegacyBytesThroughRouter(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	repo := dispatchRepo(t)
	cl := func(a []string, o, e *bytes.Buffer) int { return runClaim(a, o, e) }
	rl := func(a []string, o, e *bytes.Buffer) int { return runTaskRelease(a, o, e) }
	for _, s := range []struct {
		name string
		fn   func([]string, *bytes.Buffer, *bytes.Buffer) int
		exit int
		args []string
	}{
		{"claim", cl, 0, []string{"T-32", "--dirs", "internal/y,internal/x", "--gate", "full", "--branch", "t-032", "--owner", "alice", "--repo", repo}},
		{"claim_renewed", cl, 0, []string{"T-32", "--dirs", "internal/x,internal/y", "--gate", "full", "--branch", "t-032", "--owner", "alice", "--repo", repo}},
		{"claim_error", cl, 2, []string{"T-32", "--gate", "full", "--owner", "alice", "--repo", repo}},
		{"release", rl, 0, []string{"T-32", "--unmerged", "--owner", "alice", "--repo", repo}},
		{"release_no_claim", rl, 0, []string{"T-32", "--unmerged", "--owner", "alice", "--repo", repo}},
	} {
		got, exit := goldenRun(t, s.fn, repo, s.args...)
		if exit != s.exit {
			t.Fatalf("%s: exit %d, want %d\n%s", s.name, exit, s.exit, got)
		}
		checkGolden(t, s.name, got)
	}
	exit, out, errb := clRun(runClaim, "32", "--dirs", "internal/y,internal/x", "--gate", "full", "--repo", repo)
	if exit != 0 || !strings.HasPrefix(out, "claimed T-032 for alice until ") || !strings.Contains(out, ": internal/x, internal/y (gate full, claim ") || errb != "" {
		t.Fatalf("text: exit %d stdout %q stderr %q", exit, out, errb)
	}
	if exit, out, _ := clRun(runTaskRelease, "--unmerged", "32", "--repo", repo); exit != 0 || !strings.HasPrefix(out, "released T-032") {
		t.Fatalf("release text: exit %d %q", exit, out)
	}
}

func TestClaimsUsage(t *testing.T) {
	base := clIsolate(t)
	_ = base
	repo := clClone(t, clRemote(t))
	nine := "a,b,c,d,e,f,g,h,i"
	for name, c := range map[string]struct {
		fn   verb
		args []string
	}{
		"dirs":        {runClaim, []string{"BACK-1", "--dirs", "a"}},
		"gate":        {runClaim, []string{"BACK-1", "--gate", "full"}},
		"nine":        {runClaim, []string{"BACK-1", "--workers", nine}},
		"ttl zero":    {runClaim, []string{"BACK-1", "--ttl", "0s"}},
		"empty path":  {runClaim, []string{"BACK-1", "--paths", "a,,b"}},
		"bad path":    {runClaim, []string{"BACK-1", "--paths", ".throcken/x", "--owner", "alice"}},
		"six paths":   {runClaim, []string{"BACK-1", "--paths", "a,b,c,d,e,f", "--owner", "alice"}},
		"h key":       {runClaim, []string{"h-" + strings.Repeat("a", 20)}},
		"no owner":    {runClaim, []string{"BACK-1"}},
		"neg max":     {runClaim, []string{"BACK-1", "--max-per-holder", "-1"}},
		"check empty": {runClaims, []string{"--check", ""}},
	} {
		args := append(c.args, "--repo", repo)
		exit, out, errb := clRun(c.fn, args...)
		if exit != 2 || out != "" || errb == "" {
			t.Errorf("%s: exit %d stdout %q stderr %q", name, exit, out, errb)
		}
		exit, j := clJ(t, c.fn, args...)
		if exit != 2 || j.OK || j.Error.Exit != 2 || (j.Error.Code != "usage" && j.Error.Code != "invalid_key") {
			t.Errorf("%s json: exit %d %+v", name, exit, j.Error)
		}
	}
	for _, c := range []struct {
		fn   verb
		args []string
	}{{runClaims, []string{"--json", "--repo", repo, "x"}}, {runClaim, []string{"BACK-1", "--json", "--repo", repo, "BACK-2"}},
		{runTaskRelease, []string{"BACK-1", "--json", "--repo", repo, "BACK-2"}}} {
		if exit, out, _ := clRun(c.fn, c.args...); exit != 2 || !strings.Contains(out, `"code":"usage"`) {
			t.Errorf("extra argument %q: %d %q", c.args, exit, out)
		}
	}
	var o, e bytes.Buffer
	if exit := runClaim([]string{"BACK-1", "--bogus"}, &o, &e); exit != 2 || o.Len() != 0 || !strings.Contains(e.String(), "Usage: throcken claim <key>") {
		t.Errorf("flag parse: exit %d stdout %q stderr %q", exit, o.String(), e.String())
	}
}

func TestClaimsTaskRecordID(t *testing.T) {
	for in, want := range map[string][2]string{"BACK-260": {"bl-back-260", "BACK-260"}, "#123": {"gh-123", "123"},
		"gh-123": {"gh-123", "123"}, "bl-back-260": {"bl-back-260", "back-260"}, "task-4.1": {"bl-task-4.1", "task-4.1"}} {
		task, err := claims.ParseTyped(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		id, err := taskRecordID(task)
		if err != nil || task.Key != want[0] || id != want[1] {
			t.Errorf("%s: key %q id %q err %v, want %v", in, task.Key, id, err, want)
		}
	}
	for _, in := range []string{"h-" + strings.Repeat("0", 20), "ticket-5", "T-5"} {
		task, _ := claims.ParseTyped(in)
		if _, err := taskRecordID(task); asClaimError(err).code != "invalid_key" {
			t.Errorf("%s: err %v, want invalid_key", in, err)
		}
	}
}

func TestClaimsErrorMapping(t *testing.T) {
	held := store.Claim{Key: "bl-x", Record: clRec("x", "bob", time.Now())}
	for _, c := range []struct {
		err  error
		code string
		exit int
	}{
		{&store.HeldError{Key: "bl-x", Held: &held}, "already_claimed", 4},
		{&store.HeldError{Key: "bl-x", Rule: "no claim.json"}, "bad_ref", 4},
		{fmt.Errorf("k: %w", store.ErrExists), "already_claimed", 4},
		{fmt.Errorf("k: %w", store.ErrLost), "lost", 4},
		{fmt.Errorf("k: %w", store.ErrNotHolder), "not_holder", 4},
		{fmt.Errorf("%w: 5 held, limit 5", claims.ErrHolderCap), "holder_cap", 4},
		{fmt.Errorf("k: %w", store.ErrNotTakeable), "expired", 4},
		{fmt.Errorf("k: %w", store.ErrHiveKey), "invalid_key", 2},
		{fmt.Errorf("k: %w", claims.ErrInvalidKey), "invalid_key", 2},
		{&claims.RecordError{Field: "paths", Rule: "x"}, "usage", 2},
		{usageError("x"), "usage", 2},
		{context.Canceled, "interrupted", 1},
		{errors.New("git: boom"), "environment", 3},
		{cerr("overlap", 4, "x"), "overlap", 4},
	} {
		if got := asClaimError(c.err); got.code != c.code || got.exit != c.exit {
			t.Errorf("%v: got %s/%d, want %s/%d", c.err, got.code, got.exit, c.code, c.exit)
		}
	}
	if msg := asClaimError(fmt.Errorf("%w: 5 held, limit 5", claims.ErrHolderCap)).Error(); !strings.Contains(msg, "5 held, limit 5") {
		t.Errorf("holder_cap message %q", msg)
	}
}

func TestClaimsHostileText(t *testing.T) {
	bad := "a\x1b[2Jb\x00c\nd e"
	r := claimRowJSON{Key: "bl-x", Holder: bad, Lead: bad, Workers: []string{bad}, Paths: []string{bad}, State: "live", ExpiresAt: "t", OID: strings.Repeat("a", 40)}
	if l := r.line(); strings.ContainsAny(l, "\x1b\x00\n ") {
		t.Errorf("row line keeps control text: %q", l)
	}
	var o, e bytes.Buffer
	if exit := failClaims(taskOut{"claim", false, &o, &e}, "bl-x", cerr("already_claimed", 4, "%s", bad)); exit != 4 || strings.ContainsAny(e.String(), "\x1b\x00 ") || strings.Count(e.String(), "\n") != 1 {
		t.Errorf("stderr %q", e.String())
	}
	o.Reset()
	e.Reset()
	failClaims(taskOut{"claim", true, &o, &e}, "bl-x", cerr("already_claimed", 4, "%s", bad))
	if strings.Count(o.String(), "\n") != 1 || !json.Valid(o.Bytes()) {
		t.Errorf("json %q", o.String())
	}
	if l := claimRowLine("claimed", store.Claim{OID: strings.Repeat("a", 40), Record: clRec("x", "bob", time.Now())}); strings.ContainsAny(l, "\x1b\n") {
		t.Errorf("claim line %q", l)
	}
}

func TestClaimsRoundTrip(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	exit, out, errb := clRun(runClaim, "BACK-260", "--paths", "src/export,src/export/../lib", "--lead", "team-a-lead", "--workers", "w1,w2", "--title", strings.Repeat("t", 130), "--owner", "alice", "--repo", repo)
	if exit != 0 || errb != "" || !strings.HasPrefix(out, "claimed bl-back-260 for alice (lead team-a-lead) until ") {
		t.Fatalf("exit %d stdout %q stderr %q", exit, out, errb)
	}
	refs := clRefs(t, remote)
	if n := strings.Count(refs, "refs/throcken/claims/"); n != 1 || !strings.Contains(refs, "refs/throcken/claims/bl-back-260 ") {
		t.Fatalf("refs:\n%s", refs)
	}
	oid := clOID(t, remote, "refs/throcken/claims/bl-back-260")
	if !strings.Contains(out, "claim "+oid[:12]) {
		t.Errorf("output lacks the short oid: %q", out)
	}
	r := clBody(t, remote, "bl-back-260")
	if r.Holder != "alice" || r.Lead != "team-a-lead" || r.Task != "BACK-260" || len(r.Title) != 120 || strings.Join(r.Workers, ",") != "w1,w2" ||
		strings.Join(r.Paths, ",") != "src/export,src/lib" || !r.ScopedAt.Equal(base) || !r.ClaimedAt.Equal(base) || !r.ExpiresAt.Equal(base.Add(2*time.Hour)) {
		t.Errorf("record %+v", r)
	}
	if exit, j := clJ(t, runClaims, "--repo", repo); exit != 0 || len(j.Claims) != 1 || j.Claims[0].Key != "bl-back-260" || j.Claims[0].OID != oid || j.Claims[0].State != "live" {
		t.Errorf("claims: exit %d %+v", exit, j)
	}
	// a claim without paths has none, and the same holder claiming again is a no-op.
	if exit, j := clJ(t, runClaim, "#7", "--owner", "alice", "--repo", repo); exit != 0 || j.Outcome != "claimed" {
		t.Fatalf("no paths: exit %d %+v", exit, j)
	}
	if r := clBody(t, remote, "gh-7"); len(r.Paths) != 0 || !r.ScopedAt.IsZero() || r.Source != "github" || r.Task != "7" {
		t.Errorf("record %+v", r)
	}
	before := clOID(t, remote, "refs/throcken/claims/gh-7")
	if exit, j := clJ(t, runClaim, "gh-7", "--owner", "ALICE", "--repo", repo); exit != 0 || j.Outcome != "already_held" || clOID(t, remote, "refs/throcken/claims/gh-7") != before {
		t.Errorf("again: exit %d %+v", exit, j)
	}
	clOnlyClaims(t, remote)
}

func TestClaimsRefusalAndRace(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	if exit, _, _ := clRun(runClaim, "BACK-260", "--owner", "alice", "--repo", clClone(t, remote)); exit != 0 {
		t.Fatal("alice's claim failed")
	}
	oid := clOID(t, remote, "refs/throcken/claims/bl-back-260")
	exit, out, errb := clRun(runClaim, "BACK-260", "--owner", "bob", "--repo", clClone(t, remote))
	if exit != 4 || out != "" || !strings.Contains(errb, "alice") || !strings.Contains(errb, rfc3339(base.Add(2*time.Hour))) || clOID(t, remote, "refs/throcken/claims/bl-back-260") != oid {
		t.Fatalf("exit %d stdout %q stderr %q", exit, out, errb)
	}
	if _, j := clJ(t, runClaim, "BACK-260", "--owner", "bob", "--repo", clClone(t, remote)); j.Error.Code != "already_claimed" {
		t.Errorf("code %q", j.Error.Code)
	}

	const n = 20
	clones := make([]string, n)
	for i := range clones {
		clones[i] = clClone(t, remote)
	}
	exits, errs := make([]int, n), make([]string, n)
	var wg sync.WaitGroup
	for i := range clones {
		wg.Add(1)
		go func() {
			defer wg.Done()
			exits[i], _, errs[i] = clRun(runClaim, "BACK-900", "--owner", fmt.Sprintf("user%02d", i), "--repo", clones[i])
		}()
	}
	wg.Wait()
	won, lost := 0, 0
	for i, e := range exits {
		switch e {
		case 0:
			won++
		case 4:
			lost++
			if !strings.Contains(errs[i], "is held by user") {
				t.Errorf("loser %d does not name the winner: %q", i, errs[i])
			}
		default:
			t.Errorf("clone %d: exit %d %q", i, e, errs[i])
		}
	}
	if won != 1 || lost != n-1 {
		t.Fatalf("won %d lost %d", won, lost)
	}
	clOnlyClaims(t, remote)
}

func TestClaimsHolderCap(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	for i := 1; i <= 5; i++ {
		if exit, _, errb := clRun(runClaim, fmt.Sprintf("BACK-%d", i), "--owner", "alice", "--repo", repo); exit != 0 {
			t.Fatalf("claim %d: %s", i, errb)
		}
	}
	refs := clRefs(t, remote)
	exit, _, errb := clRun(runClaim, "BACK-6", "--owner", "ALICE", "--repo", repo)
	if exit != 4 || !strings.Contains(errb, "5 held, limit 5") || strings.Contains(strings.ToLower(errb), "alice") || clRefs(t, remote) != refs {
		t.Fatalf("exit %d stderr %q", exit, errb)
	}
	if _, j := clJ(t, runClaim, "BACK-6", "--owner", "alice", "--repo", repo); j.Error.Code != "holder_cap" {
		t.Errorf("code %q", j.Error.Code)
	}
	if exit, _, errb := clRun(runClaim, "BACK-6", "--owner", "alice", "--max-per-holder", "6", "--repo", repo); exit != 0 {
		t.Fatalf("--max-per-holder 6: %d %s", exit, errb)
	}
	clockSet(t, base.Add(3*time.Hour)) // all six are past expiry and grace
	if exit, _, errb := clRun(runClaim, "BACK-7", "--owner", "alice", "--repo", repo); exit != 0 {
		t.Fatalf("expired claims counted: %d %s", exit, errb)
	}
}

func TestClaimsOverlap(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	other := clStore(t, remote, base.Add(-time.Hour))

	// (a) refused before any write.
	if _, err := other.Create(context.Background(), clRec("a", "alice", base.Add(-time.Hour), "src/x")); err != nil {
		t.Fatal(err)
	}
	refs := clRefs(t, remote)
	exit, _, errb := clRun(runClaim, "BACK-2", "--paths", "src/x/y", "--owner", "bob", "--repo", repo)
	if exit != 4 || !strings.Contains(errb, "bl-a") || !strings.Contains(errb, "alice") || clRefs(t, remote) != refs {
		t.Fatalf("(a) exit %d stderr %q", exit, errb)
	}
	if _, j := clJ(t, runClaim, "BACK-2", "--paths", "src/x/y", "--owner", "bob", "--repo", repo); j.Error.Code != "overlap" {
		t.Errorf("(a) code %q", j.Error.Code)
	}

	// (b) a rival with an older scoped_at appears after the write: back off.
	afterWrite = func() {
		afterWrite = nil
		if _, err := other.Create(context.Background(), clRec("c", "carol", base.Add(-30*time.Minute), "src/q")); err != nil {
			t.Error(err)
		}
	}
	exit, _, errb = clRun(runClaim, "BACK-3", "--paths", "src/q/z", "--owner", "bob", "--repo", repo)
	log, _ := clStoreLog(t, remote)
	if exit != 4 || !strings.Contains(errb, "bl-c") || !strings.Contains(errb, "carol") || clOID(t, remote, "refs/throcken/claims/bl-back-3") != "" ||
		clOID(t, remote, "refs/throcken/claims/bl-c") == "" || len(log) == 0 || log[0].Entry.Reason != "backed-off" || log[0].Entry.Key != "bl-back-3" {
		t.Fatalf("(b) exit %d stderr %q log %+v", exit, errb, log)
	}
	if bob := (&claimEnv{common: filepath.Join(repo, ".git")}); bob.lastWrote("bl-back-3") != "" {
		t.Error("(b) the back-off kept the last-wrote record")
	}

	// (c) no paths: never backs off.
	afterWrite = func() { afterWrite = nil }
	if exit, _, errb := clRun(runClaim, "BACK-4", "--owner", "bob", "--repo", repo); exit != 0 {
		t.Fatalf("(c) exit %d %q", exit, errb)
	}
	clOnlyClaims(t, remote)
}

// clStoreLog reads the claim log through a store.
func clStoreLog(t *testing.T, remote string) ([]store.LogItem, error) {
	t.Helper()
	items, err := clStore(t, remote, time.Now()).ReadLog(context.Background(), 20)
	if err != nil {
		t.Fatal(err)
	}
	return items, nil
}

func TestClaimsHiveLeaseWins(t *testing.T) {
	clIsolate(t)
	t.Setenv("GITHUB_TOKEN", "")
	remote := clRemote(t)
	repo := dispatchRepo(t)
	clGit(t, repo, "", "remote", "add", "origin", remote)
	clGit(t, repo, "", "push", "-q", "origin", "main")
	cfgPath := filepath.Join(repo, ".throcken/control/config.yaml")
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(strings.Replace(string(cfg), "forge:\n", "forge:\n  remote: origin\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	ticket := func() string { return clOID(t, remote, "refs/throcken/claims/ticket-9") }

	// A new claim made before the hive lease: the lease still wins after the write.
	afterWrite = func() {
		afterWrite = nil
		if exit, _, errb := clRun(runClaim, "T-9", "--dirs", "src/x", "--gate", "full", "--owner", "alice", "--repo", repo); exit != 0 {
			t.Errorf("hive claim: %d %s", exit, errb)
		}
	}
	exit, _, errb := clRun(runClaim, "BACK-5", "--paths", "src/x/y", "--owner", "bob", "--repo", repo)
	if exit != 4 || !strings.Contains(errb, "ticket-9") || clOID(t, remote, "refs/throcken/claims/bl-back-5") != "" {
		t.Fatalf("exit %d stderr %q", exit, errb)
	}
	lease := ticket()
	if lease == "" {
		t.Fatal("no hive lease")
	}
	// Now it is there before the write: refused outright.
	if exit, _, errb := clRun(runClaim, "BACK-6", "--paths", "src/x", "--owner", "bob", "--repo", repo); exit != 4 || !strings.Contains(errb, "ticket-9") {
		t.Fatalf("pre-check: exit %d %q", exit, errb)
	}
	exit, j := clJ(t, runClaims, "--repo", repo)
	if exit != 0 || len(j.Hive) != 1 || j.Hive[0].Source != "hive" || j.Hive[0].Key != "ticket-9" || j.Hive[0].Holder != "alice" {
		t.Errorf("claims: %d %+v", exit, j.Hive)
	}
	if exit, _, _ := clRun(runClaim, "BACK-7", "--owner", "bob", "--repo", repo); exit != 0 {
		t.Fatal("claim without paths failed")
	}
	if exit, _, _ := clRun(runTaskRelease, "BACK-7", "--owner", "bob", "--repo", repo); exit != 0 {
		t.Fatal("release failed")
	}
	if ticket() != lease {
		t.Error("the ticket-9 ref changed")
	}
	// release T-9 still reaches today's code.
	if exit, out, _ := clRun(runTaskRelease, "T-9", "--unmerged", "--owner", "alice", "--repo", repo); exit != 0 || !strings.HasPrefix(out, "released T-009") {
		t.Errorf("release T-9: %d %q", exit, out)
	}
}

func TestClaimsRelease(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	for _, k := range []string{"BACK-1", "BACK-2"} {
		if exit, _, errb := clRun(runClaim, k, "--owner", "alice", "--repo", repo); exit != 0 {
			t.Fatal(errb)
		}
	}
	ref, oid := "refs/throcken/claims/bl-back-1", clOID(t, remote, "refs/throcken/claims/bl-back-1")
	logTip := clOID(t, remote, "refs/throcken/claim-log")
	exit, _, errb := clRun(runTaskRelease, "BACK-1", "--owner", "bob", "--repo", repo)
	if exit != 4 || clOID(t, remote, ref) != oid || clOID(t, remote, "refs/throcken/claim-log") != logTip {
		t.Fatalf("not holder: exit %d %q", exit, errb)
	}
	if _, j := clJ(t, runTaskRelease, "BACK-1", "--owner", "bob", "--repo", repo); j.Error.Code != "not_holder" {
		t.Errorf("code %q", j.Error.Code)
	}
	if exit, out, errb := clRun(runTaskRelease, "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 || !strings.HasPrefix(out, "released bl-back-1 for alice") {
		t.Fatalf("release: %d %q %q", exit, out, errb)
	}
	if exit, out, _ := clRun(runTaskRelease, "bl-back-2", "--merged", "--owner", "alice", "--repo", repo); exit != 0 || !strings.HasPrefix(out, "merged bl-back-2") {
		t.Fatalf("merged: %d %q", exit, out)
	}
	log, _ := clStoreLog(t, remote)
	if clOID(t, remote, ref) != "" || len(log) != 2 || log[1].Entry.Reason != "released" || log[0].Entry.Reason != "merged" {
		t.Fatalf("ref %q log %+v", clOID(t, remote, ref), log)
	}
	exit, out, _ := clRun(runTaskRelease, "BACK-1", "--owner", "alice", "--repo", repo)
	if exit != 0 || !strings.Contains(out, "no claim exists, "+ref+" was not found") {
		t.Errorf("second release: %d %q", exit, out)
	}
	if exit, j := clJ(t, runTaskRelease, "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 || j.Outcome != "no_claim" {
		t.Errorf("json: %d %+v", exit, j)
	}
	_ = base
	clOnlyClaims(t, remote)
}

func TestClaimsListing(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	for _, c := range [][]string{{"BACK-1", "alice"}, {"BACK-2", "bob"}} {
		if exit, _, errb := clRun(runClaim, c[0], "--paths", "p/"+c[0], "--owner", c[1], "--repo", repo); exit != 0 {
			t.Fatal(errb)
		}
	}
	blob := clGit(t, remote, "marker PLANTED-MARKER\n", "hash-object", "-w", "--stdin")
	tree := clGit(t, remote, "100644 blob "+blob+"\tnotes.txt\n", "mktree")
	commit := clGit(t, remote, "", "commit-tree", tree, "-m", "planted")
	clGit(t, remote, "", "update-ref", "refs/throcken/claims/bl-planted", commit)
	exit, j := clJ(t, runClaims, "--repo", repo)
	if exit != 0 || len(j.Claims) != 2 || len(j.Hive) != 0 || len(j.Bad) != 1 || j.Bad[0].Key != "bl-planted" || j.Bad[0].Rule != "no claim.json" {
		t.Fatalf("exit %d %+v", exit, j)
	}
	exit, out, errb := clRun(runClaims, "--repo", repo)
	if exit != 0 || strings.Contains(out+errb, "PLANTED-MARKER") || !strings.Contains(out, "bad bl-planted: no claim.json") || !strings.Contains(out, "live bl-back-1 alice") {
		t.Errorf("text: %d %q %q", exit, out, errb)
	}
	if exit, j := clJ(t, runClaims, "--mine", "--owner", "ALICE", "--repo", repo); exit != 0 || len(j.Claims) != 1 || j.Claims[0].Holder != "alice" {
		t.Errorf("--mine: %d %+v", exit, j)
	}
	if exit, _, _ := clRun(runClaims, "--mine", "--repo", repo); exit != 2 {
		t.Errorf("--mine without an owner: exit %d, want 2", exit)
	}
	_ = base
	clOnlyClaims(t, remote)
}

func TestClaimsCheck(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	chk := func(key, owner string) (int, string) {
		exit, _, errb := clRun(runClaims, "--check", key, "--owner", owner, "--repo", repo)
		return exit, errb
	}
	if exit, _, errb := clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 {
		t.Fatal(errb)
	}
	if exit, errb := chk("BACK-1", "alice"); exit != 0 {
		t.Fatalf("own claim: %d %q", exit, errb)
	}
	if exit, j := clJ(t, runClaims, "--check", "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 || j.Outcome != "held" {
		t.Errorf("json: %d %+v", exit, j)
	}
	if exit, errb := chk("BACK-1", "bob"); exit != 4 || !strings.Contains(errb, "held by alice") {
		t.Errorf("held by: %d %q", exit, errb)
	}
	if exit, errb := chk("BACK-9", "alice"); exit != 4 || !strings.Contains(errb, "not held") {
		t.Errorf("absent: %d %q", exit, errb)
	}
	// the same login re-claims from another clone: the oid is not the one this clone wrote.
	other := clStore(t, remote, base)
	c, _ := findClaim(mustList(t, other), "bl-back-1")
	if err := other.Release(context.Background(), c, "alice", claims.ReasonReleased); err != nil {
		t.Fatal(err)
	}
	re := clRec("BACK-1", "alice", base.Add(time.Minute))
	if _, err := other.Create(context.Background(), re); err != nil {
		t.Fatal(err)
	}
	if exit, errb := chk("BACK-1", "alice"); exit != 4 || !strings.Contains(errb, "moved") {
		t.Errorf("moved: %d %q", exit, errb)
	}
	if exit, _, _ := clRun(runClaim, "BACK-2", "--owner", "alice", "--repo", repo); exit != 0 {
		t.Fatal("claim 2 failed")
	}
	clockSet(t, base.Add(3*time.Hour))
	if exit, errb := chk("BACK-2", "alice"); exit != 4 || !strings.Contains(errb, "expired") {
		t.Errorf("expired: %d %q", exit, errb)
	}
	clOnlyClaims(t, remote)
}

func mustList(t *testing.T, s *store.Store) store.Snapshot {
	t.Helper()
	snap, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestClaimsSentinelRefsUntouched(t *testing.T) {
	clIsolate(t)
	remote := clRemote(t)
	for _, ref := range []string{"refs/heads/sentinel", "refs/throcken/other/x", "refs/throcken/claims/ticket-3"} {
		blob := clGit(t, remote, "s\n", "hash-object", "-w", "--stdin")
		tree := clGit(t, remote, "100644 blob "+blob+"\tf\n", "mktree")
		clGit(t, remote, "", "update-ref", ref, clGit(t, remote, "", "commit-tree", tree, "-m", ref))
	}
	pins := clRefs(t, remote)
	repo := clClone(t, remote)
	for _, a := range [][]string{{"claim", "BACK-1", "--paths", "a"}, {"claims"}, {"claims", "--check", "BACK-1"}, {"release", "BACK-1"}} {
		fn := map[string]verb{"claim": runClaim, "claims": runClaims, "release": runTaskRelease}[a[0]]
		if exit, _, errb := clRun(fn, append(a[1:], "--owner", "alice", "--repo", repo)...); exit != 0 {
			t.Fatalf("%v: %d %s", a, exit, errb)
		}
	}
	for _, l := range strings.Split(pins, "\n") {
		if !strings.Contains(clRefs(t, remote), l) {
			t.Errorf("ref line changed: %s", l)
		}
	}
	clOnlyClaims(t, remote, "refs/heads/sentinel", "refs/throcken/other/x")
}

func TestClaimsInterrupted(t *testing.T) {
	clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	env, err := openClaimEnv(repo, "alice", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	task, _ := claims.ParseTyped("BACK-1")
	if _, err := claimOnce(ctx, env, task, claimInput{}); asClaimError(err).code != "interrupted" || asClaimError(err).exit != 1 {
		t.Errorf("err %v", err)
	}
	if got := clRefs(t, remote); got != "" {
		t.Errorf("remote changed: %s", got)
	}
}

func TestClaimsUsageText(t *testing.T) {
	if !strings.Contains(strings.Join(commandNames, " "), "claims") {
		t.Error("commandNames lacks claims")
	}
	if got := nearCommand("clam"); got != "claim" {
		t.Errorf("clam suggests %q", got)
	}
	var out, errb bytes.Buffer
	if exit := runMain([]string{"claims", "-h"}, nil, &out, &errb, os.Getenv); exit != 0 || !strings.Contains(errb.String(), "Usage: throcken claims") {
		t.Errorf("claims -h: %d %q", exit, errb.String())
	}
	var usage bytes.Buffer
	printUsageTo(&usage)
	if !strings.Contains(usage.String(), "\n  claims ") || !strings.Contains(usage.String(), "<task|key>") {
		t.Errorf("usage lacks claims or <task|key>:\n%s", usage.String())
	}
}

// clLeak fails if text holds a temp-dir path or a remote URL.
func clLeak(t *testing.T, what, text string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if s != "" && strings.Contains(text, s) {
			t.Errorf("%s leaks %q: %q", what, s, text)
		}
	}
	if strings.Contains(text, os.TempDir()) {
		t.Errorf("%s leaks a temp path: %q", what, text)
	}
}

func TestClaimsEnvironmentErrorIsFixed(t *testing.T) {
	raw := errors.New("fatal: unable to access 'https://user:token@example.com/x.git': " + os.TempDir() + "/repo")
	ce := asClaimError(raw)
	if ce.code != "environment" || ce.exit != 3 || ce.Error() != "git or remote failure; claim state unchanged" {
		t.Errorf("got %s/%d %q", ce.code, ce.exit, ce.Error())
	}
	clLeak(t, "environment message", ce.Error(), "token", "example.com")
}

func TestClaimsNoPathOrURLInOutput(t *testing.T) {
	clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)

	// (a) the remote is gone: listing fails in git, and the text names no path or URL.
	gone := remote + ".moved"
	if err := os.Rename(remote, gone); err != nil {
		t.Fatal(err)
	}
	exit, out, errb := clRun(runClaims, "--repo", repo)
	if exit != 3 {
		t.Errorf("(a) exit %d", exit)
	}
	clLeak(t, "(a) stdout", out, remote, repo)
	clLeak(t, "(a) stderr", errb, remote, repo)
	exit, out, errb = clRun(runClaim, "BACK-1", "--owner", "alice", "--json", "--repo", repo)
	if exit != 3 {
		t.Errorf("(a) claim exit %d", exit)
	}
	clLeak(t, "(a) claim json", out, remote, repo)
	clLeak(t, "(a) claim stderr", errb, remote, repo)
	if err := os.Rename(gone, remote); err != nil {
		t.Fatal(err)
	}

	// (b) the re-list after the write fails.
	afterWrite = func() {
		afterWrite = nil
		if err := os.Rename(remote, gone); err != nil {
			t.Error(err)
		}
	}
	exit, out, errb = clRun(runClaim, "BACK-2", "--owner", "alice", "--repo", repo)
	if exit != 3 || !strings.Contains(errb, "overlap re-check failed; run throcken claims --check bl-back-2") {
		t.Errorf("(b) exit %d stderr %q", exit, errb)
	}
	clLeak(t, "(b) stdout", out, remote, repo)
	clLeak(t, "(b) stderr", errb, remote, repo)
	if err := os.Rename(gone, remote); err != nil {
		t.Fatal(err)
	}
	afterWrite = nil

	// (c) the claim oid cannot be recorded: the git directory path is not named.
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	env, err := openClaimEnv(repo, "alice", 0)
	if err != nil {
		t.Fatal(err)
	}
	env.common = file
	task, _ := claims.ParseTyped("BACK-3")
	res, err := claimOnce(context.Background(), env, task, claimInput{})
	if err != nil || len(res.Warnings) != 1 || res.Warnings[0] != "could not record the claim oid; run throcken claims --check" {
		t.Fatalf("(c) err %v warnings %q", err, res.Warnings)
	}
	clLeak(t, "(c) warning", res.Warnings[0], file, repo)

	// (d) a rival wins after the write and the back-off release fails: the warning is fixed text.
	base := claimNow()
	other := clStore(t, remote, base.Add(-time.Hour))
	afterWrite = func() {
		afterWrite = nil
		if _, err := other.Create(context.Background(), clRec("c", "carol", base.Add(-30*time.Minute), "src/q")); err != nil {
			t.Error(err)
		}
		clGit(t, remote, "", "update-ref", "-d", "refs/throcken/claims/bl-back-4")
	}
	env, err = openClaimEnv(repo, "bob", 0)
	if err != nil {
		t.Fatal(err)
	}
	task, _ = claims.ParseTyped("BACK-4")
	res, err = claimOnce(context.Background(), env, task, claimInput{Paths: []string{"src/q/z"}})
	if err == nil {
		t.Fatal("(d) want an overlap error")
	}
	for _, w := range res.Warnings {
		if w != "the back-off release failed; run throcken claims --check" {
			t.Errorf("(d) warning %q", w)
		}
		clLeak(t, "(d) warning", w, remote, repo)
	}
	if len(res.Warnings) != 1 {
		t.Errorf("(d) warnings %q", res.Warnings)
	}
	clLeak(t, "(d) error", asClaimError(err).Error(), remote, repo)
}

// --- phase t-130b: scope, renew --mine, takeover inside claim ---

func TestClaimsUsageTextScopeRenew(t *testing.T) {
	var usage bytes.Buffer
	printUsageTo(&usage)
	for _, c := range []string{"scope", "renew"} {
		if !slices.Contains(commandNames, c) || !strings.Contains(usage.String(), "\n  "+c+" ") {
			t.Errorf("%s missing from commandNames or the usage text", c)
		}
	}
	if got := nearCommand("clam"); got != "claim" {
		t.Errorf("clam suggests %q", got)
	}
	var out, errb bytes.Buffer
	if exit := runMain([]string{"renew", "-h"}, nil, &out, &errb, os.Getenv); exit != 0 || !strings.Contains(errb.String(), "Usage: throcken renew --mine") {
		t.Errorf("renew -h: %d %q", exit, errb.String())
	}
}

func TestClaimsScopeAndRenewUsage(t *testing.T) {
	clIsolate(t)
	repo := clClone(t, clRemote(t))
	for name, c := range map[string]struct {
		fn   verb
		args []string
	}{
		"bare renew":      {runRenew, []string{}},
		"renew ttl zero":  {runRenew, []string{"--mine", "--ttl", "0s"}},
		"scope no paths":  {runScope, []string{"BACK-1"}},
		"scope no key":    {runScope, []string{"--paths", "a"}},
		"scope empty ent": {runScope, []string{"BACK-1", "--paths", "a,,b"}},
		"scope hive":      {runScope, []string{"T-5", "--paths", "a"}},
		"scope throcken":  {runScope, []string{"BACK-1", "--paths", ".throcken/x", "--owner", "alice"}},
		"scope six":       {runScope, []string{"BACK-1", "--paths", "a,b,c,d,e,f", "--owner", "alice"}},
		"scope dotdot":    {runScope, []string{"BACK-1", "--paths", "../x", "--owner", "alice"}},
	} {
		args := append(c.args, "--repo", repo)
		if exit, out, errb := clRun(c.fn, args...); exit != 2 || out != "" || errb == "" {
			t.Errorf("%s: exit %d stdout %q stderr %q", name, exit, out, errb)
		}
		if exit, j := clJ(t, c.fn, args...); exit != 2 || j.OK || (j.Error.Code != "usage" && j.Error.Code != "invalid_key") {
			t.Errorf("%s json: exit %d %+v", name, exit, j.Error)
		}
	}
	for _, c := range []struct {
		fn   verb
		args []string
	}{{runRenew, []string{"--mine", "--json", "--repo", repo, "x"}}, {runScope, []string{"BACK-1", "--paths", "a", "--json", "--repo", repo, "BACK-2"}}} {
		if exit, out, _ := clRun(c.fn, c.args...); exit != 2 || !strings.Contains(out, `"code":"usage"`) {
			t.Errorf("extra argument %q: %d %q", c.args, exit, out)
		}
	}
	if _, _, errb := clRun(runRenew, "--repo", repo); !strings.Contains(errb, "--mine") {
		t.Errorf("bare renew does not name --mine: %q", errb)
	}
}

func TestClaimsScope(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	ref := "refs/throcken/claims/bl-back-1"
	if exit, _, errb := clRun(runClaim, "BACK-1", "--owner", "Alice", "--repo", repo); exit != 0 {
		t.Fatal(errb)
	}
	sc := func(owner string, paths string) (int, string) {
		exit, _, errb := clRun(runScope, "BACK-1", "--paths", paths, "--owner", owner, "--repo", repo)
		return exit, errb
	}
	step := func(at time.Time, paths string, want []string, scoped time.Time) {
		t.Helper()
		clockSet(t, at)
		if exit, errb := sc("alice", paths); exit != 0 {
			t.Fatalf("scope %q: %d %s", paths, exit, errb)
		}
		r := clBody(t, remote, "bl-back-1")
		if !slices.Equal(r.Paths, want) || !r.ScopedAt.Equal(scoped) || r.Holder != "Alice" {
			t.Errorf("scope %q: paths %v scoped_at %v holder %q", paths, r.Paths, r.ScopedAt, r.Holder)
		}
	}
	t1, t2, t3 := base.Add(time.Minute), base.Add(2*time.Minute), base.Add(3*time.Minute)
	step(t1, "a", []string{"a"}, t1)                       // empty to [a] sets scoped_at
	step(t2, "a/b", []string{"a/b"}, t1)                   // narrowing keeps it
	step(t3, "a/b,c", []string{"a/b", "c"}, t3)            // widening resets it
	step(t3.Add(time.Minute), "", []string{}, time.Time{}) // clearing removes it
	if exit, errb := sc("bob", "x"); exit != 4 || !strings.Contains(errb, "not held by you") {
		t.Errorf("another holder: %d %q", exit, errb)
	}
	if _, j := clJ(t, runScope, "BACK-1", "--paths", "x", "--owner", "bob", "--repo", repo); j.Error.Code != "not_holder" {
		t.Errorf("code %q", j.Error.Code)
	}
	if exit, _, errb := clRun(runScope, "BACK-9", "--paths", "x", "--owner", "alice", "--repo", repo); exit != 4 || !strings.Contains(errb, "not held") {
		t.Errorf("absent key: %d %q", exit, errb)
	}
	// in grace the claim is refused and the message says renew comes first; past
	// grace it says the claim lapsed and to claim it again. No ref moves.
	before := clOID(t, remote, ref)
	expiry := clBody(t, remote, "bl-back-1").EffectiveExpiry()
	for _, row := range []struct {
		name string
		at   time.Time
		has  string
		not  string
	}{
		{"in grace", expiry.Add(claims.Grace / 2), "in grace; run throcken renew --mine first", "lapsed"},
		{"past grace", expiry.Add(claims.Grace + time.Minute), "lapsed; claim it again with throcken claim bl-back-1", "renew"},
	} {
		clockSet(t, row.at)
		exit, errb := sc("alice", "x")
		if exit != 4 || !strings.Contains(errb, row.has) || strings.Contains(errb, row.not) || clOID(t, remote, ref) != before {
			t.Errorf("%s: %d %q", row.name, exit, errb)
		}
	}
	clOnlyClaims(t, remote)
}

func TestClaimsScopeLosesAndReverts(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	other := clStore(t, remote, base.Add(-time.Hour))
	ctx := context.Background()
	if exit, _, errb := clRun(runClaim, "BACK-2", "--paths", "lib", "--owner", "bob", "--repo", repo); exit != 0 {
		t.Fatal(errb)
	}
	ref := "refs/throcken/claims/bl-back-2"
	clockSet(t, base.Add(time.Minute))

	// refused before the write: Carol already holds src/x, scoped first.
	if _, err := other.Create(ctx, clRec("c", "carol", base.Add(-time.Hour), "src/x")); err != nil {
		t.Fatal(err)
	}
	pin := clOID(t, remote, ref)
	exit, j := clJ(t, runScope, "BACK-2", "--paths", "lib,src/x/y", "--owner", "bob", "--repo", repo)
	if exit != 4 || j.Error.Code != "overlap" || !strings.Contains(j.Error.Message, "bl-c") || clOID(t, remote, ref) != pin {
		t.Fatalf("pre-check: %d %+v", exit, j.Error)
	}

	// a rival with an older scoped_at appears after the write: the scope is reverted.
	afterWrite = func() {
		afterWrite = nil
		if _, err := other.Create(ctx, clRec("d", "dave", base.Add(-30*time.Minute), "src/q")); err != nil {
			t.Error(err)
		}
	}
	exit, _, errb := clRun(runScope, "BACK-2", "--paths", "lib,src/q/z", "--owner", "bob", "--repo", repo)
	r := clBody(t, remote, "bl-back-2")
	if exit != 4 || !strings.Contains(errb, "bl-d") || !slices.Equal(r.Paths, []string{"lib"}) || !r.ScopedAt.Equal(base) {
		t.Fatalf("revert: exit %d stderr %q record %+v", exit, errb, r)
	}
	if clOID(t, remote, ref) == pin {
		t.Error("the scope write and its revert left no new commits")
	}
	if exit, _, errb := clRun(runClaims, "--check", "BACK-2", "--owner", "bob", "--repo", repo); exit != 0 {
		t.Errorf("the claim is not held after the revert: %d %s", exit, errb)
	}
	clOnlyClaims(t, remote)
}

func TestClaimsRenewMine(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	hook := filepath.Join(remote, "hooks", "pre-receive")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho x >> pushes\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := map[string]string{}
	for _, c := range [][]string{{"BACK-1", "alice", "p1"}, {"BACK-2", "alice"}, {"BACK-3", "Alice", "p3"}, {"BACK-4", "bob"}} {
		args := []string{c[0], "--owner", c[1], "--repo", repo}
		if len(c) > 2 {
			args = append(args, "--paths", c[2])
		}
		if exit, _, errb := clRun(runClaim, args...); exit != 0 {
			t.Fatal(errb)
		}
		k, _ := claims.KeyFor(claims.SourceBacklog, c[0])
		old[k] = clOID(t, remote, "refs/throcken/claims/"+k)
	}
	pushes := func() int {
		data, _ := os.ReadFile(filepath.Join(remote, "pushes"))
		return strings.Count(string(data), "x")
	}
	os.Remove(filepath.Join(remote, "pushes"))
	at := base.Add(30 * time.Minute)
	clockSet(t, at)
	exit, j := clJ(t, runRenew, "--mine", "--owner", "alice", "--repo", repo)
	if exit != 0 || !j.OK || pushes() != 1 {
		t.Fatalf("renew: exit %d ok %v pushes %d", exit, j.OK, pushes())
	}
	for k, oid := range old {
		ref := "refs/throcken/claims/" + k
		r := clBody(t, remote, k)
		if k == "bl-back-4" {
			if clOID(t, remote, ref) != oid {
				t.Error("another holder's claim was written")
			}
			continue
		}
		if clGit(t, remote, "", "rev-parse", ref+"^") != oid || !r.RenewedAt.Equal(at) || !r.ExpiresAt.Equal(at.Add(2*time.Hour)) || !r.ClaimedAt.Equal(base) {
			t.Errorf("%s: parent, renewed_at %v, expires_at %v or claimed_at %v wrong", k, r.RenewedAt, r.ExpiresAt, r.ClaimedAt)
		}
		if len(r.Paths) > 0 && !r.ScopedAt.Equal(base) {
			t.Errorf("%s: scoped_at %v not kept", k, r.ScopedAt)
		}
		if exit, _, errb := clRun(runClaims, "--check", k, "--owner", "alice", "--repo", repo); exit != 0 {
			t.Errorf("%s not held after renew: %s", k, errb)
		}
	}
	clockSet(t, at.Add(time.Minute))
	if exit, _, errb := clRun(runRenew, "--mine", "--ttl", "48h", "--owner", "alice", "--repo", repo); exit != 0 {
		t.Fatal(errb)
	}
	if r := clBody(t, remote, "bl-back-1"); r.ExpiresAt.Sub(r.RenewedAt) != 24*time.Hour {
		t.Errorf("--ttl 48h gave %v", r.ExpiresAt.Sub(r.RenewedAt))
	}
	if exit, out, _ := clRun(runRenew, "--mine", "--owner", "nobody", "--repo", repo); exit != 0 || !strings.Contains(out, "no claims held") {
		t.Errorf("no claims: %d %q", exit, out)
	}
	clOnlyClaims(t, remote)
}

func TestClaimsRenewLostAndExpired(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	for _, k := range []string{"BACK-1", "BACK-2", "BACK-3"} {
		if exit, _, errb := clRun(runClaim, k, "--owner", "alice", "--repo", repo); exit != 0 {
			t.Fatal(errb)
		}
	}
	if _, err := clStore(t, remote, base).Create(context.Background(), clRec("BACK-4", "alice", base.Add(-5*time.Hour))); err != nil {
		t.Fatal(err)
	}
	// during the first push another clone moves bl-back-1 and deletes bl-back-2.
	blob := clGit(t, remote, "x\n", "hash-object", "-w", "--stdin")
	tree := clGit(t, remote, "100644 blob "+blob+"\tf\n", "mktree")
	moved := clGit(t, remote, "", "commit-tree", tree, "-m", "moved")
	script := "#!/bin/sh\nif [ ! -e hooked ]; then\n: > hooked\nunset GIT_QUARANTINE_PATH GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES\ngit update-ref refs/throcken/claims/bl-back-1 " + moved +
		"\ngit update-ref -d refs/throcken/claims/bl-back-2\nfi\n"
	if err := os.WriteFile(filepath.Join(remote, "hooks", "pre-receive"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	clockSet(t, base.Add(time.Minute))
	exit, out, errb := clRun(runRenew, "--mine", "--owner", "alice", "--repo", repo)
	if exit != 4 || strings.Count(out, "renewed ") != 1 || !strings.Contains(out, "bl-back-3") {
		t.Errorf("exit %d stdout %q", exit, out)
	}
	for _, want := range []string{"bl-back-1: moved", "bl-back-2: gone", "bl-back-4: expired"} {
		if !strings.Contains(errb, want) {
			t.Errorf("stderr lacks %q: %q", want, errb)
		}
	}
	if r := clBody(t, remote, "bl-back-3"); !r.RenewedAt.Equal(base.Add(time.Minute)) {
		t.Errorf("the untouched claim was not renewed: %v", r.RenewedAt)
	}
}

func TestClaimsRenewBacksOffLoser(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	for _, c := range [][]string{{"BACK-5", "--paths", "src/z"}, {"BACK-6"}} {
		if exit, _, errb := clRun(runClaim, append(c, "--owner", "alice", "--repo", repo)...); exit != 0 {
			t.Fatal(errb)
		}
	}
	// Carol holds the same path with an older scoped_at, written past the checks.
	if _, err := clStore(t, remote, base).Create(context.Background(), clRec("c", "carol", base.Add(-time.Hour), "src/z")); err != nil {
		t.Fatal(err)
	}
	clockSet(t, base.Add(time.Minute))
	exit, _, errb := clRun(runRenew, "--mine", "--owner", "alice", "--repo", repo)
	log, _ := clStoreLog(t, remote)
	if exit != 4 || !strings.Contains(errb, "bl-back-5: overlap") || clOID(t, remote, "refs/throcken/claims/bl-back-5") != "" ||
		len(log) == 0 || log[0].Entry.Reason != "backed-off" || log[0].Entry.Key != "bl-back-5" {
		t.Fatalf("exit %d stderr %q log %+v", exit, errb, log)
	}
	if clOID(t, remote, "refs/throcken/claims/bl-back-6") == "" || clOID(t, remote, "refs/throcken/claims/bl-c") == "" {
		t.Error("a claim without paths, or the winner, was touched")
	}
	if r := clBody(t, remote, "bl-back-6"); !r.RenewedAt.Equal(base.Add(time.Minute)) {
		t.Errorf("the claim without paths was not renewed: %v", r.RenewedAt)
	}
}

func TestClaimsTakeoverInsideClaim(t *testing.T) {
	base := clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	ref := "refs/throcken/claims/bl-back-1"
	if exit, _, errb := clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 {
		t.Fatal(errb)
	}
	old := clOID(t, remote, ref)
	for _, d := range []time.Duration{time.Hour, 2*time.Hour + 5*time.Minute} { // live, then grace
		clockSet(t, base.Add(d))
		if _, j := clJ(t, runClaim, "BACK-1", "--owner", "bob", "--repo", repo); j.Error.Code != "already_claimed" || clOID(t, remote, ref) != old {
			t.Fatalf("at +%v: %+v", d, j.Error)
		}
	}
	at := base.Add(3 * time.Hour)
	clockSet(t, at)
	exit, out, errb := clRun(runClaim, "BACK-1", "--owner", "bob", "--repo", repo)
	log, _ := clStoreLog(t, remote)
	if exit != 0 || !strings.Contains(out, "taken over") || clGit(t, remote, "", "rev-parse", ref+"^") != old ||
		len(log) == 0 || log[0].Entry.Reason != "taken-over" || log[0].Entry.Holder != "alice" || clBody(t, remote, "bl-back-1").Holder != "bob" {
		t.Fatalf("takeover: exit %d out %q err %q log %+v", exit, out, errb, log)
	}
	// two takers race on the next lapse: one wins.
	clockSet(t, at.Add(3*time.Hour))
	var wg sync.WaitGroup
	exits := make([]int, 2)
	for i, who := range []string{"carol", "dave"} {
		wg.Add(1)
		go func(i int, who, dir string) {
			defer wg.Done()
			exits[i], _, _ = clRun(runClaim, "BACK-1", "--owner", who, "--repo", dir)
		}(i, who, clClone(t, remote))
	}
	wg.Wait()
	if exits[0]+exits[1] != 4 || (exits[0] != 0 && exits[1] != 0) {
		t.Errorf("two takers gave exits %v, want one 0 and one 4", exits)
	}
	clOnlyClaims(t, remote)
}

func TestClaimsHashShapedKeys(t *testing.T) {
	clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	for _, a := range []string{"#007", "#0", "#1234567890", "gh-007", "gh-0", "bl-Back-260", "h-ZZ"} {
		exit, j := clJ(t, runClaim, a, "--owner", "alice", "--repo", repo)
		if exit != 2 || j.Error.Code != "invalid_key" {
			t.Errorf("%s: exit %d %+v", a, exit, j.Error)
		}
		if _, ok := claimsRoute([]string{a}); !ok {
			t.Errorf("%s must still route to the new layer to be refused there", a)
		}
	}
	for _, a := range []string{"#123", "gh-9", "bl-back-260", "BACK-260"} {
		if _, err := typedTask(a); err != nil {
			t.Errorf("%s: %v", a, err)
		}
	}
	if got := clRefs(t, remote); got != "" {
		t.Errorf("a refused key wrote %s", got)
	}
}

func TestClaimsEnvironmentTypedErrors(t *testing.T) {
	clIsolate(t)
	notRepo := t.TempDir()
	exit, _, errb := clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", notRepo)
	if exit != 3 || !strings.Contains(errb, "is not a git repository") || !strings.Contains(errb, notRepo) {
		t.Errorf("not a repo: %d %q", exit, errb)
	}
	// The message is notRepoError's own text: the passed dir twice and nothing
	// else, so no other path, no "://" and no "@" can ride along.
	wantMsg := notRepo + " is not a git repository (run it inside your repo or pass --repo " + notRepo + ")"
	if want := "throcken claim: " + wantMsg + "\n"; errb != want {
		t.Errorf("not a repo message:\n got %q\nwant %q", errb, want)
	}
	if strings.Count(errb, notRepo) != 2 || strings.Contains(errb, "://") || strings.Contains(errb, "@") {
		t.Errorf("not a repo message holds more than the passed dir: %q", errb)
	}
	repo := clClone(t, clRemote(t))
	cfg := filepath.Join(repo, ".throcken", "control")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "config.yaml"), []byte("version: 1\nforge:\n  provider: github\n  remote: upstream\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	exit, _, errb = clRun(runClaims, "--repo", repo)
	if exit != 3 || !strings.Contains(errb, `remote "upstream" does not exist`) || !strings.Contains(errb, "git remote add upstream <url>") ||
		strings.Contains(errb, "empty string") || strings.Contains(errb, "git or remote failure") {
		t.Errorf("missing remote: %d %q", exit, errb)
	}
	clLeak(t, "missing remote", errb, repo)
}

func TestClaimsAlreadyHeldRecordsOID(t *testing.T) {
	clIsolate(t)
	remote := clRemote(t)
	repo := clClone(t, remote)
	if exit, _, errb := clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 {
		t.Fatal(errb)
	}
	env, err := openClaimEnv(repo, "alice", 0)
	if err != nil {
		t.Fatal(err)
	}
	env.forget("bl-back-1")
	if exit, _, _ := clRun(runClaims, "--check", "BACK-1", "--owner", "alice", "--repo", repo); exit != 4 {
		t.Fatal("setup: --check should fail without the record")
	}
	if exit, out, errb := clRun(runClaim, "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 || !strings.Contains(out, "already held") {
		t.Fatalf("already held: %d %q %q", exit, out, errb)
	}
	if exit, _, errb := clRun(runClaims, "--check", "BACK-1", "--owner", "alice", "--repo", repo); exit != 0 {
		t.Errorf("--check after already_held: %d %q", exit, errb)
	}
}
