// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hookFile(t *testing.T, file, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func hookRequest(t *testing.T, root, input string) string {
	t.Helper()
	var out, errs strings.Builder
	code := runMain([]string{"hook", "pretooluse", "--repo", root}, strings.NewReader(input), &out, &errs, func(key string) string {
		if key == "XDG_STATE_HOME" {
			return root
		}
		return ""
	})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if out.Len() == 0 {
		return ""
	}
	var reply struct{ HookSpecificOutput map[string]string }
	if err := json.Unmarshal([]byte(out.String()), &reply); err != nil {
		t.Fatal(err)
	}
	d := reply.HookSpecificOutput
	if d["hookEventName"] != "PreToolUse" || d["permissionDecision"] != "deny" || d["permissionDecisionReason"] == "" {
		t.Fatal(out.String())
	}
	return d["permissionDecisionReason"]
}

func TestHookReplay(t *testing.T) {
	root := t.TempDir()
	data, err := os.ReadFile("../../internal/hook/testdata/launch-guard.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures struct {
		Cases []struct{ Command, Rule, Verdict string }
	}
	if err := json.Unmarshal(data, &fixtures); err != nil || len(fixtures.Cases) == 0 {
		t.Fatal(err)
	}
	const raw = "Raw worker-start skips the router and the brief template. Use the launch gate: python3 $PROJECT/bin/launch.py --kind K --repo OWNER/REPO --worktree W --host H --item N --task TEXT"
	const apply = "Apply with AWS_PROFILE=allowed-apply on the line, after approval of the plan SHA-256. Never an admin profile."
	const merge = "Merges run as the allowed account, never with the other token."
	messages := map[string]string{"raw-worker-start": raw, "apply-wrong-role": apply, "wrong-account-merge": merge, "update-branch": "Never update a DCO branch through GitHub: it makes an unsigned merge commit. Merge main locally with a sign-off."}
	hookFile(t, filepath.Join(root, ".throcken/control/config.yaml"), "hook:\n  log: local/events.jsonl\nrules:\n  extra: overlay.json\n")
	hookFile(t, filepath.Join(root, "overlay.json"), `{"version":1,"checks":{
 "start":{"impl":"hook:raw-worker-start","message":"`+raw+`"},
 "apply":{"impl":"hook:apply-wrong-role","apply_assign":"AWS_PROFILE=allowed-apply","message":"`+apply+`"},
 "merge":{"impl":"hook:wrong-account-merge","merge_wrapper":"merge-wrapper.sh","message":"`+merge+`"}},
 "rules":[
 {"id":"raw-worker-start","source":"fixture","class":"a","check":"start","summary":"launch gate","status":"enforced"},
 {"id":"apply-wrong-role","source":"fixture","class":"a","check":"apply","summary":"profile","status":"enforced"},
 {"id":"wrong-account-merge","source":"fixture","class":"a","check":"merge","summary":"account","status":"enforced"}]}`)
	var blocked []string
	for _, c := range fixtures.Cases {
		command, _ := json.Marshal(c.Command)
		got := hookRequest(t, root, `{"tool_name":"Bash","tool_input":{"command":`+string(command)+`}}`)
		want := ""
		if c.Verdict == "deny" {
			want = "[" + c.Rule + "] " + messages[c.Rule]
			blocked = append(blocked, c.Rule)
		}
		if got != want {
			t.Fatalf("%q got %q want %q", c.Command, got, want)
		}
	}
	log, err := os.ReadFile(filepath.Join(root, "local/events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	if len(lines) != len(blocked) {
		t.Fatalf("got %d events, want %d", len(lines), len(blocked))
	}
	for i, line := range lines {
		var event struct {
			Action, Rule string
			TS           int64
		}
		if json.Unmarshal([]byte(line), &event) != nil || event.TS <= 0 || event.Action != "block" || event.Rule != blocked[i] {
			t.Fatal(line)
		}
	}
}

func TestHookFailClosed(t *testing.T) {
	root := t.TempDir()
	for _, s := range []string{"", "{", "null", "{}", `{"tool_name":"Bash"}`, `{"tool_name":"Bash","tool_input":{}}`, `{"tool_name":"Bash","tool_input":{"command":1}}`, `{"tool_name":"Bash","tool_input":{"command":""}}`, `{"tool_name":"Read","tool_input":{}}{}`, `{"tool_name":"Read","tool_input":{},"hook_event_name":"PostToolUse"}`} {
		if !strings.HasPrefix(hookRequest(t, root, s), "[hook-error]") {
			t.Fatal(s)
		}
	}
	const request = `{"tool_name":"Bash","tool_input":{"command":"true"}}`
	hookFile(t, filepath.Join(root, ".throcken/control/rules.json"), "{")
	if !strings.HasPrefix(hookRequest(t, root, request), "[hook-error]") {
		t.Fatal("broken registry allowed")
	}
	hookFile(t, filepath.Join(root, ".throcken/control/config.yaml"), "hook: false\n")
	if !strings.HasPrefix(hookRequest(t, root, request), "[hook-error]") {
		t.Fatal("broken config allowed")
	}
}

func TestHookOverride(t *testing.T) {
	root := t.TempDir()
	const allow = `{"permission_mode":"bypassPermissions","tool_name":"Read","tool_input":{"command":"start-worker"}}`
	const deny = `{"permission_mode":"bypassPermissions","tool_name":"Bash","tool_input":{"command":"start-worker private"}}`
	if hookRequest(t, root, allow) != "" || !strings.HasPrefix(hookRequest(t, root, deny), "[raw-worker-start]") {
		t.Fatal("permission mode changed decision")
	}
	b, err := os.ReadFile(filepath.Join(root, "throcken/bypass.jsonl"))
	if err != nil || strings.Count(string(b), `"override"`) != 2 || strings.Count(string(b), `"block"`) != 1 || strings.Contains(string(b), "private") {
		t.Fatalf("%s %v", b, err)
	}
	hookFile(t, filepath.Join(root, ".throcken/control/config.yaml"), "hook:\n  log: .\n")
	if hookRequest(t, root, allow) == "" || !strings.HasPrefix(hookRequest(t, root, deny), "[raw-worker-start]") {
		t.Fatal("log failure allowed override or lost denial")
	}
}

func TestHookProjectPattern(t *testing.T) {
	root := t.TempDir()
	const registry = `{"version":1,"checks":{"push":{"impl":"hook:deny-force-push","match":{"command":"git","subcommand":"push","args_any":["--force","-f"]}}},"rules":[{"id":"safe-push","class":"a","check":"push","status":"enforced","source":"fixture","summary":"Push safely."}]}`
	file := filepath.Join(root, ".throcken/control/rules.json")
	hookFile(t, file, registry)
	const push = `{"tool_name":"Bash","tool_input":{"command":"git push -f"}}`
	if got := hookRequest(t, root, push); got != "[safe-push] Push safely." {
		t.Fatal(got)
	}
	if hookRequest(t, root, strings.Replace(push, "push", "commit", 1)) != "" {
		t.Fatal("wrong subcommand")
	}
	hookFile(t, file, strings.Replace(registry, "enforced", "drafted", 1))
	if hookRequest(t, root, push) != "" {
		t.Fatal("draft enforced")
	}
	hookFile(t, file, strings.Replace(registry, "args_any", "args", 1))
	if !strings.HasPrefix(hookRequest(t, root, push), "[hook-error]") {
		t.Fatal("invalid pattern allowed")
	}
}

func TestHookInputLimit(t *testing.T) {
	root := t.TempDir()
	const request = `{"tool_name":"Bash","tool_input":{"command":"true"}}`
	atLimit := request + strings.Repeat(" ", maxHookInput-len(request))
	if got := hookRequest(t, root, atLimit); got != "" {
		t.Fatalf("at limit: %s", got)
	}
	if got := hookRequest(t, root, atLimit+" "); got != "[input-too-large] PreToolUse request exceeds the 1 MiB input limit." {
		t.Fatalf("over limit: %q", got)
	}
	b, err := os.ReadFile(filepath.Join(root, "throcken/bypass.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var event struct{ Action, Rule string }
	if json.Unmarshal(b, &event) != nil || event.Action != "block" || event.Rule != "input-too-large" {
		t.Fatal(string(b))
	}
}
