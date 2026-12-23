// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/throcken-sh/throcken/internal/claims"
)

// GovernanceConfig is the governance: block (T-141, T-124 section 8). It is
// parsed and validated here and enforces nothing. An absent block leaves it
// zero; a present block without mode has Mode "owners".
type GovernanceConfig struct {
	Mode           string              // "owners"
	Owners         []string            // nil: the repo's admins, supplied by the caller
	Reprioritizers map[string][]string // area name to logins; owners always may
	Areas          map[string]string   // area name to "label:<name>" or "path:<prefix>"
	SteeringPaths  []string            // nil: claims.DefaultSteeringPaths
}

// Spec returns the plain values for claims.NewGovernance. Slices and maps are
// copied; nil stays nil.
func (g GovernanceConfig) Spec() claims.GovernanceSpec {
	s := claims.GovernanceSpec{Owners: slices.Clone(g.Owners), SteeringPaths: slices.Clone(g.SteeringPaths)}
	if g.Reprioritizers != nil {
		s.Reprioritizers = make(map[string][]string, len(g.Reprioritizers))
		for k, v := range g.Reprioritizers {
			s.Reprioritizers[k] = slices.Clone(v)
		}
	}
	if g.Areas != nil {
		s.Areas = make(map[string]string, len(g.Areas))
		for k, v := range g.Areas {
			s.Areas[k] = v
		}
	}
	return s
}

const (
	claimsOnlyFile = "throcken.yml"
	hiveFile       = ".throcken/control/config.yaml"
)

var (
	errNoConfigFile    = errors.New("config: neither throcken.yml nor .throcken/control/config.yaml exists")
	errBothConfigFiles = errors.New("config: both throcken.yml and .throcken/control/config.yaml exist; keep one")
)

// FindFile returns the one config file under repoDir: throcken.yml for a
// claims-only repo (layout "claims-only") or .throcken/control/config.yaml for
// a hive repo (layout "hive"). The path is repo-relative with / separators.
// Both or neither is an error.
func FindFile(repoDir string) (file, layout string, err error) {
	var found []string
	for _, f := range []string{claimsOnlyFile, hiveFile} {
		_, err := os.Stat(filepath.Join(repoDir, filepath.FromSlash(f)))
		switch {
		case err == nil:
			found = append(found, f)
		case !errors.Is(err, os.ErrNotExist):
			return "", "", fmt.Errorf("config: %w", err)
		}
	}
	switch len(found) {
	case 0:
		return "", "", errNoConfigFile
	case 1:
		if found[0] == hiveFile {
			return hiveFile, "hive", nil
		}
		return claimsOnlyFile, "claims-only", nil
	}
	return "", "", errBothConfigFiles
}

// LoadGovernance finds and loads the config file under repoDir with Load, and
// returns its governance block and the repo-relative file name for
// claims.NewGovernance.
func LoadGovernance(repoDir string) (GovernanceConfig, string, error) {
	file, _, err := FindFile(repoDir)
	if err != nil {
		return GovernanceConfig{}, "", err
	}
	c, err := Load(filepath.Join(repoDir, filepath.FromSlash(file)))
	if err != nil {
		return GovernanceConfig{}, "", err
	}
	return c.Governance, file, nil
}

// parseGovernance reads and validates tree["governance"]; an absent block
// gives the zero value.
func parseGovernance(tree map[string]*node) (GovernanceConfig, error) {
	var g GovernanceConfig
	b, ok := tree["governance"]
	if !ok {
		return g, nil
	}
	if !b.isMapping() {
		return g, invalid(b.line, "governance", "must be a mapping")
	}
	g.Mode = "owners"
	for _, k := range sortedKeys(b.children) {
		n, p := b.children[k], "governance."+k
		var err error
		switch k {
		case "mode":
			var s string
			if s, err = stringValue(p, n); err == nil {
				switch s {
				case "owners":
				case "quorum":
					err = invalid(n.line, p, "quorum mode is frozen (D-411); only owners is supported")
				default:
					err = invalid(n.line, p, "unknown mode %q; only owners is supported", s)
				}
			}
		case "owners":
			g.Owners, err = govLogins(p, n)
		case "steering_paths":
			g.SteeringPaths, err = govPaths(p, n)
		case "reprioritizers":
			g.Reprioritizers, err = govMap(p, n, func(p string, n *node) ([]string, error) { return govLogins(p, n) })
		case "areas":
			var m map[string][]string
			if m, err = govMap(p, n, func(p string, n *node) ([]string, error) { return govArea(p, n) }); err == nil {
				g.Areas = map[string]string{}
				for a, v := range m {
					g.Areas[a] = v[0]
				}
			}
		default:
			err = invalid(n.line, p, "unknown key")
		}
		if err != nil {
			return GovernanceConfig{}, err
		}
	}
	for _, a := range sortedKeys(b.children["reprioritizers"].childrenOrNil()) {
		if _, ok := g.Areas[a]; !ok {
			return GovernanceConfig{}, invalid(b.children["reprioritizers"].children[a].line, "governance.reprioritizers."+a, "area has no governance.areas entry")
		}
	}
	return g, nil
}

// childrenOrNil lets a missing node range as an empty mapping.
func (n *node) childrenOrNil() map[string]*node {
	if n == nil {
		return nil
	}
	return n.children
}

// govMap reads a mapping of area name to one entry parsed by f.
func govMap(p string, n *node, f func(string, *node) ([]string, error)) (map[string][]string, error) {
	if !n.isMapping() {
		return nil, invalid(n.line, p, "must be a mapping")
	}
	m := map[string][]string{}
	for _, k := range sortedKeys(n.children) {
		v, err := f(p+"."+k, n.children[k])
		if err != nil {
			return nil, err
		}
		m[k] = v
	}
	return m, nil
}

// govList returns the entries of a non-empty comma separated scalar.
func govList(p string, n *node, max int) ([]string, error) {
	list, err := listValue(p, n)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, invalid(n.line, p, "must not be empty; omit the key for the default")
	}
	if len(list) > max {
		return nil, invalid(n.line, p, "at most %d entries", max)
	}
	return list, nil
}

// govLogins reads GitHub logins by the gate.approvers rule, without duplicates.
func govLogins(p string, n *node) ([]string, error) {
	list, err := govList(p, n, maxApprovers)
	if err != nil {
		return nil, err
	}
	for i, e := range list {
		if !approverPattern.MatchString(e) {
			return nil, invalid(n.line, p, "entries must be GitHub logins of 1 to 39 letters, digits or hyphens, not starting with a hyphen, without @")
		}
		if slices.ContainsFunc(list[:i], func(o string) bool { return strings.EqualFold(o, e) }) {
			return nil, invalid(n.line, p, "duplicate entry %q", e)
		}
	}
	return list, nil
}

// govPaths reads repo-relative files or directory prefixes, without duplicates.
func govPaths(p string, n *node) ([]string, error) {
	list, err := govList(p, n, maxProtectedPaths)
	if err != nil {
		return nil, err
	}
	for i, e := range list {
		if why := validProtectedPath(e); why != "" {
			return nil, invalid(n.line, p, "%s", why)
		}
		if slices.ContainsFunc(list[:i], func(o string) bool { return strings.EqualFold(o, e) }) {
			return nil, invalid(n.line, p, "duplicate entry %q", e)
		}
	}
	return list, nil
}

// govArea reads "label:<name>" or "path:<prefix>" as a one entry list.
func govArea(p string, n *node) ([]string, error) {
	s, err := stringValue(p, n)
	if err != nil {
		return nil, err
	}
	kind, val, _ := strings.Cut(s, ":")
	switch {
	case kind == "label" && val != "" && len(val) <= 256 && !strings.ContainsAny(val, ",\x7f") && strings.TrimSpace(val) == val:
	case kind == "path" && validProtectedPath(val) == "":
	default:
		return nil, invalid(n.line, p, `must be "label:<name>" or "path:<repo-relative prefix>", got %q`, s)
	}
	return []string{s}, nil
}
