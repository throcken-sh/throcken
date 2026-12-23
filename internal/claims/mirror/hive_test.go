// SPDX-License-Identifier: Apache-2.0

package mirror

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/claims"
)

const hiveKey = "ticket-7"

func hiveClaim() claims.Claim {
	return claims.Claim{Key: hiveKey, Holder: "keeper", Paths: []string{"internal/x/"}, Hive: true}
}

func hiveFile() WindowTask {
	return WindowTask{Path: ".throcken/hive/tasks/T-7.md", SHA: "abc123", Body: "# T-7: The title\n", Title: "The title"}
}

func ownHive(t WindowTask, open bool) Issue {
	return Issue{Number: 55, Open: open, Author: "bot", Body: windowBody(hiveKey, t)}
}

// leaky is a writer whose FindIssue does not filter by author.
type leaky struct{ *fake }

func (l leaky) FindIssue(ctx context.Context, label, marker, author string) (Issue, bool, error) {
	l.fake.rec("find", label)
	return l.fake.windows[0], true, nil
}

func renderHive(m *Mirror) Result { return m.RenderHive(context.Background(), hiveClaim(), t0) }

// H1: a hive window is created, kept in step with its file and closed with it.
func TestRenderHive(t *testing.T) {
	f, w, m := withWindow(hiveFile())
	res := renderHive(m)
	if len(f.created) != 1 || res.Issue != 200 || len(res.Warnings) != 0 {
		t.Fatalf("calls %v res %+v", f.calls, res)
	}
	c := f.created[0]
	lines := strings.Split(c.Body, "\n")
	if c.Title != "[T-7] The title" || !slices.Equal(c.Labels, []string{WindowLabel}) || lines[0] != WindowMarker(hiveKey) ||
		lines[1] != "Mirrored from `.throcken/hive/tasks/T-7.md` at `abc123`. Edit the file. Edits made here are overwritten." {
		t.Fatalf("created %+v", c)
	}
	if !slices.Equal(f.names(), []string{"login", "find", "create-issue"}) {
		t.Fatalf("calls %v", f.calls)
	}
	if w.reads != 1 {
		t.Fatalf("reads %d", w.reads)
	}

	// The key and holder reach the reader as a record; no title.
	f, _, m = withWindow(WindowTask{Path: "p", SHA: "s"})
	renderHive(m)
	if len(f.created) != 1 || f.created[0].Title != "[T-7]" {
		t.Fatalf("untitled: %+v", f.created)
	}

	// Same sha: no edit. New sha: the body only.
	f, _, m = withWindow(hiveFile())
	f.windows = []Issue{ownHive(hiveFile(), true)}
	res = renderHive(m)
	if len(f.edits) != 0 || len(f.created) != 0 || res.Issue != 55 {
		t.Fatalf("same sha: %v %+v", f.calls, res)
	}
	changed := hiveFile()
	changed.SHA, changed.Body = "def456", "new\n"
	f, _, m = withWindow(changed)
	f.windows = []Issue{ownHive(hiveFile(), true)}
	renderHive(m)
	if len(f.edits) != 1 || f.edits[0].Body == nil || f.edits[0].State != nil || !strings.Contains(*f.edits[0].Body, "`def456`") {
		t.Fatalf("new sha: %+v", f.edits)
	}

	// Done or gone closes an open window and never opens or creates one.
	for _, c := range []struct {
		name       string
		last, gone bool
		open       bool
		closes     bool
	}{{"done", true, false, true, true}, {"gone", false, true, true, true}, {"already closed", true, false, false, false}} {
		task := hiveFile()
		task.Last, task.Gone = c.last, c.gone
		f, _, m = withWindow(task)
		f.windows = []Issue{ownHive(hiveFile(), c.open)}
		renderHive(m)
		closed := len(f.edits) == 1 && f.edits[0].State != nil && *f.edits[0].State == "closed" && f.edits[0].Body == nil
		if closed != c.closes || (!c.closes && len(f.edits) != 0) {
			t.Fatalf("%s: edits %+v", c.name, f.edits)
		}
	}
	for _, task := range []WindowTask{{Last: true}, {Gone: true}} {
		f, _, m = withWindow(task)
		renderHive(m)
		if len(f.created) != 0 {
			t.Fatalf("created for a finished task: %v", f.calls)
		}
	}

	// A closed window with a live task reopens, body untouched.
	f, _, m = withWindow(hiveFile())
	f.windows = []Issue{ownHive(hiveFile(), false)}
	renderHive(m)
	if len(f.edits) != 1 || *f.edits[0].State != "open" || f.edits[0].Body != nil {
		t.Fatalf("reopen: %+v", f.edits)
	}

	// The author rule: a window by another author is never edited and no second
	// window is made beside it, even when the writer returns it.
	foreign := ownHive(hiveFile(), true)
	foreign.Author = "mallory"
	foreign.Body = windowBody(hiveKey, WindowTask{Path: "p", SHA: "old"})
	f, _, m = withWindow(changed)
	f.windows = []Issue{foreign}
	renderHive(New(leaky{f}, Options{Window: &fakeWindow{task: changed}}))
	if len(f.edits) != 0 || len(f.created) != 0 {
		t.Fatalf("a foreign window was written: %v", f.calls)
	}
	// A writer that filters finds none and the window is created, as P9.
	f, _, m = withWindow(hiveFile())
	f.windows = []Issue{foreign}
	renderHive(m)
	if len(f.created) != 1 || f.author != "bot" {
		t.Fatalf("author %q, calls %v", f.author, f.calls)
	}

	// Never a comment, a label, an assignee or a read of an issue.
	for _, n := range f.names() {
		if !slices.Contains([]string{"login", "find", "create-issue", "edit-issue"}, n) {
			t.Fatalf("unexpected call %q in %v", n, f.calls)
		}
	}
}

// H2: bad input and failing calls are fixed warnings and never a write beside a failure.
func TestRenderHiveRefusesBadInput(t *testing.T) {
	ctx := context.Background()
	bad := []claims.Claim{
		{Key: hiveKey, Holder: "k"},                // not Hive
		{Key: "gh-7", Holder: "k", Hive: true},     // not a hive key
		{Key: "Ticket-7", Holder: "k", Hive: true}, // not a valid key
		{Key: "", Hive: true},
	}
	for _, c := range bad {
		f, _, m := withWindow(hiveFile())
		res := m.RenderHive(ctx, c, t0)
		if len(res.Warnings) != 1 || len(f.calls) != 0 {
			t.Fatalf("%+v: %v %v", c, res, f.calls)
		}
	}
	f := newFake()
	if res := New(f, Options{}).RenderHive(ctx, hiveClaim(), t0); len(res.Warnings) != 1 || len(f.calls) != 0 {
		t.Fatalf("no reader: %v %v", res, f.calls)
	}

	for _, c := range []struct {
		name   string
		fail   map[string]bool
		all    bool
		winErr bool
		window *Issue
		want   []string
	}{
		{name: "login", fail: map[string]bool{"login": true}, want: []string{"login"}},
		{name: "find", fail: map[string]bool{"find": true}, want: []string{"login", "find"}},
		{name: "every call", all: true, want: []string{"login"}},
		{name: "reader", winErr: true, want: []string{"login", "find"}},
		{name: "create", fail: map[string]bool{"create-issue": true}, want: []string{"login", "find", "create-issue"}},
		{name: "edit", fail: map[string]bool{"edit-issue": true}, window: &Issue{Number: 55, Open: false, Author: "bot"}, want: []string{"login", "find", "edit-issue"}},
	} {
		f, w, m := withWindow(hiveFile())
		f.failAll, f.failOnly = c.all, c.fail
		w.err = map[bool]error{true: errors.New("secret remote text"), false: nil}[c.winErr]
		if c.window != nil {
			f.windows = []Issue{*c.window}
		}
		res := renderHive(m)
		if len(res.Warnings) != 1 || strings.Contains(strings.Join(res.Warnings, ""), "SECRET") || strings.Contains(strings.Join(res.Warnings, ""), "secret") {
			t.Fatalf("%s: %v", c.name, res.Warnings)
		}
		if !slices.Equal(f.names(), c.want) {
			t.Fatalf("%s: calls %v", c.name, f.calls)
		}
	}
}

// H3: Apply never writes for a hive key, whatever the kind.
func TestApplyStillSkipsHive(t *testing.T) {
	rec := claims.Record{V: 1, Key: hiveKey, Source: claims.SourceHive, Task: "T-7", Title: "t", Holder: "keeper", Lead: "keeper",
		ClaimedAt: t0, RenewedAt: t0, ScopedAt: t0, ExpiresAt: t0.Add(2 * 3600e9)}
	for _, k := range []Kind{Claimed, Scoped, Renewed, Released, BackedOff, TakenOver} {
		f, _, m := withWindow(hiveFile())
		prev := rec
		e := ev(k, rec)
		e.Prev = &prev
		res := m.Apply(context.Background(), e)
		if len(f.calls) != 0 || res.Issue != 0 || len(res.Warnings) != 0 {
			t.Fatalf("%s: %v %+v", k, f.calls, res)
		}
	}
}

const vanishedOID = oid40

// V1: a vanished gh- claim is shown on its own sticky and nowhere else.
func TestVanished(t *testing.T) {
	ctx := context.Background()
	sticky := func(author string, sh Shown) []Comment {
		return []Comment{stickyFor(7, author, ghRec(123, "alice"), sh)}
	}

	f := newFake()
	f.comments = sticky("bot", Shown{Assigned: "alice", Expires: t0})
	res := New(f, Options{}).Vanished(ctx, "gh-123", vanishedOID, t0)
	body := f.bodies[7]
	if len(res.Warnings) != 0 || res.Issue != 123 || !slices.Equal(f.names(), []string{"login", "list", "edit", "label-", "assign-", "edit"}) ||
		!strings.Contains(body, "claim vanished without a release (last seen `0123456`)") ||
		!strings.Contains(body, "assigned=- ") || strings.Contains(body, "alice") || strings.Contains(body, "@") ||
		strings.Split(body, "\n")[0] != Marker("gh-123") {
		t.Fatalf("calls %v res %+v body %q", f.calls, res, body)
	}
	if !slices.Contains(f.calls, "label- 123claimed") || !slices.Contains(f.calls, "assign- 123alice") {
		t.Fatalf("calls %v", f.calls)
	}

	// A failed removal keeps assigned=alice for the next event.
	f = newFake()
	f.comments = sticky("bot", Shown{Assigned: "alice"})
	f.failOnly = map[string]bool{"assign-": true}
	res = New(f, Options{}).Vanished(ctx, "gh-123", vanishedOID, t0)
	if len(res.Warnings) != 1 || !strings.Contains(f.bodies[7], "assigned=alice ") || slices.Equal(f.names()[len(f.names())-2:], []string{"edit", "edit"}) {
		t.Fatalf("calls %v res %+v body %q", f.calls, res, f.bodies[7])
	}

	// No assignee set by Throcken: the label goes and the assignee is untouched.
	f = newFake()
	f.comments = sticky("bot", Shown{})
	New(f, Options{}).Vanished(ctx, "gh-123", vanishedOID, t0)
	if !slices.Equal(f.names(), []string{"login", "list", "edit", "label-"}) {
		t.Fatalf("calls %v", f.calls)
	}

	// No sticky, a foreign sticky, a bl- key: zero writes.
	for name, c := range map[string]struct {
		key      string
		comments []Comment
		want     []string
	}{
		"no sticky":      {"gh-123", nil, []string{"login", "list"}},
		"foreign sticky": {"gh-123", sticky("mallory", Shown{Assigned: "alice"}), []string{"login", "list"}},
		"bl key":         {"bl-back-260", sticky("bot", Shown{}), nil},
	} {
		f = newFake()
		f.comments = c.comments
		res = New(f, Options{}).Vanished(ctx, c.key, vanishedOID, t0)
		if !slices.Equal(f.names(), c.want) || len(f.bodies) != 0 || len(res.Warnings) != 0 || res.Issue != 0 {
			t.Fatalf("%s: calls %v res %+v", name, f.calls, res)
		}
	}

	// A bad oid, a bad key and a hive key: a warning and zero calls.
	for _, c := range [][2]string{{"gh-123", "abc"}, {"gh-123", strings.ToUpper(vanishedOID)}, {"gh-123", vanishedOID + "0"}, {"GH-1", vanishedOID}, {hiveKey, vanishedOID}} {
		f = newFake()
		f.comments = sticky("bot", Shown{})
		res = New(f, Options{}).Vanished(ctx, c[0], c[1], t0)
		if len(res.Warnings) != 1 || len(f.calls) != 0 {
			t.Fatalf("%v: %v %v", c, res, f.calls)
		}
	}
}
