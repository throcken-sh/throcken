// SPDX-License-Identifier: Apache-2.0

package mirror

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

var fullOID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// RenderHive opens or refreshes the window issue of a hive claim (key
// ticket-<n>): found by its marker and the writer's own login, else created;
// titled "[T-<n>] <title>"; the body is the task file through windowBody;
// reopened and re-rendered when the file's sha changed; closed when the task is
// done or its file is gone. There is no sticky, no label other than the window
// label and no assignee. It reads, writes and deletes no claim ref. A claim that
// is not a hive claim, or a key that is not valid, is a warning and no call.
//
// The WindowSource is given a claims.Record built from c: Key, Task (T-<n>),
// Holder and Paths. Every other field is zero. now is accepted so the call
// matches the sweep's consumer; a window shows no clock.
func (m *Mirror) RenderHive(ctx context.Context, c claims.Claim, _ time.Time) Result {
	var res Result
	warn := func(s string) { res.Warnings = append(res.Warnings, s) }
	if !c.Hive || !claims.ValidKey(c.Key) || !claims.IsHiveKey(c.Key) {
		warn("the claim is not a hive claim")
		return res
	}
	if m.win == nil {
		warn("no task file reader")
		return res
	}
	if !m.who(ctx, warn) {
		return res
	}
	rec := claims.Record{Key: c.Key, Task: "T-" + strings.TrimPrefix(c.Key, "ticket-"), Holder: c.Holder, Paths: slices.Clone(c.Paths)}
	w, found, err := m.api.FindIssue(ctx, WindowLabel, WindowMarker(rec.Key), m.login)
	if err != nil {
		warn("find the window issue failed")
		return res
	}
	if found && !fold(w.Author, m.login) {
		return res // not ours: never edited, and no second window beside it
	}
	t, err := m.win.Task(ctx, rec)
	if err != nil {
		warn("read the task file failed")
		return res
	}
	over := t.Gone || t.Last
	if !found {
		if over {
			return res
		}
		rec.Title = t.Title
		info, err := m.api.CreateIssue(ctx, strings.TrimSpace(windowTitle(rec)), windowBody(rec.Key, t), []string{WindowLabel})
		if err != nil {
			warn("create the window issue failed")
			return res
		}
		res.Issue = info.Number
		return res
	}
	res.Issue = w.Number
	var e IssueEdit
	switch {
	case over && w.Open:
		s := "closed"
		e.State = &s
	case !over && !w.Open:
		s := "open"
		e.State = &s
	}
	if !over && staleBody(w, t) {
		b := windowBody(rec.Key, t)
		e.Body = &b
	}
	if (e.State != nil || e.Body != nil) && m.api.EditIssue(ctx, w.Number, e) != nil {
		warn("edit the window issue failed")
	}
	return res
}

// Vanished shows "claim vanished without a release" for key, whose ref is gone
// with no log entry; lastOID is the last claim commit seen (40 or 64 lower-case
// hex). A gh- key gets its own sticky rewritten, the claimed label removed and
// the assignee removed when the sticky says Throcken set it, as a release does. No
// sticky means no write. A bl- key is left alone: its window shows the task
// file, not claim state. A hive key, a key that is not valid or a bad oid is a
// warning and no call.
func (m *Mirror) Vanished(ctx context.Context, key, lastOID string, now time.Time) Result {
	var res Result
	warn := func(s string) { res.Warnings = append(res.Warnings, s) }
	if !claims.ValidKey(key) || claims.IsHiveKey(key) || !fullOID.MatchString(lastOID) {
		warn("the vanished claim has a bad key or commit")
		return res
	}
	t, ok := strings.CutPrefix(key, "gh-")
	n, err := strconv.Atoi(t)
	if !ok || err != nil || n <= 0 || strconv.Itoa(n) != t {
		return res
	}
	if !m.who(ctx, warn) {
		return res
	}
	all, _, err := m.api.ListIssueComments(ctx, n)
	if err != nil {
		warn("list comments failed")
		return res
	}
	own := m.stickies(all, key)
	if len(own) == 0 {
		return res
	}
	res.Issue = n
	m.release(ctx, n, func(s Shown) string { return renderVanished(key, lastOID, s, now) }, own[0], warn)
	return res
}
