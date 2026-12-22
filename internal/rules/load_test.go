// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func checkFindings(t *testing.T, got []Finding, want []string) {
	t.Helper()
	var labels []string
	for _, f := range got {
		if f.File == "" || f.Path == "" || f.Message == "" {
			t.Errorf("incomplete diagnostic: %+v", f)
		}
		label := f.Code
		if f.ID != "" {
			label += " " + f.ID
		}
		if f.Code == "E02" {
			label += " " + f.Path
		}
		if f.Code == "V03" {
			label += " " + strings.TrimPrefix(f.Message, "missing ")
		}
		labels = append(labels, label)
	}
	if !slices.Equal(labels, want) {
		t.Fatalf("got %v, want %v: %v", labels, want, got)
	}
}

func compareFile(t *testing.T, r Registry, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var x, y any
	if json.Unmarshal(b, &x) != nil || json.Unmarshal(got, &y) != nil || !reflect.DeepEqual(x, y) {
		t.Fatalf("expected %s, got %s", b, got)
	}
}

func writeFile(t *testing.T, path, data string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadIndex(t *testing.T) {
	ix := readIndex(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "docs", "POLICY.md"), strings.Repeat("line\n", 10))
	fixture := func(name string) string { return filepath.Join("testdata", name) }
	run := func(name string, want []string) {
		t.Run(name, func(t *testing.T) {
			o := Options{Project: fixture(name)}
			if slices.Contains(ix.Source, name) {
				o.SourceRoot = root
			}
			if slices.Contains(ix.Exec, name) {
				o.ExecRoot = t.TempDir()
			}
			if path := ix.Templates[name]; path != "" {
				o.Template = &Template{File: fixture(path)}
				b, err := os.ReadFile(o.Template.File)
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(b, o.Template); err != nil {
					t.Fatal(err)
				}
			}
			r, f := Load(o)
			checkFindings(t, f, want)
			if len(want) == 0 {
				compareFile(t, r, o.Project)
			}
		})
	}
	for _, name := range ix.Valid {
		run(name, nil)
	}
	for name, want := range ix.Invalid {
		run(name, want)
	}
	for name, raw := range ix.Loader {
		if name == "_doc" {
			continue
		}
		var want []string
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		run(name, want)
	}
	layers := ix.Layers
	pair := func(base, extra string, want []string) Registry {
		t.Helper()
		r, f := Load(Options{Project: fixture(base), Extra: []string{fixture(extra)}})
		checkFindings(t, f, want)
		return r
	}
	r := pair(layers.Base, layers.OK.Extra, nil)
	compareFile(t, r, fixture(layers.OK.Merged))
	if !slices.Equal(r.CheckOrder, []string{"hook-a", "later", "hook-b"}) {
		t.Fatal(r.CheckOrder)
	}
	for name, want := range layers.Errors {
		t.Run(name, func(t *testing.T) { pair(layers.Base, name, want) })
	}
	if r := pair(layers.Limits.Base, layers.Limits.Extra, layers.Limits.Problems); r.MaxProse != 1 {
		t.Fatal(r.MaxProse)
	}
}

func TestLayerPrecedence(t *testing.T) {
	dir := t.TempDir()
	file := func(name, data string) string { return writeFile(t, filepath.Join(dir, name), data) }
	o := Options{
		Builtin:  file("pack", `{"version":1,"rules":[{"id":"x","class":"d","source":"old","reason":"old"}],"sources":[{"path":"a","status":"unread","note":"first"}]}`),
		Drop:     []string{"x"},
		Project:  file("project", `{"version":1,"checks":{"z":{"impl":"hook:z","flag":true}},"rules":[{"id":"x","class":"a","source":"a:1-20","summary":"first","check":"z","status":"enforced","n":9007199254740993}],"sources":[{"path":"a","status":"mapped","note":"second"}]}`),
		Extra:    []string{file("config", `{"version":1,"tag":1,"rules":[{"id":"x","summary":"config"}],"sources":[{"path":"a","status":"unread","note":""}]}`)},
		EnvExtra: []string{file("env", `{"version":1,"tag":2,"checks":{"a":{"impl":null},"z":{"note":"new"}},"rules":[{"id":"x","summary":"env"}]}`)}, SourceRoot: dir,
	}
	file("a", "one")
	r, f := Load(o)
	checkFindings(t, f, nil)
	if r.Sources[0].String("status") != "mapped" || r.Sources[0].String("note") != "second" || r.Rules[0].String("summary") != "env" || r.Root.integer("tag") != 2 {
		t.Fatal(r)
	}
	b, err := json.Marshal(r)
	if err != nil || !strings.Contains(string(b), `"n":9007199254740993`) || !strings.Contains(string(b), `"checks":{"z":{"flag":true,"impl":"hook:z","note":"new"},"a":`) {
		t.Fatalf("%s %v", b, err)
	}
	o.EnvExtra = append(o.EnvExtra, file("last", `{"version":1,"rules":[{"id":"x","source":"a:2-3"}]}`))
	_, f = Load(o)
	checkFindings(t, f, []string{"V04 x"})
	if f[0].File != o.EnvExtra[1] || f[0].Path != "rules[0].source" {
		t.Fatal(f)
	}
}

func TestIndependentFindings(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, filepath.Join(dir, "rules.json"), `{
 "version":1,"checks":{"one":{"impl":false},"two":{"impl":null}},
 "rules":[false,
 {"id":"x","class":"a","source":"missing:10","summary":"x","status":"enforced","check":"one"},
 {"id":"y","class":"a","summary":"y","status":"enforced","check":"two"},
 {"id":"z","class":"b","source":"s","clause":"c","summary":null}]}`)
	template := &Template{}
	if err := json.Unmarshal([]byte(`{"clauses":[{"id":"c","rule":"z"}]}`), template); err != nil {
		t.Fatal(err)
	}
	_, f := Load(Options{Project: path, Template: template, SourceRoot: dir})
	checkFindings(t, f, []string{"E02 checks.one.impl", "E02 rules[0]", "E02 rules[3].summary", "V03 y source", "V07 y"})
	_, f = Load(Options{Project: filepath.Join(dir, "absent")})
	checkFindings(t, f, []string{"E01"})
}

func TestSchemaFields(t *testing.T) {
	path := writeFile(t, filepath.Join(t.TempDir(), "rules.json"), `{
 "version":1,"limits":{"max_prose":-1},"sources":[{"path":"","status":"pending"}],
 "rules":[{"id":"x","class":"b","source":"s","summary":"x"}],"checks":{"none":{}}}`)
	_, f := Load(Options{Project: path})
	checkFindings(t, f, []string{"E02 limits.max_prose", "E02 sources[0].path", "E02 sources[0].status", "E02 x rules[0].clause", "E02 none checks.none.impl"})
}

func TestStatusExtension(t *testing.T) {
	dir := t.TempDir()
	project := writeFile(t, filepath.Join(dir, "project"), `{"version":1,"rules":[
 {"id":"x","class":"c","source":"s","summary":"s","status":"done"},
 {"id":"y","class":"b","source":"s","summary":"s","clause":"c","status":{"custom":true}},
 {"id":"z","class":"d","source":"s","reason":"s","status":"enforced"}]}`)
	r, f := Load(Options{Project: project})
	checkFindings(t, f, nil)
	compareFile(t, r, project)
	extra := writeFile(t, filepath.Join(dir, "extra"), `{"version":1,"rules":[{"id":"z","status":"proposed"}]}`)
	r, f = Load(Options{Project: project, Extra: []string{extra}})
	checkFindings(t, f, nil)
	if r.Rules[2].String("status") != "proposed" {
		t.Fatal("extension was not updated")
	}
}

func TestImplementationRestatement(t *testing.T) {
	dir := t.TempDir()
	layer := func(name, impl string) string {
		return writeFile(t, filepath.Join(dir, name), `{"version":1,"rules":[],"checks":{"k":{"impl":`+impl+`}}}`)
	}
	for _, tc := range []struct {
		base, extra string
		want        []string
	}{
		{`"a.sh"`, `"exec:a.sh"`, nil},
		{`"exec:a.sh"`, `"a.sh"`, nil},
		{`"a.sh"`, `"b.sh"`, []string{"L03 k"}},
		{`"a.sh"`, `null`, []string{"L03 k"}},
	} {
		t.Run(tc.base+" to "+tc.extra, func(t *testing.T) {
			r, f := Load(Options{Project: layer("base", tc.base), Extra: []string{layer("extra", tc.extra)}})
			checkFindings(t, f, tc.want)
			if len(tc.want) > 0 && r.Checks["k"].String("impl") != "a.sh" {
				t.Fatal("lost original implementation")
			}
		})
	}
}

func TestLoaderDiagnostics(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "repo")
	writeFile(t, filepath.Join(root, "script"), "")
	writeFile(t, filepath.Join(dir, "outside"), "one")
	const rule = `{"id":"x","class":"a","source":"../outside:2","summary":"s","check":"k","status":"enforced"}`
	for _, tc := range []struct {
		checks string
		want   []string
	}{
		{`[]`, []string{"E02 checks"}},
		{`{"k":5}`, []string{"E02 checks.k"}},
		{`{"other":5}`, []string{"E02 checks.other", "V05 x"}},
		{`{"k":{"impl":"exec:"}}`, []string{"V13 k"}},
		{`{"k":{"impl":"script"}}`, nil},
	} {
		t.Run(tc.checks, func(t *testing.T) {
			path := writeFile(t, filepath.Join(dir, "project"), `{"version":1,"checks":`+tc.checks+`,"rules":[`+rule+`]}`)
			_, f := Load(Options{Project: path, ExecRoot: root, SourceRoot: root})
			checkFindings(t, f, tc.want)
		})
	}
	path := writeFile(t, filepath.Join(dir, "project"), `{"version":1}`)
	_, f := Load(Options{Project: path})
	checkFindings(t, f, []string{"E02 rules"})
	if !strings.Contains(f[0].Message, "missing") {
		t.Fatal(f)
	}
}
