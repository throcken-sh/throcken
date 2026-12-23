// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/forge"
	"github.com/throcken-sh/throcken/internal/layout"
)

// keeperConfig lists alice first, so alice is the Head Keeper; bob is another
// listed approver.
const keeperConfig = "version: 1\ngate:\n  approvers: alice, bob\n"

// keeperRepo is main with a base config and a one-entry log, then a branch
// with a T-031 commit that adds docs/a.md and a hive brief under a full claim
// on docs. more adds commits.
func keeperRepo(t *testing.T, config string, more func(r gateRepo)) gateRepo {
	t.Helper()
	r := newGateRepo(t)
	r.write("README.md", []byte("hive\n"))
	r.write(layout.Decisions, gateLog(1))
	if config != "" {
		r.write(layout.Config, []byte(config))
	}
	r.commit("init")
	r.git("checkout", "-q", "-b", "branch")
	r.claimOn(31, []string{"x"}, "full", active, "docs")
	r.write("docs/a.md", []byte("a\n"))
	r.write(".throcken/hive/tasks/T-099.md", []byte("brief\n"))
	r.commit("T-031: change")
	if more != nil {
		more(r)
	}
	return r
}

// TestHeadKeeperHivePaths is T-056: a change under .throcken/hive/ passes only
// when the first listed approver approved exactly the head commit, and nothing
// else the gate checks gets weaker.
func TestHeadKeeperHivePaths(t *testing.T) {
	const brief = "file=.throcken/hive/tasks/T-099.md::leases: T-031: path is outside the claim directories"
	const passed = "hive paths approved by the Head Keeper alice at "
	const needKeeper = "hive paths need an approving review or throcken-approve comment from the Head Keeper (the first entry of gate.approvers)"
	add := func(files map[string]string, msg string) func(r gateRepo) {
		return func(r gateRepo) {
			for p, c := range files {
				r.write(p, []byte(c))
			}
			r.commit(msg)
		}
	}
	at := func(login, state string) func(head, prev string) []forge.Review {
		return func(head, prev string) []forge.Review { return []forge.Review{approval(1, login, state, head)} }
	}
	cases := []struct {
		name    string
		config  string
		more    func(r gateRepo)
		reviews func(head, prev string) []forge.Review
		code    int
		want    []string
		not     []string
	}{
		{name: "head keeper approved", reviews: at("alice", "APPROVED"), code: 0,
			want: []string{"leases: ok", "tiers: ok", "decisions: unchanged", passed}, not: []string{"::error"}},
		{name: "head keeper login case folded", reviews: at("ALICE", "APPROVED"), code: 0, want: []string{passed}},
		{name: "other approver", reviews: at("bob", "APPROVED"), code: 1,
			want: []string{brief, needKeeper}, not: []string{passed}},
		{name: "unlisted approver", reviews: at("carol", "APPROVED"), code: 1,
			want: []string{brief, noApproval}},
		{name: "no approval", reviews: func(string, string) []forge.Review { return nil }, code: 1,
			want: []string{brief, noApproval}},
		{name: "head keeper commented only", reviews: at("alice", "COMMENTED"), code: 1, want: []string{brief}},
		{name: "stale sha after a new push",
			more: add(map[string]string{"docs/b.md": "b\n"}, "T-031: more"),
			reviews: func(head, prev string) []forge.Review {
				return []forge.Review{approval(1, "alice", "APPROVED", prev)}
			}, code: 1, want: []string{brief, noApproval}, not: []string{passed}},
		// T-120: a review reported at the head whose body names an earlier
		// head does not count.
		{name: "approval naming an earlier head",
			more: baseMerge,
			reviews: func(head, prev string) []forge.Review {
				r := approval(1, "alice", "APPROVED", head)
				r.Approves = []string{prev}
				return []forge.Review{r}
			}, code: 1, want: []string{brief, noApproval, "its body has the line throcken-approve "}, not: []string{passed}},
		{name: "approval at head without a throcken-approve line",
			reviews: func(head, prev string) []forge.Review {
				return []forge.Review{bare(approval(1, "alice", "APPROVED", head))}
			},
			code: 1, want: []string{brief, noApproval, "its body has the line throcken-approve "}, not: []string{passed}},
		{name: "fresh approval naming the head after a push",
			more: baseMerge,
			reviews: func(head, prev string) []forge.Review {
				old := approval(1, "alice", "APPROVED", head)
				old.Approves = []string{prev}
				return []forge.Review{old, approval(2, "alice", "APPROVED", head)}
			}, code: 0, want: []string{"leases: ok", passed}, not: []string{"::error"}},
		{name: "other approver requests changes",
			reviews: func(head, prev string) []forge.Review {
				return []forge.Review{approval(1, "alice", "APPROVED", head), approval(2, "bob", "CHANGES_REQUESTED", head)}
			}, code: 1, want: []string{brief}, not: []string{passed}},
		{name: "tier 3 control paths still fail",
			more:    add(map[string]string{".throcken/control/x.md": "x\n", ".github/workflows/x.yml": "x\n", "go.mod": "module x\n"}, "T-031: control"),
			reviews: at("alice", "APPROVED"), code: 1,
			want: []string{"file=.throcken/control/x.md::tiers: Tier 3 path; only an admin bypass merges it, approval does not",
				"file=.github/workflows/x.yml::tiers: Tier 3 path", "file=go.mod::tiers: Tier 3 path", passed},
			not: []string{brief}},
		{name: "hive case variant is tier 3",
			// Through the index: a case-insensitive checkout would fold the directory.
			more: func(r gateRepo) {
				blob := r.gitIn("x\n", "hash-object", "-w", "--stdin")
				r.git("update-index", "--add", "--cacheinfo", "100644,"+blob+",.throcken/HIVE/x.md")
				r.git("commit", "-q", "-m", "T-031: variant")
			},
			reviews: at("alice", "APPROVED"), code: 1,
			want: []string{"file=.throcken/HIVE/x.md::tiers: Tier 3 path", passed}, not: []string{brief}},
		{name: "decisions append passes",
			more:    add(map[string]string{layout.Decisions: string(gateLog(2))}, "T-031: D-002"),
			reviews: at("alice", "APPROVED"), code: 0, want: []string{"decisions: ok, appended D-002", passed}},
		{name: "decisions non-append still fails",
			more:    add(map[string]string{layout.Decisions: string(bytes.Replace(gateLog(2), []byte("tiny."), []byte("tidy."), 1))}, "T-031: edit D-001"),
			reviews: at("alice", "APPROVED"), code: 1,
			want: []string{"leases: ok", "tiers: ok", "::error file=" + layout.Decisions + "::", passed}},
		{name: "unbound hive commit still fails",
			more:    add(map[string]string{".throcken/hive/x.md": "x\n"}, "records"),
			reviews: at("alice", "APPROVED"), code: 1, want: []string{"commit has no T-<id>"}},
		{name: "light claim still fails tier 2",
			more:    func(r gateRepo) { r.claimOn(31, []string{"x"}, "light", active, "docs") },
			reviews: at("alice", "APPROVED"), code: 1,
			want: []string{"file=.throcken/hive/tasks/T-099.md::tiers: Tier 2 path under a light claim", passed}},
		{name: "head keeper is read from base",
			config: "version: 1\ngate:\n  approvers: bob, alice\n", reviews: at("alice", "APPROVED"), code: 1,
			want: []string{brief, needKeeper}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := tc.config
			if config == "" {
				config = keeperConfig
			}
			r := keeperRepo(t, config, tc.more)
			head, prev := r.head(), r.git("rev-parse", "branch~1")
			useFake(t, &fakeReviews{rv: forge.PRReviews{Reviews: tc.reviews(head, prev)}})
			code, out := r.runWith(prEnv(writeEvent(t, head, "x", apprBody)), "verify")
			bad := code != tc.code
			for _, w := range tc.want {
				bad = bad || !strings.Contains(out, w)
			}
			for _, w := range tc.not {
				bad = bad || strings.Contains(out, w)
			}
			if bad {
				t.Errorf("exit %d, want %d\n%s", code, tc.code, out)
			}
		})
	}
}

// baseMerge adds a commit to main and merges main into the branch.
func baseMerge(r gateRepo) {
	r.git("checkout", "-q", "main")
	r.write("other.md", []byte("o\n"))
	r.commit("main moves")
	r.git("checkout", "-q", "branch")
	r.git("merge", "-q", "--no-ff", "-m", "Merge main into branch", "main")
}

// TestReviewBodyUnread: when a candidate review's body cannot be read, the
// review does not count and the gate says why; a comment naming the head
// still passes.
func TestReviewBodyUnread(t *testing.T) {
	const passed = "hive paths approved by the Head Keeper alice at "
	const why = "an approving review's body could not be read; that review was not counted"
	for _, withComment := range []bool{false, true} {
		r := keeperRepo(t, keeperConfig, nil)
		head := r.head()
		f := &fakeReviews{rv: forge.PRReviews{Reviews: []forge.Review{approval(1, "alice", "APPROVED", head)}},
			bodyErr: errors.New("read failed")}
		if withComment {
			f.comments = []forge.Comment{{ID: 1, Login: "alice", Created: apprTime, Approves: []string{head}}}
		}
		useFake(t, f)
		code, out := r.runWith(prEnv(writeEvent(t, head, "x", apprBody)), "verify")
		switch {
		case f.bodyReads != 1:
			t.Errorf("comment %v: %d body reads, want 1", withComment, f.bodyReads)
		case !withComment && (code != 1 || !strings.Contains(out, why) || strings.Contains(out, passed)):
			t.Errorf("no comment: exit %d\n%s", code, out)
		case withComment && (code != 0 || !strings.Contains(out, passed)):
			t.Errorf("comment: exit %d\n%s", code, out)
		}
	}
}

// TestReviewBodyReadOnlyForCandidates: bodies are read only for a listed
// approver's last deciding review when it is APPROVED at head.
func TestReviewBodyReadOnlyForCandidates(t *testing.T) {
	r := keeperRepo(t, keeperConfig, nil)
	head := r.head()
	f := &fakeReviews{rv: forge.PRReviews{Reviews: []forge.Review{
		approval(1, "alice", "APPROVED", otherHead), approval(2, "carol", "APPROVED", head),
		approval(3, "bob", "APPROVED", head), approval(4, "bob", "COMMENTED", head)}}}
	useFake(t, f)
	code, out := r.runWith(prEnv(writeEvent(t, head, "x", apprBody)), "verify")
	if code != 1 || f.bodyReads != 1 || !strings.Contains(out, "need an approving review or throcken-approve comment from the Head Keeper") {
		t.Errorf("exit %d, %d body reads, want 1\n%s", code, f.bodyReads, out)
	}
}

// TestHeadKeeperInertWithoutApprovers: with no gate.approvers there is no Head
// Keeper, so a hive change fails as before and no review is read.
func TestHeadKeeperInertWithoutApprovers(t *testing.T) {
	f := &fakeReviews{rv: forge.PRReviews{Reviews: []forge.Review{approval(1, "alice", "APPROVED", otherHead)}}}
	useFake(t, f)
	for _, config := range []string{"", "version: 1\ngate:\n  protected_paths: deploy/\n"} {
		r := keeperRepo(t, config, nil)
		code, out := r.runWith(prEnv(writeEvent(t, r.head(), "x", apprBody)), "verify")
		if code != 1 || !strings.Contains(out, ".throcken/hive/tasks/T-099.md") || strings.Contains(out, "approv") {
			t.Errorf("config %q: exit %d\n%s", config, code, out)
		}
	}
	if f.calls != 0 {
		t.Errorf("review source called %d times", f.calls)
	}
}

// TestHeadKeeperWaivesMissingClaim is T-154 W1 to W6 (W6 also covers a
// symlink and a gitlink under the task prefix): the Head Keeper's
// approval at head waives "no claim for <id>" only for a ticket whose every
// bound commit changes task files under .throcken/hive/tasks/ alone.
func TestHeadKeeperWaivesMissingClaim(t *testing.T) {
	const waived = "no claim for T-009; waived by the Head Keeper alice at "
	const missing = "no claim for T-009; claims must stay until merge"
	add := func(files ...string) func(r gateRepo) {
		return func(r gateRepo) {
			for _, p := range files {
				r.write(p, []byte("x\n"))
			}
			r.commit("T-009: more")
		}
	}
	// The T-008 commit on a valid claim, then the claimless T-009 task file.
	withClaim := func(r gateRepo) {
		r.claimOn(8, []string{"x"}, "full", active, "docs")
		r.write("docs/a.md", []byte("a\n"))
		r.write("other.md", []byte("o\n"))
		r.commit("T-008: docs and one file outside the claim")
	}
	cases := []struct {
		name  string
		file  string // the T-009 commit's file; default is the task file
		mode  string // when set, the task file is added through the index with this mode
		more  func(r gateRepo)
		login string
		stale bool // the approval names another head
		code  int
		want  []string
		not   []string
	}{
		{name: "W1 task file waived", login: "alice", code: 0, want: []string{"leases: ok", waived}, not: []string{missing}},
		{name: "W2 second commit outside task files", more: add("README.md"), login: "alice", code: 1,
			want: []string{missing}, not: []string{waived}},
		{name: "W3 listed approver who is not the Head Keeper", login: "bob", code: 1,
			want: []string{missing}, not: []string{waived}},
		{name: "W4 other ticket keeps its checks", more: withClaim, login: "alice", code: 1,
			want: []string{waived, "file=other.md::leases: T-008: path is outside the claim directories"},
			not:  []string{missing, "file=docs/a.md"}},
		{name: "W5 approval at an older head", login: "alice", stale: true, code: 1,
			want: []string{missing, noApproval}, not: []string{waived}},
		// T-163: adding a reviews file alone is a records-only batch, which
		// needs no claim; the Head Keeper's waiver is not what passes it.
		{name: "W6 reviews file", file: ".throcken/hive/reviews/T-009-x.md", login: "alice", code: 0,
			want: []string{recordsNote}, not: []string{missing, waived}},
		{name: "W6 TASKS case variant", file: ".throcken/hive/TASKS/T-009.md", login: "alice", code: 1,
			want: []string{missing}, not: []string{waived}},
		{name: "W6 symlink under tasks", mode: "120000", login: "alice", code: 1,
			want: []string{missing}, not: []string{waived}},
		{name: "W6 gitlink under tasks", mode: "160000", login: "alice", code: 1,
			want: []string{missing}, not: []string{waived}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newGateRepo(t)
			r.write("README.md", []byte("hive\n"))
			r.write(layout.Decisions, gateLog(1))
			r.write(layout.Config, []byte(keeperConfig))
			r.commit("init")
			r.git("checkout", "-q", "-b", "branch")
			file := tc.file
			if file == "" {
				file = ".throcken/hive/tasks/T-009.md"
			}
			switch tc.mode {
			case "":
				r.write(file, []byte("brief\n"))
				r.commit("T-009: brief")
			default:
				// Built in the index, so no symlink or submodule checkout is
				// needed; the blob file stays untracked.
				oid := "1111111111111111111111111111111111111111"
				if tc.mode == "120000" {
					r.write("link-target.txt", []byte("T-008.md"))
					oid = r.git("hash-object", "-w", "link-target.txt")
				}
				r.git("update-index", "--add", "--cacheinfo", tc.mode+","+oid+","+file)
				r.git("commit", "-q", "-m", "T-009: brief")
			}
			if tc.more != nil {
				tc.more(r)
			}
			head := r.head()
			if tc.stale {
				head = otherHead
			}
			useFake(t, &fakeReviews{rv: forge.PRReviews{Reviews: []forge.Review{approval(1, tc.login, "APPROVED", head)}}})
			code, out := r.runWith(prEnv(writeEvent(t, r.head(), "x", apprBody)), "leases")
			bad := code != tc.code
			for _, w := range tc.want {
				bad = bad || !strings.Contains(out, w)
			}
			for _, w := range tc.not {
				bad = bad || strings.Contains(out, w)
			}
			if bad {
				t.Errorf("exit %d, want %d\n%s", code, tc.code, out)
			}
		})
	}
}

func TestKeeperPath(t *testing.T) {
	cases := map[string]bool{
		".throcken/hive/DECISIONS.md":   true,
		".throcken/hive/tasks/T-099.md": true,
		".throcken/HIVE/x.md":           false,
		".Throcken/hive/x.md":           false,
		".throcken/control/config.yaml": false,
		".throcken/hivex/x.md":          false,
		"docs/.throcken/hive/x.md":      false,
		"docs/gate.md":                  false,
	}
	for p, want := range cases {
		if got := keeperPath(p); got != want {
			t.Errorf("keeperPath(%q) = %v, want %v", p, got, want)
		}
	}
}
