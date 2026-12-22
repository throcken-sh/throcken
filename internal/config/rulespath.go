// SPDX-License-Identifier: Apache-2.0

package config

import (
	"path/filepath"
	"strings"
)

// RulesFiles are the optional rules.path and rules.template values: where a
// project already keeps its registry and launch template. Both are
// repo-relative and use slashes. An empty value means the default under
// .waggle/control/.
type RulesFiles struct {
	Path     string
	Template string
}

// ParseRulesFiles reads rules.path and rules.template. A path must stay inside
// the repository: no absolute path, no drive, and no .. that leaves it.
func ParseRulesFiles(data []byte) (RulesFiles, error) {
	var f RulesFiles
	tree, err := parseTree(data)
	if err != nil {
		return f, err
	}
	section := tree["rules"]
	if section == nil {
		return f, nil
	}
	if !section.isMapping() {
		return f, invalid(section.line, "rules", "must be a mapping")
	}
	for key, dst := range map[string]*string{"path": &f.Path, "template": &f.Template} {
		n := section.children[key]
		if n == nil {
			continue
		}
		v, err := stringValue("rules."+key, n)
		if err != nil {
			return f, err
		}
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if err := repoRelative("rules."+key, n.line, v); err != nil {
			return f, err
		}
		*dst = filepath.ToSlash(filepath.Clean(v))
	}
	return f, nil
}

func repoRelative(key string, line int, v string) error {
	slashed := filepath.ToSlash(v)
	if strings.HasPrefix(slashed, "/") || filepath.IsAbs(v) || strings.Contains(v, ":") || strings.ContainsRune(v, 0) {
		return invalid(line, key, "must be a path inside the repository, got %q", v)
	}
	clean := filepath.ToSlash(filepath.Clean(v))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return invalid(line, key, "must be a path inside the repository, got %q", v)
	}
	return nil
}
