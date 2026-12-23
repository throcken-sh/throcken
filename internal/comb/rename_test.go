// SPDX-License-Identifier: Apache-2.0

package comb

import (
	"context"
	"errors"
	"testing"
)

// The old control folder name (T-176) is classified like the current one:
// Tier 3 in any case, with the exact-case hive folder as the one Tier 2 part.
// A repository that has not run throcken migrate keeps its protection.
func TestLegacyControlFolderTiers(t *testing.T) {
	cases := map[string]RiskTier{
		".waggle":                             Tier3ControlPlane,
		".waggle/control/config.yaml":         Tier3ControlPlane,
		".waggle/control/allowed_signers":     Tier3ControlPlane,
		".waggle/hivex/a":                     Tier3ControlPlane,
		".waggle/HIVE/tasks/a":                Tier3ControlPlane,
		".WAGGLE/control/x":                   Tier3ControlPlane,
		".waggle/hive/../control/config.yaml": Tier3ControlPlane,
		".waggle/hive":                        Tier2Logic,
		".waggle/hive/tasks/T-011.md":         Tier2Logic,
		".waggle/hive/DECISIONS.md":           Tier2Logic,
		"waggle/control/x":                    Tier0Trivial,
		".wagglex/control/x":                  Tier0Trivial,
	}
	for p, want := range cases {
		if got := RequiredMinTier(p); got != want {
			t.Errorf("RequiredMinTier(%q) = %d; want %d", p, got, want)
		}
	}
	for p, want := range map[string]bool{
		".waggle/hive":       true,
		".waggle/hive/x":     true,
		".throcken/hive/x":   true,
		".waggle/HIVE/x":     false,
		".waggle/hivex":      false,
		".waggle/control/x":  false,
		"docs/.waggle/hive/": false,
	} {
		if got := InHiveCarveOut(p); got != want {
			t.Errorf("InHiveCarveOut(%q) = %v; want %v", p, got, want)
		}
	}
}

// No claim can lease any part of the old control folder.
func TestAcquireLeaseRejectsLegacyControlFolder(t *testing.T) {
	requireGit(t)
	dir := newRepo(t, false)
	b := newBackend(t, dir, "", newClock())
	ctx := context.Background()
	for _, d := range []string{".waggle/hive/tasks", ".waggle/hive", ".waggle", ".Waggle/hive/x", ".waggle/control"} {
		err := b.AcquireLease(ctx, mkLease("T-001", "k1", "internal/ok", d))
		if !errors.Is(err, ErrThrockenDir) || !errors.Is(err, ErrTier3Path) {
			t.Errorf("dir %q: got %v; want ErrThrockenDir and ErrTier3Path", d, err)
		}
	}
	if refs := claimRefs(t, dir); refs != "" {
		t.Fatalf("refs created after rejection: %s", refs)
	}
}
