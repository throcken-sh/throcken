// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/comb"
	"github.com/throcken-sh/throcken/internal/forge"
	"github.com/throcken-sh/throcken/internal/layout"
)

// recordsRepo is main with keeperConfig, a one-entry log, a task file and a
// record file, then a branch named records-x. more adds the branch commits.
func recordsRepo(t *testing.T, config string, more func(r gateRepo)) gateRepo {
	t.Helper()
	r := newGateRepo(t)
	r.write("README.md", []byte("hive\n"))
	r.write(layout.Decisions, gateLog(1))
	r.write(layout.Config, []byte(config))
	r.write(".throcken/hive/tasks/T-099.md", []byte("brief\n"))
	r.write(".throcken/hive/media/T-099/old.json", []byte("{}\n"))
	r.commit("init")
	r.git("checkout", "-q", "-b", "branch")
	more(r)
	return r
}

// runRecords runs verify as a pull_request from branch records-x with no
// review and no comment.
func runRecords(t *testing.T, r gateRepo) (int, string) {
	t.Helper()
	useFake(t, &fakeReviews{rv: forge.PRReviews{}})
	return r.runWith(prEnv(writeEvent(t, r.head(), "records-x", "Records\n\nThrocken-Ticket: T-138\n")), "verify")
}

func addCommit(files map[string]string, msg string) func(r gateRepo) {
	return func(r gateRepo) {
		for p, c := range files {
			r.write(p, []byte(c))
		}
		r.commit(msg)
	}
}

func chain(fs ...func(r gateRepo)) func(r gateRepo) {
	return func(r gateRepo) {
		for _, f := range fs {
			f(r)
		}
	}
}

// TestRecordsOnlyBatch is T-163 (D-431): a PR that only adds regular files
// under .throcken/hive/media/ or .throcken/hive/reviews/ passes with no claim and
// no Head Keeper line; anything more needs the line exactly as before.
func TestRecordsOnlyBatch(t *testing.T) {
	media := addCommit(map[string]string{".throcken/hive/media/T-138/day0.json": "{}\n"}, "T-138: Record day 0")
	review := addCommit(map[string]string{".throcken/hive/reviews/T-138a-opus.md": "review\n"}, "T-138: Record the guard review")
	const noClaim = "no claim for T-138; claims must stay until merge"
	// claimed gives T-138 a full claim on docs that names records-x, so a
	// hive change shows up as a file finding rather than a missing claim.
	claimed := func(r gateRepo) { r.claimOn(138, []string{"records-x"}, "full", active, "docs") }
	const outside = "::leases: T-138: path is outside the claim directories"
	passes := []struct {
		name string
		more func(r gateRepo)
	}{
		{"media add, no claim", media},
		{"review add, no claim", review},
		{"two commits", chain(media, review)},
		{"live claim on other dirs and branches", chain(func(r gateRepo) { r.claimOn(138, []string{"t-138"}, "full", active, "examples/dogfood") }, media)},
		{"light claim", chain(func(r gateRepo) { r.claimOn(138, []string{"records-x"}, "light", active, "docs") }, media)},
		{"update from base", chain(media, baseMerge)},
	}
	for _, tc := range passes {
		t.Run("pass/"+tc.name, func(t *testing.T) {
			r := recordsRepo(t, keeperConfig, tc.more)
			code, out := runRecords(t, r)
			if code != 0 || !strings.Contains(out, recordsNote) || !strings.Contains(out, "leases: ok") || !strings.Contains(out, "tiers: ok") {
				t.Errorf("exit %d, want 0\n%s", code, out)
			}
		})
	}

	fails := []struct {
		name string
		more func(r gateRepo)
		want string
	}{
		{"also modifies a task file", chain(media, addCommit(map[string]string{".throcken/hive/tasks/T-099.md": "brief, done\n"}, "T-138: done")), noClaim},
		{"also modifies a task file, claimed", chain(claimed, media, addCommit(map[string]string{".throcken/hive/tasks/T-099.md": "brief, done\n"}, "T-138: done")), "file=.throcken/hive/tasks/T-099.md" + outside},
		{"also appends a decision, claimed", chain(claimed, media, addCommit(map[string]string{layout.Decisions: string(gateLog(2))}, "T-138: D-002")), "file=" + layout.Decisions + outside},
		{"adds a task file, claimed", chain(claimed, addCommit(map[string]string{".throcken/hive/tasks/T-200.md": "stub\n"}, "T-138: stub")), "file=.throcken/hive/tasks/T-200.md" + outside},
		{"adds a hive file outside the record folders, claimed", chain(claimed, addCommit(map[string]string{".throcken/hive/notes.md": "n\n"}, "T-138: notes")), "file=.throcken/hive/notes.md" + outside},
		{"modifies a record, claimed", chain(claimed, addCommit(map[string]string{".throcken/hive/media/T-099/old.json": "{\"a\":1}\n"}, "T-138: edit")), "file=.throcken/hive/media/T-099/old.json" + outside},
		{"deletes a record", func(r gateRepo) {
			r.git("rm", "-q", ".throcken/hive/media/T-099/old.json")
			r.git("commit", "-q", "-m", "T-138: drop")
		}, noClaim},
		{"adds then edits its own record, claimed", chain(claimed, media, addCommit(map[string]string{".throcken/hive/media/T-138/day0.json": "{\"b\":2}\n"}, "T-138: fix")), "file=.throcken/hive/media/T-138/day0.json" + outside},
		{"also changes code", chain(media, addCommit(map[string]string{"docs/a.md": "a\n"}, "T-138: docs")), noClaim},
		{"symlink under media", func(r gateRepo) {
			blob := r.gitIn("../tasks/T-099.md", "hash-object", "-w", "--stdin")
			r.git("update-index", "--add", "--cacheinfo", "120000,"+blob+",.throcken/hive/media/T-138/link")
			r.git("commit", "-q", "-m", "T-138: link")
		}, noClaim},
		{"executable under media", func(r gateRepo) {
			blob := r.gitIn("#!/bin/sh\n", "hash-object", "-w", "--stdin")
			r.git("update-index", "--add", "--cacheinfo", "100755,"+blob+",.throcken/hive/media/T-138/run.sh")
			r.git("commit", "-q", "-m", "T-138: script")
		}, noClaim},
		{"case variant of the record folder", func(r gateRepo) {
			blob := r.gitIn("x\n", "hash-object", "-w", "--stdin")
			r.git("update-index", "--add", "--cacheinfo", "100644,"+blob+",.throcken/hive/Media/x.json")
			r.git("commit", "-q", "-m", "T-138: variant")
		}, noClaim},
		{"claim that does not name the branch, plus a code change", chain(
			func(r gateRepo) { r.claimOn(138, []string{"t-138"}, "full", active, "docs") }, media,
			addCommit(map[string]string{"docs/a.md": "a\n"}, "T-138: docs")), "claim does not name this pull request's branch"},
	}
	for _, tc := range fails {
		t.Run("fail/"+tc.name, func(t *testing.T) {
			r := recordsRepo(t, keeperConfig, tc.more)
			code, out := runRecords(t, r)
			if code != 1 || !strings.Contains(out, tc.want) || strings.Contains(out, recordsNote) {
				t.Errorf("exit %d, want 1 with %q and no records note\n%s", code, tc.want, out)
			}
		})
	}

	// The binding rule still holds: a records commit must name its ticket.
	t.Run("fail/unbound records commit", func(t *testing.T) {
		r := recordsRepo(t, keeperConfig, addCommit(map[string]string{".throcken/hive/media/x.json": "{}\n"}, "records"))
		code, out := runRecords(t, r)
		if code != 1 || !strings.Contains(out, "commit has no T-<id>") {
			t.Errorf("exit %d, want 1\n%s", code, out)
		}
	})

	// A record folder listed in gate.protected_paths stays protected.
	t.Run("fail/protected record folder", func(t *testing.T) {
		r := recordsRepo(t, keeperConfig+"  protected_paths: \".throcken/hive/media/\"\n", media)
		code, out := runRecords(t, r)
		if code != 1 || strings.Contains(out, recordsNote) {
			t.Errorf("exit %d, want 1 and no records note\n%s", code, out)
		}
	})
}

func TestRecordAdd(t *testing.T) {
	for _, c := range []struct {
		path, oldMode, newMode string
		want                   bool
	}{
		{".throcken/hive/media/T-1/a.json", "000000", "100644", true},
		{".throcken/hive/reviews/T-1a.md", "000000", "100644", true},
		{".throcken/hive/media/", "000000", "100644", false},
		{".throcken/hive/media/a.json", "100644", "100644", false},
		{".throcken/hive/media/a.json", "100644", "000000", false},
		{".throcken/hive/media/a.json", "000000", "100755", false},
		{".throcken/hive/media/a.json", "000000", "120000", false},
		{".throcken/hive/media/a.json", "000000", "160000", false},
		{".throcken/hive/mediax/a.json", "000000", "100644", false},
		{".throcken/hive/tasks/T-1.md", "000000", "100644", false},
		{".throcken/hive/DECISIONS.md", "000000", "100644", false},
		{".throcken/control/media/a.json", "000000", "100644", false},
		{".throcken/HIVE/media/a.json", "000000", "100644", false},
	} {
		if got := recordAdd(changeOf(c.path, c.oldMode, c.newMode)); got != c.want {
			t.Errorf("recordAdd(%s %s->%s) = %v, want %v", c.path, c.oldMode, c.newMode, got, c.want)
		}
	}
}

func changeOf(path, oldMode, newMode string) comb.Change {
	return comb.Change{Path: path, OldMode: oldMode, NewMode: newMode}
}
