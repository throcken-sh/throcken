// SPDX-License-Identifier: Apache-2.0

package main

import (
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
	var pre []json.RawMessage
	if raw, ok := hooks["PreToolUse"]; ok {
		if err := json.Unmarshal(raw, &pre); err != nil {
			return false, fmt.Errorf("%s: hooks.PreToolUse is not a list, left unchanged", path)
		}
	}
	for _, raw := range pre {
		var entry struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		}
		if json.Unmarshal(raw, &entry) != nil {
			continue
		}
		for _, h := range entry.Hooks {
			if h.Command == command {
				return false, nil
			}
		}
	}
	pre = append(pre, mustJSON(hookEntry(command)))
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

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
