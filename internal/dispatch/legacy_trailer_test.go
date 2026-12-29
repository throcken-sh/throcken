// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"context"
	"testing"
	"time"
)

// History written before the rename carries a Waggle-Ticket trailer. A
// release still finds the merged work of such a task on the default branch
// (bindLogFormat in merged.go), though the gate no longer binds it on a pull
// request.
func TestBindingRunReadsLegacyTicketTrailer(t *testing.T) {
	dir, g := newRepo(t)
	ctx := context.Background()

	write(t, dir, "internal/x/b.go", "package x\n")
	sh(t, dir, "add", "-A")
	sh(t, dir, "commit", "-q", "-m", "tidy x\n\nWaggle-Ticket: T-044")
	direct := sh(t, dir, "rev-parse", "HEAD")
	last, base, found, err := bindingRun(ctx, g, "main", "T-044", time.Time{})
	if err != nil || !found || last.oid != direct || base == "" {
		t.Fatalf("direct commit: last %q base %q found %v err %v", last.oid, base, found, err)
	}

	// A pull request merged with a merge commit binds through its side commits.
	sh(t, dir, "checkout", "-q", "-b", "side")
	write(t, dir, "internal/x/c.go", "package x\n")
	sh(t, dir, "add", "-A")
	sh(t, dir, "commit", "-q", "-m", "more x\n\nWaggle-Ticket: T-045")
	sh(t, dir, "checkout", "-q", "main")
	sh(t, dir, "merge", "-q", "--no-ff", "-m", "Merge pull request #1 from org/side", "side")
	merge := sh(t, dir, "rev-parse", "HEAD")
	last, _, found, err = bindingRun(ctx, g, "main", "T-045", time.Time{})
	if err != nil || !found || last.oid != merge {
		t.Fatalf("merge commit: last %q found %v err %v", last.oid, found, err)
	}
}
