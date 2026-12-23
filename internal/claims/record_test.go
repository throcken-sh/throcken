// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/comb"
)

const golden = `{
  "v": 1,
  "key": "bl-back-260",
  "source": "backlog",
  "task": "BACK-260",
  "title": "Add retry to the export job",
  "holder": "example-user",
  "lead": "team-a-lead",
  "workers": ["w1", "w2"],
  "paths": ["src/export/retry.ts"],
  "scoped_at": "2026-12-01T09:20:00Z",
  "claimed_at": "2026-12-01T09:15:00Z",
  "renewed_at": "2026-12-01T09:45:00Z",
  "expires_at": "2026-12-01T11:45:00Z",
  "issue": 301,
  "branch": "back-260-retry"
}
`

func mustT(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

func goldenRecord() Record {
	return Record{V: 1, Key: "bl-back-260", Source: "backlog", Task: "BACK-260",
		Title: "Add retry to the export job", Holder: "example-user", Lead: "team-a-lead",
		Workers: []string{"w1", "w2"}, Paths: []string{"src/export/retry.ts"},
		ScopedAt: mustT("2026-12-01T09:20:00Z"), ClaimedAt: mustT("2026-12-01T09:15:00Z"),
		RenewedAt: mustT("2026-12-01T09:45:00Z"), ExpiresAt: mustT("2026-12-01T11:45:00Z"),
		Issue: 301, Branch: "back-260-retry"}
}

func TestR1Golden(t *testing.T) {
	b, err := goldenRecord().Render()
	if err != nil || string(b) != golden {
		t.Fatalf("render = %q, %v", b, err)
	}
	r, err := ParseRecord([]byte(golden), "bl-back-260")
	if err != nil || !reflect.DeepEqual(r, goldenRecord()) {
		t.Fatalf("parse = %+v, %v", r, err)
	}
}

// edit replaces one line of the golden record.
func edit(old, repl string) []byte {
	if !strings.Contains(golden, old) {
		panic(old)
	}
	return []byte(strings.Replace(golden, old, repl, 1))
}

func TestR2Refusals(t *testing.T) {
	rows := []struct {
		name  string
		data  []byte
		field string
	}{
		{"v2", edit(`"v": 1`, `"v": 2`), "v"},
		{"v missing", edit(`  "v": 1,`+"\n", ""), "v"},
		{"key mismatch ref", edit(`"key": "bl-back-260"`, `"key": "bl-other"`), "key"},
		{"key mismatch task", edit(`"task": "BACK-260"`, `"task": "BACK-261"`), "key"},
		{"source hive", edit(`"source": "backlog"`, `"source": "hive"`), "source"},
		{"holder empty", edit(`"example-user"`, `""`), "holder"},
		{"holder long", edit(`"example-user"`, `"`+strings.Repeat("a", 40)+`"`), "holder"},
		{"holder space", edit(`"example-user"`, `"a b"`), "holder"},
		{"lead missing", edit(`  "lead": "team-a-lead",`+"\n", ""), "lead"},
		{"source missing", edit(`  "source": "backlog",`+"\n", ""), "source"},
		{"task missing", edit(`  "task": "BACK-260",`+"\n", ""), "task"},
		{"key missing", edit(`  "key": "bl-back-260",`+"\n", ""), "key"},
		{"claimed missing", edit(`  "claimed_at": "2026-12-01T09:15:00Z",`+"\n", ""), "claimed_at"},
		{"renewed missing", edit(`  "renewed_at": "2026-12-01T09:45:00Z",`+"\n", ""), "renewed_at"},
		{"expires missing", edit(`  "expires_at": "2026-12-01T11:45:00Z",`+"\n", ""), "expires_at"},
		{"holder missing", edit(`  "holder": "example-user",`+"\n", ""), "holder"},
		{"claimed after renewed", edit(`"claimed_at": "2026-12-01T09:15:00Z"`, `"claimed_at": "2026-12-01T09:50:00Z"`), "claimed_at"},
		{"renewed after expires", edit(`"renewed_at": "2026-12-01T09:45:00Z"`, `"renewed_at": "2026-12-01T12:00:00Z"`), "renewed_at"},
		{"scoped before claimed", edit(`"scoped_at": "2026-12-01T09:20:00Z"`, `"scoped_at": "2026-12-01T09:10:00Z"`), "scoped_at"},
		{"paths no scoped", edit(`  "scoped_at": "2026-12-01T09:20:00Z",`+"\n", ""), "scoped_at"},
		{"scoped no paths", edit(`"paths": ["src/export/retry.ts"]`, `"paths": []`), "scoped_at"},
		{"traversal", edit(`"src/export/retry.ts"`, `"../x"`), "paths"},
		{"throcken", edit(`"src/export/retry.ts"`, `".throcken/hive"`), "paths"},
		{"THROCKEN", edit(`"src/export/retry.ts"`, `".THROCKEN"`), "paths"},
		{"six", edit(`"src/export/retry.ts"`, `"a","b","c","d","e","f"`), "paths"},
		{"not normalized", edit(`"src/export/retry.ts"`, `"a/../b"`), "paths"},
		{"unsorted", edit(`"src/export/retry.ts"`, `"b","a"`), "paths"},
		{"bad time", edit(`"2026-12-01T09:45:00Z"`, `"yesterday"`), "renewed_at"},
		{"null", []byte("null"), "v"},
		{"array", []byte("[]"), "record"},
		{"number", []byte("7"), "record"},
		{"trailing", append([]byte(golden), []byte("x")...), "record"},
		{"second object", append([]byte(golden), []byte("{}")...), "record"},
		{"truncated", []byte(`{"v":1,"workers":`), "record"},
		{"wrong type", edit(`"issue": 301`, `"issue": "x"`), "issue"},
		{"size", []byte(`{"v":1,"title":"` + strings.Repeat("a", comb.MaxLeaseBytes) + `"}`), "record"},
	}
	for _, r := range rows {
		_, err := ParseRecord(r.data, "bl-back-260")
		var re *RecordError
		if !errors.As(err, &re) {
			t.Errorf("%s: err = %v", r.name, err)
			continue
		}
		if re.Field != r.field {
			t.Errorf("%s: field %q, want %q (%v)", r.name, re.Field, r.field, err)
		}
		for _, leak := range []string{"example-user", "team-a-lead", "BACK-260"} {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("%s: error leaks input", r.name)
			}
		}
	}
	_, err := ParseRecord([]byte(`{"v":1,"title":"`+strings.Repeat("a", comb.MaxLeaseBytes)+`"}`), "x")
	if err == nil || !strings.Contains(err.Error(), "size") {
		t.Errorf("size rule not named: %v", err)
	}
}

func TestR3ReadRepairs(t *testing.T) {
	ws := `["a","b","c","d","e","f","g","h","i"]`
	data := edit(`"title": "Add retry to the export job"`, `"title": "`+strings.Repeat("t", 500)+`"`)
	data = []byte(strings.Replace(string(data), `["w1", "w2"]`, ws, 1))
	data = []byte(strings.Replace(string(data), `"team-a-lead"`, `"team\u0007-a-lead"`, 1))
	data = []byte(strings.Replace(string(data), `"back-260-retry"`, `"`+strings.Repeat("b", 400)+`"`, 1))
	r, err := ParseRecord(data, "bl-back-260")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Title) != MaxTitleBytes || r.Lead != "team-a-lead" || len(r.Workers) != MaxWorkers || len(r.Branch) != MaxBranchBytes {
		t.Errorf("not repaired: %d %q %d %d", len(r.Title), r.Lead, len(r.Workers), len(r.Branch))
	}
	g := goldenRecord()
	if r.Key != g.Key || r.Holder != g.Holder || r.ClaimedAt != g.ClaimedAt || !reflect.DeepEqual(r.Paths, g.Paths) {
		t.Error("arbiter fields changed")
	}
	title := edit(`"title": "Add retry to the export job"`, `"title": "a\n\u0000b"`)
	if r, err := ParseRecord(title, "bl-back-260"); err != nil || r.Title != "ab" {
		t.Errorf("control title: %q, %v", r.Title, err)
	}
	over := goldenRecord()
	over.Title = strings.Repeat("t", 121)
	if over.Validate() == nil {
		t.Error("Validate accepted a long title")
	}
	for _, mut := range []func(*Record){
		func(r *Record) { r.Title = "a\nb" },
		func(r *Record) { r.Lead = "a\x00" },
		func(r *Record) { r.Workers = make([]string, 9) },
		func(r *Record) { r.Workers = []string{strings.Repeat("w", 33)} },
		func(r *Record) { r.Branch = strings.Repeat("b", 201) },
	} {
		c := goldenRecord()
		mut(&c)
		if c.Validate() == nil {
			t.Error("Validate accepted a bad display field")
		}
	}
}

func TestR4Times(t *testing.T) {
	d := edit(`"2026-12-01T09:45:00Z"`, `"2026-12-01T09:45:00.9Z"`)
	d = []byte(strings.Replace(string(d), `"2026-12-01T09:15:00Z"`, `"2026-12-01T11:15:00+02:00"`, 1))
	r, err := ParseRecord(d, "bl-back-260")
	if err != nil {
		t.Fatal(err)
	}
	if !r.ClaimedAt.Equal(mustT("2026-12-01T09:15:00Z")) || r.ClaimedAt.Location() != time.UTC || !r.RenewedAt.Equal(mustT("2026-12-01T09:45:00Z")) {
		t.Errorf("times: %v %v", r.ClaimedAt, r.RenewedAt)
	}
	a, _ := r.Render()
	r2, err := ParseRecord(a, r.Key)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := r2.Render()
	if string(a) != string(b) || string(a) != golden {
		t.Errorf("not byte stable:\n%s", a)
	}
}

func TestR5UnknownFields(t *testing.T) {
	r, err := ParseRecord(edit(`"v": 1,`, `"v": 1, "future": 1,`), "bl-back-260")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := r.Render()
	if strings.Contains(string(b), "future") {
		t.Error("unknown field kept")
	}
}

func TestRenderOptional(t *testing.T) {
	r := goldenRecord()
	r.Paths, r.ScopedAt, r.Issue, r.Branch, r.Workers, r.Title = nil, time.Time{}, 0, "", nil, ""
	b, err := r.Render()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"workers": []`, `"paths": []`, `"title": ""`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, no := range []string{"scoped_at", "issue", "branch"} {
		if strings.Contains(string(b), no) {
			t.Errorf("has %s", no)
		}
	}
	if _, err := ParseRecord(b, r.Key); err != nil {
		t.Error(err)
	}
}

func TestNormalizePathsAndCapText(t *testing.T) {
	if p, err := NormalizePaths(nil); err != nil || p == nil || len(p) != 0 {
		t.Errorf("nil: %v %v", p, err)
	}
	if p, err := NormalizePaths([]string{"b/", "a", "a"}); err != nil || !reflect.DeepEqual(p, []string{"a", "b"}) {
		t.Errorf("%v %v", p, err)
	}
	if _, err := NormalizePaths([]string{".Throcken/x"}); err == nil {
		t.Error(".Throcken accepted")
	}
	if got := CapText("aéé", 4); got != "aé" {
		t.Errorf("cut mid rune: %q", got)
	}
	if got := CapText("a\xffb\tc", 10); got != "abc" {
		t.Errorf("%q", got)
	}
}

func TestL1Boundaries(t *testing.T) {
	r := goldenRecord()
	e := r.ExpiresAt
	rows := []struct {
		at   time.Time
		want State
		take bool
	}{
		{e.Add(-time.Second), StateLive, false},
		{e, StateGrace, false},
		{e.Add(Grace - time.Second), StateGrace, false},
		{e.Add(Grace), StateExpired, true},
	}
	for _, c := range rows {
		if got := r.StateAt(c.at); got != c.want || r.CanTakeOver(c.at) != c.take || got.Held() != (c.want != StateExpired) {
			t.Errorf("at %v: %v", c.at, got)
		}
	}
	if StateLive.String() != "live" || StateGrace.String() != "grace" || StateExpired.String() != "expired" {
		t.Error("String")
	}
}

func TestL2ReadCap(t *testing.T) {
	r := goldenRecord()
	R := r.RenewedAt
	r.ExpiresAt = R.Add(90 * 24 * time.Hour)
	if !r.EffectiveExpiry().Equal(R.Add(MaxLease)) || !r.OverLong() {
		t.Error("cap or OverLong")
	}
	if r.StateAt(R.Add(MaxLease-time.Second)) != StateLive || r.StateAt(R.Add(MaxLease+Grace)) != StateExpired {
		t.Error("states")
	}
	r.ExpiresAt = R.Add(MaxLease)
	if r.OverLong() {
		t.Error("exactly 24h is not over-long")
	}
}

func TestL3Skew(t *testing.T) {
	r := goldenRecord()
	now := mustT("2026-12-01T10:00:00Z")
	r.RenewedAt = now.Add(11 * time.Minute)
	r.ExpiresAt = r.RenewedAt.Add(time.Hour)
	if !r.Skewed(now) || r.StateAt(now) != StateLive {
		t.Error("11m")
	}
	r.RenewedAt = now.Add(9 * time.Minute)
	if r.Skewed(now) {
		t.Error("9m")
	}
	r = goldenRecord()
	r.ScopedAt = now.Add(time.Hour)
	if !r.Skewed(now) {
		t.Error("scoped_at skew")
	}
}

func TestL4ClampRenew(t *testing.T) {
	t0 := mustT("2026-12-01T10:00:00Z")
	for ttl, want := range map[time.Duration]time.Duration{0: 2 * time.Hour, 48 * time.Hour: 24 * time.Hour, 30 * time.Minute: 30 * time.Minute} {
		if got := ClampExpiry(t0, ttl); !got.Equal(t0.Add(want)) {
			t.Errorf("ttl %v: %v", ttl, got)
		}
	}
	if got := ClampExpiry(t0.Add(900*time.Millisecond), time.Hour); got.Nanosecond() != 0 {
		t.Error("not truncated")
	}
	r := goldenRecord()
	n := r.Renewed(t0, 0)
	if !n.RenewedAt.Equal(t0) || !n.ExpiresAt.Equal(t0.Add(DefaultLease)) {
		t.Error("renew times")
	}
	want := goldenRecord()
	want.RenewedAt, want.ExpiresAt = n.RenewedAt, n.ExpiresAt
	if !reflect.DeepEqual(n, want) {
		t.Error("other fields changed")
	}
	n.Workers = append(n.Workers[:1], "zz")
	n.Paths[0] = "changed"
	if !reflect.DeepEqual(r, goldenRecord()) {
		t.Error("receiver mutated")
	}
}

func TestG1LogEntry(t *testing.T) {
	at := mustT("2026-12-01T10:00:00Z")
	oid := strings.Repeat("ab", 20)
	for _, reason := range []string{ReasonReleased, ReasonMerged, ReasonBackedOff, ReasonTakenOver, ReasonExpired} {
		e := LogEntry{V: 1, Key: "gh-9", Holder: "alice", Reason: reason, At: at, Oid: oid}
		want := `{"v":1,"key":"gh-9","holder":"alice","reason":"` + reason + `","at":"2026-12-01T10:00:00Z","oid":"` + oid + `"}` + "\n"
		b, err := e.Render()
		if err != nil || string(b) != want {
			t.Fatalf("%s: %q %v", reason, b, err)
		}
		got, err := ParseLogEntry(b)
		if err != nil || got != e {
			t.Fatalf("%s: parse %+v %v", reason, got, err)
		}
	}
	good := LogEntry{V: 1, Key: "gh-9", Holder: "alice", Reason: ReasonMerged, At: at}
	b, err := good.Render()
	if err != nil || strings.Contains(string(b), "oid") {
		t.Errorf("empty oid: %q %v", b, err)
	}
	for name, mut := range map[string]func(*LogEntry){
		"reason": func(e *LogEntry) { e.Reason = "deleted" },
		"holder": func(e *LogEntry) { e.Holder = "" },
		"key":    func(e *LogEntry) { e.Key = "BAD KEY" },
		"oid39":  func(e *LogEntry) { e.Oid = oid[:39] },
		"oidup":  func(e *LogEntry) { e.Oid = strings.ToUpper(oid) },
		"v":      func(e *LogEntry) { e.V = 2 },
		"at":     func(e *LogEntry) { e.At = time.Time{} },
	} {
		e := good
		mut(&e)
		if _, err := e.Render(); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	big := `{"v":1,"key":"gh-9","holder":"alice","reason":"merged","at":"2026-12-01T10:00:00Z","x":"` + strings.Repeat("a", comb.MaxLeaseBytes) + `"}`
	if _, err := ParseLogEntry([]byte(big)); err == nil || !strings.Contains(err.Error(), "size") {
		t.Errorf("size: %v", err)
	}
	if _, err := ParseLogEntry([]byte(`{"v":1} x`)); err == nil {
		t.Error("trailing accepted")
	}
}
