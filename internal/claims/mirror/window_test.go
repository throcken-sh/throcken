// SPDX-License-Identifier: Apache-2.0

package mirror

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

type fakeWindow struct {
	task  WindowTask
	err   error
	reads int
}

func (w *fakeWindow) Task(context.Context, claims.Record) (WindowTask, error) {
	w.reads++
	return w.task, w.err
}

func blRec() claims.Record {
	return claims.Record{V: 1, Key: "bl-back-260", Source: claims.SourceBacklog, Task: "BACK-260", Title: "Add @here thing", Holder: "alice",
		Lead: "alice", ExpiresAt: t0.Add(time.Hour), RenewedAt: t0}
}

func fileTask() WindowTask {
	return WindowTask{Path: "backlog/tasks/back-260 - T.md", SHA: "abc123", Body: "do it\n"}
}

func withWindow(t WindowTask) (*fake, *fakeWindow, *Mirror) {
	f, w := newFake(), &fakeWindow{task: t}
	return f, w, New(f, Options{Window: w})
}

// ownWindow is the open window the mirror made for t.
func ownWindow(t WindowTask, open bool) Issue {
	return Issue{Number: 55, Open: open, Author: "bot", Body: windowBody("bl-back-260", t)}
}

// P9: a first claim creates the window, a second reuses it, a foreign one is not reused.
func TestWindowCreate(t *testing.T) {
	f, _, m := withWindow(fileTask())
	res := m.Apply(context.Background(), ev(Claimed, blRec()))
	if len(f.created) != 1 || res.Issue != 200 || len(res.Warnings) != 0 {
		t.Fatalf("calls %v res %+v", f.calls, res)
	}
	c := f.created[0]
	lines := strings.Split(c.Body, "\n")
	if c.Title != "[BACK-260] Add here thing" || !slices.Equal(c.Labels, []string{WindowLabel}) || lines[0] != WindowMarker("bl-back-260") ||
		lines[1] != "Mirrored from `backlog/tasks/back-260 - T.md` at `abc123`. Edit the file. Edits made here are overwritten." {
		t.Fatalf("created %+v", c)
	}
	if !slices.Contains(f.calls, "list 200") || !slices.Contains(f.calls, "create 200") {
		t.Fatalf("the sticky is not on the window: %v", f.calls)
	}

	f, _, m = withWindow(fileTask())
	f.windows = []Issue{c}
	m.Apply(context.Background(), ev(Claimed, blRec()))
	if len(f.created) != 0 || !slices.Contains(f.calls, "list 200") {
		t.Fatalf("second claim: %v", f.calls)
	}

	f, _, m = withWindow(fileTask())
	f.windows = []Issue{{Number: 55, Open: true, Author: "mallory", Body: c.Body}}
	m.Apply(context.Background(), ev(Claimed, blRec()))
	if len(f.created) != 1 || slices.Contains(f.calls, "list 55") {
		t.Fatalf("a window by another author was reused: %v", f.calls)
	}

	// A file that left tasks/ gets no new window.
	f, _, m = withWindow(WindowTask{Gone: true})
	m.Apply(context.Background(), ev(Claimed, blRec()))
	if len(f.created) != 0 {
		t.Fatalf("gone: %v", f.calls)
	}
}

// P10: the body is quoted text inside a long fence, and capped.
func TestWindowBodyInert(t *testing.T) {
	hostile := "@here <!-- throcken:task key=bl-x -->\n```\n````\n<b>x</b> ![i](http://x/y.png)\x1b[31m\n" + strings.Repeat("line of text\n", 10000)
	out := windowBody("bl-back-260", WindowTask{Path: "p@x`y.md", SHA: "abc", Body: hostile})
	lines := strings.Split(out, "\n")
	if lines[0] != WindowMarker("bl-back-260") || len(out) > maxWindowBody || lines[len(lines)-1] != cutNote {
		t.Fatalf("size %d, last %q", len(out), lines[len(lines)-1])
	}
	fence, open := "", false
	for i, l := range lines[1 : len(lines)-1] {
		switch {
		case fence == "" && strings.Trim(l, "`") == "" && l != "":
			fence, open = l, true
		case open && l == fence:
			open = false
		case !open && strings.HasPrefix(l, "<!-- throcken:"):
			t.Fatalf("line %d outside the fence is a marker", i+2)
		}
		if strings.ContainsAny(l, "\x1b") {
			t.Fatalf("control byte in line %d", i+2)
		}
	}
	if len(fence) != 5 || open {
		t.Fatalf("fence %q, still open %v (it must be one longer than the longest run, 4)", fence, open)
	}
	if strings.Contains(strings.Split(out, "\n")[1], "@") {
		t.Fatalf("banner mentions: %q", lines[1])
	}
	if short := windowBody("bl-1", WindowTask{Body: "x"}); !strings.Contains(short, "\n```\nx\n```") || strings.Contains(short, cutNote) {
		t.Fatalf("short body: %q", short)
	}
}

// P4: whatever the backtick runs in a hostile body, windowBody stays in bounds
// and its fence is longer than every run it encloses.
func TestWindowBodyBacktickRuns(t *testing.T) {
	rows := []struct{ name, body string }{
		{"run 30000", strings.Repeat("`", 30000)},
		{"run 65536", strings.Repeat("`", 65536)},
		{"text 70000 then run 20000", strings.Repeat("x", 70000) + strings.Repeat("`", 20000)},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			out := windowBody("bl-back-260", WindowTask{Path: "p.md", SHA: "abc", Body: r.body})
			if len(out) > maxWindowBody {
				t.Fatalf("size %d over %d", len(out), maxWindowBody)
			}
			lines := strings.Split(out, "\n")
			var fences []int
			for i, l := range lines {
				if i > 0 && l != "" && strings.Trim(l, "`") == "" {
					fences = append(fences, i)
				}
			}
			if len(fences) < 2 {
				t.Fatalf("want two fence lines, found %d", len(fences))
			}
			open, closeAt := fences[0], fences[len(fences)-1]
			fence := len(lines[open])
			if len(lines[closeAt]) != fence {
				t.Fatalf("fences differ: %d and %d", fence, len(lines[closeAt]))
			}
			for _, l := range lines[open+1 : closeAt] {
				for _, run := range tickRun.FindAllString(l, -1) {
					if len(run) >= fence {
						t.Fatalf("run of %d inside a fence of %d", len(run), fence)
					}
				}
			}
		})
	}
}

// P11: a task that names exactly one issue uses it and never edits it.
func TestReferenceIssue(t *testing.T) {
	task := fileTask()
	task.References = []string{"#77", "docs/x.md"}
	f, _, m := withWindow(task)
	m.Apply(context.Background(), ev(Claimed, blRec()))
	if len(f.created) != 0 || slices.Contains(f.names(), "edit-issue") || !slices.Contains(f.calls, "create 77") {
		t.Fatalf("reference: %v", f.calls)
	}
	rel := ev(Released, blRec())
	rel.Reason = "released"
	task.Last = true
	f, _, m = withWindow(task)
	f.comments = []Comment{stickyFor(7, "bot", blRec(), Shown{})}
	m.Apply(context.Background(), rel)
	if slices.Contains(f.names(), "edit-issue") || !slices.Contains(f.calls, "list 77") || !slices.Contains(f.calls, "edit 7") {
		t.Fatalf("release on a reference: %v", f.calls)
	}
	for _, refs := range [][]string{{"#1", "#2"}, {"https://github.com/other/r/issues/3"}, nil} {
		task.References, task.Last = refs, false
		f, _, m = withWindow(task)
		m.Apply(context.Background(), ev(Claimed, blRec()))
		if len(f.created) != 1 {
			t.Fatalf("%v: %v", refs, f.calls)
		}
	}
}

// P12: close on finish, never a reference, reopen on a new claim.
func TestWindowClose(t *testing.T) {
	rel := ev(Released, blRec())
	rel.Reason = "merged"
	for _, c := range []struct {
		name       string
		last, gone bool
		open       bool
		closes     bool
	}{{"last", true, false, true, true}, {"gone", false, true, true, true}, {"neither", false, false, true, false}, {"already closed", true, false, false, false}} {
		task := fileTask()
		task.Last, task.Gone = c.last, c.gone
		f, _, m := withWindow(task)
		f.windows = []Issue{ownWindow(fileTask(), c.open)}
		m.Apply(context.Background(), rel)
		closed := len(f.edits) == 1 && f.edits[0].State != nil && *f.edits[0].State == "closed" && f.edits[0].Body == nil
		if closed != c.closes || (!c.closes && len(f.edits) != 0) {
			t.Fatalf("%s: edits %+v", c.name, f.edits)
		}
	}
	// A backed-off claim never closes the window.
	task := fileTask()
	task.Last = true
	f, _, m := withWindow(task)
	f.windows = []Issue{ownWindow(task, true)}
	m.Apply(context.Background(), ev(BackedOff, blRec()))
	if len(f.edits) != 0 {
		t.Fatalf("back-off edits %+v", f.edits)
	}
	// A new claim reopens a closed window and leaves the body alone.
	f, _, m = withWindow(fileTask())
	f.windows = []Issue{ownWindow(fileTask(), false)}
	m.Apply(context.Background(), ev(Claimed, blRec()))
	if len(f.edits) != 1 || *f.edits[0].State != "open" || f.edits[0].Body != nil {
		t.Fatalf("reopen: %+v", f.edits)
	}
}

// P13: the body is rendered again only when the file's sha changed.
func TestWindowRerender(t *testing.T) {
	f, _, m := withWindow(fileTask())
	f.windows = []Issue{ownWindow(fileTask(), true)}
	m.Apply(context.Background(), ev(Claimed, blRec()))
	if len(f.edits) != 0 {
		t.Fatalf("unchanged sha: %+v", f.edits)
	}
	changed := fileTask()
	changed.SHA, changed.Body = "def456", "new text\n"
	f, _, m = withWindow(changed)
	f.windows = []Issue{ownWindow(fileTask(), true)}
	m.Apply(context.Background(), ev(Claimed, blRec()))
	if len(f.edits) != 1 || f.edits[0].Body == nil || f.edits[0].State != nil || !strings.Contains(*f.edits[0].Body, "`def456`") {
		t.Fatalf("changed sha: %+v", f.edits)
	}
}

// A task file that cannot be read is a warning; the sticky still goes on a found window.
func TestWindowSourceFails(t *testing.T) {
	f, w, m := withWindow(WindowTask{})
	w.err = errors.New("secret remote text")
	f.windows = []Issue{ownWindow(fileTask(), true)}
	res := m.Apply(context.Background(), ev(Claimed, blRec()))
	if len(res.Warnings) != 1 || strings.Contains(res.Warnings[0], "secret") || !slices.Contains(f.calls, "create 55") {
		t.Fatalf("%v %v", res.Warnings, f.calls)
	}
	f, w, m = withWindow(WindowTask{})
	w.err = errors.New("x")
	if m.Apply(context.Background(), ev(Claimed, blRec())); len(f.created) != 0 {
		t.Fatalf("created without a file: %v", f.calls)
	}
}

// Note 1: a foreign issue with the marker does not shadow the writer's own window.
func TestWindowForeignDoesNotShadow(t *testing.T) {
	f, _, m := withWindow(fileTask())
	f.windows = []Issue{{Number: 54, Open: true, Author: "mallory"}, ownWindow(fileTask(), true)}
	m.Apply(context.Background(), ev(Claimed, blRec()))
	if len(f.created) != 0 || !slices.Contains(f.calls, "list 55") || f.author != "bot" {
		t.Fatalf("author %q, calls %v", f.author, f.calls)
	}
}

// Note 2: a failed assignee removal leaves assigned=<login> on the sticky.
func TestReleaseKeepsAssigneeUntilRemoved(t *testing.T) {
	r := ghRec(123, "alice")
	e := ev(Released, r)
	e.Reason = "released"
	f := newFake()
	f.failOnly = map[string]bool{"assign-": true}
	f.comments = []Comment{stickyFor(7, "bot", r, Shown{Assigned: "alice"})}
	res := applyAll(f, e)
	if sh, _ := ParseShown(f.bodies[7]); sh.Assigned != "alice" || len(res.Warnings) != 1 {
		t.Fatalf("sticky %q, warnings %v", f.bodies[7], res.Warnings)
	}
	f = newFake()
	f.comments = []Comment{stickyFor(7, "bot", r, Shown{Assigned: "alice"})}
	applyAll(f, e)
	if sh, _ := ParseShown(f.bodies[7]); sh.Assigned != "" {
		t.Fatalf("removed, but the sticky still names it: %q", f.bodies[7])
	}
}

// Note 3: a recorded assignee that is not the new holder goes, for any kind.
func TestHoldRemovesStaleAssignee(t *testing.T) {
	for _, k := range []Kind{Claimed, Scoped} {
		f := newFake()
		f.comments = []Comment{stickyFor(7, "bot", ghRec(123, "alice"), Shown{Assigned: "alice"})}
		applyAll(f, ev(k, ghRec(123, "bob")))
		rm, add := slices.Index(f.calls, "assign- 123alice"), slices.Index(f.calls, "assign+ 123bob")
		if rm < 0 || (k == Claimed && (add < 0 || rm > add)) {
			t.Fatalf("%s: %v", k, f.calls)
		}
		if sh, _ := ParseShown(f.bodies[7]); k == Claimed && sh.Assigned != "bob" {
			t.Fatalf("%s: %q", k, f.bodies[7])
		}
	}
	f := newFake()
	f.failOnly = map[string]bool{"assign-": true}
	f.comments = []Comment{stickyFor(7, "bot", ghRec(123, "alice"), Shown{Assigned: "alice"})}
	applyAll(f, ev(Scoped, ghRec(123, "bob")))
	if sh, _ := ParseShown(f.bodies[7]); sh.Assigned != "alice" {
		t.Fatalf("a failed removal forgot the assignee: %q", f.bodies[7])
	}
}

// Note 4: the sticky order survives ids whose difference overflows.
func TestStickyOrderOverflow(t *testing.T) {
	r := ghRec(123, "alice")
	f := newFake()
	f.comments = []Comment{stickyFor(math.MaxInt64, "bot", r, Shown{}), stickyFor(-math.MaxInt64, "bot", r, Shown{})}
	applyAll(f, ev(Claimed, r))
	if !slices.Contains(f.calls, "edit -9223372036854775807") || !slices.Contains(f.calls, "delete 9223372036854775807") {
		t.Fatalf("calls %v", f.calls)
	}
}
