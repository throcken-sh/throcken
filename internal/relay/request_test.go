// SPDX-License-Identifier: Apache-2.0

package relay

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// A1: grammar.
func TestParseCommands(t *testing.T) {
	cases := map[string]struct {
		body string
		want Request
	}{
		"claim full": {
			"/throcken claim T-123 --dirs internal/pricing --branch alice/shop:t-123",
			Request{Command: CommandClaim, Task: "T-123", Dirs: []string{"internal/pricing"}, Branches: []string{"alice/shop:t-123"}, Gate: GateFull},
		},
		"claim all options": {
			"/throcken claim 7 --dirs b/x,a/y --branch alice/shop:one --branch alice/shop:two --ttl 90m --gate light",
			Request{Command: CommandClaim, Task: "T-007", Dirs: []string{"a/y", "b/x"}, Branches: []string{"alice/shop:one", "alice/shop:two"}, TTLMinutes: 90, Gate: GateLight},
		},
		"claim no branch parses": {
			"/throcken claim T-1 --dirs a",
			Request{Command: CommandClaim, Task: "T-001", Dirs: []string{"a"}, Gate: GateFull},
		},
		"release": {"/throcken release T-123", Request{Command: CommandRelease, Task: "T-123"}},
		"approve": {"/throcken approve-claim 3f9a01c2b7de", Request{Command: CommandApprove, Digest: "3f9a01c2b7de"}},
		"leading text lines": {
			"Hello,\nplease:\n  /throcken release T-5  \nthanks",
			Request{Command: CommandRelease, Task: "T-005"},
		},
		"crlf":         {"/throcken release T-5\r\n", Request{Command: CommandRelease, Task: "T-005"}},
		"first wins":   {"/throcken release T-1\n/throcken release T-2", Request{Command: CommandRelease, Task: "T-001"}},
		"extra spaces": {"/throcken   release    T-9", Request{Command: CommandRelease, Task: "T-009"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := Parse(tc.body, 0)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseRefusals(t *testing.T) {
	cases := map[string]string{
		"owner":            "/throcken claim T-1 --dirs a --owner bob",
		"base":             "/throcken claim T-1 --dirs a --base main",
		"repo":             "/throcken claim T-1 --dirs a --repo x/y",
		"json":             "/throcken claim T-1 --dirs a --json",
		"unknown flag":     "/throcken claim T-1 --dirs a --force",
		"short flag":       "/throcken claim T-1 --dirs a -f",
		"equals form":      "/throcken claim T-1 --dirs=a",
		"double quote":     `/throcken claim T-1 --dirs "a b"`,
		"single quote":     "/throcken claim T-1 --dirs 'a'",
		"backslash":        `/throcken claim T-1 --dirs a\b`,
		"tab":              "/throcken claim\tT-1 --dirs a",
		"non ASCII":        "/throcken claim T-1 --dirs café",
		"invalid UTF-8":    "/throcken release T-1\n\xff",
		"NUL":              "/throcken release T-1\x00",
		"over long":        "/throcken release T-1\n" + strings.Repeat("x", MaxBodyBytes),
		"no dirs":          "/throcken claim T-1 --branch a/b:c",
		"no task":          "/throcken claim --dirs a",
		"two tasks":        "/throcken claim T-1 T-2 --dirs a",
		"bad task":         "/throcken claim T-x --dirs a",
		"task zero":        "/throcken release T-0",
		"flag no value":    "/throcken claim T-1 --dirs",
		"flag eats flag":   "/throcken claim T-1 --dirs --branch a/b:c",
		"dirs twice":       "/throcken claim T-1 --dirs a --dirs b",
		"ttl twice":        "/throcken claim T-1 --dirs a --ttl 5m --ttl 6m",
		"gate twice":       "/throcken claim T-1 --dirs a --gate full --gate light",
		"ttl no unit":      "/throcken claim T-1 --dirs a --ttl 90",
		"ttl zero":         "/throcken claim T-1 --dirs a --ttl 0m",
		"ttl hours":        "/throcken claim T-1 --dirs a --ttl 2h",
		"ttl negative":     "/throcken claim T-1 --dirs a --ttl -5m",
		"gate bad":         "/throcken claim T-1 --dirs a --gate none",
		"root dir":         "/throcken claim T-1 --dirs .",
		"empty dir entry":  "/throcken claim T-1 --dirs a,,b",
		"glob dir":         "/throcken claim T-1 --dirs a/*",
		"too many dirs":    "/throcken claim T-1 --dirs a,b,c,d,e,f",
		"branch bad":       "/throcken claim T-1 --dirs a --branch a/b:c..d",
		"branch dup":       "/throcken claim T-1 --dirs a --branch a/b:c --branch a/b:c",
		"five branches":    "/throcken claim T-1 --dirs a --branch a/b:1 --branch a/b:2 --branch a/b:3 --branch a/b:4 --branch a/b:5",
		"release extra":    "/throcken release T-1 T-2",
		"release flag":     "/throcken release --all",
		"release none":     "/throcken release",
		"approve bad":      "/throcken approve-claim 3F9A01C2B7DE",
		"approve short":    "/throcken approve-claim 3f9a",
		"approve extra":    "/throcken approve-claim 3f9a01c2b7de x",
		"unknown command":  "/throcken help",
		"dirs root tier 3": "/throcken claim T-1 --dirs ./",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(body, 0)
			var r *Refusal
			if !errors.As(err, &r) || r.Reason == "" {
				t.Fatalf("err = %v; want a Refusal with a reason", err)
			}
		})
	}
}

func TestParseNoRequest(t *testing.T) {
	for name, body := range map[string]string{
		"empty":            "",
		"plain":            "thanks for the fix",
		"gate approve":     "throcken-approve 0123456789abcdef0123456789abcdef01234567",
		"slash approve":    "/throcken-approve 0123456789abcdef0123456789abcdef01234567",
		"no space":         "/throcken",
		"not at line head": "please run /throcken claim T-1 --dirs a",
		"upper case":       "/Throcken claim T-1 --dirs a",
		"bare":             "/throcken  ",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(body, 0); !errors.Is(err, ErrNoRequest) {
				t.Errorf("err = %v; want ErrNoRequest", err)
			}
		})
	}
}

// A2: attacker text is data or refused, never executed. The parser has no
// shell in its path; the table asserts what comes out.
func TestParseInjection(t *testing.T) {
	refused := map[string]string{
		"command substitution": "/throcken claim T-1 --dirs $(id) --branch a/b:c",
		"backticks":            "/throcken claim T-1 --dirs `id`",
		"semicolon dir":        "/throcken claim T-1 --dirs a;id",
		"and and":              "/throcken claim T-1 --dirs a&&id",
		"pipe":                 "/throcken claim T-1 --dirs a|id",
		"redirect":             "/throcken claim T-1 --dirs a>b",
		"actions expression":   "/throcken claim T-1 --dirs ${{secrets.TOKEN}}",
		"expression task":      "/throcken release ${{github.token}}",
		"rtl override":         "/throcken claim T-1 --dirs a‮b",
		"nul in line":          "/throcken claim T-1 --dirs a\x00b",
		"task substitution":    "/throcken release $(id)",
		"digest substitution":  "/throcken approve-claim $(id)",
		"newline in token":     "/throcken claim T-1 --dirs a\\nb",
	}
	for name, body := range refused {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(body, 0)
			var r *Refusal
			if !errors.As(err, &r) {
				t.Fatalf("err = %v; want a Refusal", err)
			}
			for _, bad := range []string{"$(", "`", "${{", "‮", "\x00"} {
				if strings.Contains(r.Reason, bad) {
					t.Errorf("reason echoes request text: %q", r.Reason)
				}
			}
		})
	}
	// Branch names may hold shell characters git allows; they come out as data
	// and policy refuses them unless they sit under the commenter's fork.
	for _, b := range []string{"a/b:$(id)", "a/b:${{github.token}}", "a/b:x;y"} {
		got, err := Parse("/throcken claim T-1 --dirs a --branch "+b, 0)
		if err != nil || len(got.Branches) != 1 || got.Branches[0] != b {
			t.Errorf("branch %q: %+v, %v", b, got, err)
		}
	}
	// A second line is never a second command; only the first matching line
	// is read, and text before it is ignored.
	got, err := Parse("/throcken release T-1\n/throcken claim T-2 --dirs .throcken", 0)
	if err != nil || got.Command != CommandRelease || got.Task != "T-001" {
		t.Errorf("multi line: %+v, %v", got, err)
	}
	got, err = Parse("$(id)\n; rm -rf /\n/throcken release T-3", 0)
	if err != nil || got.Task != "T-003" {
		t.Errorf("text before: %+v, %v", got, err)
	}
	// A body that carries the command after a literal backslash n stays one line.
	if _, err := Parse(`x\n/throcken release T-1`, 0); !errors.Is(err, ErrNoRequest) {
		t.Errorf("escaped newline: %v", err)
	}
}

// Refusal reasons are fixed text: they never carry the value that caused them.
func TestRefusalsDoNotEchoValues(t *testing.T) {
	for _, body := range []string{
		"/throcken claim SECRETVALUE --dirs a",
		"/throcken claim T-1 --dirs SECRET*VALUE",
		"/throcken claim T-1 --dirs a --branch SECRETVALUE:x",
		"/throcken claim T-1 --dirs a --ttl SECRETVALUE",
		"/throcken claim T-1 --dirs a --gate SECRETVALUE",
		"/throcken approve-claim SECRETVALUE",
		"/throcken SECRETVALUE",
		"/throcken claim T-1 --dirs a --SECRETVALUE",
	} {
		_, err := Parse(body, 0)
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%q: err = %v", body, err)
		}
	}
}

func TestParseMaxDirs(t *testing.T) {
	if _, err := Parse("/throcken claim T-1 --dirs a,b", 1); err == nil {
		t.Error("two dirs with limit 1: no error")
	}
	if _, err := Parse("/throcken claim T-1 --dirs a,b", 2); err != nil {
		t.Errorf("two dirs with limit 2: %v", err)
	}
}
