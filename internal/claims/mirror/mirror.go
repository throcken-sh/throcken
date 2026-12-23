// SPDX-License-Identifier: Apache-2.0

// Package mirror writes a claim onto its GitHub issue: one sticky comment, the
// claimed label and an assignee. The claim ref is the truth; the issue is a
// window onto it, written and never read back for claim state. Nothing here can
// fail a claim: Apply returns warnings, never an error.
package mirror

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

// Kind is what happened to a claim.
type Kind string

// The six events.
const (
	Claimed   Kind = "claimed"
	Scoped    Kind = "scoped"
	Renewed   Kind = "renewed"
	Released  Kind = "released"
	BackedOff Kind = "backed-off"
	TakenOver Kind = "taken-over"
)

// Event is one claim event. Rec is the record after the write; for Released and
// BackedOff it is the record that was deleted. Prev is the old record of a
// Renewed or TakenOver. OID is the claim commit. Reason is the log reason of a
// release: released, merged or backed-off.
type Event struct {
	Kind   Kind
	Rec    claims.Record
	Prev   *claims.Record
	OID    string
	Reason string
	Now    time.Time
}

// Comment and Issue are the shapes the writer returns. They are aliases of the
// unnamed structs behind forge.IssueComment and forge.IssueInfo, so a
// forge.IssueWriter is an Issues with no adapter and this package imports no
// forge.
type (
	Comment = struct {
		ID           int64
		Author, Body string
	}
	Issue = struct {
		Number              int
		Open                bool
		Author, Title, Body string
		Labels, Assignees   []string
	}
)

// Issues is what Apply needs of GitHub. forge.IssueWriter satisfies it.
type Issues interface {
	Login(ctx context.Context) (string, error)
	ListIssueComments(ctx context.Context, n int) ([]Comment, bool, error)
	CreateIssueComment(ctx context.Context, n int, body string) (int64, error)
	EditIssueComment(ctx context.Context, id int64, body string) error
	DeleteIssueComment(ctx context.Context, id int64) error
	AddIssueLabel(ctx context.Context, n int, label string) error
	RemoveIssueLabel(ctx context.Context, n int, label string) error
	AddAssignee(ctx context.Context, n int, login string) (assigned bool, err error)
	RemoveAssignee(ctx context.Context, n int, login string) error
	GetIssue(ctx context.Context, n int) (Issue, error)
	FindIssue(ctx context.Context, label, marker, author string) (Issue, bool, error)
	CreateIssue(ctx context.Context, title, body string, labels []string) (Issue, error)
	EditIssue(ctx context.Context, n int, e IssueEdit) error
}

// IssueEdit is the change EditIssue makes: a nil field is left alone. It is an
// alias of the unnamed struct behind forge.IssueEdit.
type IssueEdit = struct{ Title, Body, State *string }

// Options holds the task-file reader. With a nil Window a window issue is found
// but never created, re-rendered or closed.
type Options struct{ Window WindowSource }

// Mirror applies events for one command. It caches the writer's login.
type Mirror struct {
	api   Issues
	win   WindowSource
	login string
}

// New returns a Mirror over api.
func New(api Issues, o Options) *Mirror { return &Mirror{api: api, win: o.Window} }

// Result is what Apply did. Issue is the issue written (0 for none). Warnings
// are fixed strings naming an operation, never remote text.
type Result struct {
	Issue    int
	Warnings []string
}

// driftLimit is how far the shown expiry may lag a renewed claim before the
// sticky is rewritten.
const driftLimit = 30 * time.Minute

func fold(a, b string) bool { return strings.EqualFold(a, b) }

// Apply turns one claim event into issue calls. It never returns an error: a
// failed call is a warning and the next call still runs.
func (m *Mirror) Apply(ctx context.Context, ev Event) Result {
	var res Result
	warn := func(s string) { res.Warnings = append(res.Warnings, s) }
	rec := ev.Rec
	if rec.Key == "" || claims.IsHiveKey(rec.Key) {
		return res
	}
	if !m.who(ctx, warn) {
		return res
	}
	n := m.target(ctx, ev, warn)
	if n == 0 {
		return res
	}
	res.Issue = n
	all, capped, err := m.api.ListIssueComments(ctx, n)
	if err != nil {
		warn("list comments failed")
		return res
	}
	own := m.stickies(all, rec.Key)
	for _, d := range own[min(1, len(own)):] {
		if m.api.DeleteIssueComment(ctx, d.ID) != nil {
			warn("delete a duplicate comment failed")
		}
	}
	var sticky *Comment
	if len(own) > 0 {
		sticky = &own[0]
	}
	switch ev.Kind {
	case Released, BackedOff:
		if sticky != nil {
			m.release(ctx, n, func(s Shown) string { return RenderComment(ev, s) }, *sticky, warn)
		}
	case Renewed:
		if sticky != nil {
			m.renew(ctx, ev, *sticky, warn)
		}
	case Claimed, Scoped, TakenOver:
		if sticky == nil && capped {
			warn("the comment list was cut at the page cap; no sticky was written")
			return res
		}
		m.hold(ctx, n, ev, sticky, warn)
	}
	return res
}

// who reads and caches the writer's login; false means it could not be read.
func (m *Mirror) who(ctx context.Context, warn func(string)) bool {
	if m.login == "" {
		l, err := m.api.Login(ctx)
		if err != nil || l == "" {
			warn("read the login failed")
			return false
		}
		m.login = l
	}
	return true
}

// target is the issue to write: the number in the task id of a GitHub claim, or
// the window issue of a Backlog.md claim (window.go). Rec.Issue is never used.
// 0 means none.
func (m *Mirror) target(ctx context.Context, ev Event, warn func(string)) int {
	rec := ev.Rec
	switch rec.Source {
	case claims.SourceGitHub:
		t := strings.TrimPrefix(rec.Task, "#")
		n, err := strconv.Atoi(t)
		if err != nil || n <= 0 || strconv.Itoa(n) != t {
			warn("the claim has no issue number")
			return 0
		}
		return n
	case claims.SourceBacklog:
		return m.window(ctx, ev, warn)
	}
	return 0
}

// stickies are the comments this login wrote whose first line is the marker of
// key, smallest id first. A marker from anyone else is ignored.
func (m *Mirror) stickies(all []Comment, key string) []Comment {
	var out []Comment
	for _, c := range all {
		first, _, _ := strings.Cut(c.Body, "\n")
		if strings.TrimSuffix(first, "\r") == Marker(key) && fold(c.Author, m.login) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Comment) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// hold writes a claim that is held: the sticky first, then the label, then the
// assignee. Throcken assigns only on a first sticky or a new holder, and records
// the login only when GitHub says it assigned it and it was not assigned before.
func (m *Mirror) hold(ctx context.Context, n int, ev Event, sticky *Comment, warn func(string)) {
	rec := ev.Rec
	var assigned string
	if sticky != nil {
		if sh, ok := ParseShown(sticky.Body); ok {
			assigned = sh.Assigned
		}
	}
	if assigned != "" && !fold(assigned, rec.Holder) {
		// Whatever the kind: a sticky that records another login's assignee is
		// stale (a takeover, or a claim over an old sticky). The record stays
		// until the removal succeeds.
		if m.api.RemoveAssignee(ctx, n, assigned) != nil {
			warn("remove the old assignee failed")
		} else {
			assigned = ""
		}
	}
	want := sticky == nil || ((ev.Kind == Claimed || ev.Kind == TakenOver) && !fold(assigned, rec.Holder))
	shown := Shown{Assigned: assigned, Expires: rec.EffectiveExpiry()}
	var id int64
	if sticky != nil {
		id = sticky.ID
		if m.api.EditIssueComment(ctx, id, RenderComment(ev, shown)) != nil {
			warn("edit the comment failed")
		}
	} else {
		var err error
		if id, err = m.api.CreateIssueComment(ctx, n, RenderComment(ev, shown)); err != nil {
			warn("create the comment failed")
			want = false // the assignee could not be recorded
		}
	}
	if m.api.AddIssueLabel(ctx, n, ClaimedLabel) != nil {
		warn("add the label failed")
	}
	if !want {
		return
	}
	info, err := m.api.GetIssue(ctx, n)
	if err != nil {
		warn("read the issue failed")
		return
	}
	if slices.ContainsFunc(info.Assignees, func(a string) bool { return fold(a, rec.Holder) }) {
		return // Throcken did not set it, so Throcken never removes it
	}
	ok, err := m.api.AddAssignee(ctx, n, rec.Holder)
	switch {
	case err != nil:
		warn("assign the issue failed")
	case ok:
		shown.Assigned = rec.Holder
		if m.api.EditIssueComment(ctx, id, RenderComment(ev, shown)) != nil {
			warn("edit the comment failed")
		}
	}
}

// release rewrites the sticky as released, removes the label and removes the
// assignee only when the sticky says Throcken set it. It never creates a sticky.
// render is the text of the sticky for a hidden state line.
func (m *Mirror) release(ctx context.Context, n int, render func(Shown) string, sticky Comment, warn func(string)) {
	sh, _ := ParseShown(sticky.Body)
	// The sticky keeps assigned=<login> until the removal succeeds, so a failed
	// removal is retried by the next event.
	edit := func(s Shown) {
		if m.api.EditIssueComment(ctx, sticky.ID, render(s)) != nil {
			warn("edit the comment failed")
		}
	}
	edit(Shown{Assigned: sh.Assigned})
	if m.api.RemoveIssueLabel(ctx, n, ClaimedLabel) != nil {
		warn("remove the label failed")
	}
	if sh.Assigned == "" {
		return
	}
	if m.api.RemoveAssignee(ctx, n, sh.Assigned) != nil {
		warn("remove the assignee failed")
		return
	}
	edit(Shown{})
}

// renew rewrites the sticky only when its shown expiry is more than driftLimit
// behind the renewed claim's. A claim with no sticky is left alone.
func (m *Mirror) renew(ctx context.Context, ev Event, sticky Comment, warn func(string)) {
	exp := ev.Rec.EffectiveExpiry()
	sh, ok := ParseShown(sticky.Body)
	if ok && !sh.Expires.IsZero() && exp.Sub(sh.Expires) <= driftLimit {
		return
	}
	if !ok {
		sh = Shown{}
	}
	sh.Expires = exp
	if m.api.EditIssueComment(ctx, sticky.ID, RenderComment(ev, sh)) != nil {
		warn("edit the comment failed")
	}
}
