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
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/throcken-sh/throcken/internal/rules"
)

type ruleAdd struct {
	layer, file string
	dry         bool
	fields      map[string]any
}

func (a *ruleAdd) flags(fs *flag.FlagSet) {
	fs.StringVar(&a.layer, "layer", "project", "project or a configured extra registry path")
	fs.StringVar(&a.file, "file", "", "single JSON rule instead of field flags")
	fs.BoolVar(&a.dry, "dry-run", false, "show the diff without writing")
	a.fields = map[string]any{}
	for _, key := range []string{"id", "source", "class", "summary", "reason", "check", "status", "clause"} {
		fs.Func(key, "rule "+key, func(s string) error { a.fields[key] = s; return nil })
	}
	fs.Func("moved", "rank of the moved rule", func(s string) error {
		n, err := strconv.Atoi(s)
		a.fields["moved"] = n
		return err
	})
	fs.Usage = func() { fmt.Fprintln(fs.Output(), rulesUsage); fs.PrintDefaults() }
}

func (a ruleAdd) run(fs *flag.FlagSet, o rules.Options, template []rules.Finding, out, errs io.Writer) int {
	target := o.Project
	if a.layer != "project" {
		target = filepath.Clean(a.layer)
		if !filepath.IsAbs(target) {
			target = filepath.Join(o.SourceRoot, target)
		}
		if !slices.Contains(o.Extra, target) && !slices.Contains(o.EnvExtra, target) {
			fmt.Fprintln(errs, "--layer must be project or a configured extra path")
			return exitUsage
		}
	}
	hasFile, hasFields := a.file != "", len(a.fields) != 0
	if hasFile == hasFields {
		fs.Usage()
		return exitUsage
	}
	var rule []byte
	if a.file != "" {
		data, err := os.ReadFile(a.file)
		if err != nil || !json.Valid(data) {
			msg := "invalid JSON"
			if err != nil {
				msg = err.Error()
			}
			return reportRules(errs, []rules.Finding{{Code: "E01", File: a.file, Path: "<root>", Message: msg}}, true)
		}
		rule = data
	} else {
		rule, _ = json.Marshal(a.fields)
	}

	old, err := os.ReadFile(target)
	fresh := os.IsNotExist(err)
	if err != nil && !fresh {
		return reportRules(errs, []rules.Finding{{Code: "E01", File: target, Path: "<root>", Message: err.Error()}}, true)
	}
	if fresh {
		old = []byte("{\n  \"version\": 1,\n  \"rules\": []\n}\n")
	}
	next := appendRule(old, rule)
	o.Overlay = map[string][]byte{}
	if next != nil {
		o.Overlay[target] = next
	}
	_, findings := rules.Load(o)
	if code := reportRules(errs, append(findings, template...), true); code != 0 {
		return code
	}
	if next == nil {
		fmt.Fprintln(errs, "cannot append to", target)
		return 2
	}
	if err := ruleDiff(out, target, next, fresh); err != nil {
		fmt.Fprintln(errs, err)
		return 2
	}
	if !a.dry {
		// Do not overwrite edits made while validating or printing the diff.
		current, err := os.ReadFile(target)
		if (fresh && !os.IsNotExist(err)) || (!fresh && (err != nil || !bytes.Equal(current, old))) {
			fmt.Fprintln(errs, "registry changed during add:", target)
			return 2
		}
		if err := writeRuleLayer(target, next); err != nil {
			fmt.Fprintln(errs, err)
			return 2
		}
	}
	return 0
}

// Insert after the final element without reserializing extensions, checks or
// other rules. Leave malformed registries to Load for normal check diagnostics.
func appendRule(old, rule []byte) []byte {
	if !json.Valid(old) {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(old))
	if tok, _ := d.Token(); tok != json.Delim('{') {
		return nil
	}
	var pos int64
	var comma string
	for d.More() {
		key, _ := d.Token()
		var raw json.RawMessage
		d.Decode(&raw)
		if key != "rules" {
			continue
		}
		if raw[0] != '[' {
			pos = 0
			continue
		}
		body := bytes.TrimRight(raw[:len(raw)-1], " \r\n\t")
		pos = d.InputOffset() - int64(len(raw)-len(body))
		comma = ""
		if len(body) > 1 {
			comma = ","
		}
	}
	if pos == 0 {
		return nil
	}
	var b bytes.Buffer
	b.Write(old[:pos])
	b.WriteString(comma + "\n    ")
	json.Indent(&b, bytes.TrimSpace(rule), "    ", "  ")
	if old[pos] == ']' {
		b.WriteString("\n  ")
	}
	b.Write(old[pos:])
	return b.Bytes()
}

func ruleDiff(out io.Writer, target string, next []byte, fresh bool) error {
	from := target
	if fresh {
		from = os.DevNull
	}
	cmd := exec.Command("git", "diff", "--no-index", "--no-ext-diff", "--no-color", "--", from, "-")
	cmd.Stdin = bytes.NewReader(next)
	diff, err := cmd.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return fmt.Errorf("diff %s: %v", target, err)
	}
	_, hunk, ok := bytes.Cut(diff, []byte("\n@@ "))
	if !ok {
		return fmt.Errorf("missing diff for %s", target)
	}
	_, err = fmt.Fprintf(out, "--- %s\n+++ %s\n@@ %s", from, target, hunk)
	return err
}

func writeRuleLayer(target string, data []byte) error {
	mode := os.FileMode(0644)
	if info, err := os.Lstat(target); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", target)
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".rules-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Chmod(f.Name(), mode); err != nil {
		return err
	}
	return os.Rename(f.Name(), target)
}
