// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/forge"
	"github.com/throcken-sh/throcken/internal/layout"
)

func migrate(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = runMigrate(args, &out, &errb)
	return code, out.String(), errb.String()
}

func (r gateRepo) read(rel string) string {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(rel)))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

func (r gateRepo) has(rel string) bool {
	_, err := os.Lstat(filepath.Join(r.dir, filepath.FromSlash(rel)))
	return err == nil
}

// legacyHive is a repository as the old init left it: the control folder, the
// gate workflow and the lines that name them, all under the old names.
func legacyHive(t *testing.T) gateRepo {
	t.Helper()
	r := newGateRepo(t)
	r.write(".waggle/control/config.yaml", []byte("version: 1\n\nwaggle:\n  pin: v0.1.11 # the build this hive runs\n\nforge:\n  provider: github\n  remote: \"\"\n\ndaemon:\n  socket_path: .waggle/control/run.sock\n\ngate:\n  protected_paths: deploy/\n  approvers: keeper\n"))
	r.write(".waggle/control/WAGGLE.md", []byte("# WAGGLE.md\n"))
	r.write(".waggle/control/allowed_signers", []byte("keeper ssh-ed25519 AAAA\n"))
	r.write(".waggle/hive/DECISIONS.md", gateLog(2))
	r.write(".waggle/hive/tasks/T-001.md", []byte("# T-001: a task that says .waggle/ and waggle claim\n"))
	r.write(".github/workflows/waggle-gate.yml", []byte("# waggle:managed: installed by waggle init\nname: Waggle Gatekeeper\n"))
	r.write("CLAUDE.md", []byte("# Project\n\nOur own waggle notes stay.\n\n<!-- waggle:start -->\n@.waggle/control/WAGGLE.md\n<!-- waggle:end -->\n"))
	r.write(".gitignore", []byte("node_modules/\n# --- waggle:start ---\n.waggle/worktrees/\n.waggle/control/local.yaml\n# --- waggle:end ---\n"))
	r.write(".github/CODEOWNERS", []byte("/.waggle/ @keeper\n/.github/workflows/waggle-gate.yml @keeper\n"))
	r.write("README.md", []byte("This README says .waggle/ and is not ours to rewrite.\n"))
	r.commit("init")
	return r
}

func TestMigrateFolder(t *testing.T) {
	r := legacyHive(t)
	head := r.git("rev-parse", "HEAD")

	// A dry run prints the plan and changes nothing.
	code, out, errs := migrate("--repo", r.dir, "--dry-run")
	if code != 0 || !strings.Contains(out, "[would move] .waggle -> .throcken") || !strings.Contains(out, "nothing was changed") {
		t.Fatalf("dry run: exit %d\n%s%s", code, out, errs)
	}
	if !r.has(".waggle") || r.has(".throcken") || r.git("status", "--porcelain") != "" {
		t.Fatal("dry run changed the repository")
	}

	code, out, errs = migrate("--repo", r.dir)
	if code != 0 {
		t.Fatalf("migrate: exit %d\n%s%s", code, out, errs)
	}
	for _, gone := range []string{".waggle", ".github/workflows/waggle-gate.yml", ".throcken/control/WAGGLE.md"} {
		if r.has(gone) {
			t.Errorf("%s still exists", gone)
		}
	}
	for _, want := range []string{layout.Config, layout.ThrockenMD, layout.Decisions, layout.GateWorkflow, ".throcken/control/allowed_signers", ".throcken/hive/tasks/T-001.md"} {
		if !r.has(want) {
			t.Errorf("%s is missing", want)
		}
	}
	for rel, wants := range map[string][]string{
		layout.Config:                   {"\nthrocken:\n  pin: v0.1.11 # the build this hive runs\n", "socket_path: .throcken/control/run.sock"},
		"CLAUDE.md":                     {"Our own waggle notes stay.", "<!-- throcken:start -->\n@.throcken/control/THROCKEN.md\n<!-- throcken:end -->"},
		".gitignore":                    {"# --- throcken:start ---\n.throcken/worktrees/\n.throcken/control/local.yaml\n# --- throcken:end ---"},
		".github/CODEOWNERS":            {"/.throcken/ @keeper\n/.github/workflows/throcken-gate.yml @keeper\n"},
		layout.GateWorkflow:             {"# throcken:managed: installed by waggle init\nname: Waggle Gatekeeper\n"},
		"README.md":                     {"This README says .waggle/ and is not ours to rewrite.\n"},
		".throcken/hive/tasks/T-001.md": {"# T-001: a task that says .waggle/ and waggle claim\n"},
	} {
		got := r.read(rel)
		for _, w := range wants {
			if !strings.Contains(got, w) {
				t.Errorf("%s: missing %q in\n%s", rel, w, got)
			}
		}
	}
	// The log moves byte for byte, and the gate reads the move as no change.
	if got := r.read(layout.Decisions); got != string(gateLog(2)) {
		t.Error("the decisions log changed in the move")
	}
	// Everything is staged and nothing is committed.
	if got := r.git("rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD moved to %s", got)
	}
	if unstaged := r.git("diff", "--name-only"); unstaged != "" {
		t.Errorf("unstaged changes:\n%s", unstaged)
	}
	r.git("checkout", "-q", "-b", "branch")
	r.commit("T-001: move")
	r.check(t, 0, "decisions: unchanged\n", "", nil)

	// A second run finds nothing to do.
	code, out, errs = migrate("--repo", r.dir)
	if code != 0 || !strings.HasPrefix(out, "Nothing to do") {
		t.Errorf("second run: exit %d\n%s%s", code, out, errs)
	}
}

func TestMigrateFolderRefuses(t *testing.T) {
	t.Run("both folders", func(t *testing.T) {
		r := legacyHive(t)
		r.write(".throcken/control/config.yaml", []byte("version: 1\n"))
		r.commit("both")
		code, _, errs := migrate("--repo", r.dir)
		if code != 1 || !strings.Contains(errs, "both .waggle and .throcken exist") || !strings.Contains(errs, "nothing was changed") {
			t.Errorf("exit %d\n%s", code, errs)
		}
		if !r.has(".waggle/control/WAGGLE.md") || r.git("status", "--porcelain") != "" {
			t.Error("the repository changed")
		}
	})
	t.Run("uncommitted change", func(t *testing.T) {
		r := legacyHive(t)
		r.write("README.md", []byte("edited\n"))
		code, _, errs := migrate("--repo", r.dir)
		if code != 1 || !strings.Contains(errs, "uncommitted changes") || r.has(".throcken") {
			t.Errorf("exit %d\n%s", code, errs)
		}
	})
	t.Run("claims only", func(t *testing.T) {
		r := newGateRepo(t)
		r.write("waggle.yml", []byte("version: 1\nclaims:\n  sources: backlog\n"))
		r.commit("init")
		code, out, errs := migrate("--repo", r.dir)
		if code != 0 || !r.has("throcken.yml") || r.has("waggle.yml") {
			t.Errorf("exit %d\n%s%s", code, out, errs)
		}
	})
	t.Run("usage", func(t *testing.T) {
		for _, args := range [][]string{{"--prune"}, {"--remote", "origin"}, {"extra"}, {"--nope"}} {
			if code, _, _ := migrate(args...); code != 2 {
				t.Errorf("%v: exit %d; want 2", args, code)
			}
		}
	})
}

// refRepo is a clone with a bare remote named origin that holds two live
// claims, an expired one and a record ref under the old namespace.
func refRepo(t *testing.T) (r, remote gateRepo, oids map[string]string) {
	t.Helper()
	remote = gateRepo{t, t.TempDir()}
	remote.git("init", "-q", "--bare")
	r = newGateRepo(t)
	r.write(layout.Config, []byte("version: 1\n\nforge:\n  provider: github\n  remote: origin\n"))
	r.commit("init")
	r.git("remote", "add", "origin", remote.dir)
	r.git("push", "-q", "origin", "main")
	oids = map[string]string{}
	for name, expires := range map[string]string{"claims/ticket-31": active, "claims/ticket-32": active, "claims/ticket-33": "2020-01-02T00:00:00Z", "receipts/main": ""} {
		body := `{"version":2,"ticket_id":"T-0` + name[len(name)-2:] + `","keeper_id":"keeper","role":"builder","gate":"full","directories":["docs"],"claimed_at":"2020-01-01T00:00:00Z","expires_at":"` + expires + `","branches":["t-0` + name[len(name)-2:] + `"]}`
		blob := r.gitIn(body, "hash-object", "-w", "--stdin")
		tree := r.gitIn("100644 blob "+blob+"\tlease.json\n", "mktree")
		oid := r.git("commit-tree", tree, "-m", "waggle: claim "+name)
		r.git("push", "-q", "origin", oid+":refs/waggle/"+name)
		oids[name] = oid
	}
	return r, remote, oids
}

func remoteRefs(remote gateRepo, prefix string) map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split(remote.git("for-each-ref", "--format=%(objectname) %(refname)", prefix), "\n") {
		if oid, name, ok := strings.Cut(l, " "); ok {
			out[strings.TrimPrefix(name, prefix)] = oid
		}
	}
	return out
}

func TestMigrateRefs(t *testing.T) {
	r, remote, oids := refRepo(t)

	code, out, errs := migrate("--repo", r.dir, "--refs", "--dry-run")
	if code != 0 || !strings.Contains(out, "4 to copy, 0 already copied, 0 in conflict") || len(remoteRefs(remote, "refs/throcken/")) != 0 {
		t.Fatalf("dry run: exit %d\n%s%s", code, out, errs)
	}

	code, out, errs = migrate("--repo", r.dir, "--refs")
	if code != 0 || !strings.Contains(out, "4 of 4 refs are under refs/throcken/ on origin with the same commits (4 copied now, 0 already there).") {
		t.Fatalf("copy: exit %d\n%s%s", code, out, errs)
	}
	got, old := remoteRefs(remote, "refs/throcken/"), remoteRefs(remote, "refs/waggle/")
	if len(got) != 4 || len(old) != 4 {
		t.Fatalf("after copy: %d new, %d old refs", len(got), len(old))
	}
	for name, oid := range oids {
		if got[name] != oid || old[name] != oid {
			t.Errorf("%s: new %s old %s; want %s", name, got[name], old[name], oid)
		}
	}
	// The copied claim reads as the same lease, holder, directories, branch
	// list and expiry included, live or expired.
	r.git("fetch", "-q", "origin", "refs/throcken/claims/*:refs/throcken/claims/*")
	for _, n := range []string{"31", "33"} {
		lease := r.git("cat-file", "-p", "refs/throcken/claims/ticket-"+n+":lease.json")
		if !strings.Contains(lease, `"keeper_id":"keeper"`) || !strings.Contains(lease, `"branches":["t-0`+n+`"]`) || !strings.Contains(lease, `"directories":["docs"]`) {
			t.Errorf("ticket-%s lease: %s", n, lease)
		}
	}
	if leftover := r.git("for-each-ref", "refs/throcken-migrate/"); leftover != "" {
		t.Errorf("scratch refs left behind:\n%s", leftover)
	}

	// A second run copies nothing.
	code, out, errs = migrate("--repo", r.dir, "--refs")
	if code != 0 || !strings.Contains(out, "(0 copied now, 4 already there)") {
		t.Errorf("second run: exit %d\n%s%s", code, out, errs)
	}

	// A new name that holds another commit is a conflict: reported, left
	// alone, and its old ref survives --prune.
	other := r.git("commit-tree", r.git("rev-parse", "HEAD^{tree}"), "-m", "other")
	r.git("push", "-q", "--force", "origin", other+":refs/throcken/claims/ticket-32")
	code, out, errs = migrate("--repo", r.dir, "--refs", "--prune")
	if code != 1 || !strings.Contains(errs, "[conflict] refs/waggle/claims/ticket-32 and refs/throcken/claims/ticket-32 hold different commits") {
		t.Errorf("conflict: exit %d\n%s%s", code, out, errs)
	}
	got, old = remoteRefs(remote, "refs/throcken/"), remoteRefs(remote, "refs/waggle/")
	if got["claims/ticket-32"] != other {
		t.Error("the conflicting ref was overwritten")
	}
	if len(old) != 1 || old["claims/ticket-32"] != oids["claims/ticket-32"] {
		t.Errorf("after prune the old refs are %v; want only claims/ticket-32", old)
	}
	if len(got) != 4 {
		t.Errorf("after prune there are %d new refs; want 4", len(got))
	}
}

// Without a remote the refs are copied inside the clone.
func TestMigrateRefsLocal(t *testing.T) {
	r := newGateRepo(t)
	r.write(layout.Config, []byte("version: 1\n\nforge:\n  provider: github\n  remote: \"\"\n"))
	r.commit("init")
	oid := r.git("rev-parse", "HEAD")
	r.git("update-ref", "refs/waggle/claims/ticket-31", oid)
	code, out, errs := migrate("--repo", r.dir, "--refs", "--prune")
	if code != 0 || r.git("rev-parse", "refs/throcken/claims/ticket-31") != oid || r.git("for-each-ref", "refs/waggle/") != "" {
		t.Errorf("exit %d\n%s%s", code, out, errs)
	}
	if code, out, _ := migrate("--repo", r.dir, "--refs"); code != 0 || !strings.HasPrefix(out, "Nothing to do") {
		t.Errorf("second run: exit %d\n%s", code, out)
	}
}

// A command run in a repository that still uses the old names stops with one
// message that says what to do. The gate and migrate still run there.
func TestLegacyRefusal(t *testing.T) {
	r := legacyHive(t)
	run := func(args ...string) (int, string) {
		var out, errb bytes.Buffer
		code := runMain(args, strings.NewReader(""), &out, &errb, func(string) string { return "" })
		return code, out.String() + errb.String()
	}
	for _, args := range [][]string{
		{"claims", "--repo", r.dir},
		{"claim", "T-001", "--dirs", "docs", "--gate", "full", "--repo=" + r.dir},
		{"status", "--repo", r.dir},
		{"doctor", "--repo", r.dir},
	} {
		code, out := run(args...)
		if code != 1 || !strings.Contains(out, "still uses .waggle from before the rename") || !strings.Contains(out, "Run throcken migrate here") {
			t.Errorf("%v: exit %d\n%s", args, code, out)
		}
	}
	if code, out := run("gate", "decisions", "--base", "main", "--head", "main", "--repo", r.dir); code != 0 {
		t.Errorf("gate in a legacy repository: exit %d\n%s", code, out)
	}
	if code, out := run("version"); code != 0 {
		t.Errorf("version: exit %d\n%s", code, out)
	}
	r.write(".throcken/x", []byte("x\n"))
	if code, out := run("claims", "--repo", r.dir); code != 1 || !strings.Contains(out, "both .waggle and .throcken exist") || !strings.Contains(out, "Run throcken migrate here") {
		t.Errorf("both: exit %d\n%s", code, out)
	}
	if msg := legacyRefusal("claims", []string{"--repo", t.TempDir()}); msg != "" {
		t.Errorf("outside a repository: %q", msg)
	}
}

// The gate reads the base config and the signer file from the old folder
// when the base has only that one, and fails closed when it has both.
func TestGateReadsLegacyBase(t *testing.T) {
	r := legacyHive(t)
	g := gitRunner{context.Background(), r.dir}
	base := r.git("rev-parse", "HEAD")
	policy, approvers, mode, err := baseTierPolicy(g, base)
	if err != nil || len(policy.ExtraTier3) != 1 || policy.ExtraTier3[0] != "deploy/" || len(approvers) != 1 || approvers[0] != "keeper" || mode == "" {
		t.Fatalf("legacy base: policy %v approvers %v mode %q err %v", policy, approvers, mode, err)
	}
	if data, why, err := baseSigners(g, base); err != nil || why != "" || !strings.HasPrefix(string(data), "keeper ssh-ed25519") {
		t.Errorf("legacy signers: %q %q %v", data, why, err)
	}

	if code, _, errs := migrate("--repo", r.dir); code != 0 {
		t.Fatal(errs)
	}
	r.commit("move")
	moved := r.git("rev-parse", "HEAD")
	policy, approvers, _, err = baseTierPolicy(g, moved)
	if err != nil || len(policy.ExtraTier3) != 1 || len(approvers) != 1 {
		t.Errorf("moved base: policy %v approvers %v err %v", policy, approvers, err)
	}
	if data, why, err := baseSigners(g, moved); err != nil || why != "" || len(data) == 0 {
		t.Errorf("moved signers: %q %q %v", data, why, err)
	}

	r.write(".waggle/control/config.yaml", []byte("version: 1\n\ngate:\n  approvers: intruder\n"))
	r.commit("both")
	both := r.git("rev-parse", "HEAD")
	if _, _, _, err := baseTierPolicy(g, both); err == nil || !strings.Contains(err.Error(), "both .throcken/ and .waggle/ exist") {
		t.Errorf("both at base: err %v", err)
	}
	if _, _, err := baseSigners(g, both); err == nil {
		t.Error("both at base: the signer file was read")
	}
}

// Names from before the rename still bind and approve: the commit trailer,
// the pull request trailers and the approve line.
func TestGateReadsLegacyNames(t *testing.T) {
	r := leaseRepo(t)
	r.claim(31, "full", active, "docs")
	r.write("docs/a.md", []byte("a\n"))
	r.commit("add docs\n\nWaggle-Ticket: T-031")
	if code, out := r.runWith(nil, "verify"); code != 0 {
		t.Errorf("old commit trailer: exit %d\n%s", code, out)
	}
	r.write("docs/b.md", []byte("b\n"))
	r.commit("add more\n\nThrocken-Ticket: T-031")
	if code, out := r.runWith(nil, "verify"); code != 0 {
		t.Errorf("mixed commit trailers: exit %d\n%s", code, out)
	}

	bound := []string{"T-031"}
	for _, body := range []string{
		"x\n\nWaggle-Ticket: T-031\nWaggle-Risk-Tier: 3\nWaggle-Verdict: pass\n",
		"x\n\nThrocken-Ticket: T-031\nWaggle-Risk-Tier: 3\nThrocken-Verdict: pass\n",
	} {
		if w := trailerWarnings(body, bound, 3); len(w) != 0 {
			t.Errorf("trailers %q: %v", body, w)
		}
	}
	if w := trailerWarnings("x\n\nWaggle-Ticket: T-032\nWaggle-Risk-Tier: 3\nWaggle-Verdict: pass\n", bound, 3); len(w) != 1 || !strings.Contains(w[0], "Throcken-Ticket names T-032") {
		t.Errorf("mismatch under the old key: %v", w)
	}

	sha := strings.Repeat("a", 40)
	for _, line := range []string{"throcken-approve " + sha, "waggle-approve " + sha} {
		if got := forge.ApproveSHAs("ok\n" + line + "\n"); len(got) != 1 || got[0] != sha {
			t.Errorf("%q: %v", line, got)
		}
	}
	for _, line := range []string{"bee-approve " + sha, "waggle-approved " + sha, "x waggle-approve " + sha} {
		if got := forge.ApproveSHAs(line); len(got) != 0 {
			t.Errorf("%q counted: %v", line, got)
		}
	}
}

// TestMigrationPullRequest runs the gate on the pull request that moves a
// repository: the base has the old folder, the head the new one. It fails
// without the project owner, passes its Tier 3 paths on the owner's signed
// head, passes the hive files on the owner's approve line at that head, and
// still fails when the move rewrites the decisions log.
func TestMigrationPullRequest(t *testing.T) {
	k := newSignKeys(t)
	setup := func(t *testing.T) gateRepo {
		t.Helper()
		r := legacyHive(t)
		r.write(".waggle/control/config.yaml", []byte("version: 1\n\nwaggle:\n  pin: v0.1.11\n\ngate:\n  approvers: alice, bob\n"))
		r.write(".waggle/control/allowed_signers", []byte(signerLine("alice", k.alicePub)))
		r.commit("owner")
		r.git("checkout", "-q", "-b", "branch")
		r.claimOn(31, []string{"x"}, "full", active, "CLAUDE.md", ".gitignore", ".github/CODEOWNERS")
		if code, _, errs := migrate("--repo", r.dir); code != 0 {
			t.Fatal(errs)
		}
		return r
	}
	verify := func(r gateRepo, comments ...forge.Comment) (int, string) {
		useFake(t, &fakeReviews{comments: comments})
		return r.runWith(prEnv(writeEvent(t, r.head(), "x", apprBody)), "verify")
	}
	approve := func(login, sha string) forge.Comment {
		return forge.Comment{ID: 1, Login: login, Created: apprTime, Approves: []string{sha}}
	}
	const hiveNew = "file=.throcken/hive/tasks/T-001.md::leases: T-031: path is outside the claim directories"
	const hiveOld = "file=.waggle/hive/tasks/T-001.md::leases: T-031: path is outside the claim directories"

	t.Run("unsigned fails on both folders", func(t *testing.T) {
		r := setup(t)
		r.commit("T-031: Move the control folder")
		code, out := verify(r)
		for _, w := range []string{"file=.waggle/control/config.yaml::tiers: Tier 3 path", "file=.throcken/control/config.yaml::tiers: Tier 3 path",
			"file=.github/workflows/throcken-gate.yml::tiers: Tier 3 path", hiveNew, hiveOld} {
			if !strings.Contains(out, w) {
				t.Errorf("missing %q", w)
			}
		}
		if code != 1 || !strings.Contains(out, "decisions: unchanged") {
			t.Errorf("exit %d\n%s", code, out)
		}
	})
	t.Run("signed head leaves only the hive files", func(t *testing.T) {
		r := setup(t)
		r.signedCommit(k.alice, "T-031: Move the control folder")
		code, out := verify(r)
		if code != 1 || !strings.Contains(out, hiveNew) || !strings.Contains(out, hiveOld) || strings.Contains(out, "Tier 3 path;") ||
			!strings.Contains(out, "Tier 3 paths approved by the Head Keeper's signature on head commit "+r.head()[:12]) {
			t.Errorf("exit %d\n%s", code, out)
		}
		// Another approver's line does not pass the hive files.
		if code, out := verify(r, approve("bob", r.head())); code != 1 || !strings.Contains(out, hiveNew) {
			t.Errorf("bob: exit %d\n%s", code, out)
		}
	})
	t.Run("signed head and the owner's approve line pass", func(t *testing.T) {
		r := setup(t)
		r.signedCommit(k.alice, "T-031: Move the control folder")
		code, out := verify(r, approve("alice", r.head()))
		if code != 0 || errLines(out) != "" || !strings.Contains(out, "decisions: unchanged") ||
			!strings.Contains(out, "hive paths approved by the Head Keeper alice at "+r.head()[:12]) ||
			!strings.Contains(out, "Tier 3 paths approved by the Head Keeper's signature on head commit "+r.head()[:12]) {
			t.Errorf("exit %d\n%s", code, out)
		}
	})
	t.Run("a signer added by the move does not count", func(t *testing.T) {
		r := setup(t)
		r.write(".throcken/control/allowed_signers", []byte(signerLine("alice", k.malloryPub)))
		r.signedCommit(k.mallory, "T-031: Move the control folder")
		code, out := verify(r, approve("alice", r.head()))
		if code != 1 || !strings.Contains(out, "file=.throcken/control/config.yaml::tiers: Tier 3 path") || !strings.Contains(out, sigNoCount) {
			t.Errorf("exit %d\n%s", code, out)
		}
	})
	t.Run("a move that rewrites the log fails whoever approves", func(t *testing.T) {
		r := setup(t)
		r.write(layout.Decisions, []byte(strings.Replace(string(gateLog(2)), "tiny.", "tidy.", 1)))
		r.signedCommit(k.alice, "T-031: Move the control folder")
		code, out := verify(r, approve("alice", r.head()))
		if code != 1 || !strings.Contains(out, "::error file="+layout.Decisions+"::") {
			t.Errorf("exit %d\n%s", code, out)
		}
	})
}

// A checkout that pulls the move keeps its untracked files under the old
// folder. migrate moves them over, keeps what would overwrite, and removes
// the old folder once it is empty.
func TestMigrateLeftovers(t *testing.T) {
	r := legacyHive(t)
	if code, _, errs := migrate("--repo", r.dir); code != 0 {
		t.Fatal(errs)
	}
	r.commit("move")
	// What git leaves behind in another checkout: ignored and untracked files.
	r.write(".waggle/control/local.yaml", []byte("keeper: k1\n"))
	r.write(".waggle/control/handoffs/queen-3.md", []byte("handoff\n"))
	r.write(".waggle/control/usage.jsonl", []byte("{}\n"))
	r.git("worktree", "add", "-q", "--detach", filepath.Join(r.dir, ".waggle", "worktrees", "t-031"))

	code, out, errs := migrate("--repo", r.dir, "--dry-run")
	if code != 0 || !strings.Contains(out, "4 untracked files or worktrees would move") || !r.has(".waggle/control/local.yaml") {
		t.Fatalf("dry run: exit %d\n%s%s", code, out, errs)
	}
	code, out, errs = migrate("--repo", r.dir)
	if code != 0 || r.has(".waggle") {
		t.Fatalf("leftovers: exit %d\n%s%s", code, out, errs)
	}
	for _, want := range []string{".throcken/control/local.yaml", ".throcken/control/handoffs/queen-3.md", ".throcken/control/usage.jsonl", ".throcken/worktrees/t-031/README.md"} {
		if !r.has(want) {
			t.Errorf("%s is missing", want)
		}
	}
	if list := r.git("worktree", "list", "--porcelain"); !strings.Contains(list, "/.throcken/worktrees/t-031") || strings.Contains(list, "/.waggle/") {
		t.Errorf("worktree list:\n%s", list)
	}

	// A file that exists at both places is kept, reported, and not overwritten.
	r.write(".waggle/control/local.yaml", []byte("keeper: other\n"))
	code, _, errs = migrate("--repo", r.dir)
	if code != 1 || !strings.Contains(errs, "[kept] .waggle/control/local.yaml") || r.read(".throcken/control/local.yaml") != "keeper: k1\n" {
		t.Errorf("clash: exit %d\n%s", code, errs)
	}

	// Tracked files under both folders are never touched.
	r.git("add", "-f", ".waggle/control/local.yaml")
	r.commit("tracked again")
	code, _, errs = migrate("--repo", r.dir)
	if code != 1 || !strings.Contains(errs, "both .waggle and .throcken exist") {
		t.Errorf("tracked: exit %d\n%s", code, errs)
	}
}
