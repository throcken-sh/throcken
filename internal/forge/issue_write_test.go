// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type wreq struct{ method, uri, body string }

// writeServer records every request and answers with answer(req index, req).
func writeServer(t *testing.T, answer func(i int, s wreq) (int, string)) (IssueWriter, *[]wreq) {
	t.Helper()
	var log []wreq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s := wreq{r.Method, r.URL.RequestURI(), string(b)}
		log = append(log, s)
		code, out := answer(len(log)-1, s)
		w.WriteHeader(code)
		_, _ = io.WriteString(w, out)
	}))
	t.Cleanup(srv.Close)
	w, err := NewTokenIssueWriter("o/r", testToken, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return w, &log
}

func answer(code int, out string) func(int, wreq) (int, string) {
	return func(int, wreq) (int, string) { return code, out }
}

// F1: every method sends the exact method, path and JSON body of the brief.
func TestIssueWriterPathsAndVerbs(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name, method, uri, body, answer string
		call                            func(w IssueWriter) error
	}{
		{"login", "GET", "/user", "", `{"login":"bot"}`, func(w IssueWriter) error { _, err := w.Login(ctx); return err }},
		{"create comment", "POST", "/repos/o/r/issues/5/comments", `{"body":"hi"}`, `{"id":77}`, func(w IssueWriter) error {
			id, err := w.CreateIssueComment(ctx, 5, "hi")
			if err == nil && id != 77 {
				err = fmt.Errorf("id %d", id)
			}
			return err
		}},
		{"edit comment", "PATCH", "/repos/o/r/issues/comments/77", `{"body":"x"}`, `{}`, func(w IssueWriter) error { return w.EditIssueComment(ctx, 77, "x") }},
		{"delete comment", "DELETE", "/repos/o/r/issues/comments/77", "", ``, func(w IssueWriter) error { return w.DeleteIssueComment(ctx, 77) }},
		{"add label", "POST", "/repos/o/r/issues/5/labels", `{"labels":["claimed"]}`, `[]`, func(w IssueWriter) error { return w.AddIssueLabel(ctx, 5, "claimed") }},
		{"remove label", "DELETE", "/repos/o/r/issues/5/labels/a%20b%2Fc", "", `[]`, func(w IssueWriter) error { return w.RemoveIssueLabel(ctx, 5, "a b/c") }},
		{"add assignee", "POST", "/repos/o/r/issues/5/assignees", `{"assignees":["alice"]}`, `{"assignees":[]}`, func(w IssueWriter) error { _, err := w.AddAssignee(ctx, 5, "alice"); return err }},
		{"remove assignee", "DELETE", "/repos/o/r/issues/5/assignees", `{"assignees":["alice"]}`, `{}`, func(w IssueWriter) error { return w.RemoveAssignee(ctx, 5, "alice") }},
		{"get issue", "GET", "/repos/o/r/issues/5", "", `{"number":5,"state":"open","user":{"login":"u"},"labels":[{"name":"l"}],"assignees":[{"login":"a"}]}`, func(w IssueWriter) error {
			in, err := w.GetIssue(ctx, 5)
			if err == nil && (!in.Open || in.Author != "u" || in.Labels[0] != "l" || in.Assignees[0] != "a") {
				err = fmt.Errorf("issue %+v", in)
			}
			return err
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, log := writeServer(t, answer(200, c.answer))
			if err := c.call(w); err != nil {
				t.Fatal(err)
			}
			if len(*log) != 1 || (*log)[0].method != c.method || (*log)[0].uri != c.uri {
				t.Fatalf("requests %+v, want %s %s", *log, c.method, c.uri)
			}
			if c.body != "" {
				var got, want any
				if json.Unmarshal([]byte((*log)[0].body), &got) != nil || json.Unmarshal([]byte(c.body), &want) != nil || fmt.Sprint(got) != fmt.Sprint(want) {
					t.Fatalf("body %q, want %q", (*log)[0].body, c.body)
				}
			} else if (*log)[0].body != "" {
				t.Fatalf("unexpected body %q", (*log)[0].body)
			}
		})
	}
}

func commentPage(n, from int) string {
	var parts []string
	for i := 0; i < n; i++ {
		parts = append(parts, fmt.Sprintf(`{"id":%d,"body":"b","user":{"login":"u"}}`, from+i))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func TestListIssueCommentsPaging(t *testing.T) {
	ctx := context.Background()
	w, log := writeServer(t, func(i int, s wreq) (int, string) {
		if i == 0 {
			return 200, commentPage(100, 1)
		}
		return 200, commentPage(2, 101)
	})
	cs, capped, err := w.ListIssueComments(ctx, 5)
	if err != nil || capped || len(cs) != 102 || cs[0].ID != 1 || cs[101].ID != 102 || cs[0].Author != "u" {
		t.Fatalf("got %d comments, capped %v, err %v", len(cs), capped, err)
	}
	if len(*log) != 2 || (*log)[0].uri != "/repos/o/r/issues/5/comments?per_page=100&page=1" || (*log)[1].uri != "/repos/o/r/issues/5/comments?per_page=100&page=2" {
		t.Fatalf("requests %+v", *log)
	}

	w, log = writeServer(t, func(i int, s wreq) (int, string) { return 200, commentPage(100, 1) })
	cs, capped, err = w.ListIssueComments(ctx, 5)
	if err != nil || !capped || len(cs) != 1000 || len(*log) != 10 {
		t.Fatalf("got %d comments, capped %v, %d requests, err %v", len(cs), capped, len(*log), err)
	}
}

// F2: GitHub answers 201 and drops a login it cannot assign.
func TestAddAssigneeTruth(t *testing.T) {
	ctx := context.Background()
	w, _ := writeServer(t, answer(201, `{"assignees":[{"login":"someone"}]}`))
	if got, err := w.AddAssignee(ctx, 5, "alice"); err != nil || got {
		t.Fatalf("got %v, %v; want false and no error", got, err)
	}
	w, _ = writeServer(t, answer(201, `{"assignees":[{"login":"ALICE"}]}`))
	if got, err := w.AddAssignee(ctx, 5, "alice"); err != nil || !got {
		t.Fatalf("got %v, %v; want true and no error", got, err)
	}
}

// F3: errors carry the operation and the status, never the token or the text.
func TestIssueWriterErrors(t *testing.T) {
	ctx := context.Background()
	leak := `{"message":"secret-text ` + testToken + `"}`
	for _, code := range []int{403, 422, 500} {
		w, _ := writeServer(t, answer(code, leak))
		err := w.EditIssueComment(ctx, 1, "x")
		var se *StatusError
		if !errors.As(err, &se) || se.Status != code {
			t.Fatalf("%d: got %v", code, err)
		}
		if strings.Contains(err.Error(), testToken) || strings.Contains(err.Error(), "secret-text") {
			t.Fatalf("error leaks: %v", err)
		}
	}
	w, _ := writeServer(t, answer(404, leak))
	if err := w.DeleteIssueComment(ctx, 1); err != nil {
		t.Fatalf("404 on delete: %v", err)
	}
	if err := w.RemoveIssueLabel(ctx, 1, "claimed"); err != nil {
		t.Fatalf("404 on label delete: %v", err)
	}
	if err := w.EditIssueComment(ctx, 1, "x"); err == nil {
		t.Fatal("404 on edit must fail")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	dead, err := NewTokenIssueWriter("o/r", testToken, url)
	if err != nil {
		t.Fatal(err)
	}
	err = dead.EditIssueComment(ctx, 1, "x")
	if err == nil || strings.Contains(err.Error(), testToken) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("transport failure: %v", err)
	}

	w, _ = writeServer(t, answer(200, `{"login":"`+strings.Repeat("a", maxBody+10)+`"}`))
	if _, err := w.Login(ctx); !errors.Is(err, errBodyTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
}

// F4: construction, the none forge and pull requests.
func TestIssueWriterConstruction(t *testing.T) {
	if _, err := NewTokenIssueWriter("o/r", "", "http://x"); !errors.Is(err, ErrNoForgeAuth) {
		t.Fatalf("empty token: %v", err)
	}
	for _, repo := range []string{"a/../b", "a", "a/b/c"} {
		if _, err := NewTokenIssueWriter(repo, testToken, "http://x"); !errors.Is(err, ErrForgeRemote) {
			t.Fatalf("%q: %v", repo, err)
		}
	}
	f, err := New("none", Options{RepoDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := f.(IssueWriter); ok {
		t.Fatal("the none forge must not be an IssueWriter")
	}
	w, _ := writeServer(t, answer(200, `{"number":5,"state":"open","pull_request":{}}`))
	if _, err := w.GetIssue(context.Background(), 5); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("pull request: %v", err)
	}
	if _, err := w.GetIssue(context.Background(), 0); err == nil {
		t.Fatal("issue 0 must fail")
	}
}

func TestFindIssue(t *testing.T) {
	ctx := context.Background()
	marker := "<!-- throcken:task key=bl-1 -->"
	body := func(b string) string {
		j, _ := json.Marshal(b)
		return `{"number":9,"state":"closed","body":` + string(j) + `,"user":{"login":"bot"}}`
	}
	w, log := writeServer(t, answer(200, `[{"number":8,"body":"x `+marker+`"},{"number":7,"pull_request":{},"body":"`+marker+`"},`+body("t\n"+marker+"\nmore")+`]`))
	in, found, err := w.FindIssue(ctx, "throcken-task", marker, "BOT")
	if err != nil || !found || in.Number != 9 || in.Open || in.Author != "bot" {
		t.Fatalf("got %+v %v %v", in, found, err)
	}
	if (*log)[0].uri != "/repos/o/r/issues?labels=throcken-task&state=all&per_page=100&page=1" {
		t.Fatalf("uri %s", (*log)[0].uri)
	}

	// Note 1: a foreign issue with the marker is skipped and the search goes on.
	w, _ = writeServer(t, answer(200, `[{"number":3,"body":"`+marker+`","user":{"login":"mallory"}},`+body(marker)+`]`))
	if in, found, err := w.FindIssue(ctx, "throcken-task", marker, "bot"); err != nil || !found || in.Number != 9 {
		t.Fatalf("foreign issue shadowed the own one: %+v %v %v", in, found, err)
	}
	if _, found, _ := w.FindIssue(ctx, "throcken-task", marker, "nobody"); found {
		t.Fatal("found an issue by another author")
	}
}

// F5: the window calls send the exact paths and bodies, and the search stops at
// ten pages.
func TestWindowCalls(t *testing.T) {
	ctx := context.Background()
	w, log := writeServer(t, answer(201, `{"number":12,"state":"open","user":{"login":"bot"},"labels":[{"name":"throcken-task"}]}`))
	in, err := w.CreateIssue(ctx, "[BACK-1] t", "body", []string{"throcken-task"})
	if err != nil || in.Number != 12 || !in.Open || in.Labels[0] != "throcken-task" {
		t.Fatalf("create: %+v %v", in, err)
	}
	closed, title := "closed", "x"
	if err := w.EditIssue(ctx, 12, IssueEdit{State: &closed, Title: &title}); err != nil {
		t.Fatal(err)
	}
	want := []wreq{{"POST", "/repos/o/r/issues", `{"body":"body","labels":["throcken-task"],"title":"[BACK-1] t"}`}, {"PATCH", "/repos/o/r/issues/12", `{"state":"closed","title":"x"}`}}
	if len(*log) != 2 || (*log)[0] != want[0] || (*log)[1] != want[1] {
		t.Fatalf("requests %+v", *log)
	}
	if err := w.EditIssue(ctx, 0, IssueEdit{}); err == nil {
		t.Fatal("issue 0 must fail")
	}

	var page []string
	for i := 0; i < 100; i++ {
		page = append(page, fmt.Sprintf(`{"number":%d,"body":"x","user":{"login":"bot"}}`, i+1))
	}
	w, log = writeServer(t, answer(200, "["+strings.Join(page, ",")+"]"))
	if _, found, err := w.FindIssue(ctx, "throcken-task", "<!-- m -->", "bot"); err != nil || found || len(*log) != 10 {
		t.Fatalf("found %v, %d requests, err %v", found, len(*log), err)
	}
}
