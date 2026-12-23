// SPDX-License-Identifier: Apache-2.0

package main

import (
	"slices"
	"strings"

	"github.com/throcken-sh/throcken/internal/comb"
)

// recordDirs are the hive folders a records-only batch may add files to
// (T-163, D-431). Exact case, like the hive carve-out itself.
var recordDirs = []string{".throcken/hive/media/", ".throcken/hive/reviews/"}

// recordsNote is the warning a records-only batch carries in place of a
// claim and the Head Keeper's line.
const recordsNote = "records-only batch: every change adds a file under .throcken/hive/media/ or .throcken/hive/reviews/, so no claim and no Head Keeper line are needed (T-163)"

// recordPath reports whether p is under a record folder and still a hive path
// only the Head Keeper could pass before T-163.
func recordPath(p string) bool {
	return keeperPath(p) && slices.ContainsFunc(recordDirs, func(d string) bool {
		return strings.HasPrefix(p, d) && len(p) > len(d)
	})
}

// recordAdd reports whether ch adds a regular, non-executable file at a
// record path. A modification, deletion, rename side, symlink, submodule or
// executable is not a record add.
func recordAdd(ch comb.Change) bool {
	return ch.OldMode == "000000" && ch.NewMode == "100644" && recordPath(ch.Path)
}

// recordsOnly reports whether every commit of cs changes only record adds,
// with at least one change in all: then the PR is a records-only batch. Each
// commit is read as scan reads it, a base update from its base side; any
// other merge commit is not a records batch. A path the base config lists in
// gate.protected_paths never counts as a record.
func (s *commitScan) recordsOnly(cs []gateCommit) (bool, error) {
	n := 0
	for _, c := range cs {
		diffFrom := c
		if len(c.parents) > 1 {
			base, err := s.isBaseMerge(c)
			if err != nil || !base {
				return false, err
			}
			diffFrom.parents = []string{c.parents[1]}
		}
		changes, err := commitChanges(s.g, diffFrom)
		if err != nil {
			return false, err
		}
		for _, ch := range changes {
			if !recordAdd(ch) || s.policy.RequiredMinTier(ch.Path) != comb.Tier2Logic {
				return false, nil
			}
		}
		n += len(changes)
	}
	return n > 0, nil
}
