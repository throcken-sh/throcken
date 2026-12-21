// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var hookExecutable = func() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p, nil
}

func runHookInstall(args []string, out, errs io.Writer) int {
	fs := flag.NewFlagSet("hook install", flag.ContinueOnError)
	fs.SetOutput(errs)
	root := fs.String("repo", "", "repository root")
	settings := fs.String("settings", "", "settings file to merge into, default <repo>/.claude/settings.json")
	write := fs.Bool("write", false, "merge the entry into the settings file")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(errs, hookUsage)
		return exitUsage
	}
	exe, err := hookExecutable()
	if err != nil {
		fmt.Fprintln(errs, err)
		return 1
	}
	path := *settings
	if path == "" {
		dir, err := repoRoot(*root)
		if err != nil {
			fmt.Fprintln(errs, err)
			return 1
		}
		path = filepath.Join(dir, ".claude", "settings.json")
	}
	command := shellQuote(exe) + " hook pretooluse"
	snippet, _ := json.MarshalIndent(hookEntrySettings(command), "", "  ")
	if !*write {
		fmt.Fprintf(out, "Merge this into %s (rerun with --write to do it):\n\n%s\n", path, snippet)
		return 0
	}
	added, err := mergeHookSettings(path, command)
	if err != nil {
		fmt.Fprintln(errs, err)
		return 1
	}
	if added {
		fmt.Fprintf(out, "wrote the PreToolUse hook to %s\n", path)
	} else {
		fmt.Fprintf(out, "%s already has this PreToolUse hook\n", path)
	}
	return 0
}

// The matcher covers every tool because the hook also records permission
// mode overrides, which are not limited to Bash.
func hookEntry(command string) map[string]any {
	return map[string]any{"matcher": "*", "hooks": []any{map[string]any{"type": "command", "command": command}}}
}

func hookEntrySettings(command string) map[string]any {
	return map[string]any{"hooks": map[string]any{"PreToolUse": []any{hookEntry(command)}}}
}

func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._-+:@%") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// mergeHookSettings adds the entry to path, keeping every other setting. It
// reports false when the same command is already registered. A file that is
// not a JSON object, or whose hooks do not have the expected shape, is left
// untouched and returned as an error.
func mergeHookSettings(path, command string) (bool, error) {
	doc := map[string]json.RawMessage{}
	mode := os.FileMode(0644)
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return false, err
	default:
		if info, err := os.Stat(path); err == nil {
			mode = info.Mode().Perm()
		}
		if err := json.Unmarshal(data, &doc); err != nil || doc == nil {
			return false, fmt.Errorf("%s is not a JSON object, left unchanged", path)
		}
	}
	hooks := map[string]json.RawMessage{}
	if raw, ok := doc["hooks"]; ok {
		if err := json.Unmarshal(raw, &hooks); err != nil || hooks == nil {
			return false, fmt.Errorf("%s: hooks is not an object, left unchanged", path)
		}
	}
	var pre []map[string]json.RawMessage
	if raw, ok := hooks["PreToolUse"]; ok {
		var err error
		if pre, err = parsePreToolUse(raw); err != nil {
			return false, fmt.Errorf("%s: %v, left unchanged", path, err)
		}
	}
	// An entry that already runs the command on every tool is a complete install.
	for _, e := range pre {
		if coversAllTools(e) && runsCommand(e, command) {
			return false, nil
		}
	}
	// A scoped entry (for example Bash only) misses overrides on other tools.
	// Take this command out of it, keep every other hook, and add the full entry.
	var kept []map[string]json.RawMessage
	for _, e := range pre {
		if !runsCommand(e, command) {
			kept = append(kept, e)
			continue
		}
		list, _ := strictArray(e["hooks"])
		var rest []json.RawMessage
		for _, h := range list {
			if !isCommandHook(h, command) {
				rest = append(rest, h)
			}
		}
		if len(rest) > 0 {
			e["hooks"] = mustJSON(rest)
			kept = append(kept, e)
		}
	}
	pre = kept
	var entry map[string]json.RawMessage
	_ = json.Unmarshal(mustJSON(hookEntry(command)), &entry)
	pre = append(pre, entry)
	hooks["PreToolUse"] = mustJSON(pre)
	doc["hooks"] = mustJSON(hooks)
	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.json")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(body, '\n')); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	return true, os.Rename(tmp.Name(), path)
}

// hookTypeFields lists the fields each hook type requires. Any other type is
// refused, so an unknown shape is never rewritten around.
var hookTypeFields = map[string]string{"command": "command", "prompt": "prompt", "agent": "prompt", "http": "url"}

func jsonKind(raw json.RawMessage) byte {
	if t := bytes.TrimSpace(raw); len(t) > 0 {
		return t[0]
	}
	return 0
}

// strictString reads a JSON string and nothing else: null, numbers and the
// rest are refused, since Go would otherwise decode null into an empty string.
func strictString(raw json.RawMessage) (string, bool) {
	var s string
	if jsonKind(raw) != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

func strictObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if jsonKind(raw) != '{' || json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, false
	}
	return m, true
}

func strictArray(raw json.RawMessage) ([]json.RawMessage, bool) {
	var l []json.RawMessage
	if jsonKind(raw) != '[' || json.Unmarshal(raw, &l) != nil || l == nil {
		return nil, false
	}
	return l, true
}

// parsePreToolUse checks the whole list against one strict shape before
// anything is written. Each entry is an object with an optional string
// matcher and a hooks array. Each hook is an object with a string type and
// the string field that type requires.
func parsePreToolUse(raw json.RawMessage) ([]map[string]json.RawMessage, error) {
	items, ok := strictArray(raw)
	if !ok {
		return nil, errors.New("hooks.PreToolUse is not a list")
	}
	pre := make([]map[string]json.RawMessage, 0, len(items))
	for i, item := range items {
		e, ok := strictObject(item)
		if !ok {
			return nil, fmt.Errorf("hooks.PreToolUse[%d] is not an object", i)
		}
		if m, has := e["matcher"]; has {
			if _, ok := strictString(m); !ok {
				return nil, fmt.Errorf("hooks.PreToolUse[%d].matcher is not a string", i)
			}
		}
		list, ok := strictArray(e["hooks"])
		if !ok {
			return nil, fmt.Errorf("hooks.PreToolUse[%d].hooks is missing or not a list", i)
		}
		for j, h := range list {
			if err := checkHook(h); err != nil {
				return nil, fmt.Errorf("hooks.PreToolUse[%d].hooks[%d] %v", i, j, err)
			}
		}
		pre = append(pre, e)
	}
	return pre, nil
}

func checkHook(raw json.RawMessage) error {
	h, ok := strictObject(raw)
	if !ok {
		return errors.New("is not an object")
	}
	typ, ok := strictString(h["type"])
	if !ok {
		return errors.New("has no string type")
	}
	field, known := hookTypeFields[typ]
	if !known {
		return fmt.Errorf("has unsupported type %q", typ)
	}
	if _, ok := strictString(h[field]); !ok {
		return fmt.Errorf("of type %s has no string %s", typ, field)
	}
	return nil
}

func coversAllTools(e map[string]json.RawMessage) bool {
	m, _ := strictString(e["matcher"])
	return m == "" || m == "*" || m == ".*"
}

// isCommandHook reports a hook of type exactly command that runs exactly command.
func isCommandHook(raw json.RawMessage, command string) bool {
	h, ok := strictObject(raw)
	if !ok {
		return false
	}
	typ, _ := strictString(h["type"])
	cmd, _ := strictString(h["command"])
	return typ == "command" && cmd == command
}

func runsCommand(e map[string]json.RawMessage, command string) bool {
	list, _ := strictArray(e["hooks"])
	for _, h := range list {
		if isCommandHook(h, command) {
			return true
		}
	}
	return false
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
