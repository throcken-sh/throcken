// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
)

// Options lists layers in precedence order. EnvExtra holds the paths from
// THROCKEN_RULES_EXTRA. A nil template disables clause checks.
type Options struct {
	Builtin, Project      string
	Drop, Extra, EnvExtra []string
	SourceRoot, ExecRoot  string
	Template              *Template
	// Overlay supplies proposed layer contents keyed by registry path.
	Overlay map[string][]byte
}

type Template struct {
	File    string                      `json:"-"`
	Clauses []struct{ ID, Rule string } `json:"clauses"`
}

type Finding struct{ Code, File, Path, ID, Message string }

func (f Finding) Error() string {
	return fmt.Sprintf("%s %s %s: %s", f.Code, f.File, f.Path, f.Message)
}

type location struct{ file, path string }

// Entry retains extension fields verbatim and tracks the origin of each
// inherited field so diagnostics can point back into the original layer.
type Entry struct {
	Fields   map[string]json.RawMessage
	origin   map[string]location
	bad      map[string]bool
	location location
}

func (e Entry) String(key string) string {
	var s string
	json.Unmarshal(e.Fields[key], &s)
	return s
}

func (e Entry) integer(key string) int {
	var n int
	json.Unmarshal(e.Fields[key], &n)
	return n
}

func (e Entry) MarshalJSON() ([]byte, error) { return json.Marshal(e.Fields) }

type Registry struct {
	Root, Limits   Entry
	Rules, Sources []Entry
	Checks         map[string]Entry
	CheckOrder     []string
	MaxProse       int
}

func (r Registry) MarshalJSON() ([]byte, error) {
	out := map[string]any{"rules": r.Rules}
	for k, v := range r.Root.Fields {
		out[k] = v
	}
	if r.Limits.Fields != nil {
		out["limits"] = r.Limits
	}
	if r.Sources != nil {
		out["sources"] = r.Sources
	}
	if r.Checks != nil {
		var buf bytes.Buffer
		buf.WriteByte('{')
		for i, k := range r.CheckOrder {
			if i > 0 {
				buf.WriteByte(',')
			}
			key, _ := json.Marshal(k)
			value, err := json.Marshal(r.Checks[k])
			if err != nil {
				return nil, err
			}
			buf.Write(key)
			buf.WriteByte(':')
			buf.Write(value)
		}
		buf.WriteByte('}')
		out["checks"] = json.RawMessage(buf.Bytes())
	}
	return json.Marshal(out)
}

type loader struct {
	Registry
	findings          []Finding
	rules, sources    map[string]int
	invalidChecks     bool
	invalidCheckNames map[string]bool
}

func (l *loader) report(code string, loc location, id, msg string, args ...any) {
	l.findings = append(l.findings, Finding{code, loc.file, loc.path, id, fmt.Sprintf(msg, args...)})
}

func (e Entry) at(key string) location {
	if loc, ok := e.origin[key]; ok {
		return loc
	}
	loc := e.location
	if loc.path == "<root>" {
		loc.path = key
	} else {
		loc.path += "." + key
	}
	return loc
}

// Load applies all readable layers before checking cross-references. Findings
// include both loader errors and coded problems per SPEC section 6.1.
func Load(o Options) (Registry, []Finding) {
	l := loader{rules: map[string]int{}, sources: map[string]int{}}
	l.MaxProse = 15
	if o.Builtin != "" {
		l.layer(o.Builtin, o.Drop, o.Overlay)
	}
	if o.Project != "" {
		l.layer(o.Project, nil, o.Overlay)
	}
	for _, paths := range [][]string{o.Extra, o.EnvExtra} {
		for _, path := range paths {
			l.layer(path, nil, o.Overlay)
		}
	}
	l.validate(o)
	return l.Registry, l.findings
}

func (l *loader) entry(raw json.RawMessage, loc location, keys ...string) Entry {
	e := Entry{location: loc, origin: map[string]location{}, bad: map[string]bool{}}
	if json.Unmarshal(raw, &e.Fields) != nil || e.Fields == nil {
		l.report("E02", loc, "", "expected object")
		return Entry{}
	}
	l.checkTypes(e, keys...)
	return e
}

func (l *loader) checkTypes(e Entry, keys ...string) {
	for _, key := range keys {
		v, ok := e.Fields[key]
		if !ok {
			continue
		}
		kind := "string"
		var dst any = new(string)
		switch key {
		case "version", "max_prose", "moved":
			kind = "integer"
			dst = new(int)
		case "impl":
			if string(v) == "null" {
				continue
			}
			kind = "string or null"
		}
		if string(v) == "null" || json.Unmarshal(v, dst) != nil {
			l.report("E02", e.at(key), "", "expected %s", kind)
			delete(e.Fields, key)
			e.bad[key] = true
		}
	}
}

func (l *loader) layer(file string, drop []string, overlayFiles map[string][]byte) {
	raw, ok := overlayFiles[file]
	var err error
	if !ok {
		raw, err = os.ReadFile(file)
	}
	rootLoc := location{file, "<root>"}
	if err != nil {
		l.report("E01", rootLoc, "", "%v", err)
		return
	}
	if !json.Valid(raw) {
		l.report("E01", rootLoc, "", "invalid JSON")
		return
	}
	root := l.entry(raw, rootLoc, "version", "$schema", "_doc")
	if root.Fields == nil {
		return
	}
	if !root.bad["version"] && root.integer("version") != 1 {
		l.report("V00", root.at("version"), "", "version must be 1")
	}
	if v, ok := root.Fields["limits"]; ok {
		e := l.entry(v, root.at("limits"), "max_prose")
		if e.Fields != nil {
			if e.Fields["max_prose"] != nil {
				n := e.integer("max_prose")
				if n < 0 {
					l.report("E02", e.at("max_prose"), "", "must be nonnegative")
					delete(e.Fields, "max_prose")
				} else if l.Limits.Fields["max_prose"] != nil && n > l.MaxProse {
					delete(e.Fields, "max_prose")
				} else {
					l.MaxProse = n
				}
			}
			l.Limits = overlay(l.Limits, e)
		}
	}
	if v, ok := root.Fields["checks"]; ok {
		l.loadChecks(v, root.at("checks"))
	}
	for _, key := range []string{"sources", "rules"} {
		v, ok := root.Fields[key]
		if !ok {
			if key == "rules" {
				l.report("E02", root.at(key), "", "missing required rules array")
			}
			continue
		}
		var rows []json.RawMessage
		if json.Unmarshal(v, &rows) != nil || rows == nil {
			l.report("E02", root.at(key), "", "expected array")
			continue
		}
		if key == "rules" && l.Rules == nil {
			l.Rules = []Entry{}
		}
		if key == "sources" && l.Sources == nil {
			l.Sources = []Entry{}
		}
		seen := map[string]bool{}
		for i, row := range rows {
			loc := location{file, fmt.Sprintf("%s[%d]", key, i)}
			if key == "sources" {
				e := l.entry(row, loc, "path", "status", "note")
				if e.Fields != nil {
					l.mergeSource(e)
				}
				continue
			}
			e := l.entry(row, loc, "id", "class", "source", "summary", "reason", "check", "clause", "moved")
			if e.Fields == nil {
				continue
			}
			id := e.String("id")
			if id != "" && slices.Contains(drop, id) {
				continue
			}
			l.mergeRule(e, seen[id])
			seen[id] = true
		}
	}
	for _, k := range []string{"limits", "checks", "sources", "rules"} {
		delete(root.Fields, k)
	}
	l.Root = overlay(l.Root, root)
}

// Read object keys in token order because encoding/json maps lose that order.
func (l *loader) loadChecks(raw json.RawMessage, loc location) {
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, _ := d.Token()
	if tok != json.Delim('{') {
		l.invalidChecks = true
		l.report("E02", loc, "", "expected object")
		return
	}
	if l.Checks == nil {
		l.Checks = map[string]Entry{}
	}
	for d.More() {
		name, _ := d.Token()
		k := name.(string)
		var v json.RawMessage
		d.Decode(&v) // The complete input passed json.Valid.
		e := l.entry(v, location{loc.file, loc.path + "." + k}, "impl", "note")
		if e.Fields == nil {
			if l.invalidCheckNames == nil {
				l.invalidCheckNames = map[string]bool{}
			}
			l.invalidCheckNames[k] = true
			continue
		}
		old, exists := l.Checks[k]
		if !exists {
			l.CheckOrder = append(l.CheckOrder, k)
		} else if impl := old.String("impl"); impl != "" && e.Fields["impl"] != nil && canonicalImpl(impl) != canonicalImpl(e.String("impl")) {
			l.report("L03", e.at("impl"), k, "cannot remove or replace implementation of check %s", k)
			delete(e.Fields, "impl")
		}
		l.Checks[k] = overlay(old, e)
	}
}

// Bare paths and explicit exec paths name the same implementation. Keep
// the original spelling in the registry for round trips.
func canonicalImpl(impl string) string {
	if impl != "" && !schemePattern.MatchString(impl) {
		return "exec:" + impl
	}
	return impl
}

// RegistryFile returns the layer file that last stated this rule's id.
func (e Entry) RegistryFile() string { return e.at("id").file }
