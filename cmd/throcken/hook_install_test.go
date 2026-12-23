// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fakeExecutable(t *testing.T, path string) {
	t.Helper()
	old := hookExecutable
	hookExecutable = func() (string, error) { return path, nil }
	t.Cleanup(func() { hookExecutable = old })
}

func settingsHooks(t *testing.T, data []byte) (map[string]json.RawMessage, []struct {
	Matcher string
	Hooks   []struct{ Type, Command string }
}) {
	t.Helper()
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	var hooks struct {
		PreToolUse []struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal(doc["hooks"], &hooks); err != nil {
		t.Fatal(err)
	}
	return doc, hooks.PreToolUse
}

func TestHookInstallPrintsSnippet(t *testing.T) {
	fakeExecutable(t, "/opt/throcken/bin/throcken")
	dir := t.TempDir()
	code, out, errs := hookCLI(t, dir, "install", "--settings", filepath.Join(dir, "s.json"))
	if code != 0 || errs != "" {
		t.Fatalf("%d %s", code, errs)
	}
	if _, err := os.Stat(filepath.Join(dir, "s.json")); err == nil {
		t.Fatal("printing wrote the file")
	}
	start := strings.Index(out, "{")
	_, entries := settingsHooks(t, []byte(out[start:]))
	if len(entries) != 1 || entries[0].Matcher != "*" || len(entries[0].Hooks) != 1 ||
		entries[0].Hooks[0].Type != "command" || entries[0].Hooks[0].Command != "/opt/throcken/bin/throcken hook pretooluse" {
		t.Fatal(out)
	}
	if !strings.Contains(out, filepath.Join(dir, "s.json")) || !strings.Contains(out, "--write") {
		t.Fatal(out)
	}
}

func TestHookInstallQuotesPath(t *testing.T) {
	fakeExecutable(t, "/opt/o'brien/my tools/throcken")
	dir := t.TempDir()
	code, out, _ := hookCLI(t, dir, "install", "--settings", filepath.Join(dir, "s.json"))
	if code != 0 {
		t.Fatal(out)
	}
	_, entries := settingsHooks(t, []byte(out[strings.Index(out, "{"):]))
	if got := entries[0].Hooks[0].Command; got != `'/opt/o'\''brien/my tools/throcken' hook pretooluse` {
		t.Fatal(got)
	}
}

func TestHookInstallDefaultPathIsRepoSettings(t *testing.T) {
	fakeExecutable(t, "/bin/throcken")
	repo := t.TempDir()
	if err := exec.Command("git", "-C", repo, "init", "-q").Run(); err != nil {
		t.Skip("git unavailable")
	}
	real, _ := filepath.EvalSymlinks(repo)
	_, out, _ := hookCLI(t, repo, "install", "--repo", repo)
	if !strings.Contains(out, filepath.Join(real, ".claude", "settings.json")) {
		t.Fatal(out)
	}
}

func TestHookInstallWriteCreatesAndIsIdempotent(t *testing.T) {
	fakeExecutable(t, "/bin/throcken")
	dir := t.TempDir()
	file := filepath.Join(dir, ".claude", "settings.json")
	for i, want := range []string{"wrote", "already has"} {
		code, out, errs := hookCLI(t, dir, "install", "--settings", file, "--write")
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("run %d: %d %q %q", i, code, out, errs)
		}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, entries := settingsHooks(t, data); len(entries) != 1 {
		t.Fatalf("%d entries: %s", len(entries), data)
	}
}

func TestHookInstallWriteKeepsExistingSettings(t *testing.T) {
	fakeExecutable(t, "/bin/throcken")
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	hookFile(t, file, `{"model":"x","permissions":{"allow":["Read"]},"hooks":{"PostToolUse":[{"matcher":"*","hooks":[]}],"PreToolUse":[{"matcher":"Edit","hooks":[{"type":"command","command":"other"}]}]}}`)
	if err := os.Chmod(file, 0600); err != nil {
		t.Fatal(err)
	}
	code, _, errs := hookCLI(t, dir, "install", "--settings", file, "--write")
	if code != 0 {
		t.Fatal(errs)
	}
	data, _ := os.ReadFile(file)
	doc, entries := settingsHooks(t, data)
	if len(entries) != 2 || entries[0].Hooks[0].Command != "other" || entries[1].Hooks[0].Command != "/bin/throcken hook pretooluse" {
		t.Fatalf("%s", data)
	}
	if string(doc["model"]) != `"x"` || !strings.Contains(string(doc["permissions"]), "Read") || !strings.Contains(string(doc["hooks"]), "PostToolUse") {
		t.Fatalf("lost settings: %s", data)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", info.Mode())
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".settings-*")); len(m) != 0 {
		t.Fatalf("temp file left: %v", m)
	}
}

func TestHookInstallWriteRefusesBadSettings(t *testing.T) {
	fakeExecutable(t, "/bin/throcken")
	for _, content := range []string{"{", "[]", "null", `{"hooks":[]}`, `{"hooks":{"PreToolUse":{}}}`, `{"hooks":null}`, `{"hooks":{"PreToolUse":null}}`, `{"hooks":{"PreToolUse":[42]}}`, `{"hooks":{"PreToolUse":[null]}}`, `{"hooks":{"PreToolUse":[{"matcher":1}]}}`, `{"hooks":{"PreToolUse":[{"hooks":null}]}}`, `{"hooks":{"PreToolUse":[{"hooks":[1]}]}}`} {
		dir := t.TempDir()
		file := filepath.Join(dir, "settings.json")
		hookFile(t, file, content)
		code, _, errs := hookCLI(t, dir, "install", "--settings", file, "--write")
		data, _ := os.ReadFile(file)
		if code == 0 || errs == "" || string(data) != content {
			t.Fatalf("%q: exit %d, file %q", content, code, data)
		}
	}
}

func TestHookInstallUsage(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"extra"}, {"--bogus"}} {
		if code, _, _ := hookCLI(t, dir, append([]string{"install"}, args...)...); code != exitUsage {
			t.Fatalf("%v: %d", args, code)
		}
	}
}

func TestHookInstallScopedMatcher(t *testing.T) {
	fakeExecutable(t, "/bin/throcken")
	const ours = `{"type":"command","command":"/bin/throcken hook pretooluse"}`
	const other = `{"type":"command","command":"other-hook"}`
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	hookFile(t, file, `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[`+ours+`,`+other+`],"note":"keep"},{"matcher":"Edit","hooks":[`+ours+`]},{"matcher":"Read","hooks":[`+other+`]}]}}`)
	for i, want := range []string{"wrote", "already has"} {
		code, out, errs := hookCLI(t, dir, "install", "--settings", file, "--write")
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("run %d: %d %q %q", i, code, out, errs)
		}
	}
	data, _ := os.ReadFile(file)
	_, entries := settingsHooks(t, data)
	var full, others int
	for _, e := range entries {
		for _, h := range e.Hooks {
			switch {
			case h.Command == "/bin/throcken hook pretooluse" && e.Matcher == "*":
				full++
			case h.Command == "/bin/throcken hook pretooluse":
				t.Fatalf("scoped entry kept: %s", data)
			case h.Command == "other-hook":
				others++
			}
		}
	}
	if full != 1 || others != 2 || len(entries) != 3 || !strings.Contains(string(data), `"note": "keep"`) {
		t.Fatalf("%d full, %d others, %d entries: %s", full, others, len(entries), data)
	}
	// An entry with no matcher already covers every tool.
	hookFile(t, file, `{"hooks":{"PreToolUse":[{"hooks":[`+ours+`]}]}}`)
	if code, out, _ := hookCLI(t, dir, "install", "--settings", file, "--write"); code != 0 || !strings.Contains(out, "already has") {
		t.Fatal(out)
	}
}

func TestHookInstallMalformedShapes(t *testing.T) {
	fakeExecutable(t, "/bin/throcken")
	const good = `{"matcher":"Edit","hooks":[{"type":"command","command":"other"}]}`
	wrapList := func(list string) string { return `{"model":"x","hooks":{"PreToolUse":` + list + `}}` }
	wrapEntry := func(entry string) string { return wrapList(`[` + entry + `]`) }
	wrapHook := func(hook string) string { return wrapEntry(`{"matcher":"Bash","hooks":[` + hook + `]}`) }
	var cases []string
	// The list itself.
	for _, v := range []string{`null`, `1`, `"x"`, `{}`, `true`} {
		cases = append(cases, wrapList(v))
	}
	// Each entry.
	for _, v := range []string{`null`, `42`, `"s"`, `[]`, `true`, `[null]`} {
		cases = append(cases, wrapEntry(v), wrapList(`[`+good+`,`+v+`]`), wrapList(`[`+v+`,`+good+`]`))
	}
	// The matcher.
	for _, v := range []string{`null`, `1`, `[]`, `{}`, `true`} {
		cases = append(cases, wrapEntry(`{"matcher":`+v+`,"hooks":[{"type":"command","command":"other"}]}`))
	}
	// The hooks field of an entry.
	cases = append(cases, wrapEntry(`{"matcher":"Bash"}`))
	for _, v := range []string{`null`, `1`, `"x"`, `{}`, `true`} {
		cases = append(cases, wrapEntry(`{"matcher":"Bash","hooks":`+v+`}`), wrapEntry(`{"hooks":`+v+`}`))
	}
	// Each hook item, alone and next to a valid one.
	for _, v := range []string{
		`null`, `1`, `"s"`, `[]`, `true`, `{}`,
		`{"type":null,"command":"c"}`, `{"type":1,"command":"c"}`, `{"command":"c"}`,
		`{"type":"command"}`, `{"type":"command","command":null}`, `{"type":"command","command":1}`,
		`{"type":"prompt"}`, `{"type":"prompt","prompt":null}`, `{"type":"prompt","command":"c"}`,
		`{"type":"agent"}`, `{"type":"http"}`, `{"type":"http","url":5}`,
		`{"type":"unknown","command":"c"}`, `{"type":"Command","command":"c"}`,
	} {
		cases = append(cases, wrapHook(v), wrapHook(`{"type":"command","command":"other"},`+v))
	}
	for _, content := range cases {
		dir := t.TempDir()
		file := filepath.Join(dir, "settings.json")
		hookFile(t, file, content)
		code, out, errs := hookCLI(t, dir, "install", "--settings", file, "--write")
		data, _ := os.ReadFile(file)
		if code == 0 || errs == "" || out != "" || string(data) != content {
			t.Fatalf("%s: exit %d, out %q, err %q, file %q", content, code, out, errs, data)
		}
	}
}

func TestHookInstallNearMissHooks(t *testing.T) {
	fakeExecutable(t, "/bin/throcken")
	const cmd = "/bin/throcken hook pretooluse"
	for name, c := range map[string]struct {
		entry    string
		survives string // a hook that must still be in the file afterwards
	}{
		"prompt type with our command": {`{"matcher":"*","hooks":[{"type":"prompt","prompt":"p","command":"` + cmd + `"}]}`, `"prompt": "p"`},
		"agent type with our command":  {`{"hooks":[{"type":"agent","prompt":"p","command":"` + cmd + `"}]}`, `"prompt": "p"`},
		"scoped prompt with command":   {`{"matcher":"Bash","hooks":[{"type":"prompt","prompt":"p","command":"` + cmd + `"}]}`, `"prompt": "p"`},
		"different command":            {`{"matcher":"*","hooks":[{"type":"command","command":"/bin/throcken hook audit"}]}`, `hook audit`},
		"same binary other args":       {`{"matcher":"*","hooks":[{"type":"command","command":"` + cmd + ` --repo ."}]}`, `--repo .`},
		"scoped with our command":      {`{"matcher":"Bash","hooks":[{"type":"command","command":"` + cmd + `"},{"type":"prompt","prompt":"p"}]}`, `"prompt": "p"`},
	} {
		dir := t.TempDir()
		file := filepath.Join(dir, "settings.json")
		hookFile(t, file, `{"hooks":{"PreToolUse":[`+c.entry+`]}}`)
		for i, want := range []string{"wrote", "already has"} {
			code, out, errs := hookCLI(t, dir, "install", "--settings", file, "--write")
			if code != 0 || !strings.Contains(out, want) {
				t.Fatalf("%s run %d: %d %q %q", name, i, code, out, errs)
			}
		}
		data, _ := os.ReadFile(file)
		_, entries := settingsHooks(t, data)
		full := 0
		for _, e := range entries {
			for _, h := range e.Hooks {
				if h.Type == "command" && h.Command == cmd && (e.Matcher == "*" || e.Matcher == "") {
					full++
				} else if h.Type == "command" && h.Command == cmd {
					t.Fatalf("%s: scoped command hook kept: %s", name, data)
				}
			}
		}
		if full != 1 || !strings.Contains(string(data), c.survives) {
			t.Fatalf("%s: %d full entries: %s", name, full, data)
		}
	}
}
