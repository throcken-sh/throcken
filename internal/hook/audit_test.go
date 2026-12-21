// SPDX-License-Identifier: Apache-2.0

package hook

import (
	"os"
	"path/filepath"
	"testing"
)

func i64(n int64) *int64 { return &n }

func writeLog(t *testing.T, data string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "bypass.jsonl")
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

const sampleLog = `{"ts":100,"action":"block","rule":"a"}
{"ts":300,"action":"override","rule":"bypassPermissions"}
{"ts":200,"action":"block","rule":"b"}
{"ts":300,"action":"block","rule":"a"}
`

func TestAuditMissingAndEmpty(t *testing.T) {
	r, err := Audit(filepath.Join(t.TempDir(), "none.jsonl"), Filter{})
	if err != nil || len(r.Events) != 0 || r.Malformed != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = Audit(writeLog(t, ""), Filter{})
	if err != nil || len(r.Events) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestAuditNewestFirstAndCounts(t *testing.T) {
	r, err := Audit(writeLog(t, sampleLog), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Blocks != 3 || r.Overrides != 1 || r.ByRule["a"] != 2 || r.ByRule["b"] != 1 {
		t.Fatalf("%+v", r)
	}
	// Equal timestamps keep the later log line first.
	want := []Event{{300, "block", "a"}, {300, "override", "bypassPermissions"}, {200, "block", "b"}, {100, "block", "a"}}
	for i, e := range want {
		if r.Events[i] != e {
			t.Fatalf("event %d: got %+v want %+v", i, r.Events[i], e)
		}
	}
}

func TestAuditFilters(t *testing.T) {
	file := writeLog(t, sampleLog)
	for _, c := range []struct {
		f    Filter
		want int
	}{
		{Filter{Rule: "a"}, 2},
		{Filter{Action: "override"}, 1},
		{Filter{Action: "block", Rule: "a"}, 2},
		{Filter{Since: i64(200)}, 3},
		{Filter{Until: i64(200)}, 1},
		{Filter{Since: i64(200), Until: i64(300)}, 1},
		{Filter{Until: i64(0)}, 0},
		{Filter{Until: i64(-5)}, 0},
		{Filter{Since: i64(0)}, 4},
		{Filter{Rule: "zzz"}, 0},
	} {
		r, err := Audit(file, c.f)
		if err != nil || len(r.Events) != c.want || r.Blocks+r.Overrides != c.want {
			t.Fatalf("%+v: got %d want %d (%v)", c.f, len(r.Events), c.want, err)
		}
	}
}

func TestAuditMalformedLines(t *testing.T) {
	data := "not json\n" + `{"ts":1,"action":"block","rule":"a"}` + "\n\n" + `{"ts":0,"action":"block","rule":"a"}` + "\n" +
		`{"ts":5,"action":"other","rule":"a"}` + "\n" + `{"ts":6,"action":"block"}` + "\n" + `[1]` + "\n" +
		`{"ts":7,"action":"override","rule":"m"}` // no trailing newline
	r, err := Audit(writeLog(t, data), Filter{})
	if err != nil || len(r.Events) != 2 || r.Malformed != 5 || r.Events[0].TS != 7 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestAuditUnreadable(t *testing.T) {
	if _, err := Audit(t.TempDir(), Filter{}); err == nil {
		t.Fatal("directory read as a log")
	}
}
