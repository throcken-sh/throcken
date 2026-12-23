// SPDX-License-Identifier: Apache-2.0

package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

func task(fields ...string) string {
	return "---\n" + strings.Join(fields, "\n") + "\n---\n\nbody\n"
}

func readBacklog(t *testing.T, tr Tree) Result {
	t.Helper()
	r, err := NewBacklog(tr).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func keys(r Result) []string {
	var out []string
	for _, k := range r.Tasks {
		out = append(out, k.Key)
	}
	slices.Sort(out)
	return out
}

// fakeTree overrides kinds and counts reads.
type fakeTree struct {
	MapTree
	kinds    map[string]Kind
	sizes    map[string]int64
	reads    int
	failRead string
	failDir  string
}

func (f *fakeTree) ReadDir(dir string) ([]Entry, error) {
	if f.failDir != "" && dir == f.failDir {
		return nil, errors.New("boom")
	}
	es, err := f.MapTree.ReadDir(dir)
	for i := range es {
		if k, ok := f.kinds[es[i].ID]; ok {
			es[i].Kind = k
		}
		if s, ok := f.sizes[es[i].ID]; ok {
			es[i].Size = s
		}
	}
	return es, err
}

func (f *fakeTree) Read(e Entry) ([]byte, error) {
	if e.ID == f.failRead {
		return nil, errors.New("boom")
	}
	f.reads++
	return f.MapTree.Read(e)
}

func TestResolveBacklog(t *testing.T) { // B1
	x := task("id: A")
	cases := []struct {
		name   string
		tree   MapTree
		folder string
		found  bool
		skips  int
	}{
		{"backlog only", MapTree{"backlog/tasks/x.md": x}, "backlog", true, 0},
		{".backlog only", MapTree{".backlog/tasks/x.md": x}, ".backlog", true, 0},
		{"dot with config", MapTree{"backlog/tasks/x.md": x, ".backlog/tasks/x.md": x, ".backlog/config.yml": "statuses: [a]"}, ".backlog", true, 0},
		{"both with config", MapTree{"backlog/config.yml": "x: 1", ".backlog/config.yaml": "x: 1"}, "backlog", true, 0},
		{"both no config", MapTree{"backlog/tasks/x.md": x, ".backlog/tasks/x.md": x}, "backlog", true, 0},
		{"named", MapTree{"backlog.config.yml": "backlog_directory: docs/work", "docs/work/tasks/x.md": x}, "docs/work", true, 0},
		{"none", MapTree{"README.md": "x"}, "", false, 0},
	}
	for _, bad := range []string{"../x", "/abs", `a\b`, ".git", ".throcken/x", "a/b/c/d", "é"} {
		cases = append(cases, struct {
			name   string
			tree   MapTree
			folder string
			found  bool
			skips  int
		}{"bad " + bad, MapTree{"backlog.config.yml": "backlog_directory: '" + bad + "'", "backlog/tasks/x.md": x}, "backlog", true, 1})
	}
	for _, c := range cases {
		cfg, found, skips, err := ResolveBacklog(c.tree)
		if err != nil || found != c.found || cfg.Folder != c.folder || len(skips) != c.skips {
			t.Errorf("%s: %q %v %v %v", c.name, cfg.Folder, found, skips, err)
		}
		for _, s := range skips {
			if s.Reason != SkipBadFolder {
				t.Errorf("%s: reason %q", c.name, s.Reason)
			}
		}
	}
}

func TestBacklogConfig(t *testing.T) { // B2
	cfg, _, _, _ := ResolveBacklog(MapTree{"backlog/config.yml": "statuses: [Open, Doing, Shipped]\ndefault_status: Doing\ntask_prefix: back\npriorities:\n  - critical\n  - high\n", "backlog/tasks/a.md": "x"})
	want := BacklogConfig{Folder: "backlog", Statuses: []string{"Open", "Doing", "Shipped"}, DefaultStatus: "Doing", TaskPrefix: "back", Priorities: []string{"critical", "high"}}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("config = %#v", cfg)
	}
	cfg, _, _, _ = ResolveBacklog(MapTree{"backlog/tasks/a.md": "x"})
	if !reflect.DeepEqual(cfg, defaultBacklogConfig("backlog")) || cfg.DefaultStatus != "To Do" || len(cfg.Statuses) != 3 {
		t.Errorf("defaults = %#v", cfg)
	}
	cfg, _, skips, _ := ResolveBacklog(MapTree{"backlog/config.yml": "statuses: [a\n", "backlog/tasks/a.md": "x"})
	if !reflect.DeepEqual(cfg, defaultBacklogConfig("backlog")) || len(skips) != 1 || skips[0].Reason != SkipUnreadable {
		t.Errorf("broken = %#v %v", cfg, skips)
	}
}

func TestBacklogCandidates(t *testing.T) { // B3
	tr := MapTree{
		"backlog/tasks/a.md":            task("id: A", "status: To Do"),
		"backlog/tasks/b.md":            task("id: B", "status: to do"),
		"backlog/tasks/c.md":            task("id: C", "status: In Progress"),
		"backlog/tasks/d.md":            task("id: D", "status: Done"),
		"backlog/tasks/e.txt":           task("id: E", "status: To Do"),
		"backlog/tasks/sub/f.md":        task("id: F", "status: To Do"),
		"backlog/drafts/g.md":           task("id: G", "status: To Do"),
		"backlog/archive/tasks/h.md":    task("id: H", "status: To Do"),
		"backlog/completed/i.md":        task("id: I", "status: Done"),
		"backlog/tasks/dep-ok.md":       task("id: DEPOK", "status: To Do", "dependencies: [I, d]"),
		"backlog/tasks/dep-open.md":     task("id: DEPOPEN", "status: To Do", "dependencies: [C]"),
		"backlog/tasks/dep-nowhere.md":  task("id: DEPNO", "status: To Do", "dependencies: [ZZZ]"),
		"backlog/tasks/dep-archived.md": task("id: DEPARC", "status: To Do", "dependencies: [H]"),
		"backlog/tasks/dep-block.md":    task("id: DEPBLK", "status: To Do", "dependencies:", "  - I", "  - C"),
	}
	got := keys(readBacklog(t, tr))
	want := []string{"bl-a", "bl-b", "bl-depok"}
	if !slices.Equal(got, want) {
		t.Errorf("offered %v, want %v", got, want)
	}
}

func TestBacklogIDsAndKeys(t *testing.T) { // B4
	tr := MapTree{
		"backlog/tasks/back-1 - other.md": task("id: BACK-260", "status: To Do"),
		"backlog/tasks/space.md":          task("id: has space", "status: To Do"),
		"backlog/tasks/noid.md":           task("status: To Do"),
		"backlog/tasks/d1.md":             task("id: BACK-1", "status: To Do"),
		"backlog/tasks/d2.md":             task("id: back-1", "status: To Do"),
	}
	r := readBacklog(t, tr)
	sum := sha256.Sum256([]byte("backlog:has space"))
	want := []string{"bl-back-260", "h-" + hex.EncodeToString(sum[:])[:20]}
	if !slices.Equal(keys(r), want) {
		t.Errorf("keys = %v, want %v", keys(r), want)
	}
	for _, k := range r.Tasks {
		if k.Key == "bl-back-260" && k.ID != "BACK-260" {
			t.Errorf("ID = %q", k.ID)
		}
	}
	reasons := map[string]int{}
	for _, s := range r.Skipped {
		reasons[s.Reason]++
	}
	if reasons[SkipNoID] != 1 || reasons[SkipDuplicateID] != 2 || len(r.Skipped) != 3 {
		t.Errorf("skips = %v", r.Skipped)
	}
}

func TestBacklogOrderFields(t *testing.T) { // B5
	tr := MapTree{
		"backlog/config.yml":    "priorities: [critical, high]",
		"backlog/tasks/p.md":    task("id: P", "status: To Do", "priority: High"),
		"backlog/tasks/n.md":    task("id: N", "status: To Do"),
		"backlog/tasks/o1.md":   task("id: O1", "status: To Do", "ordinal: 1000"),
		"backlog/tasks/o2.md":   task("id: O2", "status: To Do", "ordinal: 1.5"),
		"backlog/tasks/bad1.md": task("id: B1", "status: To Do", "ordinal: abc"),
		"backlog/tasks/bad2.md": task("id: B2", "status: To Do", "ordinal: NaN"),
		"backlog/tasks/bad3.md": task("id: B3", "status: To Do", "ordinal: Inf"),
		"backlog/tasks/bad4.md": task("id: B4", "status: To Do", "ordinal:"),
		"backlog/tasks/dt.md":   task("id: DT", "status: To Do", "created_date: 2026-01-02 10:00"),
	}
	by := map[string]Task{}
	for _, k := range readBacklog(t, tr).Tasks {
		by[k.ID] = k
	}
	if by["P"].Bucket != 2 || by["N"].Bucket != claims.BucketNone {
		t.Errorf("buckets %d %d", by["P"].Bucket, by["N"].Bucket)
	}
	if o := by["O1"].Ordinal; o == nil || *o != 1000 {
		t.Errorf("O1 ordinal %v", o)
	}
	if o := by["O2"].Ordinal; o == nil || *o != 1.5 {
		t.Errorf("O2 ordinal %v", o)
	}
	for _, id := range []string{"B1", "B2", "B3", "B4"} {
		if by[id].Ordinal != nil {
			t.Errorf("%s ordinal not nil", id)
		}
	}
	if !by["DT"].CreatedAt.Equal(time.Time{}) || by["P"].Paths != nil {
		t.Error("CreatedAt or Paths set")
	}

	tr = MapTree{}
	for i, f := range [][]string{{"id: task-4.10"}, {"id: task-4.2"}, {"id: task-12"}, {"id: o-a", "ordinal: 5"}, {"id: o-b", "ordinal: 2"}} {
		tr[fmt.Sprintf("backlog/tasks/%d.md", i)] = task(append(f, "status: To Do", "created_date: 2026-01-0"+fmt.Sprint(5-i))...)
	}
	r := readBacklog(t, tr)
	Order(r.Tasks, []string{"backlog"})
	var ids []string
	for _, k := range r.Tasks {
		ids = append(ids, k.ID)
	}
	if want := []string{"o-b", "o-a", "task-4.2", "task-4.10", "task-12"}; !slices.Equal(ids, want) {
		t.Errorf("order = %v, want %v", ids, want)
	}
}

func TestBacklogCaps(t *testing.T) { // B6
	tr := MapTree{}
	for i := 0; i < 5001; i++ {
		tr[fmt.Sprintf("backlog/tasks/t%05d.md", i)] = task(fmt.Sprintf("id: T%d", i), "status: To Do")
	}
	r := readBacklog(t, tr)
	if len(r.Tasks) != 5000 || len(r.Skipped) != 1 || r.Skipped[0].Reason != SkipTooMany {
		t.Errorf("tasks %d skips %v", len(r.Tasks), r.Skipped)
	}

	ft := &fakeTree{MapTree: MapTree{
		"backlog/tasks/big.md":  task("id: BIG", "status: To Do") + strings.Repeat("x", 70*1024),
		"backlog/tasks/link.md": task("id: LINK", "status: To Do"),
		"backlog/tasks/sub.md":  task("id: SUB", "status: To Do"),
		"backlog/tasks/a\nb.md": task("id: NL", "status: To Do"),
		"backlog/tasks/ok.md":   task("id: OK", "status: To Do", "title: \""+strings.Repeat("t", 500)+"\x00\""),
	}, kinds: map[string]Kind{"backlog/tasks/link.md": KindOther, "backlog/tasks/sub.md": KindOther}}
	r = readBacklog(t, ft)
	reasons := map[string]string{}
	for _, s := range r.Skipped {
		reasons[s.Ref] = s.Reason
	}
	if reasons["backlog/tasks/big.md"] != SkipTooLarge || reasons["backlog/tasks/link.md"] != SkipNotRegular ||
		reasons["backlog/tasks/sub.md"] != SkipNotRegular || reasons["backlog/tasks/ab.md"] != SkipBadName {
		t.Errorf("skips = %v", r.Skipped)
	}
	if ft.reads != 1 {
		t.Errorf("reads = %d, want only ok.md", ft.reads)
	}
	if len(r.Tasks) != 1 || len(r.Tasks[0].Title) != 120 || strings.ContainsRune(r.Tasks[0].Title, 0) {
		t.Errorf("tasks = %+v", r.Tasks)
	}

	tr = MapTree{}
	for i := 0; i < MaxSkips+5; i++ {
		tr[fmt.Sprintf("backlog/tasks/t%03d.md", i)] = task("status: To Do")
	}
	r = readBacklog(t, tr)
	if len(r.Skipped) != MaxSkips || !r.Truncated {
		t.Errorf("skips %d truncated %v", len(r.Skipped), r.Truncated)
	}
}

func TestBacklogPartialFailure(t *testing.T) { // B8
	ft := &fakeTree{MapTree: MapTree{
		"backlog/tasks/a.md": task("id: A", "status: To Do"),
		"backlog/tasks/b.md": task("id: B", "status: To Do"),
	}, failRead: "backlog/tasks/a.md"}
	r := readBacklog(t, ft)
	if !slices.Equal(keys(r), []string{"bl-b"}) || len(r.Skipped) != 1 || r.Skipped[0].Reason != SkipUnreadable {
		t.Errorf("result = %+v", r)
	}
	ft = &fakeTree{MapTree: MapTree{"backlog/tasks/a.md": task("id: A")}, failDir: "backlog/tasks"}
	if _, err := NewBacklog(ft).Read(context.Background()); err == nil {
		t.Error("ReadDir failure returned no error")
	}
}

func TestGatherAndOrder(t *testing.T) {
	a := fixed{name: "backlog", res: Result{Tasks: []Task{{Candidate: claims.Candidate{Key: "bl-a", Source: "backlog", ID: "A", Bucket: 2}}}}}
	g := fixed{name: "github", res: Result{Tasks: []Task{{Candidate: claims.Candidate{Key: "gh-1", Source: "github", ID: "1", Bucket: 2}}}}}
	bad := fixed{name: "hive", err: errors.New("down")}
	for order, want := range map[string][]string{"backlog,github": {"bl-a", "gh-1"}, "github,backlog": {"gh-1", "bl-a"}} {
		r, err := Gather(context.Background(), []Source{g, bad, a}, strings.Split(order, ","))
		if err == nil || !strings.HasPrefix(err.Error(), "hive: ") {
			t.Errorf("err = %v", err)
		}
		var got []string
		for _, k := range r.Tasks {
			got = append(got, k.Key)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v", order, got)
		}
	}
}

type fixed struct {
	name string
	res  Result
	err  error
}

func (f fixed) Name() string                         { return f.name }
func (f fixed) Read(context.Context) (Result, error) { return f.res, f.err }
