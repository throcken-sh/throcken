// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func hookCLI(t *testing.T, root string, args ...string) (int, string, string) {
	t.Helper()
	var out, errs strings.Builder
	code := runMain(append([]string{"hook"}, args...), strings.NewReader(""), &out, &errs, func(key string) string {
		if key == "XDG_STATE_HOME" {
			return root
		}
		return ""
	})
	return code, out.String(), errs.String()
}

func auditRoot(t *testing.T, log string) string {
	t.Helper()
	root := t.TempDir()
	if log != "" {
		hookFile(t, filepath.Join(root, "throcken/bypass.jsonl"), log)
	}
	return root
}

const auditSample = `{"ts":1700000000,"action":"block","rule":"raw-worker-start"}
{"ts":1700003600,"action":"override","rule":"bypassPermissions"}
{"ts":1700007200,"action":"block","rule":"update-branch"}
{"ts":1700010800,"action":"block","rule":"raw-worker-start"}
`

func TestHookAuditMissingLog(t *testing.T) {
	root := auditRoot(t, "")
	code, out, errs := hookCLI(t, root, "audit", "--repo", root)
	if code != 0 || errs != "" || !strings.Contains(out, "blocks: 0\noverrides: 0\n") || !strings.Contains(out, "no events") {
		t.Fatalf("%d %q %q", code, out, errs)
	}
	code, out, _ = hookCLI(t, root, "audit", "--repo", root, "--json")
	var doc struct {
		Events []any
		Blocks int
	}
	if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || doc.Events == nil || len(doc.Events) != 0 {
		t.Fatalf("%d %q", code, out)
	}
}

func TestHookAuditEmptyLog(t *testing.T) {
	root := auditRoot(t, "\n\n")
	code, out, _ := hookCLI(t, root, "audit", "--repo", root)
	if code != 0 || !strings.Contains(out, "no events") || strings.Contains(out, "malformed") {
		t.Fatalf("%d %q", code, out)
	}
}

func TestHookAuditReport(t *testing.T) {
	root := auditRoot(t, auditSample)
	code, out, _ := hookCLI(t, root, "audit", "--repo", root)
	if code != 0 || !strings.Contains(out, "blocks: 3\noverrides: 1\n") || !strings.Contains(out, "  2  raw-worker-start\n") {
		t.Fatalf("%d %q", code, out)
	}
	newest := strings.Index(out, "2023-11-15T01:13:20Z")
	oldest := strings.Index(out, "2023-11-14T22:13:20Z")
	if newest < 0 || oldest < 0 || newest > oldest {
		t.Fatalf("not newest first: %q", out)
	}
}

func TestHookAuditMalformedLine(t *testing.T) {
	root := auditRoot(t, "garbage{\n"+auditSample+"{\"ts\":\n")
	code, out, errs := hookCLI(t, root, "audit", "--repo", root)
	if code != 0 || errs != "" || !strings.Contains(out, "skipped 2 malformed lines") || !strings.Contains(out, "blocks: 3\n") {
		t.Fatalf("%d %q %q", code, out, errs)
	}
	_, out, _ = hookCLI(t, root, "audit", "--repo", root, "--json")
	var doc struct{ Malformed int }
	if json.Unmarshal([]byte(out), &doc) != nil || doc.Malformed != 2 {
		t.Fatal(out)
	}
}

func TestHookAuditFilters(t *testing.T) {
	root := auditRoot(t, auditSample)
	count := func(args ...string) (int, int) {
		code, out, errs := hookCLI(t, root, append([]string{"audit", "--repo", root, "--json"}, args...)...)
		if code != 0 {
			t.Fatalf("%v: %d %s", args, code, errs)
		}
		var doc struct{ Events []struct{ Rule string } }
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(err)
		}
		return code, len(doc.Events)
	}
	for _, c := range []struct {
		args []string
		want int
	}{
		{[]string{"--rule", "raw-worker-start"}, 2},
		{[]string{"--action", "override"}, 1},
		{[]string{"--since", "2023-11-15T00:00:00Z"}, 2},
		{[]string{"--until", "2023-11-15T00:00:00Z"}, 2},
		{[]string{"--since", "2023-11-14", "--until", "2023-11-16"}, 4},
		{[]string{"--since", "2023-11-16"}, 0},
		{[]string{"--limit", "1"}, 1},
		{[]string{"--rule", "none"}, 0},
	} {
		if _, n := count(c.args...); n != c.want {
			t.Fatalf("%v: got %d want %d", c.args, n, c.want)
		}
	}
}

func TestHookAuditRelativeTime(t *testing.T) {
	old := hookNow
	defer func() { hookNow = old }()
	hookNow = func() time.Time { return time.Unix(1700010800+60, 0) }
	root := auditRoot(t, auditSample)
	_, out, _ := hookCLI(t, root, "audit", "--repo", root, "--json", "--since", "2h")
	var doc struct{ Events []struct{ Rule string } }
	if json.Unmarshal([]byte(out), &doc) != nil || len(doc.Events) != 2 {
		t.Fatal(out)
	}
	_, out, _ = hookCLI(t, root, "audit", "--repo", root, "--json", "--since", "1d")
	if json.Unmarshal([]byte(out), &doc) != nil || len(doc.Events) != 4 {
		t.Fatal(out)
	}
}

func TestHookAuditUsageErrors(t *testing.T) {
	root := auditRoot(t, "")
	for _, args := range [][]string{{"--since", "yesterday"}, {"--until", "x"}, {"--action", "allow"}, {"--limit", "-1"}, {"extra"}, {"--bogus"}} {
		code, _, _ := hookCLI(t, root, append([]string{"audit", "--repo", root}, args...)...)
		if code != exitUsage {
			t.Fatalf("%v: exit %d", args, code)
		}
	}
	code, _, errs := hookCLI(t, root, "audit", "--repo", filepath.Join(root, "missing"))
	if code == 0 || errs == "" {
		t.Fatal("missing repo accepted")
	}
}

func TestHookAuditConfiguredLog(t *testing.T) {
	root := t.TempDir()
	hookFile(t, filepath.Join(root, ".throcken/control/config.yaml"), "hook:\n  log: local/events.jsonl\n")
	hookFile(t, filepath.Join(root, "local/events.jsonl"), auditSample)
	_, out, _ := hookCLI(t, root, "audit", "--repo", root)
	if !strings.Contains(out, "blocks: 3\n") {
		t.Fatal(out)
	}
}

func TestHookAuditReadsPretooluseLog(t *testing.T) {
	root := t.TempDir()
	hookRequest(t, root, `{"permission_mode":"bypassPermissions","tool_name":"Bash","tool_input":{"command":"start-worker x"}}`)
	_, out, _ := hookCLI(t, root, "audit", "--repo", root)
	if !strings.Contains(out, "blocks: 1\noverrides: 1\n") || !strings.Contains(out, "raw-worker-start") {
		t.Fatal(out)
	}
}

func TestHookOversizedOverride(t *testing.T) {
	root := t.TempDir()
	pad := strings.Repeat("x", maxHookInput)
	for name, req := range map[string]string{
		"first":  `{"permission_mode":"bypassPermissions","tool_name":"Bash","tool_input":{"command":"` + pad + `"}}`,
		"last":   `{"tool_name":"Bash","tool_input":{"command":"` + pad + `"},"permission_mode":"bypassPermissions"}`,
		"nested": `{"tool_input":{"permission_mode":"default"},"tool_name":"Bash","extra":"` + pad + `","permission_mode":"bypassPermissions"}`,
	} {
		if got := hookRequest(t, root, req); !strings.HasPrefix(got, "[input-too-large]") {
			t.Fatalf("%s: %q", name, got)
		}
	}
	b, err := os.ReadFile(filepath.Join(root, "throcken/bypass.jsonl"))
	if err != nil || strings.Count(string(b), `"override"`) != 3 || strings.Count(string(b), `"input-too-large"`) != 3 {
		t.Fatalf("%s %v", b, err)
	}
	// Not in bypass mode, or a mode that cannot be read: block only.
	root = t.TempDir()
	for _, req := range []string{
		`{"permission_mode":"default","tool_name":"Bash","tool_input":{"command":"` + pad + `"}}`,
		`{"tool_input":{"permission_mode":"bypassPermissions","command":"` + pad + `"}}`,
		`{"permission_mode":"bypassPermissions","tool_name":"` + pad,
		strings.Repeat(" ", maxHookInput+1),
	} {
		if got := hookRequest(t, root, req); !strings.HasPrefix(got, "[input-too-large]") {
			t.Fatalf("%q", got[:20])
		}
	}
	b, _ = os.ReadFile(filepath.Join(root, "throcken/bypass.jsonl"))
	// Only the truncated request names the mode before it breaks off.
	if strings.Count(string(b), `"override"`) != 1 || strings.Count(string(b), `"input-too-large"`) != 4 {
		t.Fatalf("%s", b)
	}
}

func TestHookAuditEpochBounds(t *testing.T) {
	root := auditRoot(t, auditSample)
	count := func(args ...string) int {
		code, out, errs := hookCLI(t, root, append([]string{"audit", "--repo", root, "--json"}, args...)...)
		var doc struct {
			Events            []any
			Blocks, Overrides int
		}
		if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || doc.Blocks+doc.Overrides != len(doc.Events) {
			t.Fatalf("%v: %d %q %q", args, code, out, errs)
		}
		return len(doc.Events)
	}
	for _, until := range []string{"1970-01-01", "1970-01-01T00:00:00Z", "0", "-100"} {
		if n := count("--until", until); n != 0 {
			t.Fatalf("--until %s returned %d events", until, n)
		}
	}
	if n := count("--since", "0"); n != 4 {
		t.Fatalf("--since 0: %d", n)
	}
	if n := count("--since", "1700007200"); n != 2 {
		t.Fatalf("--since epoch: %d", n)
	}
	if n := count("--until", "1700007200"); n != 2 {
		t.Fatalf("--until epoch: %d", n)
	}
}
