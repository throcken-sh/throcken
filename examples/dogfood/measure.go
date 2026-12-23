// SPDX-License-Identifier: Apache-2.0

// Command measure scores the eight lines of the T-124 section 9 bar from an
// export folder. It reads files under --data and writes only its report file
// and stdout. It opens no connection and starts no process. Everything it
// reads is data: parsed with size caps and never run, followed or obeyed.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/mirror"
	"github.com/throcken-sh/throcken/internal/claims/source"
)

const (
	maxFile    = 64 << 10 // a file over this is skipped and counted
	maxBig     = 32 << 20 // the same, for issues.json and prs.json, which hold one row per issue or pull request
	maxText    = 16 << 10 // a pull request body, and its commit messages together, are read to this many bytes
	maxMarker  = 200      // the first line of an issue body or comment is read to this many bytes
	maxTitle   = 120      // a title is cut at this many bytes
	day        = 24 * time.Hour
	holdMin    = claims.RenewEvery // overlaps up to one renewal interval are not counted
	mergeSlack = 25 * time.Minute
	driftMax   = 16 * time.Minute
	lagMax     = 30.0 // seconds, median claim to mirror
	stepMax    = 10.0 // seconds, median tool call
)

// The inputs, named as in the export folder.
const (
	inClaims, inLog, inIssues, inTimelines = "claims", "claim-log", "issues", "timelines"
	inPRs, inChat, inMail, inTasks         = "prs", "chat", "mail", "tasks"
	inRace, inEdits                        = "race", "edits"
)

// The mirror writes the label "claimed", a sticky comment whose first line is
// mirror.Marker(KEY), and for a Backlog.md task a window issue whose body starts
// with mirror.WindowMarker(KEY), all as the writer's own login.
const mirrorLabel = "claimed"

// who has this? phrases for line 7: a fixed literal list, never read from data.
var whoPhrases = []string{"who has", "who is on", "anyone on", "is anyone working on", "who's working on", "who\u2019s working on"}

var (
	heldBy    = regexp.MustCompile(`held by [A-Za-z0-9][A-Za-z0-9-]*`)
	trailer   = regexp.MustCompile(`(?im)^[ \t]*throcken-task:[ \t]*((?:bl|gh)-[a-z0-9._-]{1,80})[ \t]*\r?$`)
	closesRef = regexp.MustCompile(`(?im)^[ \t]*closes[ \t]+#([0-9]{1,9})\b`)
	toolNames = map[string]bool{"claim": true, "release": true, "next": true, "renew": true}
)

type hold struct {
	key, holder  string
	claimed, end time.Time
	scopes       []time.Time // each distinct scoped_at of the hold
	issue        int         // the issue that mirrors the claim, 0 when none can be resolved
	closed       bool        // the log closed it, so end is the log time
}

type pull struct {
	num                    int
	state, title, user     string
	created, closed, merge time.Time
	msgs                   []string // the body and each commit message, kept apart: read for trailers only
}

type msg struct {
	ts                      time.Time
	file, typ, id, tool, tx string
}

type raceResult struct {
	Date     string `json:"date"`
	Repo     string `json:"repo"`
	Winners  int    `json:"winners"`
	Refusals int    `json:"refusals"`
	Loser    string `json:"loser_text"`
}

type data struct {
	dir        string
	start, end time.Time // end is exclusive
	queens     map[string]bool
	have       map[string]bool
	skipped    map[string]int // files over the size cap, per input
	refused    int            // names with "..", symlinks, odd file kinds
	unparsed   int
	bad        map[string]int // refused, unparsed and unreadable files and lines, per input
	recs       map[string][]claims.Record
	hiveKeys   []string
	badRecs    []string
	log        []claims.LogEntry
	issues     map[int]time.Time              // number to closed_at, zero while open or unknown
	window     map[string]int                 // claim key to its window issue; -1 when two issues claim to be it
	timelines  map[int][]time.Time            // claimed label changes per issue
	edits      map[int]map[string][]time.Time // sticky comment edit times per issue and claim key
	cut        map[string]int                 // rows read short of what they hold, per input
	prs        []pull
	chat, mail []msg
	tasks      map[string]bool // lower-case id to done
	race       raceResult
	holds      []hold
	chatLines  int
	mailLines  int
	week2Chat  int // in-window chat lines on day 8 or later
}

type result struct {
	ok   bool
	num  string
	why  string
	keys []string
}

func fail(num, why string, keys ...string) result { return result{false, num, why, keys} }

func plainName(n string) bool {
	return n != "" && n != "." && !strings.ContainsAny(n, "/\\\x00") && !strings.Contains(n, "..")
}

// readFile reads one regular file named by plain components under the folder.
// A missing file is silent; a symlink or odd kind is refused; a big file is
// skipped and counted.
func (d *data) readFile(input string, parts ...string) ([]byte, bool) {
	return d.readMax(input, maxFile, parts...)
}

// readMax is readFile with the size cap of the input.
func (d *data) readMax(input string, limit int64, parts ...string) ([]byte, bool) {
	p := d.dir
	for _, s := range parts {
		if !plainName(s) {
			d.refuse(input)
			return nil, false
		}
		p = filepath.Join(p, s)
	}
	fi, err := os.Lstat(p)
	switch {
	case err != nil:
		if !os.IsNotExist(err) {
			d.bad[input]++
		}
		return nil, false
	case !fi.Mode().IsRegular():
		d.refuse(input)
		return nil, false
	case fi.Size() > limit:
		d.skipped[input]++
		return nil, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		d.bad[input]++
	}
	return b, err == nil
}

// refuse counts a refused name or file kind against an input.
func (d *data) refuse(input string) {
	d.refused++
	d.bad[input]++
}

// unparse counts an unparsed or malformed file or line against an input.
func (d *data) unparse(input string) {
	d.unparsed++
	d.bad[input]++
}

// names lists the plain, non-symlink entries of a folder under dir.
func (d *data) names(input string, dirsOnly bool, parts ...string) ([]string, bool) {
	p := filepath.Join(append([]string{d.dir}, parts...)...)
	fi, err := os.Lstat(p)
	if err != nil {
		if !os.IsNotExist(err) {
			d.bad[input]++
		}
		return nil, false
	}
	if !fi.IsDir() {
		d.refuse(input)
		return nil, false
	}
	es, err := os.ReadDir(p)
	if err != nil {
		d.bad[input]++
		return nil, false
	}
	var out []string
	for _, e := range es {
		if !plainName(e.Name()) || e.Type()&os.ModeSymlink != 0 {
			d.refuse(input)
			continue
		}
		if e.IsDir() == dirsOnly {
			out = append(out, e.Name())
		} else {
			d.refuse(input)
		}
	}
	return out, true
}

func decode(b []byte, v any) bool { return json.Unmarshal(b, v) == nil }

func ptime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func (d *data) inWindow(t time.Time) bool { return !t.Before(d.start) && t.Before(d.end) }

func (d *data) dayOf(t time.Time) int { return int(t.Sub(d.start) / day) }

func (d *data) load() {
	d.loadClaims()
	if b, ok := d.readFile(inLog, "claim-log.jsonl"); ok {
		d.have[inLog] = true
		for _, ln := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(ln) == "" {
				continue
			}
			if e, err := claims.ParseLogEntry([]byte(ln)); err == nil {
				d.log = append(d.log, e)
			} else {
				d.unparse(inLog)
			}
		}
	}
	d.loadIssues()
	d.loadEdits()
	d.loadPRs()
	d.chat, d.chatLines = d.loadMsgs(inChat)
	d.mail, d.mailLines = d.loadMsgs(inMail)
	d.loadTasks()
	if b, ok := d.readFile(inRace, "race.json"); ok {
		d.have[inRace] = true
		if !decode(b, &d.race) {
			d.unparse(inRace)
		}
	}
	d.buildHolds()
}

func (d *data) loadClaims() {
	keys, ok := d.names(inClaims, true, inClaims)
	d.have[inClaims] = ok
	for _, k := range keys {
		if claims.IsHiveKey(k) {
			d.hiveKeys = append(d.hiveKeys, claims.CapText(k, maxTitle))
			continue
		}
		files, _ := d.names(inClaims, false, inClaims, k)
		for _, f := range files {
			b, ok := d.readFile(inClaims, inClaims, k, f)
			if !ok {
				continue
			}
			if r, err := claims.ParseRecord(b, k); err == nil {
				d.recs[k] = append(d.recs[k], r)
			} else {
				d.badRecs = append(d.badRecs, claims.CapText(k, maxTitle))
				d.unparse(inClaims)
			}
		}
	}
}

func (d *data) loadIssues() {
	if b, ok := d.readMax(inIssues, maxBig, "issues.json"); ok {
		var rows []struct {
			Number int    `json:"number"`
			State  string `json:"state"`
			Closed string `json:"closed_at"`
			User   string `json:"user"`
			Body   string `json:"body"` // the first line only, as exported
		}
		if decode(b, &rows) {
			d.have[inIssues] = true
			for _, r := range rows {
				d.issues[r.Number] = time.Time{}
				if r.State == "closed" {
					d.issues[r.Number] = ptime(r.Closed)
				}
				d.mapWindow(r.Number, r.User, firstLine(r.Body))
			}
		} else {
			d.unparse(inIssues)
		}
	}
	names, ok := d.names(inTimelines, false, inTimelines)
	d.have[inTimelines] = ok
	for _, n := range names {
		num, ok := issueNumber(n)
		if !ok {
			d.refuse(inTimelines)
			continue
		}
		b, ok := d.readFile(inTimelines, inTimelines, n)
		if !ok {
			continue
		}
		var evs []struct {
			Event   string `json:"event"`
			Created string `json:"created_at"`
			Label   struct {
				Name string `json:"name"`
			} `json:"label"`
		}
		if !decode(b, &evs) {
			d.unparse(inTimelines)
			continue
		}
		d.timelines[num] = []time.Time{}
		for _, e := range evs {
			if (e.Event == "labeled" || e.Event == "unlabeled") && e.Label.Name == mirrorLabel {
				if t := ptime(e.Created); !t.IsZero() {
					d.timelines[num] = append(d.timelines[num], t)
				}
			}
		}
	}
}

func issueNumber(name string) (int, bool) {
	var num int
	if _, err := fmt.Sscanf(name, "%d.json", &num); err != nil || fmt.Sprintf("%d.json", num) != name {
		return 0, false
	}
	return num, true
}

// firstLine is the first line of s, cut at maxMarker bytes.
func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	l = strings.TrimSuffix(l, "\r")
	if len(l) > maxMarker {
		l = l[:maxMarker]
	}
	return l
}

// mapWindow records an issue as the window issue of a key when a queen login
// wrote it and its first body line is that key's window marker, exactly as the
// mirror writes it. A second issue of the same key makes the key unresolvable.
func (d *data) mapWindow(num int, user, line string) {
	const head, tail = "<!-- throcken:task key=", " -->"
	if !d.queens[strings.ToLower(user)] || !strings.HasPrefix(line, head) || !strings.HasSuffix(line, tail) {
		return
	}
	key := strings.TrimSuffix(strings.TrimPrefix(line, head), tail)
	if line != mirror.WindowMarker(key) {
		return
	}
	if _, dup := d.window[key]; dup {
		d.window[key] = -1
		return
	}
	d.window[key] = num
}

// loadEdits reads edits/<n>.json: the comments of issue n, each as
// {"login","body","more","edits":[{"createdAt","editedAt"}]} with body cut to its
// first line. Only a queen's sticky comment of a key is kept. A comment whose
// history was cut short ("more") cannot show every scope, so it fails closed.
func (d *data) loadEdits() {
	names, ok := d.names(inEdits, false, inEdits)
	d.have[inEdits] = ok
	for _, n := range names {
		num, ok := issueNumber(n)
		if !ok {
			d.refuse(inEdits)
			continue
		}
		b, ok := d.readFile(inEdits, inEdits, n)
		if !ok {
			continue
		}
		var cs []struct {
			Login string `json:"login"`
			Body  string `json:"body"`
			More  bool   `json:"more"`
			Edits []struct {
				Created string `json:"createdAt"`
				Edited  string `json:"editedAt"`
				Editor  string `json:"editor"`
			} `json:"edits"`
		}
		if !decode(b, &cs) {
			d.unparse(inEdits)
			continue
		}
		d.edits[num] = map[string][]time.Time{}
		for _, c := range cs {
			line := firstLine(c.Body)
			const head, tail = "<!-- throcken:claim v1 key=", " -->"
			if !d.queens[strings.ToLower(c.Login)] || !strings.HasPrefix(line, head) || !strings.HasSuffix(line, tail) {
				continue
			}
			key := strings.TrimSuffix(strings.TrimPrefix(line, head), tail)
			if line != mirror.Marker(key) {
				continue
			}
			if c.More {
				d.cut[inEdits]++
			}
			for _, e := range c.Edits {
				if !d.queens[strings.ToLower(e.Editor)] {
					continue // only a queen's edit is the mirror's
				}
				// editedAt is the moment the edit was made. createdAt is when
				// GitHub stored the record and stands in when editedAt is null.
				t := ptime(e.Edited)
				if t.IsZero() {
					t = ptime(e.Created)
				}
				if t.IsZero() {
					d.unparse(inEdits)
					continue
				}
				d.edits[num][key] = append(d.edits[num][key], t)
			}
		}
	}
}

func (d *data) loadPRs() {
	b, ok := d.readMax(inPRs, maxBig, "prs.json")
	var rows []struct {
		Number  int       `json:"number"`
		State   string    `json:"state"`
		Title   string    `json:"title"`
		User    string    `json:"user"`
		Head    string    `json:"head"`
		Created string    `json:"created_at"`
		Closed  string    `json:"closed_at"`
		Merged  string    `json:"merged_at"`
		Body    string    `json:"body"`
		Commits *[]string `json:"commits"` // the commit messages; null or missing: not fetched
	}
	if !ok {
		return
	}
	if !decode(b, &rows) {
		d.unparse(inPRs)
		return
	}
	d.have[inPRs] = true
	for _, r := range rows {
		var text string
		msgs := []string{cutTo(r.Body, maxText)}
		if r.Commits != nil {
			text = strings.Join(*r.Commits, "\n\n")
			for _, c := range *r.Commits {
				msgs = append(msgs, cutTo(c, maxText))
			}
		}
		// gh returns at most 250 commits per PR, so exactly 250 may be a cut list.
		if r.Commits == nil || len(*r.Commits) >= 250 || len(r.Body) >= maxText || len(text) >= maxText {
			d.cut[inPRs]++ // a trailer may lie past the cap
		}
		d.prs = append(d.prs, pull{r.Number, r.State, claims.CapText(r.Title, maxTitle) + " " + claims.CapText(r.Head, maxTitle),
			r.User, ptime(r.Created), ptime(r.Closed), ptime(r.Merged), msgs})
	}
}

func cutTo(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// loadMsgs reads the JSON lines of every file in chat/ or mail/ and returns
// the lines inside the window and the number of lines read.
func (d *data) loadMsgs(input string) ([]msg, int) {
	files, ok := d.names(input, false, input)
	d.have[input] = ok
	var out []msg
	lines := 0
	for _, f := range files {
		b, ok := d.readFile(input, input, f)
		if !ok {
			continue
		}
		for _, ln := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(ln) == "" {
				continue
			}
			var w struct {
				TS   string `json:"ts"`
				Type string `json:"type"`
				ID   string `json:"id"`
				Tool string `json:"tool"`
				Text string `json:"text"`
			}
			if !decode([]byte(ln), &w) || ptime(w.TS).IsZero() {
				d.unparse(input)
				continue
			}
			lines++
			if m := (msg{ptime(w.TS), f, w.Type, w.ID, w.Tool, w.Text}); d.inWindow(m.ts) {
				out = append(out, m)
				if input == inChat && d.dayOf(m.ts) >= 8 {
					d.week2Chat++
				}
			}
		}
	}
	return out, lines
}

func (d *data) loadTasks() {
	names, ok := d.names(inTasks, false, inTasks)
	d.have[inTasks] = ok
	for _, n := range names {
		b, ok := d.readFile(inTasks, inTasks, n)
		if !ok {
			continue
		}
		fm, err := source.ParseFrontMatter(b)
		if err != nil {
			d.unparse(inTasks)
			continue
		}
		id, _ := fm.Scalar("id")
		st, _ := fm.Scalar("status")
		if id != "" {
			d.tasks[strings.ToLower(id)] = strings.EqualFold(st, "done")
		}
	}
}

// buildHolds turns the record versions of each key into holds: one per holder
// and claimed_at. A hold ends at the first claim log entry of that holder after
// it began, else at the latest effective expiry.
func (d *data) buildHolds() {
	for key, rs := range d.recs {
		byStart := map[string]*hold{}
		var order []string
		for _, r := range rs {
			id := r.Holder + "@" + r.ClaimedAt.Format(time.RFC3339)
			h := byStart[id]
			if h == nil {
				h = &hold{key: key, holder: r.Holder, claimed: r.ClaimedAt}
				byStart[id] = h
				order = append(order, id)
			}
			if e := r.EffectiveExpiry(); e.After(h.end) {
				h.end = e
			}
			if !r.ScopedAt.IsZero() && !slices.ContainsFunc(h.scopes, r.ScopedAt.Equal) {
				h.scopes = append(h.scopes, r.ScopedAt)
			}
		}
		for _, id := range order {
			h := byStart[id]
			h.issue = d.mirrorIssue(key)
			for _, e := range d.log {
				if e.Key == key && e.Holder == h.holder && !e.At.Before(h.claimed) && (!h.closed || e.At.Before(h.end)) {
					h.end, h.closed = e.At, true
				}
			}
			d.holds = append(d.holds, *h)
		}
	}
	sort.Slice(d.holds, func(i, j int) bool {
		if d.holds[i].key != d.holds[j].key {
			return d.holds[i].key < d.holds[j].key
		}
		return d.holds[i].claimed.Before(d.holds[j].claimed)
	})
}

// mirrorIssue finds the issue that mirrors a claim key, or 0. A GitHub issue
// claim is mirrored on its own issue (key gh-N). A Backlog.md claim is mirrored
// on its window issue, found by the marker in the issue body: the record carries
// no issue number (internal/claims/mirror never reads Record.Issue).
func (d *data) mirrorIssue(key string) int {
	var n int
	if _, err := fmt.Sscanf(key, "gh-%d", &n); err == nil && fmt.Sprintf("gh-%d", n) == key {
		return n
	}
	if n := d.window[key]; n > 0 {
		return n
	}
	return 0
}

// need names the first input a line cannot do without, or "".
func (d *data) need(inputs ...string) string {
	for _, in := range inputs {
		if !d.have[in] {
			return "missing input " + in
		}
		if n := d.skipped[in]; n > 0 {
			return fmt.Sprintf("%d %s files over 64 KiB skipped", n, in)
		}
		if n := d.cut[in]; n > 0 {
			return fmt.Sprintf("%d %s rows over the export cap or cut short", n, in)
		}
		if n := d.bad[in]; n > 0 {
			return fmt.Sprintf("%d %s files or lines refused, unparsed or unreadable", n, in)
		}
	}
	return ""
}

// namedKeys returns the claim keys a pull request names in its title or branch.
func (d *data) namedKeys(p pull) []string {
	text := strings.ToLower(p.title)
	var out []string
	for id := range d.tasks {
		if k, err := claims.KeyFor(claims.SourceBacklog, id); err == nil && hasWord(text, id) {
			out = append(out, k)
		}
	}
	for n := range d.issues {
		if hasWord(text, fmt.Sprintf("#%d", n)) || hasWord(text, fmt.Sprintf("gh-%d", n)) {
			out = append(out, fmt.Sprintf("gh-%d", n))
		}
	}
	for k := range d.recs {
		if hasWord(text, k) {
			out = append(out, k)
		}
	}
	// The body and each commit message name a task by trailer only, read as git
	// reads trailers: in the last paragraph of that message. A passing mention
	// of an id in prose does not claim it (docs/claims.md, release on merge).
	for _, msg := range p.msgs {
		last := lastParagraph(msg)
		for _, m := range trailer.FindAllStringSubmatch(last, -1) {
			out = append(out, strings.ToLower(m[1]))
		}
		for _, m := range closesRef.FindAllStringSubmatch(last, -1) {
			if n := atoi(m[1]); n > 0 {
				if _, ok := d.issues[n]; ok {
					out = append(out, fmt.Sprintf("gh-%d", n))
				}
			}
		}
	}
	sort.Strings(out)
	return dedupe(out)
}

// lastParagraph returns the text after the last blank line of a message, with
// trailing blank lines and trailing whitespace ignored and CRLF read as LF.
func lastParagraph(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	start := end
	for start > 0 && strings.TrimSpace(lines[start-1]) != "" {
		start--
	}
	return strings.Join(lines[start:end], "\n")
}

func dedupe(s []string) []string {
	var out []string
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_'
}

// hasWord finds w in text where it is not part of a longer word or number.
func hasWord(text, w string) bool {
	for i := 0; ; {
		j := strings.Index(text[i:], w)
		if j < 0 {
			return false
		}
		a, b := i+j, i+j+len(w)
		if (a == 0 || !isWordByte(text[a-1])) && (b == len(text) || !isWordByte(text[b])) {
			return true
		}
		i = a + 1
	}
}

func (p pull) span(end time.Time) (time.Time, time.Time) {
	e := end
	switch {
	case !p.merge.IsZero():
		e = p.merge
	case !p.closed.IsZero():
		e = p.closed
	}
	return p.created, e
}

// overlap returns the overlap of two spans.
func overlap(a0, a1, b0, b1 time.Time) (time.Time, time.Duration) {
	s, e := a0, a1
	if b0.After(s) {
		s = b0
	}
	if b1.Before(e) {
		e = b1
	}
	return s, e.Sub(s)
}

// line1: double pickups from day 3 on.
func (d *data) line1() result {
	if w := d.need(inClaims, inPRs); w != "" {
		return fail("0", w)
	}
	set := map[string]bool{}
	// Only the part of an overlap from the start of day 3 on is judged. Double
	// holds need more than the tolerance of one renewal interval of it; two open
	// pull requests on one task count at any length.
	from := d.start.Add(3 * day)
	count := func(s time.Time, dur, tolerance time.Duration, key string) {
		if s.Before(from) {
			dur -= from.Sub(s)
		}
		if dur > tolerance {
			set[key] = true
		}
	}
	for i, a := range d.holds {
		for _, b := range d.holds[i+1:] {
			if a.key == b.key && a.holder != b.holder {
				s, dur := overlap(a.claimed, a.end, b.claimed, b.end)
				count(s, dur, holdMin, a.key)
			}
		}
	}
	for i, a := range d.prs {
		for _, b := range d.prs[i+1:] {
			if a.user == b.user {
				continue
			}
			a0, a1 := a.span(d.end)
			b0, b1 := b.span(d.end)
			s, dur := overlap(a0, a1, b0, b1)
			for _, ka := range d.namedKeys(a) {
				for _, kb := range d.namedKeys(b) {
					if ka == kb {
						count(s, dur, 0, ka)
					}
				}
			}
		}
	}
	keys := sortedKeys(set)
	return result{len(keys) == 0, fmt.Sprint(len(keys)), "double pickups after day 2", keys}
}

// line2: refusals name a holder, and one race was recorded.
func (d *data) line2() result {
	if w := d.need(inChat); w != "" {
		return fail("0", w)
	}
	if d.bad[inRace] > 0 || d.skipped[inRace] > 0 {
		return fail("0", "race.json refused, unparsed, unreadable or over 64 KiB")
	}
	refusals, unnamed := 0, 0
	for _, m := range d.chat {
		if m.typ == "result" && strings.Contains(m.tx, "already_claimed") {
			refusals++
			if !heldBy.MatchString(m.tx) {
				unnamed++
			}
		}
	}
	raceDay := ptime(d.race.Date + "T00:00:00Z")
	staged := d.have[inRace] && d.race.Winners == 1 && d.race.Refusals == 49 && d.race.Repo != "" && !raceDay.IsZero()
	n := fmt.Sprint(refusals)
	switch {
	case unnamed > 0:
		return fail(n, fmt.Sprintf("%d refusals name no holder", unnamed))
	case refusals == 0 && !staged:
		return fail(n, "no race recorded")
	case staged:
		return result{true, n, "refusals name holders; staged race " + raceDay.Format("2006-01-02") + " in " + claims.CapText(d.race.Repo, maxTitle), nil}
	}
	return result{true, n, "refusals name holders; real race recorded", nil}
}

// done reports whether the task behind a key was finished at time t: a merged
// pull request naming it from the claim start to t, or, for a GitHub issue, closed_at at
// or before t. The head status of a task file is never used: it says nothing
// about t.
func (d *data) done(key, holder string, t time.Time) bool {
	// A merge counts only from the start of the claim that expired: the latest
	// claim of the holder at or before t. With no such claim it counts nothing.
	var began time.Time
	for _, h := range d.holds {
		if h.key == key && strings.EqualFold(h.holder, holder) && !h.claimed.After(t) && h.claimed.After(began) {
			began = h.claimed
		}
	}
	nums := map[int]bool{}
	for _, rs := range d.recs[key] {
		if rs.Source == claims.SourceGitHub {
			nums[rs.Issue] = true
		}
	}
	if strings.HasPrefix(key, "gh-") {
		var n int
		fmt.Sscanf(key, "gh-%d", &n)
		nums[n] = true
	}
	for n := range nums {
		if c := d.issues[n]; !c.IsZero() && !c.After(t) {
			return true
		}
	}
	for _, p := range d.prs {
		if !began.IsZero() && !p.merge.IsZero() && !p.merge.After(t) && !p.merge.Before(began) {
			for _, k := range d.namedKeys(p) {
				if k == key {
					return true
				}
			}
		}
	}
	return false
}

// line3: expired while open.
func (d *data) line3() result {
	if w := d.need(inLog); w != "" {
		return fail("0", w)
	}
	var keys []string
	for _, e := range d.log {
		if e.Reason == claims.ReasonExpired && d.inWindow(e.At) && !d.done(e.Key, e.Holder, e.At) {
			keys = append(keys, e.Key)
		}
	}
	return result{len(keys) <= 3, fmt.Sprint(len(keys)), "expired while open, at most 3", dedupeSorted(keys)}
}

// firstAtOrAfter finds the first time in ts at or after t.
func firstAtOrAfter(ts []time.Time, t time.Time) (time.Duration, bool) {
	best, found := time.Duration(0), false
	for _, e := range ts {
		if dd := e.Sub(t); dd >= 0 && (!found || dd < best) {
			best, found = dd, true
		}
	}
	return best, found
}

// line4: mirror lag and drift. Lag and release drift read the claimed label
// events of the claim's issue. Scope drift reads the edit history of the sticky
// comment: each scope change must meet an edit within 16 minutes of its
// scoped_at, whatever edits follow it. A claim whose issue cannot be resolved
// fails the line.
func (d *data) line4() result {
	if w := d.need(inClaims, inLog, inIssues, inTimelines, inEdits); w != "" {
		return fail("0", w)
	}
	var lags []float64
	var late []string
	for _, h := range d.holds {
		if !d.inWindow(h.claimed) {
			continue
		}
		if h.issue == 0 {
			late = append(late, h.key)
			continue
		}
		ts, ok := d.timelines[h.issue]
		lag, seen := firstAtOrAfter(ts, h.claimed)
		if !ok || !seen {
			late = append(late, h.key)
			continue
		}
		lags = append(lags, lag.Seconds())
		if h.closed {
			if dd, seen := firstAtOrAfter(ts, h.end); !seen || dd > driftMax {
				late = append(late, h.key)
			}
		}
		for _, sc := range h.scopes {
			if dd, seen := firstAtOrAfter(d.edits[h.issue][h.key], sc); !seen || dd > driftMax {
				late = append(late, h.key)
			}
		}
	}
	if len(lags) == 0 {
		return fail("0", "no claim with a mirrored issue", dedupeSorted(late)...)
	}
	med := median(lags)
	late = dedupeSorted(late)
	why := fmt.Sprintf("median lag seconds, %d keys with a change over 16 minutes late or an issue not found", len(late))
	return result{med < lagMax && len(late) == 0, fmt.Sprintf("%g", med), why, late}
}

// holderOf reports whether login holds a claim record of key.
func (d *data) holderOf(key, login string) bool {
	for _, r := range d.recs[key] {
		if strings.EqualFold(r.Holder, login) {
			return true
		}
	}
	return false
}

// line5: a release logged within 25 minutes of each merge.
func (d *data) line5() result {
	if w := d.need(inClaims, inLog, inPRs); w != "" {
		return fail("0", w)
	}
	total, good := 0, 0
	var miss []string
	for _, p := range d.prs {
		if p.merge.IsZero() || !d.inWindow(p.merge) {
			continue
		}
		for _, k := range d.namedKeys(p) {
			if len(d.recs[k]) == 0 {
				continue
			}
			total++
			hit := false
			for _, e := range d.log {
				if e.Key == k && (e.Reason == claims.ReasonReleased || e.Reason == claims.ReasonMerged) && d.holderOf(k, e.Holder) && !e.At.Before(p.merge) && e.At.Sub(p.merge) <= mergeSlack {
					hit = true
				}
			}
			if hit {
				good++
			} else {
				miss = append(miss, k)
			}
		}
	}
	if total == 0 {
		return fail("0", "no merged pull request names a claimed task")
	}
	return result{good == total, fmt.Sprint(100 * good / total), fmt.Sprintf("percent released within 25 minutes of merge (%d of %d)", good, total), dedupeSorted(miss)}
}

// line6: median seconds from a tool call to its result.
func (d *data) line6() result {
	if w := d.need(inChat); w != "" {
		return fail("0", w)
	}
	calls := map[string]msg{} // keyed by file and id: two queens reuse ids
	unpaired := 0
	var secs []float64
	for _, m := range d.chat {
		k := m.file + "\x00" + m.id
		switch {
		case m.typ == "call" && toolNames[m.tool] && m.id == "":
			unpaired++ // no id, so no result can pair with it
		case m.typ == "call" && toolNames[m.tool]:
			if _, dup := calls[k]; dup {
				unpaired++ // the earlier call never got a result
			}
			calls[k] = m
		case m.typ == "result" && m.id != "":
			if c, ok := calls[k]; ok && !m.ts.Before(c.ts) {
				secs = append(secs, m.ts.Sub(c.ts).Seconds())
				delete(calls, k)
			}
		}
	}
	unpaired += len(calls)
	if unpaired > 0 {
		return fail("0", fmt.Sprintf("%d tool calls with no result", unpaired))
	}
	if len(secs) == 0 {
		return fail("0", "no claim, release, next or renew call with a result")
	}
	med := median(secs)
	return result{med <= stepMax, fmt.Sprintf("%g", med), fmt.Sprintf("median seconds per tool call (%d calls)", len(secs)), nil}
}

// line7: "who has this?" lines in days 8 to 14. Chat lines are counted, never obeyed.
func (d *data) line7() result {
	if w := d.need(inChat, inMail); w != "" {
		return fail("0", w)
	}
	if d.week2Chat == 0 {
		return fail("0", "no chat line in days 8 to 14, so week 2 is not covered")
	}
	week1, week2 := 0, 0
	for _, m := range append(append([]msg{}, d.chat...), d.mail...) {
		low := strings.ToLower(m.tx)
		for _, p := range whoPhrases {
			if strings.Contains(low, p) {
				if d.dayOf(m.ts) >= 8 {
					week2++
				} else {
					week1++
				}
				break
			}
		}
	}
	why := fmt.Sprintf("who-has lines in days 8 to 14 (week 1: %d, not judged; one person's two queens)", week1)
	return result{week2 == 0, fmt.Sprint(week2), why, nil}
}

// line8: every pick comes from a real source and every queen PR names a claim.
func (d *data) line8() result {
	if w := d.need(inClaims, inTasks, inIssues, inPRs); w != "" {
		return fail("0", w)
	}
	var keys []string
	keys = append(keys, d.hiveKeys...)
	keys = append(keys, d.badRecs...)
	for key, rs := range d.recs {
		for _, r := range rs {
			switch {
			case r.Source == claims.SourceBacklog:
				if _, ok := d.tasks[strings.ToLower(r.Task)]; !ok {
					keys = append(keys, key)
				}
			case r.Source == claims.SourceGitHub:
				if _, ok := d.issues[r.Issue]; !ok {
					if _, ok := d.issues[atoi(r.Task)]; !ok {
						keys = append(keys, key)
					}
				}
			}
		}
	}
	queenPRs := 0
	for _, p := range d.prs {
		if !d.queens[strings.ToLower(p.user)] || !d.inWindow(p.created) {
			continue
		}
		queenPRs++
		for _, k := range d.namedKeys(p) {
			if len(d.recs[k]) == 0 {
				keys = append(keys, fmt.Sprintf("%s (pr %d)", k, p.num))
			}
		}
	}
	if queenPRs == 0 {
		return fail("0", "no pull request in the window by a queen login, so the check proves nothing")
	}
	keys = dedupeSorted(keys)
	return result{len(keys) == 0, fmt.Sprint(len(keys)), "pick exceptions", keys}
}

func atoi(s string) int {
	n := 0
	fmt.Sscanf(strings.TrimPrefix(s, "#"), "%d", &n)
	return n
}

func median(v []float64) float64 {
	s := append([]float64{}, v...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dedupeSorted(s []string) []string {
	s = append([]string{}, s...)
	sort.Strings(s)
	return dedupe(s)
}

func (d *data) lines() []result {
	return []result{d.line1(), d.line2(), d.line3(), d.line4(), d.line5(), d.line6(), d.line7(), d.line8()}
}

func render(rs []result) (string, bool) {
	var b strings.Builder
	all := true
	for i, r := range rs {
		word := "pass"
		if !r.ok {
			word, all = "fail", false
		}
		fmt.Fprintf(&b, "line %d: %s %s %s\n", i+1, word, r.num, r.why)
	}
	bar := "pass"
	if !all {
		bar = "fail"
	}
	fmt.Fprintf(&b, "bar: %s\n", bar)
	return b.String(), all
}

func (d *data) report(repo, text string, rs []result) string {
	var b strings.Builder
	b.WriteString(text)
	fmt.Fprintf(&b, "\nrepo: %s\nwindow: %s to %s (end inclusive)\n", claims.CapText(repo, maxTitle),
		d.start.Format("2006-01-02"), d.end.Add(-day).Format("2006-01-02"))
	fmt.Fprintf(&b, "inputs: %d claim records, %d log entries, %d issues, %d timelines, %d pull requests, %d chat lines, %d mail lines, %d tasks\n",
		d.recordCount(), len(d.log), len(d.issues), len(d.timelines), len(d.prs), d.chatLines, d.mailLines, len(d.tasks))
	fmt.Fprintf(&b, "skipped over 64 KiB: %v; refused names: %d; unparsed lines: %d\n", d.skipped, d.refused, d.unparsed)
	b.WriteString("line 7 counts one person's two queens, so it proves less than a second human would\n")
	for i, r := range rs {
		if !r.ok && len(r.keys) > 0 {
			fmt.Fprintf(&b, "failing keys, line %d: %s\n", i+1, strings.Join(capAll(r.keys), ", "))
		}
	}
	return b.String()
}

func capAll(s []string) []string {
	out := make([]string, len(s))
	for i, v := range s {
		out[i] = claims.CapText(v, maxTitle)
	}
	return out
}

// reportPathOK refuses a report file that is a symlink or lies inside the data
// folder, so the run can never change what it reads.
//
// It returns the path to write. The parent is split off the raw string, never
// cleaned, and resolved physically, so "link/../x" means the parent of the
// link's target. The check and the write use that one resolved path. A file with
// more than one link is refused: a hard link into the folder looks like an
// outside file.
func reportPathOK(dir, report string) (string, bool) {
	i := strings.LastIndex(report, string(filepath.Separator))
	parent, base := ".", report
	if i >= 0 {
		parent, base = report[:i+1], report[i+1:]
	}
	if base == "" || base == "." || base == ".." {
		return "", false
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return "", false
	}
	if parent, err = filepath.Abs(parent); err != nil {
		return "", false
	}
	path := filepath.Join(parent, base)
	if fi, err := os.Lstat(path); err == nil && (!fi.Mode().IsRegular() || linkCount(fi) != 1) {
		return "", false
	}
	rel, err := filepath.Rel(root, path)
	return path, err == nil && (rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func (d *data) recordCount() int {
	n := 0
	for _, rs := range d.recs {
		n += len(rs)
	}
	return n
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("measure", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", "", "owner/repo")
	start := fs.String("start", "", "first day, YYYY-MM-DD")
	end := fs.String("end", "", "last day, YYYY-MM-DD")
	queens := fs.String("queens", "", "comma-separated queen logins")
	dir := fs.String("data", "", "export folder")
	reportPath := fs.String("report", "", "report file to write")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	s, e := ptime(*start+"T00:00:00Z"), ptime(*end+"T00:00:00Z")
	if *repo == "" || *dir == "" || *queens == "" || s.IsZero() || e.IsZero() || e.Before(s) || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: measure --repo owner/repo --start YYYY-MM-DD --end YYYY-MM-DD --queens a,b --data DIR [--report FILE]")
		return 2
	}
	if fi, err := os.Stat(*dir); err != nil || !fi.IsDir() {
		fmt.Fprintln(stderr, "measure: the data folder is not readable")
		return 2
	}
	if _, err := os.ReadDir(*dir); err != nil {
		fmt.Fprintln(stderr, "measure: the data folder is not readable")
		return 2
	}
	d := &data{dir: *dir, start: s, end: e.Add(day), queens: map[string]bool{}, have: map[string]bool{},
		skipped: map[string]int{}, bad: map[string]int{}, recs: map[string][]claims.Record{}, issues: map[int]time.Time{},
		timelines: map[int][]time.Time{}, tasks: map[string]bool{}, window: map[string]int{},
		edits: map[int]map[string][]time.Time{}, cut: map[string]int{}}
	for _, q := range strings.Split(*queens, ",") {
		if q = strings.ToLower(strings.TrimSpace(q)); q != "" {
			d.queens[q] = true
		}
	}
	if len(d.queens) == 0 {
		fmt.Fprintln(stderr, "measure: --queens names no login")
		return 2
	}
	out := ""
	if *reportPath != "" {
		var ok bool
		if out, ok = reportPathOK(*dir, *reportPath); !ok {
			fmt.Fprintln(stderr, "measure: the report path is inside the data folder, a symlink or a linked file")
			return 2
		}
	}
	d.load()
	rs := d.lines()
	text, all := render(rs)
	fmt.Fprint(stdout, text)
	if out != "" {
		if err := os.WriteFile(out, []byte(d.report(*repo, text, rs)), 0o644); err != nil {
			fmt.Fprintln(stderr, "measure: cannot write the report")
			return 2
		}
	}
	if !all {
		return 1
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
