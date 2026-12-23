// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/layout"
	"github.com/throcken-sh/throcken/internal/rules"
)

const rulesUsage = `Usage: throcken rules <command> [--repo <dir>]
  list [--class a|b|c|d] [--json]  Show rules in merge order
  add [--layer project|<extra-path>] [--dry-run] (--file <rule.json> | --id <id> ...)
  check [--if-configured] [--base <rev> [--head <rev>]]
                                   Validate rules (0 clean, 1 problems, 2 cannot load);
                                   --if-configured exits 0 when the project names no registry;
                                   --base takes rules.path and rules.template from <rev>, so a
                                   change cannot drop the registry the base requires; a change
                                   to those settings fails unless the Head Keeper signed --head
  summary                          Count layers, classes and statuses and list unread sources
  explain <id>                     Show a rule's origin and how it applies

Paths in rules.extra are comma-separated. THROCKEN_RULES_EXTRA follows them
in OS path-list order. Relative paths start at the repository root.`

func runRules(args []string, out, errOut io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprintln(errOut, rulesUsage)
		return exitUsage
	}
	cmd := args[0]
	fs := flag.NewFlagSet("rules "+cmd, flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.Usage = func() { fmt.Fprintln(errOut, rulesUsage) }
	repo := fs.String("repo", "", "repository root")
	var add ruleAdd
	var class string
	var asJSON, ifConfigured bool
	var base, headRev string
	want := 0
	switch cmd {
	case "help", "--help", "-h":
		fmt.Fprintln(out, rulesUsage)
		return 0
	case "list":
		fs.StringVar(&class, "class", "", "filter by class")
		fs.BoolVar(&asJSON, "json", false, "print JSON")
	case "add":
		add.flags(fs)
	case "check":
		fs.BoolVar(&ifConfigured, "if-configured", false, "exit 0 when the project names no registry")
		fs.StringVar(&headRev, "head", "", "with --base, the commit under review, for the Head Keeper signature check")
		fs.StringVar(&base, "base", "", "revision whose rules.path and rules.template decide what is checked")
	case "summary":
	case "explain":
		want = 1
	default:
		fs.Usage()
		return exitUsage
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}
	if fs.NArg() != want || (class != "" && (len(class) != 1 || !strings.Contains("abcd", class))) {
		fs.Usage()
		return exitUsage
	}
	root := *repo
	if root == "" {
		var err error
		root, err = repoRoot("")
		if err != nil {
			fmt.Fprintln(errOut, err)
			return exitUsage
		}
	}
	var pin *config.RulesFiles
	var settingFindings []rules.Finding
	var checkHead bool
	if base != "" {
		var err error
		if pin, settingFindings, checkHead, err = pinFromBase(root, base, headRev, out); err != nil {
			fmt.Fprintln(errOut, err)
			return exitUsage
		}
	}
	if ifConfigured && pin == nil {
		configured, err := registryConfigured(root)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return exitUsage
		}
		if !configured {
			fmt.Fprintf(out, "Skipping rules check: no rules registry configured (no %s and no rules.path in %s)\n", filepath.ToSlash(filepath.Join(layout.ControlDir, "rules.json")), layout.Config)
			return 0
		}
	}
	opts, err := ruleOptions(root, getenv("THROCKEN_RULES_EXTRA"), pin)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return exitUsage
	}
	template, templateFindings := loadRuleTemplate(root, pin)
	opts.Template = template
	if cmd == "add" {
		return add.run(fs, opts, templateFindings, out, errOut)
	}
	reg, findings := rules.Load(opts)
	findings = append(findings, templateFindings...)
	findings = append(findings, settingFindings...)
	if headConfigured, _ := registryConfigured(root); checkHead && headConfigured {
		// An approved change to the settings must leave a configuration that
		// loads. A change that leaves no registry at all has nothing to load.
		if headOpts, err := ruleOptions(root, getenv("THROCKEN_RULES_EXTRA"), nil); err != nil {
			findings = append(findings, rules.Finding{Code: "E01", File: filepath.Join(root, layout.Config), Path: "<root>", Message: err.Error()})
		} else {
			headTemplate, headFindings := loadRuleTemplate(root, nil)
			headOpts.Template = headTemplate
			_, hf := rules.Load(headOpts)
			findings = append(findings, hf...)
			findings = append(findings, headFindings...)
		}
	}
	if cmd == "check" {
		return reportRules(out, findings, true)
	}
	if reportRules(errOut, findings, false) == 2 {
		return 2
	}
	rows := make([]ruleRow, 0, len(reg.Rules))
	for _, e := range reg.Rules {
		if class != "" && e.String("class") != class {
			continue
		}
		layer := "extra"
		if e.RegistryFile() == opts.Project {
			layer = "project"
		}
		rows = append(rows, ruleRow{e, layer})
	}
	switch cmd {
	case "list":
		if asJSON {
			if err := json.NewEncoder(out).Encode(rows); err != nil {
				fmt.Fprintln(errOut, err)
				return 1
			}
		} else {
			for _, r := range rows {
				fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", r.Rule.String("id"), r.Layer, r.Rule.String("class"), strings.Join(strings.Fields(r.text()), " "))
			}
		}
	case "summary":
		printRuleSummary(out, rows, reg.Sources)
	case "explain":
		for _, r := range rows {
			if r.Rule.String("id") == fs.Arg(0) {
				r.explain(out, reg)
				return 0
			}
		}
		fmt.Fprintf(errOut, "unknown rule %q\n", fs.Arg(0))
		return 1
	}
	return 0
}

func ruleOptions(root, env string, pin *config.RulesFiles) (rules.Options, error) {
	data, err := os.ReadFile(filepath.Join(root, layout.Config))
	if err != nil && !os.IsNotExist(err) {
		return rules.Options{}, err
	}
	opts, _, err := ruleOptionsFromData(root, env, data, pin)
	return opts, err
}

// ruleOptionsFromData also reports whether the project registry was named by
// rules.path, as opposed to being the implicit default file.
func ruleOptionsFromData(root, env string, data []byte, pin *config.RulesFiles) (rules.Options, bool, error) {
	dir := filepath.Join(root, layout.ControlDir)
	opts := rules.Options{Project: filepath.Join(dir, "rules.json"), SourceRoot: root, ExecRoot: root, EnvExtra: filepath.SplitList(env)}
	files, err := config.ParseRulesFiles(data)
	if err != nil {
		return opts, false, fmt.Errorf("%s: %w", layout.Config, err)
	}
	if pin != nil {
		files.Path = pin.Path
	}
	rel := filepath.ToSlash(filepath.Join(layout.ControlDir, "rules.json"))
	if files.Path != "" {
		rel = files.Path
	}
	if opts.Project, err = config.ResolveInRepo(root, rel); err != nil {
		return opts, false, fmt.Errorf("%s: rules.path: %w", layout.Config, err)
	}
	extra, err := config.ParseRulesExtra(data)
	if err != nil {
		return opts, false, fmt.Errorf("%s: %w", layout.Config, err)
	}
	opts.Extra = extra
	for _, paths := range [][]string{opts.Extra, opts.EnvExtra} {
		for i, p := range paths {
			if !filepath.IsAbs(p) {
				paths[i] = filepath.Join(root, p)
			}
		}
	}
	return opts, files.Path != "", nil
}

// registryConfigured reports whether the project has a rules registry: the
// default file (a dangling symlink counts), or rules.path or rules.template in
// the config. A configured file that is missing is then an error for the check,
// not a reason to skip it.
func registryConfigured(root string) (bool, error) {
	if _, err := os.Lstat(filepath.Join(root, layout.ControlDir, "rules.json")); err == nil {
		return true, nil
	}
	data, err := os.ReadFile(filepath.Join(root, layout.Config))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	files, err := config.ParseRulesFiles(data)
	if err != nil {
		return false, fmt.Errorf("%s: %w", layout.Config, err)
	}
	return files.Path != "" || files.Template != "", nil
}

// templateFile is the launch template path and whether the config named it:
// rules.template in the config, else the default under .throcken/control/. The
// path has its links resolved and must stay inside the repository.
func templateFile(root string, pin *config.RulesFiles) (string, bool, error) {
	rel := filepath.ToSlash(filepath.Join(layout.ControlDir, "launch-template.json"))
	explicit := false
	data, err := os.ReadFile(filepath.Join(root, layout.Config))
	if err != nil && !os.IsNotExist(err) {
		return "", false, err
	}
	if err == nil {
		files, err := config.ParseRulesFiles(data)
		if err != nil {
			return "", false, fmt.Errorf("%s: %w", layout.Config, err)
		}
		if pin != nil {
			files.Template = pin.Template
		}
		if files.Template != "" {
			rel, explicit = files.Template, true
		}
	} else if pin != nil && pin.Template != "" {
		rel, explicit = pin.Template, true
	}
	file, err := config.ResolveInRepo(root, rel)
	if err != nil {
		return "", false, fmt.Errorf("%s: rules.template: %w", layout.Config, err)
	}
	return file, explicit, nil
}

// A missing default template disables clause checks until the project supplies
// one. A template named in the config must exist, even when it names the
// default path.
func loadRuleTemplate(root string, pin *config.RulesFiles) (*rules.Template, []rules.Finding) {
	file, configured, err := templateFile(root, pin)
	if err != nil {
		return nil, []rules.Finding{{Code: "E01", File: filepath.Join(root, layout.Config), Path: "<root>", Message: err.Error()}}
	}
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) && !configured {
		return nil, nil
	}
	f := rules.Finding{Code: "E01", File: file, Path: "<root>"}
	var template *rules.Template
	switch {
	case err != nil:
		f.Message = err.Error()
	case !json.Valid(data):
		f.Message = "invalid JSON"
	case json.Unmarshal(data, &template) != nil || template == nil:
		f.Code = "E02"
		f.Message = "expected a launch template with string clause ids and rules"
	default:
		template.File = file
		return template, nil
	}
	return nil, []rules.Finding{f}
}

func printRuleFinding(w io.Writer, f rules.Finding) {
	label := f.Code
	switch f.Code {
	case "E01", "E02":
		fmt.Fprintf(w, "%s %s: %s (%s)\n", f.Code, f.Path, f.Message, f.File)
		return
	case "V03":
		label += " " + f.ID + " " + strings.TrimPrefix(f.Message, "missing ")
	default:
		if f.ID != "" {
			label += " " + f.ID
		}
	}
	fmt.Fprintf(w, "%s: %s\n", label, f.Message)
}

type ruleRow struct {
	Rule  rules.Entry `json:"rule"`
	Layer string      `json:"layer"`
}

func (r ruleRow) text() string {
	if r.Rule.String("class") == "d" {
		return r.Rule.String("reason")
	}
	return r.Rule.String("summary")
}

func (r ruleRow) explain(w io.Writer, reg rules.Registry) {
	e := r.Rule
	fmt.Fprintf(w, "%s (class %s, %s)\nRegistry: %s\nSource: %s\n%s\n", e.String("id"), e.String("class"), r.Layer, e.RegistryFile(), e.String("source"), r.text())
	switch e.String("class") {
	case "a":
		name := e.String("check")
		impl := reg.Checks[name].String("impl")
		if impl == "" {
			impl = "no implementation"
		}
		fmt.Fprintf(w, "Check: %s (%s, %s)\n", name, e.String("status"), impl)
	case "b":
		fmt.Fprintf(w, "Default launch clause: %s\n", e.String("clause"))
	case "c":
		fmt.Fprintln(w, "Applies by judgment.")
	case "d":
		fmt.Fprintln(w, "Marked for retirement.")
	}
}

func printRuleSummary(w io.Writer, rows []ruleRow, sources []rules.Entry) {
	layers, classes, statuses := map[string]int{}, map[string]int{}, map[string]int{}
	for _, r := range rows {
		layers[r.Layer]++
		classes[r.Rule.String("class")]++
		if r.Rule.String("class") == "a" {
			statuses[r.Rule.String("status")]++
		}
	}
	fmt.Fprintln(w, "Rules:", len(rows))
	fmt.Fprintf(w, "Layers: project %d, extra %d\n", layers["project"], layers["extra"])
	fmt.Fprintf(w, "Classes: a %d, b %d, c %d, d %d\n", classes["a"], classes["b"], classes["c"], classes["d"])
	fmt.Fprintf(w, "Status: proposed %d, drafted %d, enforced %d\n", statuses["proposed"], statuses["drafted"], statuses["enforced"])
	for _, s := range sources {
		if s.String("status") == "unread" {
			fmt.Fprintln(w, "Unread:", s.String("path"))
		}
	}
}

func reportRules(out io.Writer, findings []rules.Finding, all bool) int {
	code := 0
	for _, f := range findings {
		if f.Code == "E01" {
			code = 2
		} else if code == 0 {
			code = 1
		}
		if all || f.Code == "E01" {
			printRuleFinding(out, f)
		}
	}
	return code
}

// pinFromBase reads rules.path and rules.template from the config at rev, and
// whether the base requires a registry at all: it names one, or has the default
// file. When it does, the settings of the change under test do not apply, so a
// change cannot turn the check into a skip by removing or redirecting them. A
// base with no registry returns a nil pin and the checkout's own settings
// decide.
//
// A change to rules.path, rules.template or rules.extra is also a finding,
// because once merged the new values become the base and the next change would
// be judged by them. It passes only when the Head Keeper signed the head
// commit (the same approval a Tier 3 path needs, checked against the base's
// allowed signers); then checkHead is set so the new settings are validated
// too.
func pinFromBase(root, rev, headRev string, out io.Writer) (pin *config.RulesFiles, findings []rules.Finding, checkHead bool, err error) {
	git := func(args ...string) ([]byte, error) {
		return exec.Command("git", append([]string{"-C", root}, args...)...).Output()
	}
	baseOID, err := git("rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return nil, nil, false, fmt.Errorf("--base %s is not a commit in this clone", rev)
	}
	var baseFiles config.RulesFiles
	var baseData []byte
	if _, err := git("cat-file", "-e", rev+":"+layout.Config); err == nil {
		if baseData, err = git("show", rev+":"+layout.Config); err != nil {
			return nil, nil, false, err
		}
		if baseFiles, err = config.ParseRulesFiles(baseData); err != nil {
			return nil, nil, false, fmt.Errorf("%s at %s: %w", layout.Config, rev, err)
		}
	}
	defaultRegistry := filepath.ToSlash(filepath.Join(layout.ControlDir, "rules.json"))
	_, defErr := git("cat-file", "-e", rev+":"+defaultRegistry)
	if baseFiles.Path == "" && baseFiles.Template == "" && defErr != nil {
		return nil, nil, false, nil
	}
	var head config.RulesFiles
	var headData []byte
	if data, err := os.ReadFile(filepath.Join(root, layout.Config)); err == nil {
		headData = data
		head, _ = config.ParseRulesFiles(data)
	}
	baseExtra, _ := config.ParseRulesExtra(baseData)
	headExtra, _ := config.ParseRulesExtra(headData)
	type setting struct{ key, base, head string }
	var changed []setting
	for _, c := range []setting{
		{"rules.path", baseFiles.Path, head.Path},
		{"rules.template", baseFiles.Template, head.Template},
		{"rules.extra", strings.Join(baseExtra, ", "), strings.Join(headExtra, ", ")},
	} {
		if c.base != c.head {
			changed = append(changed, c)
			fmt.Fprintf(out, "Judged by the base: %s is %s at %s and %s here. The base setting decides what is checked.\n", c.key, settingText(c.base), rev, settingText(c.head))
		}
	}
	if len(changed) == 0 {
		return &baseFiles, nil, false, nil
	}
	approved := false
	if headRev != "" {
		g := gitRunner{context.Background(), root}
		headOID, e1 := git("rev-parse", "--verify", "--quiet", headRev+"^{commit}")
		_, approvers, _, e2 := baseTierPolicy(g, strings.TrimSpace(string(baseOID)))
		if e1 != nil || e2 != nil {
			return nil, nil, false, fmt.Errorf("--head %s: cannot check the Head Keeper signature", headRev)
		}
		sig, e3 := headKeeperSigned(g, strings.TrimSpace(string(baseOID)), strings.TrimSpace(string(headOID)), approvers)
		approved = e3 == nil && sig.ok
	}
	if approved {
		return &baseFiles, nil, true, nil
	}
	for _, c := range changed {
		findings = append(findings, rules.Finding{
			Code: "G01", File: filepath.Join(root, layout.Config), Path: c.key,
			Message: fmt.Sprintf("%s changed from %s to %s; a change to the required rules settings needs the Head Keeper's signature on the head commit", c.key, settingText(c.base), settingText(c.head)),
		})
	}
	return &baseFiles, findings, false, nil
}

func settingText(v string) string {
	if v == "" {
		return "not set"
	}
	return v
}
