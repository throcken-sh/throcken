// SPDX-License-Identifier: Apache-2.0

package comb

import (
	"context"
	"errors"
	"testing"
)

// The renamed control folder (T-176) is classified like the current one:
// Tier 3 in any case, with the exact-case hive folder as the one Tier 2 part.
func TestRenamedControlFolderTiers(t *testing.T) {
	cases := map[string]RiskTier{
		".throcken":                             Tier3ControlPlane,
		".throcken/control/config.yaml":         Tier3ControlPlane,
		".throcken/control/allowed_signers":     Tier3ControlPlane,
		".throcken/hivex/a":                     Tier3ControlPlane,
		".throcken/HIVE/tasks/a":                Tier3ControlPlane,
		".THROCKEN/control/x":                   Tier3ControlPlane,
		".throcken/hive/../control/config.yaml": Tier3ControlPlane,
		".throcken/hive":                        Tier2Logic,
		".throcken/hive/tasks/T-011.md":         Tier2Logic,
		".throcken/hive/DECISIONS.md":           Tier2Logic,
		"throcken/control/x":                    Tier0Trivial,
		".throckenx/control/x":                  Tier0Trivial,
	}
	for p, want := range cases {
		if got := RequiredMinTier(p); got != want {
			t.Errorf("RequiredMinTier(%q) = %d; want %d", p, got, want)
		}
	}
	for p, want := range map[string]bool{
		".throcken/hive":       true,
		".throcken/hive/x":     true,
		".throcken/hive/x":     true,
		".throcken/HIVE/x":     false,
		".throcken/hivex":      false,
		".throcken/control/x":  false,
		"docs/.throcken/hive/": false,
	} {
		if got := InHiveCarveOut(p); got != want {
			t.Errorf("InHiveCarveOut(%q) = %v; want %v", p, got, want)
		}
	}
}

// No claim can lease any part of the renamed control folder.
func TestAcquireLeaseRejectsRenamedControlFolder(t *testing.T) {
	requireGit(t)
	dir := newRepo(t, false)
	b := newBackend(t, dir, "", newClock())
	ctx := context.Background()
	for _, d := range []string{".throcken/hive/tasks", ".throcken/hive", ".throcken", ".Throcken/hive/x", ".throcken/control"} {
		err := b.AcquireLease(ctx, mkLease("T-001", "k1", "internal/ok", d))
		if !errors.Is(err, ErrThrockenDir) || !errors.Is(err, ErrTier3Path) {
			t.Errorf("dir %q: got %v; want ErrThrockenDir and ErrTier3Path", d, err)
		}
	}
	if refs := claimRefs(t, dir); refs != "" {
		t.Fatalf("refs created after rejection: %s", refs)
	}
}
