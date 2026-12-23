// SPDX-License-Identifier: Apache-2.0

package mirror

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/throcken-sh/throcken/internal/claims"
)

// WindowTask is a Backlog.md task file at the default branch head. Last is true
// when its status is the last one; Gone when the file left tasks/. References
// holds the file's references; the reader writes a reference to an issue of
// this repository as #<n>. Title is the title a hive window shows ("" for
// none); a Backlog.md window takes its title from the claim record.
type WindowTask struct {
	Path, SHA, Body, Title string
	Last, Gone             bool
	References             []string
}

// WindowSource reads the task file of a claim at the default branch head.
type WindowSource interface {
	Task(ctx context.Context, rec claims.Record) (WindowTask, error)
}

const (
	maxWindowBody  = 60000
	maxWindowTitle = 120
	cutNote        = "(cut: the task file is longer than this window shows)"
)

var (
	bannerSHA = regexp.MustCompile("(?m)^Mirrored from `[^`]*` at `([^`]*)`\\.")
	issueRef  = regexp.MustCompile(`^#([1-9][0-9]{0,8})$`)
	tickRun   = regexp.MustCompile("`+")
)

// windowRef is the one issue a task names in its references, or 0 when it names
// none or more than one.
func windowRef(refs []string) int {
	var found []int
	for _, r := range refs {
		if m := issueRef.FindStringSubmatch(strings.TrimSpace(r)); m != nil {
			n, _ := strconv.Atoi(m[1])
			found = append(found, n)
		}
	}
	if len(found) != 1 {
		return 0
	}
	return found[0]
}

func windowTitle(rec claims.Record) string {
	return "[" + safeKey(rec.Task) + "] " + strings.ReplaceAll(claims.CapText(rec.Title, maxWindowTitle), "@", "")
}

// windowBody is the marker line, the banner and the task body as quoted text:
// inside a code fence longer than any backtick run in it, so a mention, a link,
// an image, HTML or a forged marker is inert. The whole is cut at maxWindowBody.
func windowBody(key string, t WindowTask) string {
	head := WindowMarker(key) + "\nMirrored from " + plain(t.Path, 200) + " at " + plain(t.SHA, 64) +
		". Edit the file. Edits made here are overwritten.\n\n"
	body := strings.Map(func(r rune) rune {
		if r == '\r' || r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(t.Body, ""))
	fence, tail := windowFence(body), ""
	for {
		room := max(0, maxWindowBody-len(head)-2*len(fence)-2-len(cutNote)-1)
		if len(body) <= room {
			break
		}
		// Cut, then size the fence to what is left: a cut only shortens runs, so
		// the new fence is no longer and the cut body still fits.
		body, tail = strings.ToValidUTF8(body[:room], ""), "\n"+cutNote
		fence = windowFence(body)
	}
	return head + fence + "\n" + body + "\n" + fence + tail
}

// windowFence is a backtick fence one longer than the longest backtick run in
// body, and at least three.
func windowFence(body string) string {
	run := 2
	for _, r := range tickRun.FindAllString(body, -1) {
		run = max(run, len(r))
	}
	return strings.Repeat("`", run+1)
}

// window finds the issue that shows a Backlog.md claim: the window found by its
// marker and its author, else the one issue the task file references, else, on
// a first claim, a new window. The task file is read through Options.Window; a
// failed read is a warning and the sticky is still written on a found window.
func (m *Mirror) window(ctx context.Context, ev Event, warn func(string)) int {
	rec := ev.Rec
	w, found, err := m.api.FindIssue(ctx, WindowLabel, WindowMarker(rec.Key), m.login)
	if err != nil {
		warn("find the window issue failed")
		return 0
	}
	found = found && fold(w.Author, m.login)
	if m.win == nil || (ev.Kind == Renewed || ev.Kind == BackedOff) && found {
		if found {
			return w.Number
		}
		return 0
	}
	t, err := m.win.Task(ctx, rec)
	if err != nil {
		warn("read the task file failed")
		if found {
			return w.Number
		}
		return 0
	}
	if found {
		m.syncWindow(ctx, ev, w, t, warn)
		return w.Number
	}
	if n := windowRef(t.References); n > 0 {
		return n // a reference issue is never edited, closed or reopened
	}
	if ev.Kind != Claimed || t.Gone {
		return 0
	}
	info, err := m.api.CreateIssue(ctx, windowTitle(rec), windowBody(rec.Key, t), []string{WindowLabel})
	if err != nil {
		warn("create the window issue failed")
		return 0
	}
	return info.Number
}

// staleBody is true when the banner of w does not show the sha of t.
func staleBody(w Issue, t WindowTask) bool {
	sha := bannerSHA.FindStringSubmatch(w.Body)
	return sha == nil || sha[1] != strings.Trim(plain(t.SHA, 64), "`")
}

// syncWindow keeps a window Throcken created in step with its file: a new claim
// reopens it and re-renders the body when the file's sha changed, and a release
// closes it when the task finished or left tasks/.
func (m *Mirror) syncWindow(ctx context.Context, ev Event, w Issue, t WindowTask, warn func(string)) {
	var e IssueEdit
	state := func(s string) { e.State = &s }
	switch ev.Kind {
	case Released:
		if w.Open && (t.Last || t.Gone) {
			state("closed")
		}
	case Claimed, Scoped, TakenOver:
		if !w.Open {
			state("open")
		}
		if !t.Gone && staleBody(w, t) {
			b := windowBody(ev.Rec.Key, t)
			e.Body = &b
		}
	}
	if (e.State != nil || e.Body != nil) && m.api.EditIssue(ctx, w.Number, e) != nil {
		warn("edit the window issue failed")
	}
}
