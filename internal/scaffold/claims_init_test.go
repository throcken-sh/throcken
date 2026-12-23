// SPDX-License-Identifier: Apache-2.0

package scaffold

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestClaimsAgentsSectionMatchesExample pins the embedded section to the copy
// region of examples/agents-md-claims.md.
func TestClaimsAgentsSectionMatchesExample(t *testing.T) {
	ex, err := os.ReadFile(filepath.Join("..", "..", "examples", "agents-md-claims.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(ex), "<!-- BEGIN COPY -->\n")
	if !ok {
		t.Fatal("example has no BEGIN COPY")
	}
	region, _, ok := strings.Cut(rest, "<!-- END COPY -->")
	if !ok {
		t.Fatal("example has no END COPY")
	}
	section, err := claimsSection()
	if err != nil {
		t.Fatal(err)
	}
	if section != region {
		t.Errorf("embedded section differs from the example:\n%q\nvs\n%q", section, region)
	}

	dir := t.TempDir()
	var out bytes.Buffer
	if _, err := InitClaims(ClaimsOptions{TargetDir: dir, Out: &out}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if strings.Contains(string(b), "SPDX-License-Identifier") || !strings.Contains(string(b), region) {
		t.Errorf("AGENTS.md block wrong:\n%s", b)
	}
}

func TestInitClaimsLegacyLayout(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".throcken", "roles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := InitClaims(ClaimsOptions{TargetDir: dir, Out: &bytes.Buffer{}}); err == nil {
		t.Fatal("legacy layout accepted")
	}
	if _, err := os.Lstat(filepath.Join(dir, "throcken.yml")); err == nil {
		t.Error("throcken.yml written")
	}
}
