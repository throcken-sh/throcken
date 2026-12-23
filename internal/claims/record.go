// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/throcken-sh/throcken/internal/comb"
)

// RecordVersion is the v of a claim record.
const RecordVersion = 1

// Caps on record fields.
const (
	MaxTitleBytes  = 120
	MaxLeadBytes   = 64
	MaxWorkers     = 8
	MaxWorkerBytes = 32
	MaxPaths       = 5
	MaxBranchBytes = 200
	MaxTaskBytes   = 200
)

// Lease timing (docs/claims.md section 4).
const (
	DefaultLease = 2 * time.Hour
	MaxLease     = 24 * time.Hour
	Grace        = 10 * time.Minute
	RenewEvery   = 30 * time.Minute
)

const timeLayout = "2006-01-02T15:04:05Z"

var holderPat = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})(?:\[bot\])?$`)

// Record is the v1 claim record of docs/claims.md section 2.
type Record struct {
	V         int       `json:"v"`
	Key       string    `json:"key"`
	Source    string    `json:"source"`
	Task      string    `json:"task"`
	Title     string    `json:"title"`
	Holder    string    `json:"holder"`
	Lead      string    `json:"lead"`
	Workers   []string  `json:"workers"`
	Paths     []string  `json:"paths"`
	ScopedAt  time.Time `json:"scoped_at"`
	ClaimedAt time.Time `json:"claimed_at"`
	RenewedAt time.Time `json:"renewed_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Issue     int       `json:"issue,omitempty"`
	Branch    string    `json:"branch,omitempty"`
}

// RecordError names the field and the rule that failed, never the value.
type RecordError struct{ Field, Rule string }

func (e *RecordError) Error() string { return "claim record: " + e.Field + ": " + e.Rule }

func bad(field, rule string) error { return &RecordError{Field: field, Rule: rule} }

// wire is the decoded form: times stay strings until parsed.
type wire struct {
	V         int      `json:"v"`
	Key       string   `json:"key"`
	Source    string   `json:"source"`
	Task      string   `json:"task"`
	Title     string   `json:"title"`
	Holder    string   `json:"holder"`
	Lead      string   `json:"lead"`
	Workers   []string `json:"workers"`
	Paths     []string `json:"paths"`
	ScopedAt  string   `json:"scoped_at"`
	ClaimedAt string   `json:"claimed_at"`
	RenewedAt string   `json:"renewed_at"`
	ExpiresAt string   `json:"expires_at"`
	Issue     int      `json:"issue"`
	Branch    string   `json:"branch"`
}

// decodeOne decodes exactly one JSON object after the size check.
func decodeOne(data []byte, v any) error {
	if len(data) > comb.MaxLeaseBytes {
		return bad("record", "over the size limit")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(v); err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) {
			f := te.Field
			if f == "" {
				f = "record"
			}
			return bad(f, "wrong JSON type")
		}
		return bad("record", "malformed JSON")
	}
	if _, err := dec.Token(); err != io.EOF {
		return bad("record", "data after the JSON value")
	}
	return nil
}

func parseTime(field, s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, bad(field, "not an RFC 3339 time")
	}
	return t.UTC().Truncate(time.Second), nil
}

// ParseRecord decodes and checks a claim.json read from the ref named for
// refKey. Display fields are repaired (cut) instead of failing.
func ParseRecord(data []byte, refKey string) (Record, error) {
	var w wire
	if err := decodeOne(data, &w); err != nil {
		return Record{}, err
	}
	r := Record{V: w.V, Key: w.Key, Source: w.Source, Task: w.Task, Holder: w.Holder,
		Paths: w.Paths, Issue: w.Issue,
		Title: CapText(w.Title, MaxTitleBytes), Lead: CapText(w.Lead, MaxLeadBytes),
		Branch: CapText(w.Branch, MaxBranchBytes)}
	for _, f := range []struct {
		name string
		src  string
		dst  *time.Time
	}{{"scoped_at", w.ScopedAt, &r.ScopedAt}, {"claimed_at", w.ClaimedAt, &r.ClaimedAt},
		{"renewed_at", w.RenewedAt, &r.RenewedAt}, {"expires_at", w.ExpiresAt, &r.ExpiresAt}} {
		t, err := parseTime(f.name, f.src)
		if err != nil {
			return Record{}, err
		}
		*f.dst = t
	}
	for i, n := range w.Workers {
		if i == MaxWorkers {
			break
		}
		if n = CapText(n, MaxWorkerBytes); n != "" {
			r.Workers = append(r.Workers, n)
		}
	}
	if r.V != RecordVersion {
		return Record{}, bad("v", "must be 1")
	}
	if r.Key != refKey {
		return Record{}, bad("key", "does not match the ref name")
	}
	if err := r.Validate(); err != nil {
		return Record{}, err
	}
	return r, nil
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0 || !utf8.ValidString(s)
}

// Validate applies the write rules, strict on every field.
func (r Record) Validate() error {
	if r.V != RecordVersion {
		return bad("v", "must be 1")
	}
	if r.Source != SourceBacklog && r.Source != SourceGitHub {
		return bad("source", "must be backlog or github")
	}
	if len(r.Task) < 1 || len(r.Task) > MaxTaskBytes {
		return bad("task", "length out of range")
	}
	if k, err := KeyFor(r.Source, r.Task); err != nil || k != r.Key {
		return bad("key", "does not match source and task")
	}
	if !holderPat.MatchString(r.Holder) {
		return bad("holder", "not a GitHub login")
	}
	if len(r.Lead) < 1 || len(r.Lead) > MaxLeadBytes || hasControl(r.Lead) {
		return bad("lead", "length or characters out of range")
	}
	if len(r.Title) > MaxTitleBytes || hasControl(r.Title) {
		return bad("title", "length or characters out of range")
	}
	if len(r.Branch) > MaxBranchBytes || hasControl(r.Branch) {
		return bad("branch", "length or characters out of range")
	}
	if len(r.Workers) > MaxWorkers {
		return bad("workers", "too many")
	}
	for _, n := range r.Workers {
		if n == "" || len(n) > MaxWorkerBytes || hasControl(n) {
			return bad("workers", "length or characters out of range")
		}
	}
	if r.Issue < 0 {
		return bad("issue", "negative")
	}
	for _, f := range []struct {
		name string
		t    time.Time
	}{{"claimed_at", r.ClaimedAt}, {"renewed_at", r.RenewedAt}, {"expires_at", r.ExpiresAt}} {
		if f.t.IsZero() {
			return bad(f.name, "required")
		}
	}
	if r.ClaimedAt.After(r.RenewedAt) {
		return bad("claimed_at", "after renewed_at")
	}
	if r.RenewedAt.After(r.ExpiresAt) {
		return bad("renewed_at", "after expires_at")
	}
	if !r.ScopedAt.IsZero() && r.ScopedAt.Before(r.ClaimedAt) {
		return bad("scoped_at", "before claimed_at")
	}
	if len(r.Paths) > 0 && r.ScopedAt.IsZero() {
		return bad("scoped_at", "required when paths is not empty")
	}
	if len(r.Paths) == 0 && !r.ScopedAt.IsZero() {
		return bad("scoped_at", "must be unset when paths is empty")
	}
	if len(r.Paths) > 0 {
		n, err := NormalizePaths(r.Paths)
		if err != nil {
			return bad("paths", "not a valid path list")
		}
		if !slices.Equal(n, r.Paths) {
			return bad("paths", "not in normalized form")
		}
	}
	return nil
}

func jstr(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

func jlist(l []string) string {
	parts := make([]string, len(l))
	for i, s := range l {
		parts[i] = jstr(s)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func ts(t time.Time) string { return `"` + t.UTC().Format(timeLayout) + `"` }

// Render validates and emits the record in the field order of
// docs/claims.md section 2, with one trailing newline.
func (r Record) Render() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	lines := []string{
		`"v": 1`,
		`"key": ` + jstr(r.Key),
		`"source": ` + jstr(r.Source),
		`"task": ` + jstr(r.Task),
		`"title": ` + jstr(r.Title),
		`"holder": ` + jstr(r.Holder),
		`"lead": ` + jstr(r.Lead),
		`"workers": ` + jlist(r.Workers),
		`"paths": ` + jlist(r.Paths),
	}
	if !r.ScopedAt.IsZero() {
		lines = append(lines, `"scoped_at": `+ts(r.ScopedAt))
	}
	lines = append(lines, `"claimed_at": `+ts(r.ClaimedAt), `"renewed_at": `+ts(r.RenewedAt),
		`"expires_at": `+ts(r.ExpiresAt))
	if r.Issue != 0 {
		lines = append(lines, `"issue": `+itoa(r.Issue))
	}
	if r.Branch != "" {
		lines = append(lines, `"branch": `+jstr(r.Branch))
	}
	return []byte("{\n  " + strings.Join(lines, ",\n  ") + "\n}\n"), nil
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// CapText drops control characters and invalid UTF-8 and cuts s at max bytes
// on a rune boundary.
func CapText(s string, max int) string {
	var b strings.Builder
	for _, c := range s {
		if c == utf8.RuneError || unicode.IsControl(c) {
			continue
		}
		if b.Len()+utf8.RuneLen(c) > max {
			break
		}
		b.WriteRune(c)
	}
	return b.String()
}

// NormalizePaths cleans, deduplicates and sorts a claim's paths. An empty
// list is allowed. Anything in .throcken is refused, in any case.
func NormalizePaths(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return []string{}, nil
	}
	out, err := comb.NormalizeDirectories(paths, MaxPaths)
	if err != nil {
		return nil, bad("paths", "not a valid path list")
	}
	for _, p := range out {
		if first, _, _ := strings.Cut(p, "/"); asciiLower(first) == ".throcken" {
			return nil, bad("paths", ".throcken is not claimable")
		}
	}
	return out, nil
}

// State is a claim's liveness at an instant.
type State int

// The three states.
const (
	StateLive State = iota
	StateGrace
	StateExpired
)

func (s State) String() string {
	switch s {
	case StateLive:
		return "live"
	case StateGrace:
		return "grace"
	}
	return "expired"
}

// Held is true for live and grace.
func (s State) Held() bool { return s != StateExpired }

// EffectiveExpiry is the earlier of expires_at and renewed_at plus MaxLease.
func (r Record) EffectiveExpiry() time.Time {
	if c := r.RenewedAt.Add(MaxLease); c.Before(r.ExpiresAt) {
		return c
	}
	return r.ExpiresAt
}

// StateAt reports the liveness at now.
func (r Record) StateAt(now time.Time) State {
	e := r.EffectiveExpiry()
	switch {
	case now.Before(e):
		return StateLive
	case now.Before(e.Add(Grace)):
		return StateGrace
	}
	return StateExpired
}

// CanTakeOver is true only once the claim is expired past grace.
func (r Record) CanTakeOver(now time.Time) bool { return r.StateAt(now) == StateExpired }

// Skewed reports a time later than now plus Grace. It does not change StateAt.
func (r Record) Skewed(now time.Time) bool {
	limit := now.Add(Grace)
	return r.ClaimedAt.After(limit) || r.RenewedAt.After(limit) || r.ScopedAt.After(limit)
}

// OverLong reports an expires_at more than MaxLease after renewed_at.
func (r Record) OverLong() bool { return r.ExpiresAt.Sub(r.RenewedAt) > MaxLease }

// ClampExpiry returns renewedAt plus ttl, where ttl <= 0 means DefaultLease
// and ttl > MaxLease means MaxLease, truncated to the second in UTC.
func ClampExpiry(renewedAt time.Time, ttl time.Duration) time.Time {
	if ttl <= 0 {
		ttl = DefaultLease
	}
	if ttl > MaxLease {
		ttl = MaxLease
	}
	return renewedAt.Add(ttl).UTC().Truncate(time.Second)
}

// Renewed returns a copy renewed at now. Slices are not shared.
func (r Record) Renewed(now time.Time, ttl time.Duration) Record {
	c := r
	c.Workers = slices.Clone(r.Workers)
	c.Paths = slices.Clone(r.Paths)
	c.RenewedAt = now.UTC().Truncate(time.Second)
	c.ExpiresAt = ClampExpiry(c.RenewedAt, ttl)
	return c
}

// Claim log reasons (docs/claims.md section 3).
const (
	ReasonReleased  = "released"
	ReasonMerged    = "merged"
	ReasonBackedOff = "backed-off"
	ReasonTakenOver = "taken-over"
	ReasonExpired   = "expired"
)

var oidPat = regexp.MustCompile(`^[0-9a-f]{40}$`)

// LogEntry is one audit entry. Oid is the claim commit it closes, if known.
type LogEntry struct {
	V      int
	Key    string
	Holder string
	Reason string
	At     time.Time
	Oid    string
}

type logWire struct {
	V      int    `json:"v"`
	Key    string `json:"key"`
	Holder string `json:"holder"`
	Reason string `json:"reason"`
	At     string `json:"at"`
	Oid    string `json:"oid,omitempty"`
}

func (e LogEntry) validate() error {
	switch {
	case e.V != RecordVersion:
		return bad("v", "must be 1")
	case !ValidKey(e.Key):
		return bad("key", "not a valid key")
	case !holderPat.MatchString(e.Holder):
		return bad("holder", "not a GitHub login")
	case !slices.Contains([]string{ReasonReleased, ReasonMerged, ReasonBackedOff, ReasonTakenOver, ReasonExpired}, e.Reason):
		return bad("reason", "not one of the five reasons")
	case e.At.IsZero():
		return bad("at", "required")
	case e.Oid != "" && !oidPat.MatchString(e.Oid):
		return bad("oid", "not 40 lower-case hex")
	}
	return nil
}

// Render emits the entry as one JSON line plus a newline.
func (e LogEntry) Render() ([]byte, error) {
	if err := e.validate(); err != nil {
		return nil, err
	}
	b, err := json.Marshal(logWire{e.V, e.Key, e.Holder, e.Reason, e.At.UTC().Format(timeLayout), e.Oid})
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// ParseLogEntry decodes and checks one log entry.
func ParseLogEntry(data []byte) (LogEntry, error) {
	var w logWire
	if err := decodeOne(data, &w); err != nil {
		return LogEntry{}, err
	}
	at, err := parseTime("at", w.At)
	if err != nil {
		return LogEntry{}, err
	}
	e := LogEntry{V: w.V, Key: w.Key, Holder: w.Holder, Reason: w.Reason, At: at, Oid: w.Oid}
	if err := e.validate(); err != nil {
		return LogEntry{}, err
	}
	return e, nil
}
