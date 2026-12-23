// SPDX-License-Identifier: Apache-2.0

package mirror

import (
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/throcken-sh/throcken/internal/claims"
)

// The labels the mirror writes. They are constants: no config key names them.
const (
	ClaimedLabel = "claimed"
	WindowLabel  = "throcken-task"
)

const (
	maxComment = 4096
	timeLayout = "2006-01-02T15:04:05Z"
)

// safeKey keeps the characters a claim key can hold, so a marker line can never
// be broken out of.
func safeKey(key string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '.' || r == '_') {
			return r
		}
		return -1
	}, key)
}

// Marker is line 1 of a sticky comment.
func Marker(key string) string { return "<!-- throcken:claim v1 key=" + safeKey(key) + " -->" }

// WindowMarker is the marker line of a window issue.
func WindowMarker(key string) string { return "<!-- throcken:task key=" + safeKey(key) + " -->" }

// Shown is what the mirror wrote last, in its own hidden line: the login it set
// as assignee ("" for none) and the expiry the comment shows (zero for none).
type Shown struct {
	Assigned string
	Expires  time.Time
}

var shownLine = regexp.MustCompile(`^<!-- throcken:mirror assigned=(-|[A-Za-z0-9][A-Za-z0-9-]{0,38}(?:\[bot\])?) expires=(-|[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:]{8}Z) -->$`)

var oidShort = regexp.MustCompile(`^[0-9a-f]{7}`)

func (s Shown) line() string {
	a, e := "-", "-"
	if s.Assigned != "" {
		a = s.Assigned
	}
	if !s.Expires.IsZero() {
		e = s.Expires.UTC().Format(timeLayout)
	}
	return "<!-- throcken:mirror assigned=" + a + " expires=" + e + " -->"
}

// ParseShown reads the hidden state line, which is line 2 of a sticky comment.
func ParseShown(body string) (Shown, bool) {
	lines := strings.SplitN(body, "\n", 3)
	if len(lines) < 2 {
		return Shown{}, false
	}
	m := shownLine.FindStringSubmatch(strings.TrimSuffix(lines[1], "\r"))
	if m == nil {
		return Shown{}, false
	}
	var s Shown
	if m[1] != "-" {
		s.Assigned = m[1]
	}
	if m[2] != "-" {
		t, err := time.Parse(timeLayout, m[2])
		if err != nil {
			return Shown{}, false
		}
		s.Expires = t
	}
	return s, true
}

// plain makes one record value safe to print: cut, control characters gone, no
// mention, no markup, inside one backtick pair.
func plain(s string, max int) string {
	var b strings.Builder
	for _, r := range claims.CapText(s, max) {
		switch {
		case r == '@':
		case r == '`':
			b.WriteByte('\'')
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '&':
			b.WriteString("&amp;")
		case unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp):
		default:
			b.WriteRune(r)
		}
	}
	return "`" + b.String() + "`"
}

func plainList(l []string, max int) string {
	out := make([]string, 0, len(l))
	for _, v := range l {
		out = append(out, plain(v, max))
	}
	return strings.Join(out, ", ")
}

func releasedText(ev Event) string {
	switch {
	case ev.Reason == claims.ReasonMerged:
		return "released (merged)"
	case ev.Kind == BackedOff || ev.Reason == claims.ReasonBackedOff:
		return "released (backed off, an overlapping claim won)"
	}
	return "released"
}

var statusText = map[Kind]string{Claimed: "claimed", Scoped: "scope changed", Renewed: "renewed", TakenOver: "taken over"}

// renderVanished is the sticky of a claim whose ref is gone with no log entry.
// The record is gone too, so the text holds the key, the last claim commit seen
// and the time. oid is 40 or 64 lower-case hex.
func renderVanished(key, oid string, s Shown, now time.Time) string {
	return strings.Join([]string{Marker(key), s.line(),
		"**Throcken claim: claim vanished without a release (last seen " + plain(oid[:7], 7) + ")**",
		"As of " + plain(now.UTC().Format(timeLayout), 20) + "."}, "\n")
}

// RenderComment is the sticky comment: the full current state, never a delta.
// Line 1 is Marker, line 2 is s as the hidden state line. It is pure and holds
// no mention, no control byte and no line that starts with a throcken marker
// other than its own two.
func RenderComment(ev Event, s Shown) string {
	r := ev.Rec
	status, released := statusText[ev.Kind], ev.Kind == Released || ev.Kind == BackedOff
	if released {
		status = releasedText(ev)
	} else if r.StateAt(ev.Now) == claims.StateGrace {
		status += " (in grace)"
	}
	lines := []string{Marker(r.Key), s.line(), "**Throcken claim: " + status + "**", "Holder: " + plain(r.Holder, 64), "Lead: " + plain(r.Lead, claims.MaxLeadBytes)}
	if r.Title != "" {
		lines = append(lines, "Task: "+plain(r.Title, claims.MaxTitleBytes))
	}
	if len(r.Workers) > 0 {
		lines = append(lines, "Workers: "+plainList(r.Workers, claims.MaxWorkerBytes))
	}
	if len(r.Paths) > 0 {
		lines = append(lines, "Paths: "+plainList(r.Paths, 200))
	}
	if !released {
		lines = append(lines, "Expires: "+plain(r.EffectiveExpiry().UTC().Format(timeLayout), 20))
	}
	foot := "As of " + plain(ev.Now.UTC().Format(timeLayout), 20)
	if oidShort.MatchString(ev.OID) {
		foot += ", claim " + plain(ev.OID[:7], 7)
	}
	lines = append(lines, foot+".")
	for len(lines) > 2 && len(strings.Join(lines, "\n")) > maxComment {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}
