// SPDX-License-Identifier: Apache-2.0

package nectar

import (
	"context"
	"testing"

	"github.com/throcken-sh/throcken/internal/dispatch"
)

// History written before the rename carries a Waggle-Ticket trailer. The
// scorer still reads it on the default branch (logFormat in git.go, Bind in
// bind.go), while the gate no longer does on a pull request.
func TestScoreReadsLegacyTicketTrailer(t *testing.T) {
	f := newFx(t)
	sha := f.commit("tidy things\n\nWaggle-Ticket: T-007", map[string]string{"x.txt": lines(10, "x")})
	f.addReceipt(f.receipt("T-007", "alice", sha), "")
	rep := f.score(late)
	if rep.Counts.Unbound != 0 {
		t.Fatalf("legacy trailer left the commit unbound: %+v", rep.Counts)
	}
	if u := unitFor(t, rep, "T-007"); u.KeeperID == nil || *u.KeeperID != "alice" {
		t.Fatalf("%+v", u)
	}

	// A subject and an old trailer that name different tasks bind none, as for the new key.
	g := newFx(t)
	g.commit("T-005: x\n\nWaggle-Ticket: T-006", map[string]string{"c.txt": "c\n"})
	if rep := g.score(late); rep.Counts.Unbound != 1 || len(rep.Units) != 1 {
		t.Fatalf("%+v", rep.Counts)
	}

	// A pull request merged with a merge commit binds through its side
	// commits, which bindLogFormat in bind.go reads (mergeTask).
	h := newFx(t)
	h.commit("base", map[string]string{"base.txt": "x\n"})
	merge := h.pr("side", "more things\n\nWaggle-Ticket: T-008", map[string]string{"y.txt": lines(10, "y")})
	pg := &dispatch.Git{Dir: h.dir}
	out, err := pg.Run(context.Background(), "log", "--first-parent", "-n", "1", bindLogFormat, merge)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := parseLog(string(out))
	if err != nil || len(cs) != 1 {
		t.Fatalf("%v %v", cs, err)
	}
	if task, err := mergeTask(context.Background(), pg, cs[0]); err != nil || task != "T-008" {
		t.Fatalf("mergeTask = %q, %v", task, err)
	}
}
