// SPDX-License-Identifier: Apache-2.0

package rules

func overlay(old, next Entry) Entry {
	if old.Fields == nil {
		return next
	}
	for k, v := range next.Fields {
		old.Fields[k] = v
		old.origin[k] = next.at(k)
		delete(old.bad, k)
	}
	for k := range next.bad {
		if old.Fields[k] == nil {
			old.bad[k] = true
		}
	}
	return old
}

func (l *loader) mergeSource(e Entry) {
	path := e.String("path")
	if path == "" && !e.bad["path"] {
		l.report("E02", e.at("path"), "", "expected nonempty path")
	}
	status := e.String("status")
	if status != "mapped" && status != "unread" && !e.bad["status"] {
		l.report("E02", e.at("status"), path, "expected mapped or unread")
	}
	if i, ok := l.sources[path]; ok && path != "" {
		old := l.Sources[i]
		if old.String("status") == "mapped" {
			delete(e.Fields, "status")
		}
		if e.String("note") == "" {
			delete(e.Fields, "note")
		}
		l.Sources[i] = overlay(old, e)
		return
	}
	l.sources[path] = len(l.Sources)
	l.Sources = append(l.Sources, e)
}

var statuses = map[string]int{"proposed": 1, "drafted": 2, "enforced": 3}

func (l *loader) mergeRule(e Entry, duplicate bool) {
	id := e.String("id")
	if id != "" && !duplicate {
		if i, ok := l.rules[id]; ok {
			old := l.Rules[i]
			if class := e.String("class"); class != "" && class != old.String("class") {
				l.report("L02", e.at("class"), id, "cannot change class of %s", id)
				delete(e.Fields, "class")
			}
			if old.String("class") == "a" {
				l.checkTypes(e, "status")
				if s := statuses[e.String("status")]; s != 0 && s < statuses[old.String("status")] {
					l.report("L01", e.at("status"), id, "cannot lower status of %s", id)
					delete(e.Fields, "status")
				}
			}
			l.Rules[i] = overlay(old, e)
			return
		}
		l.rules[id] = len(l.Rules)
	}
	if e.String("class") == "a" {
		l.checkTypes(e, "status")
	}
	l.Rules = append(l.Rules, e)
}
