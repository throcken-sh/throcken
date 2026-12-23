// SPDX-License-Identifier: Apache-2.0

package sweep

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestImportAllowList reads the imports of the non-test files: the standard
// library, internal/claims and internal/claims/store only; no network; os/exec
// in git.go alone.
func TestImportAllowList(t *testing.T) {
	const mod = "github.com/throcken-sh/throcken/"
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no files")
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		if _, err := os.Stat(name); err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			first, _, _ := strings.Cut(p, "/")
			switch {
			case p == "net" || strings.HasPrefix(p, "net/"):
				t.Errorf("%s imports %s", name, p)
			case p == "os/exec" && name != "git.go":
				t.Errorf("%s imports os/exec", name)
			case !strings.Contains(first, "."): // standard library
			case p == mod+"internal/claims" || p == mod+"internal/claims/store":
			default:
				t.Errorf("%s imports %s", name, p)
			}
		}
	}
}
