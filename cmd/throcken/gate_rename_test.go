// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"

	"github.com/throcken-sh/throcken/internal/layout"
)

// legacyWithLog creates main with a one-entry log under the old control
// folder name, then a branch.
func legacyWithLog(t *testing.T) gateRepo {
	t.Helper()
	r := newGateRepo(t)
	r.write("README.md", []byte("hive\n"))
	r.write(legacyDecisions, gateLog(1))
	r.commit("D-001")
	r.git("checkout", "-q", "-b", "branch")
	return r
}

// A pull request that moves the control folder carries the decisions log from
// one path to the other. The check follows the log: the move alone changes
// nothing, a move with an append passes as that append, and a move that edits
// or drops an entry fails like the same edit in place.
func TestGateDecisionsFollowTheMove(t *testing.T) {
	move := func(t *testing.T, next []byte) gateRepo {
		t.Helper()
		r := legacyWithLog(t)
		r.git("rm", "-q", legacyDecisions)
		if next != nil {
			r.write(layout.Decisions, next)
		}
		r.commit("move")
		return r
	}
	t.Run("move only", func(t *testing.T) {
		move(t, gateLog(1)).check(t, 0, "decisions: unchanged\n", "", nil)
	})
	t.Run("move and append", func(t *testing.T) {
		move(t, gateLog(2)).check(t, 0, "decisions: ok, appended D-002\n", "", nil)
	})
	t.Run("move and rewrite", func(t *testing.T) {
		edited := append([]byte(nil), gateLog(1)...)
		for i := range edited {
			if edited[i] == 'B' {
				edited[i] = 'C'
				break
			}
		}
		move(t, edited).check(t, 1, "", "decisions: FAIL: ", nil)
	})
	t.Run("move and drop", func(t *testing.T) {
		move(t, nil).check(t, 1, "", "decisions: FAIL: ", nil)
	})
	t.Run("move back", func(t *testing.T) {
		r := mainWithLog(t)
		r.git("rm", "-q", layout.Decisions)
		r.write(legacyDecisions, gateLog(2))
		r.commit("move back")
		r.check(t, 0, "decisions: ok, appended D-002\n", "", nil)
	})
}

// A head that holds a log at both paths fails: nothing says which is the record.
func TestGateDecisionsBothPaths(t *testing.T) {
	r := legacyWithLog(t)
	r.write(layout.Decisions, gateLog(2))
	r.commit("copy")
	r.check(t, 1, "", "decisions: FAIL: head: both "+layout.Decisions+" and "+legacyDecisions+" exist", nil)
}

// A log under the old folder name is still checked in place, for a
// repository that has not moved.
func TestGateDecisionsLegacyFolder(t *testing.T) {
	r := legacyWithLog(t)
	r.write(legacyDecisions, gateLog(2))
	r.commit("D-002")
	r.check(t, 0, "decisions: ok, appended D-002\n", "", nil)

	r.git("rm", "-q", legacyDecisions)
	r.commit("delete")
	r.check(t, 1, "", "decisions: FAIL: ", nil)

	r.git("checkout", "-q", "main")
	r.git("checkout", "-q", "-B", "branch")
	r.write("blob.txt", gateLog(1))
	oid := r.git("hash-object", "-w", "blob.txt")
	r.git("update-index", "--add", "--cacheinfo", "100644,"+oid+",.waggle/hive/decisions.md")
	r.git("commit", "-q", "-m", "case variant")
	r.check(t, 1, "", "decisions: FAIL: .waggle/hive/decisions.md is a case variant", nil)
}

// The Head Keeper's approval covers hive paths under either folder name, and
// never a case variant or a control path.
func TestKeeperPathLegacyFolder(t *testing.T) {
	for p, want := range map[string]bool{
		".throcken/hive/tasks/T-001.md": true,
		".waggle/hive/tasks/T-001.md":   true,
		".waggle/hive/DECISIONS.md":     true,
		".waggle/HIVE/tasks/T-001.md":   false,
		".waggle/control/config.yaml":   false,
		".waggle/hivex/a":               false,
		"docs/.waggle/hive/tasks/a.md":  false,
	} {
		if got := keeperPath(p); got != want {
			t.Errorf("keeperPath(%q) = %v; want %v", p, got, want)
		}
	}
}
