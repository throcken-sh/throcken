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

// The gate no longer reads a decisions log under the old folder name. A base
// or a head that holds one fails with the way out, so the move cannot pass as
// "no change" and the old log cannot be edited unseen.
func TestGateDecisionsRefuseTheOldPath(t *testing.T) {
	const baseErr = "decisions: FAIL: base: the decisions log is still at " + legacyDecisions + ", which this gate no longer reads"
	const headErr = "decisions: FAIL: head: the decisions log is still at " + legacyDecisions + ", which this gate no longer reads"
	t.Run("move", func(t *testing.T) {
		r := legacyWithLog(t)
		r.git("rm", "-q", legacyDecisions)
		r.write(layout.Decisions, gateLog(1))
		r.commit("move")
		r.check(t, 1, "", baseErr, nil)
	})
	t.Run("append in place", func(t *testing.T) {
		r := legacyWithLog(t)
		r.write(legacyDecisions, gateLog(2))
		r.commit("D-002")
		r.check(t, 1, "", baseErr, nil)
	})
	t.Run("delete", func(t *testing.T) {
		r := legacyWithLog(t)
		r.git("rm", "-q", legacyDecisions)
		r.commit("delete")
		r.check(t, 1, "", baseErr, nil)
	})
	t.Run("copy to both paths", func(t *testing.T) {
		r := legacyWithLog(t)
		r.write(layout.Decisions, gateLog(2))
		r.commit("copy")
		r.check(t, 1, "", baseErr, nil)
	})
	t.Run("move back", func(t *testing.T) {
		r := mainWithLog(t)
		r.git("rm", "-q", layout.Decisions)
		r.write(legacyDecisions, gateLog(2))
		r.commit("move back")
		r.check(t, 1, "", headErr, nil)
	})
	t.Run("added beside the log", func(t *testing.T) {
		r := mainWithLog(t)
		r.write(legacyDecisions, gateLog(1))
		r.commit("add old path")
		r.check(t, 1, "", headErr, nil)
	})
	t.Run("case variant", func(t *testing.T) {
		r := legacyWithLog(t)
		r.write("blob.txt", gateLog(1))
		oid := r.git("hash-object", "-w", "blob.txt")
		r.git("update-index", "--add", "--cacheinfo", "100644,"+oid+",.waggle/hive/decisions.md")
		r.git("commit", "-q", "-m", "case variant")
		r.check(t, 1, "", "decisions: FAIL: .waggle/hive/decisions.md is a case variant", nil)
	})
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
