// SPDX-License-Identifier: Apache-2.0

package scaffold

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/layout"
)

const (
	claimsConfig = "throcken.yml"
	claimsAgents = "AGENTS.md"
	claimsStart  = "<!-- throcken:claims:start -->"
	claimsEnd    = "<!-- throcken:claims:end -->"
	claimsBlock  = "claims:\n  sources: backlog, github\n  max_per_holder: 5\n"
)

// ClaimsOptions holds what InitClaims needs.
type ClaimsOptions struct {
	TargetDir string
	// Out receives progress lines. Nil means os.Stdout.
	Out io.Writer
}

// ClaimsResult says what InitClaims did with throcken.yml. Hive is true when the
// repo has .throcken/control/config.yaml, so no throcken.yml was written.
type ClaimsResult struct {
	Hive          bool
	ConfigWritten bool
}

// claimsSection returns the AGENTS.md text of the claims template without its
// SPDX first line, which belongs to the template and not to the user's file.
func claimsSection() (string, error) {
	raw, err := templateFS.ReadFile("templates/claims-agents.md.tmpl")
	if err != nil {
		return "", fmt.Errorf("reading embedded claims section: %w", err)
	}
	first, rest, ok := strings.Cut(string(raw), "\n")
	if !ok || !strings.Contains(first, "SPDX-License-Identifier") {
		return "", fmt.Errorf("embedded claims section has no SPDX first line")
	}
	return rest, nil
}

// InitClaims writes the claims-only footprint into opts.TargetDir: a seeded
// throcken.yml (not in a hive repo) and one marked block in AGENTS.md. It makes no
// network call, commits nothing and writes nothing else. Every refusal (legacy
// layout, a symlink, malformed markers) comes before the first write.
func InitClaims(opts ClaimsOptions) (ClaimsResult, error) {
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	root := opts.TargetDir
	for _, legacy := range []string{layout.Root + "/config.yaml", layout.Root + "/roles"} {
		if exists(root, legacy) {
			return ClaimsResult{}, fmt.Errorf("found %s: %w", legacy, ErrLegacyLayout)
		}
	}
	if err := checkSymlinks(root, []string{claimsConfig, claimsAgents}); err != nil {
		return ClaimsResult{}, err
	}
	section, err := claimsSection()
	if err != nil {
		return ClaimsResult{}, err
	}
	edit, err := planBlock(root, claimsAgents, claimsStart, claimsEnd, section)
	if err != nil {
		return ClaimsResult{}, err
	}
	raw, err := templateFS.ReadFile("templates/throcken.yml.tmpl")
	if err != nil {
		return ClaimsResult{}, fmt.Errorf("reading embedded template throcken.yml.tmpl: %w", err)
	}

	res := ClaimsResult{Hive: exists(root, layout.Config)}
	cfgPath := filepath.Join(root, claimsConfig)
	switch present := exists(root, claimsConfig); {
	case res.Hive && present:
		fmt.Fprintf(out, "  [warn]   both %s and %s exist; config.FindFile fails until one is removed, so neither was changed\n", claimsConfig, layout.Config)
	case res.Hive:
		fmt.Fprintf(out, "  [note]   %s exists, so no %s was written; add this block to it:\n\n%s\n", layout.Config, claimsConfig, claimsBlock)
	case present:
		fmt.Fprintf(out, "  [skip]   %s (seeded)\n", claimsConfig)
		if _, err := config.Load(cfgPath); err != nil {
			fmt.Fprintf(out, "  [warn]   %s does not parse (%v); init leaves it alone\n", claimsConfig, err)
		}
	default:
		if err := os.WriteFile(cfgPath, raw, 0o644); err != nil {
			return ClaimsResult{}, fmt.Errorf("writing %s: %w", claimsConfig, err)
		}
		res.ConfigWritten = true
		fmt.Fprintf(out, "  [create] %s\n", claimsConfig)
	}

	switch {
	case edit.existed && edit.new == edit.old:
		fmt.Fprintf(out, "  [skip]   %s (throcken block up to date)\n", claimsAgents)
	default:
		if err := os.WriteFile(filepath.Join(root, claimsAgents), []byte(edit.new), 0o644); err != nil {
			return res, fmt.Errorf("writing %s: %w", claimsAgents, err)
		}
		verb := "create"
		if edit.existed {
			verb = "edit  "
		}
		fmt.Fprintf(out, "  [%s] %s (throcken block)\n", verb, claimsAgents)
	}
	if exists(root, "CLAUDE.md") {
		fmt.Fprintf(out, "  [note]   Claude Code reads CLAUDE.md, not %s; the claims section is in %s\n", claimsAgents, claimsAgents)
	}
	return res, nil
}
