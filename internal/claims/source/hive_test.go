// SPDX-License-Identifier: Apache-2.0

package source

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/claims"
)

const hd = ".throcken/hive/tasks/"

func readHive(t *testing.T, tr Tree) Result {
	t.Helper()
	r, err := NewHive(tr).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func hiveFile(stage string, lines ...string) string {
	return "# T-1: Title\n\n- **Stage:** " + stage + "\n" + strings.Join(lines, "\n") + "\n"
}

func TestHiveStageRule(t *testing.T) { // H1
	cases := []struct {
		name, body string
		offered    bool
		skip       string
	}{
		{"ready", "- **Stage:** ready\n", true, ""},
		{"backlog", "- **Stage:** backlog\n", false, ""},
		{"in-progress", "- **Stage:** in-progress\n", false, ""},
		{"done", "- **Stage:** done\n", false, ""},
		{"leading space", " - **Stage:** ready\n", false, SkipBadStage},
		{"trailing space", "- **Stage:** ready \n", false, SkipBadStage},
		{"capital", "- **Stage:** Ready\n", false, SkipBadStage},
		{"lower key", "- **stage:** ready\n", false, SkipBadStage},
		{"two lines", "- **Stage:** ready\n- **Stage:** done\n", false, SkipBadStage},
		{"no stage", "# T-1: x\n", false, ""},
	}
	for _, c := range cases {
		r := readHive(t, MapTree{hd + "T-1.md": c.body})
		if got := len(r.Tasks) == 1; got != c.offered {
			t.Errorf("%s: offered %v, want %v", c.name, got, c.offered)
		}
		var skip string
		if len(r.Skipped) > 0 {
			skip = r.Skipped[0].Reason
		}
		if skip != c.skip {
			t.Errorf("%s: skip %q, want %q", c.name, skip, c.skip)
		}
	}
}

func TestHiveFileNames(t *testing.T) { // H2
	body := "- **Stage:** ready\n"
	tr := MapTree{
		hd + "T-142.md":      body,
		hd + "T-99.md":       body,
		hd + "T-0142.md":     body,
		hd + "t-142.md":      body,
		hd + "T-142.md.orig": body,
		hd + "T-1234567.md":  body,
		hd + "README.md":     body,
		hd + "T-5.md/x":      body,
	}
	r := readHive(t, tr)
	if got, want := keys(r), []string{"ticket-142", "ticket-99"}; !reflect.DeepEqual(got, want) {
		t.Errorf("keys %v, want %v", got, want)
	}
	if len(r.Skipped) != 0 {
		t.Errorf("skips %v", r.Skipped)
	}
}

func TestHiveLeaseLine(t *testing.T) { // H3
	cases := []struct {
		name  string
		lines []string
		want  []string
	}{
		{"two spans", []string{"- **Lease (rw):** `internal/claims/source/` and `docs/claims.md`"}, []string{"docs/claims.md", "internal/claims/source"}},
		{"prose one span", []string{"- **Lease (rw):** the whole of `internal/x/` and nothing else."}, []string{"internal/x"}},
		{"phased", []string{"- **Lease (rw), phase `a`:** `internal/a/`"}, nil},
		{"glob", []string{"- **Lease (rw):** `internal/*/x`"}, nil},
		{"six", []string{"- **Lease (rw):** `a` `b` `c` `d` `e` `f`"}, nil},
		{"throcken", []string{"- **Lease (rw):** `.throcken/hive/x`"}, nil},
		{"two plain", []string{"- **Lease (rw):** `a/`", "- **Lease (rw):** `b/`"}, nil},
		{"none", nil, nil},
		{"no spans", []string{"- **Lease (rw):** internal"}, nil},
	}
	for _, c := range cases {
		r := readHive(t, MapTree{hd + "T-1.md": hiveFile("ready", c.lines...)})
		if len(r.Tasks) != 1 {
			t.Fatalf("%s: not offered", c.name)
		}
		if got := r.Tasks[0].Paths; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: paths %#v, want %#v", c.name, got, c.want)
		}
	}
}

func TestHiveGlobChars(t *testing.T) { // H3b
	for _, ch := range []string{"*", "?", "[", "]", "{", "}"} {
		line := "- **Lease (rw):** `a" + ch + "b`"
		r := readHive(t, MapTree{hd + "T-1.md": hiveFile("ready", line)})
		if len(r.Tasks) != 1 {
			t.Fatalf("%q: not offered", ch)
		}
		if got := r.Tasks[0].Paths; got != nil {
			t.Errorf("%q: paths %#v, want nil", ch, got)
		}
	}
}

func TestHiveTitleFirstHeading(t *testing.T) { // H4b
	cases := []struct{ name, body, want string }{
		{"fence then real", "```\n# T-1: Fake\n```\n# T-1: Real\n- **Stage:** ready\n", "Real"},
		{"closed fence only", "```\n# T-1: Fake\n```\n- **Stage:** ready\n", ""},
		{"open fence only", "```\n# T-1: Fake\n- **Stage:** ready\n", ""},
		{"tilde fence", "~~~\n# T-1: Fake\n~~~\n# T-1: Real\n- **Stage:** ready\n", "Real"},
		{"tilde fence only", "~~~\n# T-1: Fake\n~~~\n- **Stage:** ready\n", ""},
		{"other heading first", "# Notes\n# T-1: Real\n- **Stage:** ready\n", ""},
		{"short close keeps fence", "````\n```\n# T-1: Fake\n````\n# T-1: Real\n- **Stage:** ready\n", "Real"},
	}
	for _, c := range cases {
		r := readHive(t, MapTree{hd + "T-1.md": c.body})
		if len(r.Tasks) != 1 {
			t.Fatalf("%s: not offered", c.name)
		}
		if got := r.Tasks[0].Title; got != c.want {
			t.Errorf("%s: title %q, want %q", c.name, got, c.want)
		}
	}
}

type fatalStub struct {
	testing.TB
	msg string
}

func (f *fatalStub) Helper() {}

func (f *fatalStub) Fatalf(format string, args ...any) { f.msg = format }

func TestHiveTitleAndOrder(t *testing.T) { // H4
	tr := MapTree{
		hd + "T-142.md": "# T-142: Task sources and order\n- **Stage:** ready\n",
		hd + "T-9.md":   "- **Stage:** ready\n",
		hd + "T-10.md":  "- **Stage:** ready\n",
	}
	checkTitleAndOrder(t, readHive(t, tr))
}

func TestHiveTitleAndOrderShort(t *testing.T) { // H4c
	r := readHive(t, MapTree{hd + "T-9.md": "- **Stage:** ready\n", hd + "T-10.md": "- **Stage:** ready\n"})
	f := &fatalStub{}
	checkTitleAndOrder(f, r)
	if f.msg == "" {
		t.Error("two tasks did not fail the length check")
	}
}

func checkTitleAndOrder(t testing.TB, r Result) {
	t.Helper()
	if len(r.Tasks) != 3 {
		t.Fatalf("got %d tasks %v, want 3", len(r.Tasks), keys(r))
		return
	}
	for _, k := range r.Tasks {
		switch k.ID {
		case "T-142":
			if k.Title != "Task sources and order" {
				t.Errorf("title %q", k.Title)
			}
		default:
			if k.Title != "" {
				t.Errorf("%s title %q, want empty", k.ID, k.Title)
			}
		}
		if k.Bucket != claims.BucketNone || k.Ordinal != nil || !k.CreatedAt.IsZero() {
			t.Errorf("%s order fields %+v", k.ID, k.Candidate)
		}
	}
	issue := Task{Candidate: claims.Candidate{Key: "gh-1", Source: claims.SourceGitHub, ID: "1", Bucket: 3}}
	tasks := append([]Task{r.Tasks[0], r.Tasks[1], r.Tasks[2]}, issue)
	Order(tasks, []string{"hive", "github"})
	var got []string
	for _, k := range tasks {
		got = append(got, k.ID)
	}
	if want := []string{"1", "T-9", "T-10", "T-142"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

func TestHiveCaps(t *testing.T) { // H5
	body := "- **Stage:** ready\n"
	tr := &fakeTree{
		MapTree: MapTree{
			hd + "T-1.md": strings.Repeat("x", 70<<10),
			hd + "T-2.md": body,
			hd + "T-3.md": body,
		},
		kinds: map[string]Kind{hd + "T-2.md": KindOther},
		sizes: map[string]int64{hd + "T-1.md": 70 << 10},
	}
	r := readHive(t, tr)
	want := []Skip{
		{Source: "hive", Ref: hd + "T-1.md", Reason: SkipTooLarge},
		{Source: "hive", Ref: hd + "T-2.md", Reason: SkipNotRegular},
	}
	if !reflect.DeepEqual(r.Skipped, want) {
		t.Errorf("skips %v, want %v", r.Skipped, want)
	}
	if tr.reads != 1 {
		t.Errorf("reads %d, want 1 (the large file and the symlink are never read)", tr.reads)
	}
	if got := keys(r); !reflect.DeepEqual(got, []string{"ticket-3"}) {
		t.Errorf("keys %v", got)
	}
}

func TestHiveReadDirError(t *testing.T) {
	if _, err := NewHive(MapTree{}).Read(context.Background()); err == nil {
		t.Error("missing tasks directory should be an error")
	}
}
