// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var dash = regexp.MustCompile("[" + string(rune(0x2013)) + string(rune(0x2014)) + "]")

type index struct {
	Valid     []string                   `json:"valid"`
	Templates map[string]string          `json:"templates"`
	Source    []string                   `json:"source_root_files"`
	Exec      []string                   `json:"exec_root_files"`
	Invalid   map[string][]string        `json:"invalid"`
	Loader    map[string]json.RawMessage `json:"loader"`
	Layers    struct {
		Base string `json:"base"`
		OK   struct {
			Extra  string `json:"extra"`
			Merged string `json:"merged"`
		} `json:"ok"`
		Errors map[string][]string `json:"errors"`
		Limits struct {
			Base     string   `json:"base"`
			Extra    string   `json:"extra"`
			Problems []string `json:"problems"`
		} `json:"limits"`
	} `json:"layers"`
}

func readIndex(t *testing.T) index {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ix index
	if err := json.Unmarshal(b, &ix); err != nil {
		t.Fatalf("index.json: %v", err)
	}
	return ix
}

func walkFixtures(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.Walk("testdata", func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			out = append(out, filepath.ToSlash(strings.TrimPrefix(p, "testdata"+string(filepath.Separator))))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func TestFixturesParseAndAreClean(t *testing.T) {
	files := walkFixtures(t)
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join("testdata", f))
		if err != nil {
			t.Fatal(err)
		}
		var v any
		err = json.Unmarshal(b, &v)
		if strings.HasSuffix(f, ".txt") {
			if err == nil {
				t.Errorf("%s: a .txt fixture must be invalid JSON", f)
			}
		} else if err != nil {
			t.Errorf("%s: not JSON: %v", f, err)
		}
		if dash.Match(b) {
			t.Errorf("%s: contains an en or em dash", f)
		}
	}
}

func TestIndexNamesEveryFixtureOnce(t *testing.T) {
	ix := readIndex(t)
	listed := map[string]bool{"index.json": true}
	add := func(f string) {
		if f == "" {
			return
		}
		if _, err := os.Stat(filepath.Join("testdata", f)); err != nil {
			t.Errorf("index names a missing file: %s", f)
		}
		listed[f] = true
	}
	for _, f := range ix.Valid {
		add(f)
	}
	for f, tmpl := range ix.Templates {
		add(f)
		add(tmpl)
	}
	for _, f := range append(append([]string{}, ix.Source...), ix.Exec...) {
		add(f)
	}
	for f, codes := range ix.Invalid {
		add(f)
		if len(codes) == 0 {
			t.Errorf("%s: no expected problems", f)
		}
		code := regexp.MustCompile(`^V\d\d( \S+){0,2}$`)
		for _, c := range codes {
			if !code.MatchString(c) {
				t.Errorf("%s: malformed expected problem %q", f, c)
			}
		}
	}
	add(ix.Layers.Limits.Base)
	add(ix.Layers.Limits.Extra)
	for f, raw := range ix.Loader {
		if f == "_doc" {
			continue
		}
		add(f)
		var codes []string
		if err := json.Unmarshal(raw, &codes); err != nil || len(codes) == 0 {
			t.Errorf("%s: loader entry must list expected findings", f)
		}
		for _, c := range codes {
			if !regexp.MustCompile(`^(E0[12]( \S+)?|V\d\d( \S+){0,2})$`).MatchString(c) {
				t.Errorf("%s: malformed expected finding %q", f, c)
			}
		}
	}
	add(ix.Layers.Base)
	add(ix.Layers.OK.Extra)
	add(ix.Layers.OK.Merged)
	for f, codes := range ix.Layers.Errors {
		add(f)
		for _, c := range codes {
			if !regexp.MustCompile(`^L\d\d \S+$`).MatchString(c) {
				t.Errorf("%s: malformed expected problem %q", f, c)
			}
		}
	}
	for _, f := range walkFixtures(t) {
		if !listed[f] {
			t.Errorf("fixture not named by index.json: %s", f)
		}
	}
	for f := range ix.Invalid {
		if !strings.HasPrefix(f, "invalid/") {
			t.Errorf("%s: invalid fixture outside invalid/", f)
		}
	}
}

func TestInvalidCodesCoverSpec(t *testing.T) {
	ix := readIndex(t)
	seen := map[string]bool{}
	for _, codes := range ix.Invalid {
		for _, c := range codes {
			seen[strings.Fields(c)[0]] = true
		}
	}
	spec, err := os.ReadFile(filepath.Join("..", "..", "docs", "rfc-notes", "rules-registry-spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`(?m)^\| (V\d\d) \|`).FindAllSubmatch(spec, -1) {
		if !seen[string(m[1])] {
			t.Errorf("spec code %s has no invalid fixture", m[1])
		}
	}
	for _, code := range []string{"E01", "E02"} {
		found := false
		for f, raw := range ix.Loader {
			if f != "_doc" && strings.Contains(string(raw), code) {
				found = true
			}
		}
		if !found {
			t.Errorf("loader error %s has no fixture", code)
		}
	}
	for _, code := range []string{"L01", "L02", "L03"} {
		found := false
		for _, codes := range ix.Layers.Errors {
			for _, c := range codes {
				found = found || strings.HasPrefix(c, code)
			}
		}
		if !found {
			t.Errorf("layer code %s has no fixture", code)
		}
	}
}
