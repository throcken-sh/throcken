// SPDX-License-Identifier: Apache-2.0

package source

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/forge"
)

type fakeLister struct {
	list forge.IssueList
	err  error
}

func (f fakeLister) OpenIssues(context.Context) (forge.IssueList, error) { return f.list, f.err }

func readIssues(t *testing.T, is ...forge.Issue) Result {
	t.Helper()
	res, err := NewIssues(fakeLister{list: forge.IssueList{Issues: is}}).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestIssueCandidateRules(t *testing.T) { // I1
	cases := []struct {
		name  string
		issue forge.Issue
		want  bool
	}{
		{"plain", forge.Issue{Number: 1}, true},
		{"assignee", forge.Issue{Number: 2, Assignees: []string{"a"}}, false},
		{"blocked", forge.Issue{Number: 3, Labels: []string{"Blocked"}}, false},
		{"window label", forge.Issue{Number: 4, Labels: []string{"throcken-task"}}, false},
		{"window body", forge.Issue{Number: 5, Body: "x\n<!-- throcken:task key=bl-back-260 -->\n"}, false},
		{"number zero", forge.Issue{Number: 0}, false},
		{"number too long", forge.Issue{Number: 1000000000}, false},
		{"blocked past the label cap", forge.Issue{Number: 6, Labels: append(make([]string, 60), "blocked")}, false},
	}
	for _, c := range cases {
		res := readIssues(t, c.issue)
		if got := len(res.Tasks) == 1; got != c.want || len(res.Skipped) != 0 {
			t.Errorf("%s: offered %v, want %v, skips %v", c.name, got, c.want, res.Skipped)
		}
	}
	res := readIssues(t, forge.Issue{Number: 12, Title: "t\x00" + strings.Repeat("x", 500)})
	if k := res.Tasks[0]; k.Key != "gh-12" || k.ID != "12" || k.Source != "github" || k.Number != 12 || len(k.Title) != 120 {
		t.Errorf("fields: %+v", k)
	}
}

func TestIssuePathsLine(t *testing.T) { // I2
	cases := []struct {
		name, body string
		want       []string
	}{
		{"two", "Paths: internal/a, docs/b.md", []string{"docs/b.md", "internal/a"}},
		{"folded key", "paths: x", []string{"x"}},
		{"after text", "hello\r\nPaths: x\r\nmore", []string{"x"}},
		{"quoted", "> Paths: x", nil},
		{"indented", " Paths: x", nil},
		{"middle", "see Paths: x", nil},
		{"glob", "Paths: a/*", nil},
		{"dotdot", "Paths: ../x", nil},
		{"throcken", "Paths: .throcken/x", nil},
		{"six", "Paths: a, b, c, d, e, f", nil},
		{"non-ascii", "Paths: café", nil},
		{"empty", "Paths:", nil},
		{"long", "Paths: " + strings.Repeat("a", 3000), nil},
		{"first wins", "Paths: ../bad\nPaths: ok", nil},
		{"none", "no line", nil},
	}
	for _, c := range cases {
		res := readIssues(t, forge.Issue{Number: 1, Body: c.body})
		if len(res.Tasks) != 1 {
			t.Fatalf("%s: not offered", c.name)
		}
		if got := res.Tasks[0].Paths; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: paths %#v, want %#v", c.name, got, c.want)
		}
	}
	big := strings.Repeat("y\n", 32000) + "Paths: z"
	if got := readIssues(t, forge.Issue{Number: 1, Body: big}).Tasks[0].Paths; !reflect.DeepEqual(got, []string{"z"}) {
		t.Errorf("long body: %v", got)
	}
	if got := readIssues(t, forge.Issue{Number: 1, Body: "Paths: z\n" + strings.Repeat("y", 65536)}).Tasks[0].Paths; !reflect.DeepEqual(got, []string{"z"}) {
		t.Errorf("big body: %v", got)
	}
}

func TestIssueLabelsAreThePriority(t *testing.T) { // I3
	body := forge.Issue{Number: 1, Title: "[P0] urgent", Body: "Priority: p0"}
	if b := readIssues(t, body).Tasks[0].Bucket; b != claims.BucketNone {
		t.Errorf("body and title set bucket %d", b)
	}
	if b := readIssues(t, forge.Issue{Number: 1, Labels: []string{"Priority: P0"}}).Tasks[0].Bucket; b != 0 {
		t.Errorf("label bucket %d", b)
	}
	if b := readIssues(t, forge.Issue{Number: 1, Labels: []string{"priority: p3", "priority: p1"}}).Tasks[0].Bucket; b != 1 {
		t.Errorf("two labels bucket %d", b)
	}
	many := make([]string, 60)
	for i := range many {
		many[i] = "l" + strings.Repeat("x", i)
	}
	many = append(many[:3], append([]string{strings.Repeat("y", 101)}, many[3:]...)...)
	if got := readIssues(t, forge.Issue{Number: 1, Labels: many}).Tasks[0].Labels; len(got) != 49 {
		t.Errorf("labels read %d, want 49 (50 read, one of them over 100 bytes)", len(got))
	}
	// Task holds no body: only these fields.
	var names []string
	rt := reflect.TypeOf(Task{})
	for i := 0; i < rt.NumField(); i++ {
		names = append(names, rt.Field(i).Name)
	}
	want := []string{"Candidate", "Title", "Paths", "File", "Number", "References", "Labels"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("Task fields %v, want %v", names, want)
	}
}

func TestIssueOrder(t *testing.T) { // I4
	at := func(h int) time.Time { return time.Date(2026, 1, 1, h, 0, 0, 0, time.UTC) }
	res := readIssues(t,
		forge.Issue{Number: 10, CreatedAt: at(9)},
		forge.Issue{Number: 11, CreatedAt: at(10)},
		forge.Issue{Number: 9, CreatedAt: at(9)},
		forge.Issue{Number: 50, CreatedAt: at(12), Labels: []string{"priority: p1"}},
		forge.Issue{Number: 3, CreatedAt: at(1), Labels: []string{"priority: p3"}},
	)
	Order(res.Tasks, []string{"github"})
	var got []string
	for _, k := range res.Tasks {
		got = append(got, k.Key)
	}
	if want := []string{"gh-50", "gh-3", "gh-9", "gh-10", "gh-11"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

func TestMixedOrder(t *testing.T) { // I5
	tree := MapTree{
		"backlog/tasks/a.md": "---\nid: BACK-1\nstatus: To Do\npriority: high\n---\n",
		"backlog/tasks/b.md": "---\nid: BACK-2\nstatus: To Do\n---\n",
		hd + "T-5.md":        "- **Stage:** ready\n",
		hd + "T-40.md":       "- **Stage:** ready\n",
	}
	iss := fakeLister{list: forge.IssueList{Issues: []forge.Issue{
		{Number: 7, Labels: []string{"priority: p1"}},
		{Number: 8},
	}}}
	keys := func(order []string) []string {
		res, err := Gather(context.Background(), []Source{NewBacklog(tree), NewIssues(iss), NewHive(tree)}, order)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, k := range res.Tasks {
			out = append(out, k.Key)
		}
		return out
	}
	// Bucket 1 holds both a backlog and an issue task; source order breaks the tie.
	if got, want := keys([]string{"backlog", "github", "hive"}), []string{"bl-back-1", "gh-7", "bl-back-2", "gh-8", "ticket-5", "ticket-40"}; !reflect.DeepEqual(got, want) {
		t.Errorf("backlog first %v, want %v", got, want)
	}
	if got, want := keys([]string{"hive", "github", "backlog"}), []string{"gh-7", "bl-back-1", "ticket-5", "ticket-40", "gh-8", "bl-back-2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("github first %v, want %v", got, want)
	}
}

type failSource struct{ err error }

func (failSource) Name() string                           { return "backlog" }
func (f failSource) Read(context.Context) (Result, error) { return Result{}, f.err }

func TestGatherPartialFailure(t *testing.T) { // I6
	iss := NewIssues(fakeLister{list: forge.IssueList{Issues: []forge.Issue{{Number: 2}, {Number: 1}}}})
	bad := NewIssues(fakeLister{err: errors.New("secret issue text token-abc")})
	res, err := Gather(context.Background(), []Source{bad, iss, failSource{errors.New("boom")}}, []string{"github"})
	if err == nil || !strings.Contains(err.Error(), "github: ") || !strings.Contains(err.Error(), "backlog: boom") {
		t.Fatalf("error %v", err)
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "token-abc") {
		t.Errorf("error leaks text: %v", err)
	}
	if len(res.Tasks) != 2 || res.Tasks[0].Key != "gh-1" || res.Tasks[1].Key != "gh-2" {
		t.Errorf("tasks %+v", res.Tasks)
	}
}

func TestIssueTruncatedPasses(t *testing.T) {
	res, err := NewIssues(fakeLister{list: forge.IssueList{Truncated: true}}).Read(context.Background())
	if err != nil || !res.Truncated {
		t.Errorf("truncated %v err %v", res.Truncated, err)
	}
}

func TestBacklogLabels(t *testing.T) {
	tree := MapTree{"backlog/tasks/a.md": "---\nid: BACK-1\nstatus: To Do\nlabels: [a, \"b c\"]\n---\n"}
	res, err := NewBacklog(tree).Read(context.Background())
	if err != nil || len(res.Tasks) != 1 || !reflect.DeepEqual(res.Tasks[0].Labels, []string{"a", "b c"}) {
		t.Errorf("labels %+v err %v", res.Tasks, err)
	}
}
