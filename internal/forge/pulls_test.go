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
	"sync"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

var pullSince = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// pullNode renders one merged pull request node.
func pullNode(n int, mergedAt, updatedAt time.Time, body string) string {
	b, _ := json.Marshal(body)
	return fmt.Sprintf(`{"number":%d,"mergedAt":%q,"updatedAt":%q,"headRefName":"t-%d","body":%s,"author":{"login":"alice"}}`,
		n, mergedAt.Format(time.RFC3339), updatedAt.Format(time.RFC3339), n, b)
}

// pullPage renders one GraphQL reply; next is the end cursor, "" for the last page.
func pullPage(next string, nodes ...string) string {
	pi := `{"hasNextPage":false,"endCursor":null}`
	if next != "" {
		pi = fmt.Sprintf(`{"hasNextPage":true,"endCursor":%q}`, next)
	}
	return fmt.Sprintf(`{"data":{"repository":{"pullRequests":{"pageInfo":%s,"nodes":[%s]}}}}`, pi, strings.Join(nodes, ","))
}

type pullReq struct {
	Query     string `json:"query"`
	Variables struct {
		Owner  string  `json:"owner"`
		Name   string  `json:"name"`
		Cursor *string `json:"cursor"`
	} `json:"variables"`
}

// pullServer answers request k (from 1) with reply(k) and records the decoded
// request bodies. A POST to another path or without the bearer token is a 599.
func pullServer(t *testing.T, status int, reply func(k int) string) (*httptest.Server, *[]pullReq) {
	t.Helper()
	var mu sync.Mutex
	var seen []pullReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var pr pullReq
		_ = json.Unmarshal(b, &pr)
		mu.Lock()
		seen = append(seen, pr)
		k := len(seen)
		mu.Unlock()
		if r.Method != "POST" || r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(599)
			return
		}
		w.WriteHeader(status)
		fmt.Fprint(w, reply(k))
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

func pagesOf(pages ...string) func(int) string {
	return func(k int) string {
		if k > len(pages) {
			return `{"errors":[{"message":"no more"}]}`
		}
		return pages[k-1]
	}
}

func listerFor(t *testing.T, srv *httptest.Server) PullLister {
	t.Helper()
	l, err := NewTokenPullLister("o/r", "tok", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// M4: pages of 2 give the merged ones in order; the query selects exactly the
// documented fields, states MERGED, newest update first, first: 2; the cursor
// of one page is the after of the next.
func TestMergedSincePages(t *testing.T) {
	fresh, old := pullSince.Add(time.Hour), pullSince.Add(-time.Hour)
	srv, seen := pullServer(t, 200, pagesOf(
		pullPage("c1", pullNode(1, fresh, fresh, ""), pullNode(2, old, fresh, "")),
		pullPage("", pullNode(3, fresh, fresh, "Throcken-Task: bl-a-1")),
	))
	got, err := listerFor(t, srv).MergedSince(context.Background(), pullSince)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Pulls) != 2 || got.Truncated {
		t.Fatalf("got %d pulls, truncated %v", len(got.Pulls), got.Truncated)
	}
	if got.Pulls[0].Number != 1 || got.Pulls[1].Number != 3 || got.Pulls[0].Author != "alice" ||
		!got.Pulls[0].MergedAt.Equal(fresh) || got.Pulls[1].Body != "Throcken-Task: bl-a-1" ||
		got.Pulls[0].Branch != "t-1" || got.Pulls[1].Branch != "t-3" {
		t.Errorf("order or fields wrong: %+v", got.Pulls)
	}
	if len(*seen) != 2 {
		t.Fatalf("requests = %d", len(*seen))
	}
	q := (*seen)[0].Query
	for _, want := range []string{
		"repository(owner: $owner, name: $name)",
		"pullRequests(states: MERGED, orderBy: {field: UPDATED_AT, direction: DESC}, first: 2, after: $cursor)",
		"pageInfo { hasNextPage endCursor }",
		"nodes { number mergedAt updatedAt headRefName body author { login } }",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("query lacks %q:\n%s", want, q)
		}
	}
	if q != pullsQuery || pullPageSize != 2 {
		t.Errorf("query is not the one built from pullPageSize")
	}
	v0, v1 := (*seen)[0].Variables, (*seen)[1].Variables
	if v0.Owner != "o" || v0.Name != "r" || v0.Cursor != nil || v1.Cursor == nil || *v1.Cursor != "c1" {
		t.Errorf("variables = %+v then %+v", v0, v1)
	}
}

// Paging stops at a page whose last node was updated before since, even with a
// next page, and a PR merged before since is left out.
func TestMergedSinceStopsAtOldPage(t *testing.T) {
	fresh, old := pullSince.Add(time.Hour), pullSince.Add(-time.Hour)
	srv, seen := pullServer(t, 200, pagesOf(
		pullPage("c1", pullNode(1, fresh, fresh, ""), pullNode(2, old, old, "")),
		pullPage("", pullNode(3, fresh, fresh, "")),
	))
	got, err := listerFor(t, srv).MergedSince(context.Background(), pullSince)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Pulls) != 1 || got.Pulls[0].Number != 1 || got.Truncated || len(*seen) != 1 {
		t.Errorf("pulls %+v truncated %v requests %d", got.Pulls, got.Truncated, len(*seen))
	}
}

// Fifty full pages give Truncated and no 51st request; the body is cut.
func TestMergedSinceTruncatedAndBodyCut(t *testing.T) {
	fresh := pullSince.Add(time.Hour)
	long := strings.Repeat("a", 5000)
	srv, seen := pullServer(t, 200, func(k int) string {
		return pullPage(fmt.Sprintf("c%d", k), pullNode(2*k-1, fresh, fresh, long), pullNode(2*k, fresh, fresh, long))
	})
	got, err := listerFor(t, srv).MergedSince(context.Background(), pullSince)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated || len(*seen) != 50 || len(got.Pulls) != 100 {
		t.Fatalf("truncated %v requests %d pulls %d", got.Truncated, len(*seen), len(got.Pulls))
	}
	if len(got.Pulls[0].Body) != 4096 {
		t.Errorf("body length %d", len(got.Pulls[0].Body))
	}
}

func TestCutBodyKeepsCharacters(t *testing.T) {
	s := strings.Repeat("a", 4095) + "é" // the 2-byte é straddles the cut
	if got := cutBody(s); got != strings.Repeat("a", 4095) {
		t.Errorf("cut body has %d bytes", len(got))
	}
}

// M4b: the worst-case page, 2 bodies of 65536 characters that all encode as
// 6-byte escapes, plus the wrapper, fits maxBody, and page size 3 would not.
func TestPullPageFitsCap(t *testing.T) {
	const branchMax = 255 // GitHub's limit on a branch name, before the cut
	perNode := commentBodyMax*commentJSONWorst + branchMax*commentJSONWorst
	if worst := pullPageSize*perNode + commentPageWrapper; worst > maxBody {
		t.Fatalf("worst page %d bytes over maxBody %d", worst, maxBody)
	}
	if worst := 3*perNode + commentPageWrapper; worst <= maxBody {
		t.Fatalf("page size 3 would fit (%d bytes), so the cap test proves nothing", worst)
	}
	fresh := pullSince.Add(time.Hour)
	body := strings.Repeat(`\u0001`, commentBodyMax) // 6 bytes each on the wire
	branch := strings.Repeat("b", branchMax)
	node := fmt.Sprintf(`{"number":%%d,"mergedAt":%q,"updatedAt":%q,"headRefName":"%s","body":"%s","author":{"login":"alice"}}`,
		fresh.Format(time.RFC3339), fresh.Format(time.RFC3339), branch, body)
	var nodes []string
	for i := 1; i <= pullPageSize; i++ {
		nodes = append(nodes, fmt.Sprintf(node, i))
	}
	reply := pullPage("", nodes...)
	if len(reply) > maxBody || len(reply) <= pullPageSize*commentBodyMax*commentJSONWorst {
		t.Fatalf("reply is %d bytes", len(reply))
	}
	srv, _ := pullServer(t, 200, pagesOf(reply))
	got, err := listerFor(t, srv).MergedSince(context.Background(), pullSince)
	if err != nil || len(got.Pulls) != pullPageSize || len(got.Pulls[0].Body) != pullBodyMax ||
		got.Pulls[0].Branch != branch[:claims.MaxBranchBytes] {
		t.Fatalf("pulls %d err %v", len(got.Pulls), err)
	}
}

func TestMergedSinceFailures(t *testing.T) {
	cases := map[string]struct {
		status int
		reply  string
	}{
		"http status":    {500, `{"message":"boom tok"}`},
		"graphql errors": {200, `{"errors":[{"message":"x tok"}],"data":null}`},
		"no repository":  {200, `{"data":{"repository":null}}`},
		"bad cursor":     {200, pullPage(strings.Repeat("c", maxCursorSize), pullNode(1, pullSince.Add(time.Hour), pullSince.Add(time.Hour), ""))},
	}
	for name, c := range cases {
		srv, _ := pullServer(t, c.status, pagesOf(c.reply))
		_, err := listerFor(t, srv).MergedSince(context.Background(), pullSince)
		if err == nil || strings.Contains(err.Error(), "tok") {
			t.Errorf("%s: err = %v; want an error without the token or GitHub text", name, err)
		}
	}
}

func TestNewTokenPullListerRefusals(t *testing.T) {
	if _, err := NewTokenPullLister("o/r", "", "http://x"); !errors.Is(err, ErrNoForgeAuth) {
		t.Errorf("empty token: %v", err)
	}
	if _, err := NewTokenPullLister("a/../b", "tok", "http://x"); !errors.Is(err, ErrForgeRemote) {
		t.Errorf("bad repository: %v", err)
	}
}
