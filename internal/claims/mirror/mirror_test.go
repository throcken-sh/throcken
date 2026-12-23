// SPDX-License-Identifier: Apache-2.0

package mirror

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

var t0 = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

const oid40 = "0123456789abcdef0123456789abcdef01234567"

func ghRec(n int, holder string) claims.Record {
	task := fmt.Sprint(n)
	return claims.Record{V: 1, Key: "gh-" + task, Source: claims.SourceGitHub, Task: task, Title: "Fix it", Holder: holder,
		Lead: holder, Workers: []string{"w1"}, Paths: []string{"internal/x/"}, ClaimedAt: t0, RenewedAt: t0, ScopedAt: t0,
		ExpiresAt: t0.Add(2 * time.Hour)}
}

func ev(k Kind, r claims.Record) Event { return Event{Kind: k, Rec: r, OID: oid40, Now: t0} }

// fake is an Issues that records each call by name and can fail on demand.
type fake struct {
	login      string
	comments   []Comment
	capped     bool
	issue      Issue
	windows    []Issue
	author     string
	created    []Issue
	edits      []IssueEdit
	assignable bool
	failAll    bool
	failOnly   map[string]bool
	calls      []string
	bodies     map[int64]string
	nextID     int64
}

func newFake() *fake {
	return &fake{login: "bot", assignable: true, nextID: 100, bodies: map[int64]string{}, issue: Issue{Number: 123, Open: true}}
}

var errFake = errors.New("remote text and a token ghp_SECRET")

func (f *fake) rec(name string, args ...any) error {
	f.calls = append(f.calls, strings.TrimSpace(name+" "+fmt.Sprint(args...)))
	if f.failAll || f.failOnly[name] {
		return errFake
	}
	return nil
}

func (f *fake) names() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, strings.Fields(c)[0])
	}
	return out
}

func (f *fake) Login(context.Context) (string, error) { return f.login, f.rec("login") }
func (f *fake) ListIssueComments(_ context.Context, n int) ([]Comment, bool, error) {
	if err := f.rec("list", n); err != nil {
		return nil, false, err
	}
	return f.comments, f.capped, nil
}
func (f *fake) CreateIssueComment(_ context.Context, n int, body string) (int64, error) {
	if err := f.rec("create", n); err != nil {
		return 0, err
	}
	f.nextID++
	f.bodies[f.nextID] = body
	return f.nextID, nil
}
func (f *fake) EditIssueComment(_ context.Context, id int64, body string) error {
	f.bodies[id] = body
	return f.rec("edit", id)
}
func (f *fake) DeleteIssueComment(_ context.Context, id int64) error { return f.rec("delete", id) }
func (f *fake) AddIssueLabel(_ context.Context, n int, l string) error {
	return f.rec("label+", n, l)
}
func (f *fake) RemoveIssueLabel(_ context.Context, n int, l string) error {
	return f.rec("label-", n, l)
}
func (f *fake) AddAssignee(_ context.Context, n int, who string) (bool, error) {
	err := f.rec("assign+", n, who)
	return err == nil && f.assignable, err
}
func (f *fake) RemoveAssignee(_ context.Context, n int, who string) error {
	return f.rec("assign-", n, who)
}
func (f *fake) GetIssue(_ context.Context, n int) (Issue, error) {
	return f.issue, f.rec("get", n)
}
func (f *fake) FindIssue(_ context.Context, label, marker, author string) (Issue, bool, error) {
	if err := f.rec("find", label); err != nil {
		return Issue{}, false, err
	}
	f.author = author
	for _, w := range f.windows {
		if fold(w.Author, author) { // as the writer does: a foreign issue is skipped
			return w, true, nil
		}
	}
	return Issue{}, false, nil
}
func (f *fake) CreateIssue(_ context.Context, title, body string, labels []string) (Issue, error) {
	if err := f.rec("create-issue", title); err != nil {
		return Issue{}, err
	}
	f.created = append(f.created, Issue{Number: 200, Open: true, Author: f.login, Title: title, Body: body, Labels: labels})
	return f.created[len(f.created)-1], nil
}
func (f *fake) EditIssue(_ context.Context, n int, e IssueEdit) error {
	f.edits = append(f.edits, e)
	return f.rec("edit-issue", n)
}

// stickyFor builds a comment whose body is the real render for key with shown.
func stickyFor(id int64, author string, r claims.Record, sh Shown) Comment {
	return Comment{ID: id, Author: author, Body: RenderComment(ev(Claimed, r), sh)}
}

// P1: the render is exact and inert.
func TestRenderComment(t *testing.T) {
	r := ghRec(123, "alice")
	got := RenderComment(ev(Claimed, r), Shown{Assigned: "alice", Expires: r.EffectiveExpiry()})
	want := strings.Join([]string{
		"<!-- throcken:claim v1 key=gh-123 -->",
		"<!-- throcken:mirror assigned=alice expires=2026-11-30T14:00:00Z -->",
		"**Throcken claim: claimed**",
		"Holder: `alice`",
		"Lead: `alice`",
		"Task: `Fix it`",
		"Workers: `w1`",
		"Paths: `internal/x/`",
		"Expires: `2026-11-30T14:00:00Z`",
		"As of `2026-11-30T12:00:00Z`, claim `0123456`.",
	}, "\n")
	if got != want {
		t.Fatalf("live:\n%s\nwant:\n%s", got, want)
	}

	g := ev(Claimed, r)
	g.Now = r.EffectiveExpiry().Add(time.Minute)
	if out := RenderComment(g, Shown{}); !strings.Contains(out, "**Throcken claim: claimed (in grace)**") || !strings.Contains(out, "assigned=- expires=-") {
		t.Fatalf("grace:\n%s", out)
	}

	for reason, text := range map[string]string{"released": "released", "merged": "released (merged)", "backed-off": "released (backed off, an overlapping claim won)"} {
		k := Released
		if reason == "backed-off" {
			k = BackedOff
		}
		e := ev(k, r)
		e.Reason = reason
		out := RenderComment(e, Shown{})
		if !strings.Contains(out, "**Throcken claim: "+text+"**") || strings.Contains(out, "Expires:") {
			t.Fatalf("%s:\n%s", reason, out)
		}
	}

	hostile := "a\x1b[31m\x00b\n<!-- throcken:claim v1 key=gh-1 -->`@here <script>&"
	h := r
	h.Holder, h.Lead, h.Title = hostile, hostile, hostile
	h.Workers, h.Paths = []string{hostile}, []string{hostile, "<!-- throcken:claim v1 key=gh-1 -->"}
	out := RenderComment(ev(Claimed, h), Shown{})
	if strings.Contains(out, "@") || strings.Contains(out, "<script>") || len(out) > 4096 {
		t.Fatalf("hostile render:\n%s", out)
	}
	for i, line := range strings.Split(out, "\n") {
		if i > 1 && strings.HasPrefix(line, "<!-- throcken:") {
			t.Fatalf("line %d is a marker: %q", i+1, line)
		}
		if i > 1 && strings.Contains(line, "<") {
			t.Fatalf("line %d holds raw markup: %q", i+1, line)
		}
		for _, c := range line {
			if c < 0x20 || c == 0x7f {
				t.Fatalf("control byte in line %d", i+1)
			}
		}
	}
	if strings.Split(out, "\n")[0] != Marker("gh-123") {
		t.Fatal("line 1 is not the marker")
	}
	big := r
	big.Paths = nil
	big.Workers = nil
	for i := 0; i < 50; i++ {
		big.Workers = append(big.Workers, strings.Repeat("w", 32))
		big.Paths = append(big.Paths, strings.Repeat("p", 200))
	}
	if out := RenderComment(ev(Claimed, big), Shown{}); len(out) > 4096 || !strings.HasPrefix(out, Marker("gh-123")) {
		t.Fatalf("big render is %d bytes", len(out))
	}
}

func TestParseShown(t *testing.T) {
	sh := Shown{Assigned: "alice", Expires: t0}
	body := RenderComment(ev(Claimed, ghRec(1, "alice")), sh)
	if got, ok := ParseShown(body); !ok || got.Assigned != "alice" || !got.Expires.Equal(t0) {
		t.Fatalf("got %+v %v", got, ok)
	}
	if got, ok := ParseShown(RenderComment(ev(Claimed, ghRec(1, "alice")), Shown{})); !ok || got.Assigned != "" || !got.Expires.IsZero() {
		t.Fatalf("dash: %+v %v", got, ok)
	}
	for _, bad := range []string{"", "one line", "m\n<!-- throcken:mirror assigned=a b expires=- -->", "m\nassigned=a", "m\n<!-- throcken:mirror assigned=a expires=2026-13-45T99:99:99Z -->"} {
		if _, ok := ParseShown(bad); ok {
			t.Fatalf("%q parsed", bad)
		}
	}
}

// P2: only the writer's own sticky counts; duplicates collapse to the oldest.
func TestFindSticky(t *testing.T) {
	r := ghRec(123, "alice")
	own := RenderComment(ev(Claimed, r), Shown{})
	mk := func(id int64, who, body string) Comment { return Comment{ID: id, Author: who, Body: body} }
	f := newFake()
	f.comments = []Comment{
		mk(1, "mallory", own),
		mk(2, "bot", "intro\n"+own),
		mk(3, "bot", strings.Replace(own, "v1", "v2", 1)),
		mk(4, "bot", RenderComment(ev(Claimed, ghRec(124, "alice")), Shown{})),
		mk(9, "BOT", own),
		mk(5, "bot", own),
	}
	res := New(f, Options{}).Apply(context.Background(), ev(Claimed, r))
	if len(res.Warnings) != 0 {
		t.Fatalf("warnings %v", res.Warnings)
	}
	if !slices.Contains(f.calls, "edit 5") || !slices.Contains(f.calls, "delete 9") || slices.Contains(f.calls, "create 123") {
		t.Fatalf("calls %v", f.calls)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "delete") && c != "delete 9" {
			t.Fatalf("deleted a comment that is not an own duplicate: %v", f.calls)
		}
	}
}

func applyAll(f *fake, evs ...Event) Result {
	m := New(f, Options{})
	var res Result
	for _, e := range evs {
		res = m.Apply(context.Background(), e)
	}
	return res
}

// P3: the issue task flow, in order.
func TestApplyIssueTask(t *testing.T) {
	r := ghRec(123, "alice")
	f := newFake()
	res := applyAll(f, ev(Claimed, r))
	want := []string{"login", "list", "create", "label+", "get", "assign+", "edit"}
	if !slices.Equal(f.names(), want) || res.Issue != 123 || len(res.Warnings) != 0 {
		t.Fatalf("calls %v res %+v", f.calls, res)
	}
	if sh, ok := ParseShown(f.bodies[101]); !ok || sh.Assigned != "alice" {
		t.Fatalf("the comment does not record the assignee: %q", f.bodies[101])
	}

	// A scope change edits and never creates.
	f2 := newFake()
	f2.comments = []Comment{stickyFor(7, "bot", r, Shown{Assigned: "alice", Expires: r.EffectiveExpiry()})}
	applyAll(f2, ev(Scoped, r))
	if slices.Contains(f2.names(), "create") || !slices.Contains(f2.calls, "edit 7") || slices.Contains(f2.names(), "assign+") {
		t.Fatalf("scoped: %v", f2.calls)
	}

	// Release after assigned=alice removes label and assignee.
	f3 := newFake()
	f3.comments = []Comment{stickyFor(7, "bot", r, Shown{Assigned: "alice"})}
	e := ev(Released, r)
	e.Reason = "released"
	applyAll(f3, e)
	if !slices.Equal(f3.names(), []string{"login", "list", "edit", "label-", "assign-", "edit"}) || !slices.Contains(f3.calls, "assign- 123alice") {
		t.Fatalf("release: %v", f3.calls)
	}
	if !strings.Contains(f3.bodies[7], "**Throcken claim: released**") {
		t.Fatalf("release text: %q", f3.bodies[7])
	}

	// Release after assigned=- keeps the assignee Throcken did not set.
	f4 := newFake()
	f4.comments = []Comment{stickyFor(7, "bot", r, Shown{})}
	applyAll(f4, e)
	if !slices.Equal(f4.names(), []string{"login", "list", "edit", "label-"}) {
		t.Fatalf("release without assignee: %v", f4.calls)
	}

	// An assignee that GitHub refuses is not recorded; comment and label stay.
	f5 := newFake()
	f5.assignable = false
	applyAll(f5, ev(Claimed, r))
	if sh, _ := ParseShown(f5.bodies[101]); sh.Assigned != "" || !slices.Contains(f5.names(), "create") || !slices.Contains(f5.names(), "label+") {
		t.Fatalf("not assignable: %v %q", f5.calls, f5.bodies[101])
	}

	// An assignee that was already there is not Throcken's: not recorded, not removed later.
	f6 := newFake()
	f6.issue.Assignees = []string{"ALICE"}
	applyAll(f6, ev(Claimed, r))
	if slices.Contains(f6.names(), "assign+") {
		t.Fatalf("assigned twice: %v", f6.calls)
	}
	if sh, _ := ParseShown(f6.bodies[101]); sh.Assigned != "" {
		t.Fatalf("recorded an assignee Throcken did not set: %q", f6.bodies[101])
	}

	// A second claim event with the assignee on the sticky skips the assign call.
	f7 := newFake()
	f7.comments = []Comment{stickyFor(7, "bot", r, Shown{Assigned: "alice"})}
	applyAll(f7, ev(Claimed, r))
	if slices.Contains(f7.names(), "assign+") || slices.Contains(f7.names(), "get") {
		t.Fatalf("reassigned: %v", f7.calls)
	}
}

// P4: nothing fails, nothing leaks, nothing panics.
func TestApplyNeverFails(t *testing.T) {
	var _ func(*Mirror, context.Context, Event) Result = (*Mirror).Apply
	r := ghRec(123, "alice")
	f := newFake()
	f.failAll = true
	for _, k := range []Kind{Claimed, Scoped, Renewed, Released, BackedOff, TakenOver} {
		res := New(f, Options{}).Apply(context.Background(), ev(k, r))
		for _, w := range res.Warnings {
			if strings.Contains(w, "SECRET") || strings.Contains(w, "remote text") {
				t.Fatalf("%s: warning holds remote text: %q", k, w)
			}
		}
		if len(res.Warnings) == 0 {
			t.Fatalf("%s: no warning", k)
		}
	}

	// Sticky exists but the label call fails: the assignee call still runs.
	g := newFake()
	g.failOnly = map[string]bool{"label+": true}
	res := applyAll(g, ev(Claimed, r))
	if !slices.Contains(g.names(), "assign+") || len(res.Warnings) != 1 {
		t.Fatalf("label failure: %v %v", g.calls, res.Warnings)
	}

	// A cancelled context reaches the fake as it is; Apply still returns.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	New(newFake(), Options{}).Apply(ctx, ev(Claimed, r))

	// A capped list with no own sticky creates none.
	c := newFake()
	c.capped = true
	res = applyAll(c, ev(Claimed, r))
	if slices.Contains(c.names(), "create") || len(res.Warnings) != 1 {
		t.Fatalf("capped: %v %v", c.calls, res.Warnings)
	}
}

// P5: a release only ever updates.
func TestReleaseNeverCreates(t *testing.T) {
	r := ghRec(123, "alice")
	for _, k := range []Kind{Released, BackedOff} {
		f := newFake()
		res := applyAll(f, ev(k, r))
		if slices.Contains(f.names(), "create") || len(res.Warnings) != 0 || !slices.Equal(f.names(), []string{"login", "list"}) {
			t.Fatalf("%s: %v %v", k, f.calls, res.Warnings)
		}
	}
}

// P6: a takeover moves the assignee.
func TestTakeover(t *testing.T) {
	r := ghRec(123, "bob")
	prev := ghRec(123, "alice")
	f := newFake()
	f.comments = []Comment{stickyFor(7, "bot", prev, Shown{Assigned: "alice"})}
	e := ev(TakenOver, r)
	e.Prev = &prev
	applyAll(f, e)
	rm, add := slices.Index(f.calls, "assign- 123alice"), slices.Index(f.calls, "assign+ 123bob")
	if rm < 0 || add < 0 || rm > add {
		t.Fatalf("calls %v", f.calls)
	}
	if sh, _ := ParseShown(f.bodies[7]); sh.Assigned != "bob" || !strings.Contains(f.bodies[7], "taken over") {
		t.Fatalf("sticky: %q", f.bodies[7])
	}
}

// P7: the target comes from the task, never from the record's issue field.
func TestTargetFromTaskNotRecord(t *testing.T) {
	for _, task := range []string{"#123", "123"} {
		r := ghRec(123, "alice")
		r.Task, r.Issue = task, 999
		f := newFake()
		applyAll(f, ev(Claimed, r))
		for _, c := range f.calls {
			if strings.Contains(c, "999") {
				t.Fatalf("call to 999: %v", f.calls)
			}
		}
		if !slices.Contains(f.calls, "list 123") {
			t.Fatalf("%s: %v", task, f.calls)
		}
	}
	bad := ghRec(123, "alice")
	bad.Task = "12x"
	f := newFake()
	if res := applyAll(f, ev(Claimed, bad)); res.Issue != 0 || len(res.Warnings) != 1 || slices.Contains(f.names(), "list") {
		t.Fatalf("bad task: %v %+v", f.calls, res)
	}

	bl := claims.Record{Key: "bl-back-260", Source: claims.SourceBacklog, Task: "BACK-260", Title: "T", Holder: "alice", Lead: "alice", ExpiresAt: t0.Add(time.Hour), RenewedAt: t0, Issue: 999}
	f = newFake()
	applyAll(f, ev(Claimed, bl))
	if !slices.Equal(f.names(), []string{"login", "find"}) {
		t.Fatalf("no window: %v", f.calls)
	}
	f = newFake()
	f.windows = []Issue{{Number: 55, Author: "bot"}}
	applyAll(f, ev(Claimed, bl))
	if !slices.Contains(f.calls, "list 55") || slices.Contains(f.calls, "list 999") {
		t.Fatalf("window: %v", f.calls)
	}
	f = newFake()
	f.windows = []Issue{{Number: 55, Author: "mallory"}}
	applyAll(f, ev(Claimed, bl))
	if slices.Contains(f.names(), "list") {
		t.Fatalf("a window by another author was used: %v", f.calls)
	}

	h := ghRec(1, "alice")
	h.Key = "ticket-12"
	f = newFake()
	if res := applyAll(f, ev(Claimed, h)); len(f.calls) != 0 || res.Issue != 0 {
		t.Fatalf("hive key made calls: %v", f.calls)
	}
}

// P8: a renewal rewrites the sticky only when its expiry is 30 minutes stale.
func TestRenewDrift(t *testing.T) {
	r := ghRec(123, "alice")
	r.RenewedAt = t0
	r.ExpiresAt = t0.Add(2 * time.Hour)
	exp := r.EffectiveExpiry()
	renew := func(c []Comment) *fake {
		f := newFake()
		f.comments = c
		applyAll(f, ev(Renewed, r))
		return f
	}
	f := renew([]Comment{stickyFor(7, "bot", r, Shown{Assigned: "alice", Expires: exp.Add(-10 * time.Minute)})})
	if slices.Contains(f.names(), "edit") {
		t.Fatalf("10 minutes: %v", f.calls)
	}
	f = renew([]Comment{stickyFor(7, "bot", r, Shown{Assigned: "alice", Expires: exp.Add(-30 * time.Minute)})})
	if slices.Contains(f.names(), "edit") {
		t.Fatalf("exactly 30 minutes: %v", f.calls)
	}
	f = renew([]Comment{stickyFor(7, "bot", r, Shown{Assigned: "alice", Expires: exp.Add(-40 * time.Minute)})})
	if !slices.Equal(f.names(), []string{"login", "list", "edit"}) {
		t.Fatalf("40 minutes: %v", f.calls)
	}
	if sh, _ := ParseShown(f.bodies[7]); sh.Assigned != "alice" || !sh.Expires.Equal(exp) {
		t.Fatalf("renewed sticky: %q", f.bodies[7])
	}
	f = renew(nil)
	if !slices.Equal(f.names(), []string{"login", "list"}) {
		t.Fatalf("no sticky: %v", f.calls)
	}
	f = renew([]Comment{{ID: 7, Author: "bot", Body: Marker("gh-123") + "\nnot a state line"}})
	if !slices.Contains(f.calls, "edit 7") {
		t.Fatalf("unparsable: %v", f.calls)
	}
}
