// SPDX-License-Identifier: Apache-2.0

package comb

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/layout"
)

func TestRequiredMinTierFootprint(t *testing.T) {
	cases := map[string]RiskTier{
		".throcken":                             Tier3ControlPlane,
		".throcken/control/config.yaml":         Tier3ControlPlane,
		".throcken/worktrees/x":                 Tier3ControlPlane,
		".throcken/future/x":                    Tier3ControlPlane,
		".throcken/hivex/a":                     Tier3ControlPlane,
		".throcken/HIVE/tasks/a":                Tier3ControlPlane,
		".THROCKEN/control/x":                   Tier3ControlPlane,
		".throcken/hive/../control/config.yaml": Tier3ControlPlane,
		".GitHub/Workflows/ci.yml":              Tier3ControlPlane,
		".gitlab-ci.yml":                        Tier3ControlPlane,
		".devcontainer/devcontainer.json":       Tier3ControlPlane,
		".throcken/hive":                        Tier2Logic,
		".throcken/hive/tasks/T-011.md":         Tier2Logic,
		"CLAUDE.md":                             Tier2Logic,
		"agents.md":                             Tier2Logic,
		"THROCKEN.md":                           Tier0Trivial,
		"DECISIONS.md":                          Tier0Trivial,
		"docs/tasks/T-1.md":                     Tier0Trivial,
		"docs/RFC-0003.md":                      Tier0Trivial,
		"docs/GLOSSARY.md":                      Tier0Trivial,
		".github/ISSUE_TEMPLATE/bug.md":         Tier0Trivial,
	}
	for p, want := range cases {
		if got := RequiredMinTier(p); got != want {
			t.Errorf("RequiredMinTier(%q) = %d; want %d", p, got, want)
		}
	}
}

func TestLayoutPathsClassify(t *testing.T) {
	control := []string{
		layout.Root, layout.ControlDir, layout.Worktrees, layout.Config, layout.Roster,
		layout.RolesDir, layout.ThrockenMD, layout.Devcontainer, layout.Local, layout.Socket,
		layout.GateWorkflow,
	}
	control = append(control, layout.Managed...)
	control = append(control, layout.Seeded...)
	for _, p := range control {
		if got := RequiredMinTier(p); got != Tier3ControlPlane {
			t.Errorf("control path %q = tier %d; want 3", p, got)
		}
	}
	hive := []string{
		layout.HiveDir, layout.TasksDir, layout.ReviewsDir, layout.MediaDir,
		layout.Decisions, layout.Workplan, layout.Roadmap, layout.SpecsDir,
	}
	for _, p := range hive {
		if got := RequiredMinTier(p); got != Tier2Logic {
			t.Errorf("hive path %q = tier %d; want 2", p, got)
		}
	}
	if HiveCarveOut != layout.HiveDir+"/" {
		t.Errorf("HiveCarveOut = %q; want %q", HiveCarveOut, layout.HiveDir+"/")
	}
}

// No Tier 3 entry may lie inside the hive carve-out, in any case, or the
// carve-out would downgrade it.
func TestNoTier3InsideCarveOut(t *testing.T) {
	lc := strings.ToLower(HiveCarveOut)
	for _, p := range HardcodedTier3Prefixes {
		lp := strings.ToLower(p)
		if lp == strings.TrimSuffix(lc, "/") || strings.HasPrefix(lp, lc) {
			t.Errorf("Tier 3 entry %q lies inside the hive carve-out %q", p, HiveCarveOut)
		}
	}
}

func TestAcquireLeaseRejectsThrockenDir(t *testing.T) {
	requireGit(t)
	dir := newRepo(t, false)
	b := newBackend(t, dir, "", newClock())
	ctx := context.Background()
	for _, d := range []string{".throcken/hive/tasks", ".throcken/hive", ".throcken", ".Throcken/hive/x"} {
		err := b.AcquireLease(ctx, mkLease("T-001", "k1", "internal/ok", d))
		if !errors.Is(err, ErrThrockenDir) || !errors.Is(err, ErrTier3Path) {
			t.Errorf("dir %q: got %v; want ErrThrockenDir and ErrTier3Path", d, err)
		}
	}
	if err := b.AcquireLease(ctx, mkLease("T-001", "k1", ".")); !errors.Is(err, ErrTier3Path) {
		t.Errorf("dir \".\": got %v; want ErrTier3Path", err)
	}
	if refs := claimRefs(t, dir); refs != "" {
		t.Fatalf("refs created after rejection: %s", refs)
	}
	// A sibling that only shares a name prefix is not .throcken.
	if err := b.AcquireLease(ctx, mkLease("T-001", "k1", ".throcken-notes")); err != nil {
		t.Errorf(".throcken-notes: %v", err)
	}
}
