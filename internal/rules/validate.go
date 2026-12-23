// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	idPattern     = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,79}$")
	linePattern   = regexp.MustCompile("^(.+):([0-9]+)(-[0-9]+)?$")
	schemePattern = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9+.-]*:")
)

func (l *loader) validate(o Options) {
	clauses := map[string]string{}
	if o.Template != nil {
		for _, c := range o.Template.Clauses {
			clauses[c.ID] = c.Rule
		}
	}
	seen := map[string]bool{}
	ranks := map[int]bool{}
	moved, prose := 0, 0
	var rankLoc, capLoc location
	lines := map[string]int{}
	for _, e := range l.Rules {
		id := e.String("id")
		if id == "" {
			id = "<missing>"
		}
		if !e.bad["id"] && (e.String("id") == "" || seen[id]) {
			l.report("V01", e.at("id"), id, "duplicate or missing rule id")
		}
		if e.String("id") != "" && !idPattern.MatchString(id) {
			l.report("V17", e.at("id"), id, "invalid rule id %q", id)
		}
		seen[id] = true
		class := e.String("class")
		text := "summary"
		switch class {
		case "a", "b":
		case "c":
			prose++
			if prose == l.MaxProse+1 {
				capLoc = e.at("class")
			}
		case "d":
			text = "reason"
		default:
			text = ""
			if !e.bad["class"] {
				l.report("V02", e.at("class"), id, "class must be a, b, c or d")
			}
		}
		for _, k := range []string{"source", text} {
			if k != "" && !e.bad[k] && e.String(k) == "" {
				l.report("V03", e.at(k), id, "missing %s", k)
			}
		}
		if o.SourceRoot != "" {
			l.validateLine(e, id, o.SourceRoot, lines)
		}
		if class == "a" {
			l.validateStatus(e, id)
		}
		for _, key := range []string{"summary", "reason", "check", "clause"} {
			if key == text || (key == "check" && class == "a") || (key == "clause" && class == "b") {
				continue
			}
			if e.Fields[key] != nil && e.String(key) == "" {
				l.report("E02", e.at(key), id, "expected nonempty string")
			}
		}
		if class == "b" && !e.bad["clause"] {
			c := e.String("clause")
			if o.Template != nil {
				if rule, ok := clauses[c]; !ok {
					l.report("V09", e.at("clause"), id, "clause %s is not in the launch template", c)
				} else if rule != id && !e.bad["id"] {
					l.report("V10", e.at("clause"), id, "clause %s names rule %s", c, rule)
				}
			} else if c == "" {
				l.report("E02", e.at("clause"), id, "expected nonempty clause")
			}
		}
		if e.Fields["moved"] != nil {
			moved++
			n := e.integer("moved")
			ranks[n] = true
			rankLoc = e.at("moved")
		}
	}
	if o.Template != nil {
		l.validateClauses(o.Template)
	}
	for _, name := range l.CheckOrder {
		l.validateImpl(name, l.Checks[name], o.ExecRoot)
	}
	if prose > l.MaxProse {
		l.report("V14", capLoc, "", "more than %d class c rules", l.MaxProse)
	}
	for n := 1; n <= moved; n++ {
		if !ranks[n] {
			l.report("V15", rankLoc, "", "moved ranks must be 1..N")
			break
		}
	}
}

func (l *loader) validateLine(e Entry, id, root string, lines map[string]int) {
	match := linePattern.FindStringSubmatch(e.String("source"))
	if match == nil {
		return
	}
	path := match[1]
	if !filepath.IsLocal(path) {
		return
	}
	count, ok := lines[path]
	if !ok {
		b, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return
		}
		count = bytes.Count(b, []byte{'\n'})
		if len(b) > 0 && b[len(b)-1] != '\n' {
			count++
		}
		lines[path] = count
	}
	n, _ := strconv.Atoi(match[2])
	if n > count {
		l.report("V04", e.at("source"), id, "source line %d is past the end of %s", n, path)
	}
}

func (l *loader) validateStatus(e Entry, id string) {
	name, status := e.String("check"), e.String("status")
	c, ok := l.Checks[name]
	if (name == "" || (!ok && !l.invalidChecks && !l.invalidCheckNames[name])) && !e.bad["check"] {
		l.report("V05", e.at("check"), id, "check %s is not in checks", name)
	}
	if e.bad["status"] {
		return
	}
	if statuses[status] == 0 {
		l.report("V06", e.at("status"), id, "status must be one of enforced, drafted or proposed")
		return
	}
	if !ok || name == "" || c.bad["impl"] || e.bad["check"] {
		return
	}
	impl := c.String("impl")
	if status != "proposed" && impl == "" {
		l.report("V07", e.at("status"), id, "status %s but check %s has no impl", status, name)
	}
	if status == "proposed" && impl != "" {
		l.report("V08", e.at("status"), id, "check %s has an impl, so the rule is not only proposed", name)
	}
}

func (l *loader) validateClauses(t *Template) {
	file := t.File
	if file == "" {
		file = ".throcken/control/launch-template.json"
	}
	for i, c := range t.Clauses {
		loc := location{file, fmt.Sprintf("clauses[%d].rule", i)}
		if pos, ok := l.rules[c.Rule]; !ok {
			l.report("V11", loc, c.ID, "clause %s: rule %s is not in the registry", c.ID, c.Rule)
		} else if e := l.Rules[pos]; !e.bad["class"] && e.String("class") != "b" {
			l.report("V12", loc, c.ID, "clause %s: rule %s is not class b", c.ID, c.Rule)
		}
	}
}

func (l *loader) validateImpl(name string, e Entry, root string) {
	impl := e.String("impl")
	if e.bad["impl"] || string(e.Fields["impl"]) == "null" {
		return
	}
	if impl == "" {
		l.report("E02", e.at("impl"), name, "expected nonempty string or null")
		return
	}
	impl = canonicalImpl(impl)
	scheme := schemePattern.FindString(impl)
	switch scheme {
	case "builtin:", "hook:":
		return
	case "exec:":
		path := strings.TrimPrefix(impl, "exec:")
		if root != "" {
			if !filepath.IsLocal(path) {
				l.report("V13", e.at("impl"), name, "check %s: expected a nonempty path relative to the exec root", name)
			} else if _, err := os.Stat(filepath.Join(root, path)); err != nil {
				l.report("V13", e.at("impl"), name, "check %s: impl %s does not exist", name, path)
			}
		}
	default:
		l.report("V16", e.at("impl"), name, "unknown implementation scheme %s", scheme)
	}
}
