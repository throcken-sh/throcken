// SPDX-License-Identifier: Apache-2.0

package source

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestImportAllowList(t *testing.T) { // A1
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no files", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range af.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			first, _, _ := strings.Cut(p, "/")
			switch {
			case p == "net" || strings.HasPrefix(p, "net/"):
				t.Errorf("%s imports %s", f, p)
			case p == "os/exec":
				if f != "git_tree.go" {
					t.Errorf("%s imports os/exec", f)
				}
			case strings.Contains(first, "."):
				switch p {
				case "github.com/throcken-sh/throcken/internal/claims", "github.com/throcken-sh/throcken/internal/layout",
					"github.com/throcken-sh/throcken/internal/forge":
				default:
					t.Errorf("%s imports %s", f, p)
				}
			}
		}
	}
}
