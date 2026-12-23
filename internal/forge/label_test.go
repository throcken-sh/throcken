// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestEnsureLabel(t *testing.T) {
	const token = "tok-label-secret"
	tests := []struct {
		name        string
		get, post   int
		wantPost    bool
		wantCreated bool
		wantStatus  int
	}{
		{"exists", 200, 0, false, false, 0},
		{"created", 404, 201, true, true, 0},
		{"raced", 404, 422, true, false, 0},
		{"forbidden", 403, 0, false, false, 403},
		{"create forbidden", 404, 403, true, false, 403},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var reqs []string
			var posted map[string]string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				reqs = append(reqs, r.Method+" "+r.URL.EscapedPath())
				if r.Header.Get("Authorization") != "Bearer "+token {
					t.Errorf("Authorization %q", r.Header.Get("Authorization"))
				}
				status := tc.get
				if r.Method == "POST" {
					status = tc.post
					body, _ := io.ReadAll(r.Body)
					_ = json.Unmarshal(body, &posted)
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"message":"leak-body-text ` + token + `"}`))
			}))
			defer srv.Close()
			l, err := NewTokenLabelEnsurer("acme/widgets", token, srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			if l.Repository() != "acme/widgets" {
				t.Errorf("Repository %q", l.Repository())
			}
			created, err := l.EnsureLabel(context.Background(), "throcken-task", "#0e8a16", "a label")
			if created != tc.wantCreated {
				t.Errorf("created %v", created)
			}
			if (len(reqs) == 2) != tc.wantPost {
				t.Errorf("requests %v", reqs)
			}
			if reqs[0] != "GET /repos/acme/widgets/labels/throcken-task" {
				t.Errorf("first request %q", reqs[0])
			}
			if tc.wantPost && (posted["name"] != "throcken-task" || posted["color"] != "0e8a16" || posted["description"] != "a label") {
				t.Errorf("posted %v", posted)
			}
			if tc.wantStatus == 0 {
				if err != nil {
					t.Errorf("err %v", err)
				}
				return
			}
			var se *StatusError
			if !errors.As(err, &se) || se.Status != tc.wantStatus {
				t.Fatalf("err %v, want status %d", err, tc.wantStatus)
			}
			if strings.Contains(err.Error(), "leak-body-text") || strings.Contains(err.Error(), token) {
				t.Errorf("error leaks: %v", err)
			}
		})
	}
}

func TestEnsureLabelRefusesBadRepository(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request made")
	}))
	defer srv.Close()
	for _, repo := range []string{"acme", "acme/../x", "ac me/widgets", "acme/wid/gets", "acme/.."} {
		if _, err := NewTokenLabelEnsurer(repo, "tok", srv.URL); err == nil {
			t.Errorf("%q accepted", repo)
		}
	}
}
