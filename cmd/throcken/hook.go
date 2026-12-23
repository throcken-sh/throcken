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
	"unicode/utf8"

	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/hook"
	"github.com/throcken-sh/throcken/internal/layout"
	"github.com/throcken-sh/throcken/internal/rules"
)

const maxHookInput = 1 << 20 // 1 MiB

const hookUsage = `Usage: throcken hook pretooluse [--repo <dir>]
       throcken hook audit [--repo <dir>] [--action block|override] [--rule <id>] [--since <time>] [--until <time>] [--limit <n>] [--json]
       throcken hook install [--repo <dir>] [--settings <file>] [--write]`

func runHook(args []string, in io.Reader, out, errs io.Writer, getenv func(string) string) int {
	if len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, hookUsage)
		return 0
	}
	if len(args) > 0 && args[0] == "audit" {
		return runHookAudit(args[1:], out, errs, getenv)
	}
	if len(args) > 0 && args[0] == "install" {
		return runHookInstall(args[1:], out, errs)
	}
	if len(args) == 0 || args[0] != "pretooluse" {
		fmt.Fprintln(errs, hookUsage)
		return exitUsage
	}
	fs := flag.NewFlagSet("hook pretooluse", flag.ContinueOnError)
	fs.SetOutput(errs)
	root := fs.String("repo", "", "repository root")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(errs, hookUsage)
		return exitUsage
	}
	log, data, err := hookSettings(root, getenv("XDG_STATE_HOME"))
	var found *hook.Finding
	var override bool
	if err == nil {
		found, override, err = checkTool(in, *root, getenv("THROCKEN_RULES_EXTRA"), data)
	}
	if err != nil {
		fmt.Fprintln(errs, err)
		found = &hook.Finding{Rule: "hook-error", Message: "Cannot validate PreToolUse request or rules."}
	}
	// Permission mode is an audit signal, never permission to skip a deny rule.
	if override {
		if err := hook.Record(log, "override", "bypassPermissions"); err != nil {
			fmt.Fprintln(errs, err)
			if found == nil {
				found = &hook.Finding{Rule: "hook-error", Message: "Cannot record permission override."}
			}
		}
	}
	if found == nil {
		return 0
	}
	if err := hook.Record(log, "block", found.Rule); err != nil {
		fmt.Fprintln(errs, err)
	}
	result := map[string]string{"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "[" + found.Rule + "] " + found.Message}
	if err := json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": result}); err != nil {
		fmt.Fprintln(errs, err)
		return 2
	}
	return 0
}

func hookSettings(root *string, state string) (string, []byte, error) {
	if !filepath.IsAbs(state) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", nil, err
		}
		state = filepath.Join(home, ".local", "state")
	}
	log := filepath.Join(state, "throcken", "bypass.jsonl")
	if *root == "" {
		dir, err := repoRoot("")
		if err != nil {
			return log, nil, err
		}
		*root = dir
	} else if info, err := os.Stat(*root); err != nil || !info.IsDir() {
		return log, nil, errors.New("invalid repository directory")
	}
	data, err := os.ReadFile(filepath.Join(*root, layout.Config))
	if os.IsNotExist(err) {
		return log, nil, nil
	}
	if err != nil {
		return log, nil, err
	}
	p, err := config.ParseHookLog(data)
	if p != "" {
		if !filepath.IsAbs(p) {
			p = filepath.Join(*root, p)
		}
		log = p
	}
	return log, data, err
}

func checkTool(in io.Reader, root, extra string, configData []byte) (*hook.Finding, bool, error) {
	var event struct {
		Name  string                     `json:"tool_name"`
		Event string                     `json:"hook_event_name"`
		Mode  string                     `json:"permission_mode"`
		Input map[string]json.RawMessage `json:"tool_input"`
	}
	data, err := io.ReadAll(io.LimitReader(in, maxHookInput+1))
	if len(data) > maxHookInput {
		// The request is refused, but the permission mode still goes to the audit log.
		override := topLevelMode(io.MultiReader(bytes.NewReader(data), in)) == "bypassPermissions"
		return &hook.Finding{Rule: "input-too-large", Message: "PreToolUse request exceeds the 1 MiB input limit."}, override, nil
	}
	invalid := errors.New("invalid PreToolUse input")
	if err != nil || !utf8.Valid(data) || json.Unmarshal(data, &event) != nil {
		return nil, false, invalid
	}
	if strings.TrimSpace(event.Name) == "" || event.Input == nil || (event.Event != "" && event.Event != "PreToolUse") {
		return nil, false, invalid
	}
	override := event.Mode == "bypassPermissions"
	if event.Name != "Bash" {
		return nil, override, nil
	}
	var command string
	if json.Unmarshal(event.Input["command"], &command) != nil || strings.TrimSpace(command) == "" || strings.ContainsRune(command, 0) {
		return nil, override, invalid
	}
	opts, configured, err := ruleOptionsFromData(root, extra, configData, nil)
	if err != nil {
		return nil, override, err
	}
	// Only the implicit default file is optional; a registry the config names
	// must exist, so rules.Load reports it as missing.
	if _, err := os.Stat(opts.Project); os.IsNotExist(err) && !configured {
		opts.Project = ""
	}
	reg, issues := rules.Load(opts)
	if len(issues) > 0 {
		return nil, override, fmt.Errorf("invalid registry (%s)", issues[0].Code)
	}
	f, err := hook.Evaluate(command, reg)
	return f, override, err
}

// maxModeScan bounds how much of an oversized request is read to find the
// permission mode.
const maxModeScan = 64 << 20

// topLevelMode returns the top-level permission_mode string of a JSON object
// read from r, or "" when it is absent, not a string, or the input is
// malformed or longer than maxModeScan.
func topLevelMode(r io.Reader) string {
	dec := json.NewDecoder(io.LimitReader(r, maxModeScan))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return ""
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return ""
		}
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return ""
		}
		if key == "permission_mode" {
			var mode string
			if json.Unmarshal(value, &mode) != nil {
				return ""
			}
			return mode
		}
	}
	return ""
}
