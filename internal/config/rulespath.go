// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RulesFiles are the optional rules.path and rules.template values: where a
// project already keeps its registry and launch template. Both are
// repo-relative and use slashes. An empty value means the default under
// .throcken/control/.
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

// ResolveInRepo returns the path, under root as the caller spelled it, that the
// repo-relative rel names once every link is followed. It follows every link on the way, one component at a time,
// and refuses a path that leaves the repository at any step, whether through a
// linked file or a linked directory. A component that does not exist yet is
// kept as written, so a missing file still gets a path to report. Every read of
// a configured registry or launch template goes through this one function, so
// the spelling check in ParseRulesFiles is not the only protection.
func ResolveInRepo(root, rel string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	if realRoot, err = filepath.Abs(realRoot); err != nil {
		return "", err
	}
	outside := func() error {
		return fmt.Errorf("%s resolves outside the repository", filepath.ToSlash(rel))
	}
	within := func(p string) bool {
		return p == realRoot || strings.HasPrefix(p, realRoot+string(filepath.Separator))
	}
	cur := realRoot
	rest := strings.Split(filepath.ToSlash(rel), "/")
	for hops := 0; len(rest) > 0; {
		part := rest[0]
		rest = rest[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			if !within(cur) {
				return "", outside()
			}
			continue
		}
		next := filepath.Join(cur, part)
		fi, err := os.Lstat(next)
		if os.IsNotExist(err) {
			cur = next
			continue
		}
		if err != nil {
			return "", err
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			cur = next
			continue
		}
		if hops++; hops > 40 {
			return "", fmt.Errorf("%s: too many links", filepath.ToSlash(rel))
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			if r, err := filepath.EvalSymlinks(target); err == nil {
				target = r
			}
			cur = filepath.Clean(target)
			if !within(cur) {
				return "", outside()
			}
			continue
		}
		rest = append(strings.Split(filepath.ToSlash(target), "/"), rest...)
	}
	if !within(cur) {
		return "", outside()
	}
	// Report the path under root as the caller spelled it, not under its real
	// location, so messages and diffs keep the caller's form.
	tail, err := filepath.Rel(realRoot, cur)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, tail), nil
}
