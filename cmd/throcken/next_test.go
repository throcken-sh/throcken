// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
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
	"syscall"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/source"
	"github.com/throcken-sh/throcken/internal/claims/store"
	"github.com/throcken-sh/throcken/internal/comb"
	"github.com/throcken-sh/throcken/internal/forge"
	"github.com/throcken-sh/throcken/internal/layout"
)

// nxLister answers OpenIssues from a fixed list.
type nxLister struct {
	list forge.IssueList
	err  error
}

func (l nxLister) OpenIssues(context.Context) (forge.IssueList, error) { return l.list, l.err }

var nxTokens = map[string]string{"GITHUB_TOKEN": "t", "GITHUB_REPOSITORY": "o/r"}

// nxVerb is runNext with a fixed environment.
func nxVerb(env map[string]string) verb {
	return func(a []string, o, e io.Writer) int {
		return runNext(a, o, e, func(k string) string { return env[k] })
	}
}

// nxIssues replaces the issue lister for the test.
func nxIssues(t *testing.T, err error, issues ...forge.Issue) {
	t.Helper()
	old := newIssueLister
	newIssueLister = func(repository, token string) (source.IssueLister, error) {
		return nxLister{forge.IssueList{Issues: issues}, err}, nil
	}
	t.Cleanup(func() { newIssueLister = old })
}

type nxOut struct {
	OK          bool                 `json:"ok"`
	Task        json.RawMessage      `json:"task"`
	Claimed     *claimRowJSON        `json:"claimed"`
	Tried       []tryRecord          `json:"tried"`
	Skipped     []nextSkip           `json:"skipped"`
	Truncated   bool                 `json:"truncated"`
	SourceSkips []nextSourceSkipJSON `json:"source_skips"`
	Warnings    []string             `json:"warnings"`
	Error       struct {
		Code string `json:"code"`
		Exit int    `json:"exit"`
	} `json:"error"`
}

// key is the key of the chosen task, or the last key a failure names.
func (o nxOut) key() string {
	var t nextTaskJSON
	if json.Unmarshal(o.Task, &t) == nil && t.Key != "" {
		return t.Key
	}
	var s string
	_ = json.Unmarshal(o.Task, &s)
	return s
}

func (o nxOut) skipped(key string) string {
	for _, s := range o.Skipped {
		if s.Key == key {
			return s.Reason
		}
	}
	return ""
}

// nxJ runs next with --json and decodes the one line it printed.
func nxJ(t *testing.T, v verb, args ...string) (int, nxOut, string) {
	t.Helper()
	exit, out, errb := clRun(v, append([]string{"--json"}, args...)...)
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("want one JSON line, got %q (stderr %q)", out, errb)
	}
	var j nxOut
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	return exit, j, errb
}

func nxBL(id, title string, extra ...string) string {
	return "---\n" + strings.Join(append([]string{"id: " + id, "title: " + title, "status: To Do"}, extra...), "\n") + "\n---\n\nbody\n"
}

func nxHive(n int) string {
	return fmt.Sprintf("# T-%d: Hive %d\n\n- **Stage:** ready\n", n, n)
}

// nxFix is a remote with a default branch, a writer clone that pushes to it and
// sentinel refs that must never move.
type nxFix struct {
	remote, writer string
	base           time.Time
	sentinels      map[string]string
}

func nxFixture(t *testing.T, files map[string]string) *nxFix {
	t.Helper()
	base := clIsolate(t)
	t.Setenv("GITHUB_TOKEN", "")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "Fixture")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "fixture@example.com")
	}
	oldOrder, oldClaim := slices.Clone(defaultNextOrder), claimTask
	t.Cleanup(func() { defaultNextOrder, claimTask, afterPick = oldOrder, oldClaim, nil })
	remote := clRemote(t)
	clGit(t, remote, "", "symbolic-ref", "HEAD", "refs/heads/main")
	writer := dispatchRepo(t)
	clGit(t, writer, "", "remote", "add", "origin", remote)
	cfgPath := filepath.Join(writer, ".throcken/control/config.yaml")
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(strings.Replace(string(cfg), "forge:\n", "forge:\n  remote: origin\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &nxFix{remote: remote, writer: writer, base: base}
	f.commit(t, files)
	clGit(t, writer, "", "push", "-q", "origin", "main:refs/heads/sentinel", "main:refs/throcken/other/x")
	f.sentinels = map[string]string{}
	for _, ref := range []string{"refs/heads/sentinel", "refs/throcken/other/x"} {
		f.sentinels[ref] = clOID(t, remote, ref)
	}
	return f
}

// commit writes files (an empty content removes the path) and pushes main.
func (f *nxFix) commit(t *testing.T, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(f.writer, filepath.FromSlash(rel))
		if body == "" {
			clGit(t, f.writer, "", "rm", "-rq", "--ignore-unmatch", rel)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	clGit(t, f.writer, "", "add", "-A")
	clGit(t, f.writer, "", "commit", "-q", "--allow-empty", "-m", "fixture")
	clGit(t, f.writer, "", "push", "-q", "origin", "main")
}

func (f *nxFix) clone(t *testing.T) string { return clClone(t, f.remote) }

// hold writes a claim for task, held by holder, claimed at at.
func (f *nxFix) hold(t *testing.T, task, holder string, at time.Time, paths ...string) {
	t.Helper()
	if _, err := clStore(t, f.remote, at).Create(context.Background(), clRec(task, holder, at, paths...)); err != nil {
		t.Fatal(err)
	}
}

// lease writes a live hive lease on T-<n> the way today's throcken claim does.
func (f *nxFix) lease(t *testing.T, n int, dirs string) {
	t.Helper()
	exit, _, errb := clRun(runClaim, fmt.Sprintf("T-%d", n), "--dirs", dirs, "--gate", "full", "--owner", "alice", "--repo", f.writer)
	if exit != 0 {
		t.Fatalf("hive claim: %d %s", exit, errb)
	}
}

// check12 is G12: only claim refs besides the sentinels, and the sentinels keep their oids.
func (f *nxFix) check12(t *testing.T) {
	t.Helper()
	clOnlyClaims(t, f.remote, "refs/heads/main", "refs/heads/sentinel", "refs/throcken/other/x")
	for ref, oid := range f.sentinels {
		if got := clOID(t, f.remote, ref); got != oid {
			t.Errorf("%s moved: %s to %s", ref, oid, got)
		}
	}
}

func (f *nxFix) claimRefs(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, l := range strings.Split(clRefs(t, f.remote), "\n") {
		if ref, _, _ := strings.Cut(l, " "); strings.HasPrefix(ref, "refs/throcken/claims/") {
			out = append(out, ref)
		}
	}
	return out
}

func nxBacklog(n int) map[string]string {
	files := map[string]string{}
	for i := 1; i <= n; i++ {
		files[fmt.Sprintf("backlog/tasks/back-%d.md", i)] = nxBL(fmt.Sprintf("BACK-%d", i), fmt.Sprintf("Task %d", i))
	}
	return files
}

func nxTask(key, src string, paths ...string) source.Task {
	t := source.Task{Candidate: claims.Candidate{Key: key, Source: src, ID: key}}
	if len(paths) > 0 {
		t.Paths = paths
	}
	return t
}

// longIDTask is a Backlog.md task whose id is n bytes, offered under an h- key.
func longIDTask(n int) source.Task {
	id := strings.Repeat("x", n)
	return source.Task{Candidate: claims.Candidate{Key: "h-" + id, Source: "backlog", ID: id}}
}

// P1
func TestNextSelectTable(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	recs := []claims.Record{
		clRec("a", "bob", now.Add(-10*time.Minute)),            // live
		clRec("b", "bob", now.Add(-2*time.Hour-5*time.Minute)), // in grace
		clRec("c", "bob", now.Add(-5*time.Hour)),               // past expiry and grace
		clRec("x", "bob", now.Add(-10*time.Minute), "src/x"),   // scoped
		// the caller's own claim on a GitHub issue
		{V: 1, Key: "gh-5", Source: claims.SourceGitHub, Task: "5", Holder: "me", Lead: "l", Workers: []string{}, Paths: []string{}, ClaimedAt: now, RenewedAt: now, ExpiresAt: now.Add(time.Hour)},
	}
	leases := []comb.Lease{{TicketID: "T-9", KeeperID: "kay", Directories: []string{"src/h"}, ClaimedAt: now, ExpiresAt: now.Add(time.Hour)}}
	held := claims.HeldClaims(now, recs, leases)
	snap := store.Snapshot{Bad: []store.Bad{{Key: "bl-d", Rule: "claim: bad\x1b"}}}
	rows := []struct {
		task source.Task
		want string
	}{
		{nxTask("bl-a", "backlog"), "held"},
		{nxTask("bl-b", "backlog"), "held"},
		{nxTask("bl-c", "backlog"), ""},
		{nxTask("ticket-9", "hive"), "held"},
		{nxTask("gh-5", "github"), "held"},
		{nxTask("bl-d", "backlog"), "bad_ref"},
		{nxTask("bl-p1", "backlog", "src/x/y"), "overlap"},
		{nxTask("bl-p2", "backlog", "src/xy"), ""},
		{nxTask("bl-p3", "backlog"), ""},
		{nxTask("bl-p4", "backlog", "src/q"), ""},
		{nxTask("ticket-20", "hive"), ""},
		{nxTask("ticket-21", "hive", "src/x/y"), "overlap"}, // a hive task with paths is skipped like any other
		{longIDTask(250), "bad_task"},
		{longIDTask(claims.MaxTaskBytes), ""},
		{longIDTask(claims.MaxTaskBytes + 1), "bad_task"},
	}
	var tasks []source.Task
	for _, r := range rows {
		tasks = append(tasks, r.task)
	}
	offered, skips := selectNext(tasks, snap, held, nextOpts{})
	got := map[string]string{}
	for _, s := range skips {
		got[s.Key] = s.Reason
	}
	for _, r := range rows {
		if got[r.task.Key] != r.want {
			t.Errorf("%s: reason %q, want %q", r.task.Key, got[r.task.Key], r.want)
		}
	}
	if len(offered)+len(skips) != len(rows) {
		t.Errorf("offered %d + skipped %d != %d", len(offered), len(skips), len(rows))
	}
	for i := 1; i < len(offered); i++ { // the order given is kept
		if slices.IndexFunc(tasks, func(x source.Task) bool { return x.Key == offered[i-1].Key }) > slices.IndexFunc(tasks, func(x source.Task) bool { return x.Key == offered[i].Key }) {
			t.Error("offered tasks reordered")
		}
	}
	for _, s := range skips {
		if s.Key == "bl-d" && s.Note != snap.Bad[0].Rule {
			t.Errorf("bad_ref note %q", s.Note)
		}
	}
}

// P2
func TestNextFilters(t *testing.T) {
	mk := func(key, src string, labels []string, paths ...string) source.Task {
		x := nxTask(key, src, paths...)
		x.Labels = labels
		x.Title = "title " + key
		return x
	}
	tasks := []source.Task{
		mk("bl-a", "backlog", []string{"Bug", "ui"}), mk("bl-b", "backlog", []string{"bug"}), mk("gh-1", "github", nil),
		mk("gh-2", "github", nil, "src/a"), mk("gh-3", "github", nil, "other/z"), mk("ticket-4", "hive", nil),
	}
	keys := func(o nextOpts) (string, []nextSkip) {
		offered, skips := selectNext(tasks, store.Snapshot{}, nil, o)
		var ks []string
		for _, x := range offered {
			ks = append(ks, x.Key)
		}
		return strings.Join(ks, " "), skips
	}
	if got, _ := keys(nextOpts{labels: []string{"BUG", "ui"}}); got != "bl-a" {
		t.Errorf("--label BUG --label ui: %q", got)
	}
	if got, _ := keys(nextOpts{labels: []string{"bug"}}); got != "bl-a bl-b" {
		t.Errorf("--label bug: %q", got)
	}
	if got, _ := keys(nextOpts{sources: []string{"github"}}); got != "gh-1 gh-2 gh-3" {
		t.Errorf("--source github: %q", got)
	}
	got, skips := keys(nextOpts{paths: []string{"src"}})
	if got != "bl-a bl-b gh-1 gh-2 ticket-4" {
		t.Errorf("--paths src: %q", got)
	}
	for _, s := range skips {
		if s.Key != "gh-3" || s.Reason != "paths" || strings.Contains(s.Note+s.Key+s.Reason, "title") {
			t.Errorf("skip %+v", s)
		}
	}
}

// P3
func TestNextUsage(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	v := nxVerb(nxTokens)
	bad := [][]string{{"--source", "jira"}, {"foo"}, {"--paths", "a,b,c,d,e,f"}, {"--paths", ".throcken/x"}, {"--paths", "a,,b"}, {"--paths", ",a"},
		{"--label", "a", "--label", "b", "--label", "c", "--label", "d", "--label", "e", "--label", "f"}, {"--label", ""}, {"--max-per-holder", "-1"}}
	for _, a := range bad {
		exit, out, errb := clRun(v, a...)
		if exit != 2 || out != "" || errb == "" {
			t.Errorf("%q: exit %d stdout %q stderr %q", a, exit, out, errb)
		}
		if exit, j, _ := nxJ(t, v, a...); exit != 2 || j.Error.Code != "usage" || j.OK {
			t.Errorf("%q --json: exit %d %+v", a, exit, j.Error)
		}
	}
	exit, out, errb := clRun(v, "--bogus")
	if exit != 2 || out != "" || !strings.Contains(errb, "Usage: throcken next") {
		t.Errorf("flag parse: %d %q %q", exit, out, errb)
	}
	op := f.clone(t) // no keeper_id here
	exit, _, errb = clRun(v, "--claim", "--repo", op)
	if exit != 2 || !strings.Contains(errb, "no claim owner") || len(f.claimRefs(t)) != 0 {
		t.Errorf("--claim without a holder: %d %q", exit, errb)
	}
	if exit, j, _ := nxJ(t, v, "--claim", "--repo", op); exit != 2 || j.OK || j.Error.Code != "usage" {
		t.Errorf("--claim without a holder --json: %d %+v", exit, j.Error)
	}
	if exit, out, errb := clRun(v, "--repo", op, "--source", "backlog"); exit != 0 || !strings.HasPrefix(out, "bl-back-1 backlog Task 1") {
		t.Errorf("read-only without a holder: %d %q %q", exit, out, errb)
	}
	f.check12(t)
}

// P4
func TestNextClaimTries(t *testing.T) {
	task := func(i int, src string) source.Task { return nxTask(fmt.Sprintf("bl-%d", i), src) }
	var list []source.Task
	for i := 1; i <= 8; i++ {
		list = append(list, task(i, "backlog"))
	}
	codes := []error{cerr("already_claimed", 4, "x"), cerr("overlap", 4, "x"), cerr("lost", 4, "x"), cerr("expired", 4, "x"), cerr("bad_ref", 4, "x")}
	var tried []string
	res, rec, err := claimTries(list, func(x source.Task) error {
		tried = append(tried, x.Key)
		return codes[len(tried)-1]
	})
	if res != nil || err != nil || len(rec) != 5 || len(tried) != 5 || slices.Contains(tried, "bl-6") {
		t.Fatalf("five codes: %v %v %v %v", res, rec, err, tried)
	}
	for i, c := range []string{"already_claimed", "overlap", "lost", "expired", "bad_ref"} {
		if rec[i].Code != c {
			t.Errorf("record %d: %+v", i, rec[i])
		}
	}
	stops := map[string]error{"holder_cap": claims.ErrHolderCap, "usage": usageError("u"), "environment": cerr("environment", 3, "e"),
		"interrupted": context.Canceled, "plain": errors.New("boom")}
	for name, e := range stops {
		n := 0
		res, rec, err := claimTries(list, func(source.Task) error { n++; return e })
		want := cmpCode(name)
		if res != nil || err == nil || n != 1 || len(rec) != 1 || rec[0].Code != want {
			t.Errorf("%s: res %v err %v tries %d rec %v", name, res, err, n, rec)
		}
	}
	res, rec, err = claimTries(list, func(x source.Task) error {
		if x.Key == "bl-3" {
			return nil
		}
		return codes[0]
	})
	if res == nil || res.Task.Key != "bl-3" || len(rec) != 2 || err != nil {
		t.Errorf("win on third: %v %v %v", res, rec, err)
	}
	hiveFirst := append([]source.Task{nxTask("ticket-1", "hive")}, list[:2]...)
	var got []string
	res, _, _ = claimTries(hiveFirst, func(x source.Task) error { got = append(got, x.Key); return nil })
	if res == nil || res.Task.Key != "bl-1" || !slices.Equal(got, []string{"bl-1"}) {
		t.Errorf("hive first: %v %v", res, got)
	}
	for _, l := range [][]source.Task{nil, {nxTask("ticket-1", "hive"), nxTask("ticket-2", "hive")}} {
		res, rec, err := claimTries(l, func(source.Task) error { t.Error("tried"); return nil })
		if res != nil || len(rec) != 0 || err != nil {
			t.Errorf("nothing: %v %v %v", res, rec, err)
		}
	}
}

func cmpCode(name string) string {
	if name == "plain" {
		return "environment"
	}
	return name
}

// P5
func TestNextHostileText(t *testing.T) {
	evil := "e\x1b[31mv\nil x\x00y"
	f := nxFixture(t, map[string]string{})
	nxIssues(t, nil, forge.Issue{Number: 3, Title: evil, Body: "Paths: src/e", Labels: []string{"priority: p0"}, CreatedAt: f.base})
	op := f.clone(t)
	exit, out, errb := clRun(nxVerb(nxTokens), "--repo", op)
	if exit != 0 || strings.Count(out, "\n") != 1 || !strings.HasPrefix(out, "gh-3 github ") {
		t.Fatalf("text: %d %q %q", exit, out, errb)
	}
	for _, s := range []string{"\x1b", "\x00", " ", "\r"} {
		if strings.Contains(out+errb, s) {
			t.Errorf("raw %q in the text output", s)
		}
	}
	exit, j, _ := nxJ(t, nxVerb(nxTokens), "--repo", op)
	if exit != 0 || j.key() != "gh-3" {
		t.Fatalf("json: %d %+v", exit, j)
	}
	if got := taskLine(source.Task{Candidate: claims.Candidate{Key: "k\x1b", Source: "s\n"}, Title: evil, Paths: []string{"p "}}); strings.ContainsAny(got, "\x1b\n\x00 ") {
		t.Errorf("taskLine %q", got)
	}
	data, _ := json.Marshal(nextJSON{Skipped: []nextSkip{{"k\x1b", "bad_ref", evil}}, Warnings: []string{evil}})
	if strings.ContainsAny(string(data), "\x1b\n\x00 ") {
		t.Errorf("json %q", data)
	}
	var w strings.Builder
	taskOut{"next", false, io.Discard, &w}.warn([]string{evil})
	if strings.Count(w.String(), "\n") != 1 || strings.ContainsAny(w.String(), "\x1b\x00 ") {
		t.Errorf("warn %q", w.String())
	}
}

// P6
func TestNextUsageText(t *testing.T) {
	var usage strings.Builder
	printUsageTo(&usage)
	if !strings.Contains(usage.String(), "\n  next ") || !slices.Contains(commandNames, "next") || nearCommand("nxt") != "next" {
		t.Errorf("usage lacks next: %s", usage.String())
	}
	var out, errb strings.Builder
	if exit := runMain([]string{"next", "-h"}, nil, &out, &errb, os.Getenv); exit != 0 || !strings.Contains(errb.String(), "Usage: throcken next") {
		t.Errorf("next -h: %d %q", exit, errb.String())
	}
}

// P7
func TestNextSourcesAndTokens(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	op := f.clone(t)
	nxIssues(t, nil, forge.Issue{Number: 7, Title: "Seven", Labels: []string{"priority: p0"}, CreatedAt: f.base})
	exit, j, _ := nxJ(t, nxVerb(nil), "--repo", op)
	skips := 0
	for _, w := range j.Warnings {
		if strings.Contains(w, "github") {
			skips++
		}
	}
	if exit != 0 || j.key() != "bl-back-1" || skips != 1 {
		t.Errorf("no token: %d %q %v", exit, j.key(), j.Warnings)
	}
	if exit, j, _ := nxJ(t, nxVerb(nil), "--repo", op, "--source", "github"); exit != 3 || j.Error.Code != "environment" {
		t.Errorf("--source github with no token: %d %+v", exit, j.Error)
	}
	if exit, j, _ := nxJ(t, nxVerb(nxTokens), "--repo", op); exit != 0 || j.key() != "gh-7" || len(j.Warnings) != 0 {
		t.Errorf("token: %d %q %v", exit, j.key(), j.Warnings)
	}
	nxIssues(t, errors.New("secret lister text"))
	exit, j, errb := nxJ(t, nxVerb(nxTokens), "--repo", op)
	if exit != 0 || j.key() != "bl-back-1" || len(j.Warnings) != 1 || !strings.Contains(j.Warnings[0], "github") || strings.Contains(errb+j.Warnings[0], "secret") {
		t.Errorf("lister error: %d %q %v %q", exit, j.key(), j.Warnings, errb)
	}
	if exit, j, _ := nxJ(t, nxVerb(nxTokens), "--repo", op, "--source", "github"); exit != 3 || j.Error.Code != "environment" {
		t.Errorf("every source failing: %d %+v", exit, j.Error)
	}
	f.check12(t)
}

// The no-hive note of the T-142 phase t-142c review: no .throcken/hive/tasks, no hive warning.
func TestNextNoHiveTasks(t *testing.T) {
	files := nxBacklog(2)
	files[".throcken/hive/tasks/T-023.md"], files[".throcken/hive/tasks/T-024.md"], files[".throcken/hive/tasks/T-025.md"] = "", "", ""
	f := nxFixture(t, files)
	if out := clGit(t, f.writer, "", "ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(out, ".throcken/hive/tasks") {
		t.Fatalf("fixture still has a hive: %s", out)
	}
	nxIssues(t, nil)
	exit, j, errb := nxJ(t, nxVerb(nxTokens), "--repo", f.clone(t))
	if exit != 0 || j.key() != "bl-back-1" || len(j.Warnings) != 0 || len(j.SourceSkips) != 0 || strings.Contains(errb, "hive") {
		t.Errorf("exit %d key %q warnings %v skips %v stderr %q", exit, j.key(), j.Warnings, j.SourceSkips, errb)
	}
	if exit, j, _ := nxJ(t, nxVerb(nxTokens), "--repo", f.clone(t), "--source", "hive"); exit != 0 || j.key() != "" || len(j.Warnings) != 0 {
		t.Errorf("--source hive: %d %q %v", exit, j.key(), j.Warnings)
	}
}

// G1
func TestNextOrderEndToEnd(t *testing.T) {
	files := map[string]string{
		"backlog/tasks/back-1.md":      nxBL("BACK-1", "One", "priority: high"),
		"backlog/tasks/back-2.md":      nxBL("BACK-2", "Two", "priority: medium"),
		"backlog/tasks/back-3.md":      nxBL("BACK-3", "Three"),
		"backlog/tasks/back-4.md":      nxBL("BACK-4", "Four", "priority: low"),
		"backlog/tasks/back-5.md":      nxBL("BACK-5", "Five"),
		"backlog/tasks/back-6.md":      nxBL("BACK-6", "Six", "priority: high"),
		"backlog/tasks/back-7.md":      nxBL("BACK-7", "Seven", "priority: high"),
		".throcken/hive/tasks/T-9.md":  nxHive(9),
		".throcken/hive/tasks/T-20.md": nxHive(20),
	}
	f := nxFixture(t, files)
	f.lease(t, 9, "src/h")
	f.hold(t, "BACK-5", "bob", f.base.Add(-10*time.Minute))            // live
	f.hold(t, "BACK-6", "bob", f.base.Add(-2*time.Hour-5*time.Minute)) // in grace
	f.hold(t, "BACK-7", "bob", f.base.Add(-5*time.Hour))               // expired past grace
	nxIssues(t, nil,
		forge.Issue{Number: 10, Title: "Ten", Labels: []string{"priority: p0"}, CreatedAt: f.base},
		forge.Issue{Number: 11, Title: "Eleven", CreatedAt: f.base},
		forge.Issue{Number: 12, Title: "Twelve", Labels: []string{"Priority: P2"}, CreatedAt: f.base})
	v := nxVerb(nxTokens)
	op := f.clone(t)
	exit, j, _ := nxJ(t, v, "--repo", op)
	if exit != 0 || j.key() != "gh-10" {
		t.Fatalf("first: %d %q", exit, j.key())
	}
	for k, r := range map[string]string{"bl-back-5": "held", "bl-back-6": "held", "ticket-9": "held"} {
		if j.skipped(k) != r {
			t.Errorf("%s skipped as %q, want %q", k, j.skipped(k), r)
		}
	}
	if j.skipped("bl-back-7") != "" {
		t.Error("the expired claim is not offered")
	}
	want := []string{"gh-10", "bl-back-1", "bl-back-7", "bl-back-2", "gh-12", "bl-back-4", "bl-back-3", "gh-11"}
	var got []string
	for range want {
		exit, j, errb := nxJ(t, v, "--claim", "--owner", "carol", "--max-per-holder", "20", "--repo", op)
		if exit != 0 || j.Claimed == nil {
			t.Fatalf("claim %d: %d %q", len(got), exit, errb)
		}
		got = append(got, j.Claimed.Key)
	}
	if !slices.Equal(got, want) {
		t.Errorf("order\n got %v\nwant %v", got, want)
	}
	if exit, j, _ := nxJ(t, v, "--repo", op); exit != 0 || j.key() != "ticket-20" {
		t.Errorf("last: %d %q", exit, j.key())
	}
	f.check12(t)
}

// nxShim puts a git script first on PATH that logs its arguments, and returns the log.
func nxShim(t *testing.T) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := fmt.Sprintf("#!/bin/sh\necho \"$@\" >> %q\nexec %q \"$@\"\n", log, real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func nxCount(t *testing.T, log, sub string) (n, total int) {
	t.Helper()
	data, _ := os.ReadFile(log)
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if l == "" {
			continue
		}
		total++
		if slices.Contains(strings.Fields(l), sub) {
			n++
		}
	}
	return n, total
}

// G2
func TestNextOneLsRemote(t *testing.T) {
	files := nxBacklog(20)
	for i := 100; i < 120; i++ {
		files[fmt.Sprintf(".throcken/hive/tasks/T-%d.md", i)] = nxHive(i)
	}
	f := nxFixture(t, files)
	var issues []forge.Issue
	for i := 1; i <= 20; i++ {
		issues = append(issues, forge.Issue{Number: i, Title: fmt.Sprintf("Issue %d", i), CreatedAt: f.base})
	}
	nxIssues(t, nil, issues...)
	op := f.clone(t)
	log := nxShim(t)
	exit, j, errb := nxJ(t, nxVerb(nxTokens), "--repo", op)
	n, total := nxCount(t, log, "ls-remote")
	if exit != 0 || j.key() == "" || n != 1 || total > 30 {
		t.Fatalf("next: exit %d key %q ls-remote %d of %d git calls %q", exit, j.key(), n, total, errb)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	exit, j, errb = nxJ(t, nxVerb(nxTokens), "--repo", op, "--claim", "--owner", "alice", "--source", "backlog")
	if n, total = nxCount(t, log, "ls-remote"); exit != 0 || j.Claimed == nil || n != 3 {
		t.Fatalf("next --claim: exit %d ls-remote %d of %d %q", exit, n, total, errb)
	}
	f.check12(t)
}

// G3
func TestNextReadsDefaultBranchNotWorkingTree(t *testing.T) {
	f := nxFixture(t, map[string]string{
		"backlog/tasks/a.md": nxBL("A", "Alpha", "priority: medium"),
		"backlog/tasks/b.md": nxBL("B", "Beta", "priority: low"),
	})
	op := f.clone(t)
	clGit(t, op, "", "fetch", "-q", "origin", "main")
	clGit(t, op, "", "checkout", "-q", "-B", "main", "FETCH_HEAD")
	clGit(t, op, "", "rm", "-q", "backlog/tasks/b.md")
	if err := os.WriteFile(filepath.Join(op, "backlog/tasks/a.md"), []byte(strings.Replace(nxBL("A", "Alpha", "priority: medium"), "To Do", "Done", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	clGit(t, op, "", "commit", "-q", "-a", "-m", "stale")
	if err := os.WriteFile(filepath.Join(op, "backlog/tasks/c.md"), []byte(nxBL("C", "Gamma", "priority: high")), 0o644); err != nil {
		t.Fatal(err)
	}
	f.commit(t, map[string]string{"backlog/tasks/d.md": nxBL("D", "Delta", "priority: low")})
	v := nxVerb(nil)
	var got []string
	for i := 0; i < 4; i++ {
		exit, j, errb := nxJ(t, v, "--claim", "--owner", "alice", "--source", "backlog", "--repo", op)
		if i == 3 {
			if exit != 4 || j.Error.Code != "nothing_to_claim" {
				t.Errorf("fourth: %d %+v %q", exit, j.Error, errb)
			}
			break
		}
		if exit != 0 {
			t.Fatalf("claim %d: %d %q", i, exit, errb)
		}
		got = append(got, j.Claimed.Key)
	}
	if !slices.Equal(got, []string{"bl-a", "bl-b", "bl-d"}) {
		t.Errorf("offered %v", got)
	}
	f.check12(t)
}

// G4
func TestNextWritesNothingWithoutClaim(t *testing.T) {
	f := nxFixture(t, nxBacklog(3))
	f.hold(t, "BACK-1", "bob", f.base.Add(-10*time.Minute))
	nxIssues(t, nil, forge.Issue{Number: 4, Title: "Four", CreatedAt: f.base})
	before := clRefs(t, f.remote)
	op := f.clone(t)
	for _, a := range [][]string{{}, {"--json"}, {"--source", "backlog", "--label", "x"}} {
		if exit, _, errb := clRun(nxVerb(nxTokens), append(a, "--repo", op)...); exit != 0 {
			t.Fatalf("%q: %d %q", a, exit, errb)
		}
	}
	if got := clRefs(t, f.remote); got != before {
		t.Errorf("refs changed:\n%s\n%s", before, got)
	}
	f.check12(t)
}

// G5
func TestNextClaimRoundTrip(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	nxIssues(t, nil, forge.Issue{Number: 5, Title: "Issue five", Body: "Paths: src/gh", Labels: []string{"priority: p0"}, CreatedAt: f.base})
	v := nxVerb(nxTokens)
	op := f.clone(t)
	exit, j, errb := nxJ(t, v, "--claim", "--owner", "alice", "--repo", op)
	if exit != 0 || j.Claimed == nil || j.Claimed.Key != "gh-5" || j.key() != "gh-5" || len(j.Tried) != 0 {
		t.Fatalf("alice: %d %+v %q", exit, j, errb)
	}
	if refs := f.claimRefs(t); !slices.Equal(refs, []string{"refs/throcken/claims/gh-5"}) {
		t.Fatalf("refs %v", refs)
	}
	rec := clBody(t, f.remote, "gh-5")
	if rec.Holder != "alice" || rec.Title != "Issue five" || !slices.Equal(rec.Paths, []string{"src/gh"}) {
		t.Errorf("record %+v", rec)
	}
	if _, l := clJ(t, runClaims, "--repo", op); len(l.Claims) != 1 || l.Claims[0].Key != "gh-5" {
		t.Errorf("claims: %+v", l.Claims)
	}
	if exit, j, _ := nxJ(t, v, "--repo", op); exit != 0 || j.key() != "bl-back-1" {
		t.Errorf("second pick %d %q", exit, j.key())
	}
	exit, out, errb := clRun(v, "--claim", "--owner", "bob", "--repo", f.clone(t))
	if exit != 0 || !strings.HasPrefix(out, "bl-back-1 backlog Task 1") || !strings.Contains(out, "claimed bl-back-1 for bob") {
		t.Errorf("bob: %d %q %q", exit, out, errb)
	}
	if rec := clBody(t, f.remote, "bl-back-1"); rec.Holder != "bob" || rec.Title != "Task 1" || len(rec.Paths) != 0 {
		t.Errorf("bob's record %+v", rec)
	}
	f.check12(t)
}

// G6
func TestNextRace(t *testing.T) {
	f := nxFixture(t, nxBacklog(8))
	v := nxVerb(nil)
	rival := func(n int) {
		for i := 1; i <= n; i++ {
			f.hold(t, fmt.Sprintf("BACK-%d", i), "bob", f.base.Add(-time.Minute))
		}
	}
	afterPick = func() { afterPick = nil; rival(1) }
	exit, j, errb := nxJ(t, v, "--claim", "--owner", "alice", "--source", "backlog", "--repo", f.clone(t))
	if exit != 0 || j.Claimed == nil || j.Claimed.Key != "bl-back-2" || len(j.Tried) != 1 || j.Tried[0] != (tryRecord{"bl-back-1", "already_claimed", "bob"}) {
		t.Fatalf("one rival: %d %+v %q", exit, j, errb)
	}
	if rec := clBody(t, f.remote, "bl-back-1"); rec.Holder != "bob" {
		t.Errorf("rival ref touched: %+v", rec)
	}
	f = nxFixture(t, nxBacklog(8))
	afterPick = func() { afterPick = nil; rival(5) }
	exit, j, errb = nxJ(t, v, "--claim", "--owner", "alice", "--source", "backlog", "--repo", f.clone(t))
	if exit != 4 || j.Error.Code != "nothing_to_claim" || len(j.Tried) != 5 || j.Claimed != nil {
		t.Fatalf("five rivals: %d %+v %q", exit, j, errb)
	}
	if len(f.claimRefs(t)) != 5 || clOID(t, f.remote, "refs/throcken/claims/bl-back-6") != "" {
		t.Errorf("refs %v", f.claimRefs(t))
	}
	f.check12(t)
}

// G7
func TestNextBackOffTriesNext(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	nxIssues(t, nil, forge.Issue{Number: 1, Title: "One", Body: "Paths: src/q", Labels: []string{"priority: p0"}, CreatedAt: f.base})
	afterWrite = func() {
		afterWrite = nil
		f.hold(t, "RIVAL", "bob", f.base.Add(-30*time.Minute), "src/q")
	}
	exit, j, errb := nxJ(t, nxVerb(nxTokens), "--claim", "--owner", "alice", "--repo", f.clone(t))
	if exit != 0 || j.Claimed == nil || j.Claimed.Key != "bl-back-1" || len(j.Tried) != 1 || j.Tried[0] != (tryRecord{"gh-1", "overlap", ""}) {
		t.Fatalf("%d %+v %q", exit, j, errb)
	}
	log, _ := clStoreLog(t, f.remote)
	if clOID(t, f.remote, "refs/throcken/claims/gh-1") != "" || len(log) == 0 || log[0].Entry.Reason != "backed-off" || log[0].Entry.Key != "gh-1" {
		t.Errorf("gh-1 not backed off: %+v", log)
	}
	f.check12(t)
}

// G7 variant: the back-off release of the first try fails, and its warning
// survives the second try that wins.
func TestNextBackOffReleaseFailsWarns(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	nxIssues(t, nil, forge.Issue{Number: 1, Title: "One", Body: "Paths: src/q", Labels: []string{"priority: p0"}, CreatedAt: f.base})
	const warn = "the back-off release failed; run throcken claims --check"
	rig := func() {
		afterWrite = func() {
			afterWrite = nil
			f.hold(t, "RIVAL", "bob", f.base.Add(-30*time.Minute), "src/q")
			clGit(t, f.remote, "", "update-ref", "-d", "refs/throcken/claims/gh-1")
		}
	}
	rig()
	exit, j, errb := nxJ(t, nxVerb(nxTokens), "--claim", "--owner", "alice", "--repo", f.clone(t))
	if exit != 0 || j.Claimed == nil || j.Claimed.Key != "bl-back-1" || len(j.Tried) != 1 || j.Tried[0] != (tryRecord{"gh-1", "overlap", ""}) {
		t.Fatalf("json: %d %+v %q", exit, j, errb)
	}
	if !slices.Contains(j.Warnings, warn) {
		t.Errorf("json warnings %q", j.Warnings)
	}
	f = nxFixture(t, nxBacklog(2))
	nxIssues(t, nil, forge.Issue{Number: 1, Title: "One", Body: "Paths: src/q", Labels: []string{"priority: p0"}, CreatedAt: f.base})
	rig()
	exit, out, errb := clRun(nxVerb(nxTokens), "--claim", "--owner", "alice", "--repo", f.clone(t))
	if exit != 0 || !strings.Contains(out, "claimed bl-back-1 for alice") || !strings.Contains(errb, warn) || !strings.Contains(errb, "throcken next: tried gh-1: overlap\n") {
		t.Errorf("text: %d %q %q", exit, out, errb)
	}
}

// Empty lists print as [], not null.
func TestNextJSONEmptyLists(t *testing.T) {
	f := nxFixture(t, nxBacklog(1))
	exit, out, errb := clRun(nxVerb(nil), "--json", "--source", "backlog", "--repo", f.clone(t))
	if exit != 0 || !strings.Contains(out, `"skipped":[]`) || !strings.Contains(out, `"source_skips":[]`) {
		t.Errorf("%d %q %q", exit, out, errb)
	}
}

// G8
func TestNextHiveTasksNeverClaimed(t *testing.T) {
	f := nxFixture(t, map[string]string{".throcken/hive/tasks/T-9.md": nxHive(9), ".throcken/hive/tasks/T-20.md": nxHive(20), ".throcken/hive/tasks/T-30.md": nxHive(30)})
	f.lease(t, 9, "src/h")
	v := nxVerb(nil)
	op := f.clone(t)
	before, lease := clRefs(t, f.remote), clOID(t, f.remote, "refs/throcken/claims/ticket-9")
	if exit, j, _ := nxJ(t, v, "--repo", op); exit != 0 || j.key() != "ticket-20" {
		t.Errorf("read: %d %q", exit, j.key())
	}
	exit, j, _ := nxJ(t, v, "--claim", "--owner", "alice", "--repo", op)
	if exit != 4 || j.Error.Code != "nothing_to_claim" || len(j.Tried) != 0 || !strings.Contains(strings.Join(j.Warnings, "\n"), "throcken claim T-20") {
		t.Errorf("claim: %d %+v %v", exit, j.Error, j.Warnings)
	}
	if clRefs(t, f.remote) != before || clOID(t, f.remote, "refs/throcken/claims/ticket-9") != lease {
		t.Error("a ref changed")
	}
	// A hive task first and a backlog task second: the backlog task is claimed.
	defaultNextOrder = []string{claims.SourceHive, claims.SourceBacklog, claims.SourceGitHub}
	f.commit(t, map[string]string{"backlog/tasks/back-1.md": nxBL("BACK-1", "One")})
	exit, j, errb := nxJ(t, v, "--claim", "--owner", "alice", "--repo", op)
	if exit != 0 || j.Claimed == nil || j.Claimed.Key != "bl-back-1" || !strings.Contains(strings.Join(j.Warnings, "\n"), "throcken claim T-20") {
		t.Errorf("mixed: %d %+v %q", exit, j, errb)
	}
	if clOID(t, f.remote, "refs/throcken/claims/ticket-20") != "" || clOID(t, f.remote, "refs/throcken/claims/ticket-9") != lease {
		t.Error("a ticket ref changed")
	}
	f.check12(t)
}

// G9
func TestNextTwentyLeads(t *testing.T) {
	f := nxFixture(t, nxBacklog(20))
	const n = 20
	clones := make([]string, n)
	for i := range clones {
		clones[i] = f.clone(t)
	}
	exits, keys := make([]int, n), make([]string, n)
	var wg sync.WaitGroup
	for i := range clones {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var o, e strings.Builder
			exits[i] = nxVerb(nil)([]string{"--claim", "--owner", fmt.Sprintf("lead%02d", i), "--source", "backlog", "--repo", clones[i], "--json"}, &o, &e)
			var j nxOut
			if json.Unmarshal([]byte(o.String()), &j) == nil && j.Claimed != nil {
				keys[i] = j.Claimed.Key
			}
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for i, e := range exits {
		switch {
		case e == 0 && keys[i] != "" && !seen[keys[i]]:
			seen[keys[i]] = true
		case e == 4:
		default:
			t.Errorf("lead %d: exit %d key %q (a repeat or a bad exit)", i, e, keys[i])
		}
	}
	if len(seen) == 0 || len(f.claimRefs(t)) != len(seen) {
		t.Errorf("%d winners, %d refs", len(seen), len(f.claimRefs(t)))
	}
	for k := range seen {
		if !slices.Contains(f.claimRefs(t), "refs/throcken/claims/"+k) {
			t.Errorf("%s has no ref", k)
		}
	}
	f.check12(t)
}

// G10
func TestNextExpiredClaimIsOffered(t *testing.T) {
	f := nxFixture(t, nxBacklog(3))
	f.hold(t, "BACK-1", "bob", f.base.Add(-5*time.Hour))
	v := nxVerb(nil)
	op := f.clone(t)
	if exit, j, _ := nxJ(t, v, "--repo", op); exit != 0 || j.key() != "bl-back-1" {
		t.Fatalf("offer: %d %q", exit, j.key())
	}
	exit, j, errb := nxJ(t, v, "--claim", "--owner", "alice", "--repo", op)
	if exit != 0 || j.Claimed == nil || j.Claimed.Holder != "alice" || j.Claimed.Key != "bl-back-1" {
		t.Errorf("claim: %d %+v %q", exit, j, errb)
	}
	f.check12(t)
}

// G13: one task file with an over-long id must not stop next or next --claim.
func TestNextLongIDTaskDoesNotBlock(t *testing.T) {
	files := nxBacklog(2)
	long := strings.Repeat("z", 250)
	// High priority makes the long-id task the first candidate, so without the
	// bad_task check the claim try fails as usage and next exits 2.
	files["backlog/tasks/back-long.md"] = nxBL(long, "Long", "priority: high")
	f := nxFixture(t, files)
	v := nxVerb(nil)
	op := f.clone(t)
	exit, j, _ := nxJ(t, v, "--repo", op)
	if exit != 0 || j.key() != "bl-back-1" {
		t.Fatalf("offer: %d %q", exit, j.key())
	}
	exit, out, errb := clRun(v, "--json", "--claim", "--owner", "alice", "--repo", op)
	j = nxOut{}
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if exit != 0 || j.Claimed == nil || j.Claimed.Key != "bl-back-1" {
		t.Fatalf("claim: %d %+v %q", exit, j, errb)
	}
	if strings.Contains(out, long) {
		t.Errorf("stdout carries the raw id: %q", out)
	}
	bad := 0
	for _, s := range j.Skipped {
		if s.Reason == "bad_task" {
			bad++
		}
	}
	if bad != 1 || strings.Contains(errb, long) {
		t.Errorf("bad_task skips %d, stderr %q", bad, errb)
	}
	f.check12(t)
}

// G11
func TestNextInterrupted(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	before := clRefs(t, f.remote)
	afterPick = func() {
		afterPick = nil
		_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
		time.Sleep(500 * time.Millisecond)
	}
	exit, j, errb := nxJ(t, nxVerb(nil), "--claim", "--owner", "alice", "--source", "backlog", "--repo", f.clone(t))
	if exit != 1 || j.Error.Code != "interrupted" || clRefs(t, f.remote) != before {
		t.Errorf("%d %+v %q", exit, j.Error, errb)
	}
	f.check12(t)
}

// D1
func TestNextDocs(t *testing.T) {
	data, err := os.ReadFile("../../docs/claims.md")
	if err != nil {
		t.Fatal(err)
	}
	_, sec, ok := strings.Cut(string(data), "\n## 9. `throcken next`\n")
	if !ok {
		t.Fatal("docs/claims.md has no section 9 for next")
	}
	for _, s := range []string{"--claim", "--source", "--label", "--paths", "--json", "at most 5 tries", "nothing_to_claim", "one `ls-remote`", "never the same key twice", "`GITHUB_REPOSITORY`", "claims remote", "GitHub Enterprise"} {
		if !strings.Contains(sec, s) {
			t.Errorf("section 9 does not mention %q", s)
		}
	}
}

// T-159: a lost race names the holder in text and JSON; other codes do not.
func TestNextTriedHolder(t *testing.T) {
	held := &store.HeldError{Key: "bl-1", Held: &store.Claim{Key: "bl-1", Record: claims.Record{Holder: "bob"}}}
	tries := []error{held, store.ErrExists, cerr("overlap", 4, "x")}
	var n int
	list := []source.Task{nxTask("bl-1", "backlog"), nxTask("bl-2", "backlog"), nxTask("bl-3", "backlog")}
	_, rec, err := claimTries(list, func(source.Task) error { n++; return tries[n-1] })
	if err != nil || len(rec) != 3 {
		t.Fatalf("%v %+v", err, rec)
	}
	want := []tryRecord{{"bl-1", "already_claimed", "bob"}, {"bl-2", "already_claimed", ""}, {"bl-3", "overlap", ""}}
	if !slices.Equal(rec, want) {
		t.Fatalf("records %+v, want %+v", rec, want)
	}
	if got := triedLine(rec[0]); got != "throcken next: tried bl-1: already_claimed (held by bob)" {
		t.Errorf("held line %q", got)
	}
	if got := triedLine(tryRecord{"bl-4", "already_claimed", "bo\nb"}); strings.Contains(got, "\n") {
		t.Errorf("holder not cleaned: %q", got)
	}
	if got := triedLine(rec[2]); got != "throcken next: tried bl-3: overlap" {
		t.Errorf("plain line %q", got)
	}
}

// T-215: a cooperative key is not a T-<id> claim, so the merge gate cannot use it.
func TestNextClaimSaysWhenTheGateCannotUseIt(t *testing.T) {
	f := nxFixture(t, nxBacklog(1))
	v := nxVerb(nil)
	plain := f.clone(t)
	exit, j, errb := nxJ(t, v, "--claim", "--owner", "alice", "--repo", plain)
	if exit != 0 || j.Claimed == nil || strings.Contains(errb, "gate") {
		t.Fatalf("no gate installed: %d %+v %q", exit, j, errb)
	}
	f = nxFixture(t, nxBacklog(1))
	gated := f.clone(t)
	wf := filepath.Join(gated, filepath.FromSlash(layout.GateWorkflow))
	if err := os.MkdirAll(filepath.Dir(wf), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wf, []byte("name: gate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	exit, j, errb = nxJ(t, v, "--claim", "--owner", "alice", "--repo", gated)
	if exit != 0 || j.Claimed == nil {
		t.Fatalf("gated: %d %+v %q", exit, j, errb)
	}
	for _, want := range []string{"cooperative", "merge gate", "throcken claim T-"} {
		if !strings.Contains(errb, want) {
			t.Errorf("stderr lacks %q: %q", want, errb)
		}
	}
	if len(j.Warnings) == 0 {
		t.Errorf("json warnings empty")
	}
}
