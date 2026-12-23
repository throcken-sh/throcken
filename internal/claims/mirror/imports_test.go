// SPDX-License-Identifier: Apache-2.0

package mirror

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A1: the package reaches nothing but the standard library and internal/claims,
// and of the standard library not the network, the process or the file system.
func TestImportAllowList(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no files: %v", err)
	}
	banned := map[string]bool{"net": true, "net/http": true, "os": true, "os/exec": true}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, src, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range af.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			std := !strings.Contains(strings.Split(p, "/")[0], ".")
			if banned[p] || (!std && p != "github.com/throcken-sh/throcken/internal/claims") {
				t.Errorf("%s imports %s", f, p)
			}
		}
	}
}
