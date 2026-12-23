// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestNextAPIBase pins the host next reads issues from (T-160): an empty base
// made a request with no host, so the GitHub source never loaded.
func TestNextAPIBase(t *testing.T) {
	if nextAPIBase != "https://api.github.com" {
		t.Fatalf("nextAPIBase = %q", nextAPIBase)
	}
}

// TestNextIssueListerReadsBase runs the production newIssueLister against a
// local server standing in for the API base: the request reaches it with the
// token, and the open issue comes back.
func TestNextIssueListerReadsBase(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`[{"number":7,"title":"t7","body":"b","created_at":"2026-01-01T00:00:00Z","labels":[],"assignees":[]}]`))
	}))
	t.Cleanup(srv.Close)
	old := nextAPIBase
	nextAPIBase = srv.URL
	t.Cleanup(func() { nextAPIBase = old })

	l, err := newIssueLister("o/r", "tok-160")
	if err != nil {
		t.Fatal(err)
	}
	list, err := l.OpenIssues(context.Background())
	if err != nil {
		t.Fatalf("OpenIssues: %v", err)
	}
	if gotPath != "/repos/o/r/issues" || gotAuth != "Bearer tok-160" {
		t.Fatalf("request %q with auth %q", gotPath, gotAuth)
	}
	if len(list.Issues) != 1 || list.Issues[0].Number != 7 {
		t.Fatalf("issues = %+v", list.Issues)
	}
}
