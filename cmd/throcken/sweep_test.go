// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/mirror"
	"github.com/throcken-sh/throcken/internal/claims/store"
	"github.com/throcken-sh/throcken/internal/claims/sweep"
)

const sweepToken = "ghp_planted_token_value"

var sweepT0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// sweepFake answers Claims, Mirror and StateStore and counts every write.
type sweepFake struct {
	snap   store.Snapshot
	writes []string
}

func (f *sweepFake) List(context.Context) (store.Snapshot, error) { return f.snap, nil }
func (f *sweepFake) ReadLog(context.Context, int) ([]store.LogItem, error) {
	return nil, nil
}
func (f *sweepFake) Release(_ context.Context, c store.Claim, _, _ string) error {
	f.writes = append(f.writes, "release "+c.Key)
	return nil
}
func (f *sweepFake) Render(_ context.Context, c store.Claim) error {
	f.writes = append(f.writes, "render "+c.Key)
	return nil
}
func (f *sweepFake) RenderHive(context.Context, claims.Claim) error { return nil }
func (f *sweepFake) Clear(_ context.Context, key, _ string) error {
	f.writes = append(f.writes, "clear "+key)
	return nil
}
func (f *sweepFake) Vanished(context.Context, string, string) error { return nil }
func (f *sweepFake) Read(context.Context) ([]byte, string, error)   { return nil, "", nil }
func (f *sweepFake) Write(context.Context, []byte, string) (string, error) {
	f.writes = append(f.writes, "state")
	return "", nil
}

func sweepClaim(id string, expires time.Time) store.Claim {
	key, _ := claims.KeyFor(claims.SourceBacklog, id)
	ref, _ := claims.RefName(key)
	r := claims.Record{V: 1, Key: key, Source: claims.SourceBacklog, Task: id, Title: "t", Holder: "someone", Branch: "br-" + id, Lead: "lead",
		ClaimedAt: expires.Add(-2 * time.Hour), RenewedAt: expires.Add(-2 * time.Hour), ExpiresAt: expires}
	return store.Claim{Key: key, Ref: ref, OID: strings.Repeat("a", 40), Record: r}
}

// useSweepFake replaces the real wiring and the mirror, and counts their calls.
func useSweepFake(t *testing.T) (f *sweepFake, opened *int) {
	t.Helper()
	f = &sweepFake{snap: store.Snapshot{Claims: []store.Claim{
		sweepClaim("EXP-1", sweepT0.Add(-time.Hour)), sweepClaim("LIVE-1", sweepT0.Add(time.Hour))}}}
	opened = new(int)
	old, oldFor, oldMerged := sweepOpen, mirrorFor, sweepMerged
	sweepMerged = func(context.Context, string, string, string) func(context.Context, time.Time) ([]sweep.Merged, error) {
		return func(context.Context, time.Time) ([]sweep.Merged, error) { return nil, nil }
	}
	sweepOpen = func(context.Context, string, bool) (sweep.Deps, error) {
		*opened++
		return sweep.Deps{Claims: f, Mirror: f, State: f, Now: func() time.Time { return sweepT0 }}, nil
	}
	mirrorFor = func(context.Context, string, string) mirrorApplier { *opened++; return nil }
	t.Cleanup(func() { sweepOpen, mirrorFor, sweepMerged = old, oldFor, oldMerged })
	return f, opened
}

func runSweepCmd(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	env := map[string]string{"GITHUB_TOKEN": sweepToken}
	code = runMain(append([]string{"sweep"}, args...), strings.NewReader(""), &out, &errb, func(k string) string { return env[k] })
	return code, out.String(), errb.String()
}

// useSweepRemote makes the remote of the clone point at repo ("" for none) and
// counts the lookups.
func useSweepRemote(t *testing.T, repo string) *int {
	t.Helper()
	n := new(int)
	old := sweepRemoteRepo
	sweepRemoteRepo = func(context.Context, string) string { *n++; return repo }
	t.Cleanup(func() { sweepRemoteRepo = old })
	return n
}

func runSweepEnv(env map[string]string, args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	env["GITHUB_TOKEN"] = sweepToken
	code = runMain(append([]string{"sweep"}, args...), strings.NewReader(""), &out, &errb, func(k string) string { return env[k] })
	return code, out.String(), errb.String()
}

func TestSweepWantedRepository(t *testing.T) {
	for _, tc := range []struct {
		name   string
		remote string
		env    map[string]string
		args   []string
		code   int
	}{
		{"flag matches", "Owner/X", nil, []string{"--repo", "owner/x"}, 0},
		{"flag differs", "other/y", nil, []string{"--repo", "owner/x"}, 3},
		{"flag, remote not github", "", nil, []string{"--repo", "owner/x"}, 3},
		{"env used when flag empty, matches", "owner/x", map[string]string{"GITHUB_REPOSITORY": "owner/x"}, nil, 0},
		{"env used when flag empty, differs", "other/y", map[string]string{"GITHUB_REPOSITORY": "owner/x"}, nil, 3},
		{"flag wins over env, matches", "owner/x", map[string]string{"GITHUB_REPOSITORY": "other/y"}, []string{"--repo", "owner/x"}, 0},
		{"flag wins over env, differs", "other/y", map[string]string{"GITHUB_REPOSITORY": "other/y"}, []string{"--repo", "owner/x"}, 3},
		{"bad env", "owner/x", map[string]string{"GITHUB_REPOSITORY": "not a repo"}, nil, 3},
		{"neither set", "", nil, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, opened := useSweepFake(t)
			lookups := useSweepRemote(t, tc.remote)
			env := map[string]string{}
			for k, v := range tc.env {
				env[k] = v
			}
			code, stdout, stderr := runSweepEnv(env, tc.args...)
			if code != tc.code {
				t.Fatalf("exit %d, want %d: %s", code, tc.code, stderr)
			}
			if tc.code == 3 {
				if *opened != 0 || len(f.writes) != 0 {
					t.Fatalf("opened %d, writes %v", *opened, f.writes)
				}
				if msg := stdout + stderr; strings.Contains(msg, sweepToken) || strings.Contains(msg, "other/y") || strings.Contains(msg, "github.com") {
					t.Fatalf("message names a URL or token: %q", msg)
				}
			} else if tc.args != nil || tc.env != nil {
				if *opened != 1 || *lookups != 1 {
					t.Fatalf("opened %d, lookups %d", *opened, *lookups)
				}
			}
			if tc.code == 0 && tc.args == nil && tc.env == nil && *lookups != 0 {
				t.Fatal("looked up the remote with no wanted repository")
			}
		})
	}
}

func TestSweepUsageErrors(t *testing.T) {
	_, opened := useSweepFake(t)
	for _, args := range [][]string{{"--remote", "-x"}, {"--repo", "a", "b"}, {"--repo", "a b/c"}, {"--bogus"}, {"extra"}} {
		if code, _, _ := runSweepCmd(args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if *opened != 0 {
		t.Fatal("a usage error opened the forge")
	}
}

func TestSweepNoTokenIsEnvironmentError(t *testing.T) {
	_, opened := useSweepFake(t)
	var out, errb bytes.Buffer
	code := runMain([]string{"sweep"}, strings.NewReader(""), &out, &errb, func(string) string { return "" })
	if code != 3 || *opened != 0 || !strings.Contains(errb.String(), "GITHUB_TOKEN") {
		t.Fatalf("exit %d, opened %d, stderr %q", code, *opened, errb.String())
	}
}

func TestSweepDryRunWritesNothing(t *testing.T) {
	f, _ := useSweepFake(t)
	code, stdout, stderr := runSweepCmd("--dry-run")
	if code != 0 || len(f.writes) != 0 {
		t.Fatalf("exit %d, writes %v", code, f.writes)
	}
	if !strings.Contains(stderr, "would expire bl-exp-1 ") || !strings.Contains(stderr, "would render bl-live-1 ") || !strings.Contains(stdout, "dry run") {
		t.Fatalf("plan not printed:\n%s\n%s", stdout, stderr)
	}
}

// T1 at the verb: reports and a release on merge reach the JSON object and the
// log as keys and counts, with no login, path or title; the lister is the
// injected one and no network is used.
func TestSweepReportsAndMergedRelease(t *testing.T) {
	f, _ := useSweepFake(t)
	f.snap = store.Snapshot{}
	for _, id := range []string{"A-1", "A-2", "A-3", "A-4", "A-5", "A-6"} {
		f.snap.Claims = append(f.snap.Claims, sweepClaim(id, sweepT0.Add(time.Hour)))
	}
	f.snap.Bad = []store.Bad{{Key: "bl-bad-1", OID: strings.Repeat("b", 40), Rule: "claim.json"}}
	var since time.Time
	old := sweepMerged
	sweepMerged = func(context.Context, string, string, string) func(context.Context, time.Time) ([]sweep.Merged, error) {
		return func(_ context.Context, s time.Time) ([]sweep.Merged, error) {
			since = s
			// A stranger's PR on a held key reports and releases nothing; the
			// holder's own PR from the claim's branch releases.
			return []sweep.Merged{
				{Number: 7, Author: "Stranger", Branch: "br-A-1", MergedAt: sweepT0, Task: "bl-a-1"},
				{Number: 8, Author: "SOMEONE", Branch: "br-A-2", MergedAt: sweepT0, Task: "bl-a-2"},
			}, nil
		}
	}
	t.Cleanup(func() { sweepMerged = old })
	code, stdout, stderr := runSweepCmd("--json")
	if code != 0 || since.IsZero() {
		t.Fatalf("exit %d, since %v, stderr %q", code, since, stderr)
	}
	var got struct {
		Released int
		Reports  []struct {
			Kind, Key string
			N         int
		}
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, r := range got.Reports {
		kinds[r.Kind] = r.N
	}
	if got.Released != 1 || kinds["over-cap"] != 6 || kinds["bad-ref:claim.json"] != 1 || kinds["pr-not-holder"] != 1 {
		t.Fatalf("released %d reports %+v", got.Released, got.Reports)
	}
	for _, secret := range []string{"someone", "Stranger", "stranger", sweepToken} {
		if strings.Contains(stdout+stderr, secret) {
			t.Fatalf("output carries %q:\n%s\n%s", secret, stdout, stderr)
		}
	}
}

// M4c at the verb: with no lister (no token or no repository) the run adds one
// warning, releases nothing and still exits 0.
func TestSweepNoListerWarns(t *testing.T) {
	f, _ := useSweepFake(t)
	sweepMerged = func(context.Context, string, string, string) func(context.Context, time.Time) ([]sweep.Merged, error) {
		return nil
	}
	code, stdout, stderr := runSweepCmd("--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var got struct {
		Released int
		Warnings []string
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if got.Released != 0 || len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "no merged pull request lister") ||
		strings.Count(stderr, "warning:") != 1 {
		t.Fatalf("released %d warnings %q stderr %q", got.Released, got.Warnings, stderr)
	}
	for _, w := range f.writes {
		if strings.Contains(w, "merged") {
			t.Fatalf("released on merge: %v", f.writes)
		}
	}
}

func TestSweepJSON(t *testing.T) {
	f, _ := useSweepFake(t)
	code, stdout, stderr := runSweepCmd("--json")
	if code != 0 || strings.Count(stdout, "\n") != 1 {
		t.Fatalf("exit %d, stdout %q", code, stdout)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if got["version"] != float64(1) || got["command"] != "sweep" || got["expired"] != float64(1) || got["rendered"] != float64(1) {
		t.Fatalf("object %v", got)
	}
	if w, ok := got["warnings"].([]any); !ok || len(w) != 0 {
		t.Fatalf("warnings %v", got["warnings"])
	}
	if want := []string{"release bl-exp-1", "clear bl-exp-1", "render bl-live-1", "state"}; strings.Join(f.writes, ",") != strings.Join(want, ",") {
		t.Fatalf("writes %v", f.writes)
	}
	if strings.Contains(stdout+stderr, sweepToken) {
		t.Fatal("the token was printed")
	}
}

type sweepApplyRec struct{ events []mirror.Event }

func (r *sweepApplyRec) Apply(_ context.Context, ev mirror.Event) mirror.Result {
	r.events = append(r.events, ev)
	return mirror.Result{}
}

func TestSweepMirrorAdapter(t *testing.T) {
	c := sweepClaim("EXP-1", sweepT0.Add(-time.Hour))
	rec := &sweepApplyRec{}
	m := &sweepMirror{ap: rec, now: func() time.Time { return sweepT0 }, recs: map[string]store.Claim{c.Key: c}}
	ctx := context.Background()
	if err := m.Render(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := m.Clear(ctx, c.Key, claims.ReasonExpired); err != nil {
		t.Fatal(err)
	}
	if m.Clear(ctx, "bl-other-1", claims.ReasonExpired) == nil {
		t.Fatal("Clear of an unlisted key succeeded")
	}
	if len(rec.events) != 2 || rec.events[0].Kind != mirror.Claimed || rec.events[1].Kind != mirror.Released ||
		rec.events[1].Reason != claims.ReasonExpired || rec.events[1].OID != c.OID || !rec.events[1].Now.Equal(sweepT0) {
		t.Fatalf("events %+v", rec.events)
	}
}

type sweepHiveRec struct {
	sweepApplyRec
	hive     []claims.Claim
	vanished [][2]string
	nows     []time.Time
	res      mirror.Result
}

func (r *sweepHiveRec) RenderHive(_ context.Context, c claims.Claim, now time.Time) mirror.Result {
	r.hive = append(r.hive, c)
	r.nows = append(r.nows, now)
	return r.res
}

func (r *sweepHiveRec) Vanished(_ context.Context, key, oid string, now time.Time) mirror.Result {
	r.vanished = append(r.vanished, [2]string{key, oid})
	r.nows = append(r.nows, now)
	return r.res
}

func TestSweepMirrorHiveReachesMirror(t *testing.T) {
	rec := &sweepHiveRec{}
	m := &sweepMirror{ap: rec, now: func() time.Time { return sweepT0 }}
	ctx := context.Background()
	if err := m.RenderHive(ctx, claims.Claim{Key: "ticket-9"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Vanished(ctx, "ticket-9", "abc123"); err != nil {
		t.Fatal(err)
	}
	if len(rec.hive) != 1 || rec.hive[0].Key != "ticket-9" || len(rec.vanished) != 1 || rec.vanished[0] != [2]string{"ticket-9", "abc123"} {
		t.Fatalf("hive %+v vanished %+v", rec.hive, rec.vanished)
	}
	if len(rec.nows) != 2 || !rec.nows[0].Equal(sweepT0) || !rec.nows[1].Equal(sweepT0) || len(rec.events) != 0 {
		t.Fatalf("nows %v events %v", rec.nows, rec.events)
	}
}

func TestSweepMirrorHiveWarningIsError(t *testing.T) {
	rec := &sweepHiveRec{res: mirror.Result{Warnings: []string{"first", "second"}}}
	m := &sweepMirror{ap: rec, now: func() time.Time { return sweepT0 }}
	ctx := context.Background()
	if err := m.RenderHive(ctx, claims.Claim{Key: "ticket-9"}); err == nil || err.Error() != "first" {
		t.Fatalf("RenderHive error %v", err)
	}
	if err := m.Vanished(ctx, "ticket-9", "abc123"); err == nil || err.Error() != "first" {
		t.Fatalf("Vanished error %v", err)
	}
}

func TestSweepMirrorHiveWithoutMethodsIsSilent(t *testing.T) {
	rec := &sweepApplyRec{}
	ctx := context.Background()
	for _, m := range []*sweepMirror{
		{ap: rec, now: func() time.Time { return sweepT0 }},
		{now: func() time.Time { return sweepT0 }},
	} {
		if err := m.RenderHive(ctx, claims.Claim{Key: "ticket-9"}); err != nil {
			t.Fatal(err)
		}
		if err := m.Vanished(ctx, "ticket-9", "abc123"); err != nil {
			t.Fatal(err)
		}
	}
	if len(rec.events) != 0 {
		t.Fatalf("events %v", rec.events)
	}
}
