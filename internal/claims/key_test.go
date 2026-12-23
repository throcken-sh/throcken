// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestK1Keys(t *testing.T) {
	rows := []struct{ src, id, want string }{
		{SourceBacklog, "BACK-260", "bl-back-260"},
		{SourceBacklog, "back-260", "bl-back-260"},
		{SourceBacklog, "task-4.1", "bl-task-4.1"},
		{SourceGitHub, "#123", "gh-123"},
		{SourceGitHub, "123", "gh-123"},
		{SourceHive, "T-124", "ticket-124"},
		{SourceHive, "124", "ticket-124"},
		{SourceHive, "T-0124", "ticket-124"},
	}
	for _, r := range rows {
		got, err := KeyFor(r.src, r.id)
		if err != nil || got != r.want {
			t.Errorf("KeyFor(%s,%q) = %q, %v; want %q", r.src, r.id, got, err, r.want)
		}
	}
}

func TestK2HashFallback(t *testing.T) {
	ids := []string{strings.Repeat("a", 120), "has space", "café-1", "x.lock", "a..b", "a.", "A.LOCK"}
	for _, id := range ids {
		sum := sha256.Sum256([]byte("backlog:" + id))
		want := "h-" + hex.EncodeToString(sum[:])[:20]
		got, err := KeyFor(SourceBacklog, id)
		if err != nil || got != want || !ValidKey(got) || len(got) != 22 {
			t.Errorf("KeyFor(%q) = %q, %v; want %q", id, got, err, want)
		}
	}
}

func TestK3KeyLimits(t *testing.T) {
	ok := []string{strings.Repeat("a", 100), "a.locks", "a-b_c.d", "0"}
	bad := []string{strings.Repeat("a", 101), "", "A", "a/b", "a..b", "a.", "a.lock", "a b", "é"}
	for _, k := range ok {
		if !ValidKey(k) {
			t.Errorf("ValidKey(%q) = false", k)
		}
	}
	for _, k := range bad {
		if ValidKey(k) {
			t.Errorf("ValidKey(%q) = true", k)
		}
	}
}

func TestK4NoFallbackSources(t *testing.T) {
	rows := []struct{ src, id string }{
		{SourceGitHub, "abc"}, {SourceGitHub, "0"}, {SourceGitHub, "#"}, {SourceGitHub, "1234567890"},
		{SourceGitHub, "#12a"}, {SourceGitHub, "012"},
		{SourceHive, "T-0"}, {SourceHive, "T-1234567"}, {SourceHive, "t-1"},
		{"jira", "X-1"},
	}
	for _, r := range rows {
		k, err := KeyFor(r.src, r.id)
		if !errors.Is(err, ErrInvalidKey) || k != "" {
			t.Errorf("KeyFor(%s,%q) = %q, %v; want ErrInvalidKey", r.src, r.id, k, err)
		}
	}
}

func TestK5ParseTyped(t *testing.T) {
	rows := []struct {
		in   string
		want Task
	}{
		{"BACK-260", Task{SourceBacklog, "BACK-260", "bl-back-260"}},
		{"#123", Task{SourceGitHub, "#123", "gh-123"}},
		{"gh-123", Task{SourceGitHub, "", "gh-123"}},
		{"T-124", Task{SourceHive, "T-124", "ticket-124"}},
		{"ticket-124", Task{SourceHive, "", "ticket-124"}},
		{"bl-back-260", Task{SourceBacklog, "", "bl-back-260"}},
		{"task-4.1", Task{SourceBacklog, "task-4.1", "bl-task-4.1"}},
	}
	for _, r := range rows {
		got, err := ParseTyped(r.in)
		if err != nil || got != r.want {
			t.Errorf("ParseTyped(%q) = %+v, %v; want %+v", r.in, got, err, r.want)
		}
	}
	h, err := ParseTyped("h-0123456789abcdef0123")
	if err != nil || h.Key != "h-0123456789abcdef0123" || h.ID != "" {
		t.Errorf("h- key: %+v, %v", h, err)
	}
	if _, err := ParseTyped("123"); !errors.Is(err, ErrInvalidKey) || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("123: %v", err)
	}
	for _, in := range []string{"T-0", "T-1234567", ""} {
		if _, err := ParseTyped(in); err == nil && in != "" {
			t.Errorf("ParseTyped(%q) accepted", in)
		}
	}
}

func TestK6Refs(t *testing.T) {
	if r, err := RefName("bl-back-260"); err != nil || r != "refs/throcken/claims/bl-back-260" {
		t.Errorf("RefName = %q, %v", r, err)
	}
	if _, err := RefName("ticket-124"); err == nil {
		t.Error("RefName accepted a hive key")
	}
	if _, err := RefName("BL-A"); !errors.Is(err, ErrInvalidKey) {
		t.Error("RefName accepted an invalid key")
	}
	for _, ref := range []string{"refs/throcken/claims/bl-a/b", "refs/throcken/claims/ticket-124",
		"refs/throcken/claims/BL-A", "refs/heads/gh-9", "refs/throcken/claims/"} {
		if k, ok := KeyFromRef(ref); ok {
			t.Errorf("KeyFromRef(%q) = %q, true", ref, k)
		}
	}
	if k, ok := KeyFromRef("refs/throcken/claims/gh-9"); !ok || k != "gh-9" {
		t.Errorf("KeyFromRef gh-9 = %q, %v", k, ok)
	}
	if !IsHiveKey("ticket-"+strconv.Itoa(124)) || IsHiveKey("ticket-0124") || IsHiveKey("ticket-1234567") {
		t.Error("IsHiveKey")
	}
}

// I1: the package imports only the standard library (minus process, network
// and syscall packages) and internal/comb.
func TestI1ImportAllowList(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no files", err)
	}
	banned := map[string]bool{"os/exec": true, "net": true, "net/http": true, "net/url": true, "syscall": true}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		if _, err := os.Stat(f); err != nil {
			t.Fatal(err)
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range af.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			first, _, _ := strings.Cut(p, "/")
			std := !strings.Contains(first, ".")
			if banned[p] || (!std && p != "github.com/throcken-sh/throcken/internal/comb") {
				t.Errorf("%s imports %s", f, p)
			}
		}
	}
}
