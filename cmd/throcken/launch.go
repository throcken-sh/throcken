// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/throcken-sh/throcken/internal/launch"
)

const launchUsage = `Usage: throcken launch lint --kind K --brief FILE [flags]
  Check a worker brief against the launch template.
  Exit 0 clean, 1 findings, 2 cannot run.

Flags:
  --kind K           launch kind
  --brief FILE       brief path, or - for stdin
  --repo NAME        owner/name; default from the brief header
  --worktree W       worktree selector or path; default from the brief header
  --host H           target host; default from the brief header
  --local H          host running the lint; default --host
  --task TEXT        task text; default from the brief
  --item N           item number; default from the brief header
  --creates PATH     path the worker will create; repeatable
  --template FILE    launch template; default .throcken/control/launch-template.json
  --repo-root DIR    repository root for path checks
  --json             print one JSON object`

type launchCreates []string

func (c *launchCreates) String() string { return strings.Join(*c, ",") }

func (c *launchCreates) Set(v string) error {
	*c = append(*c, v)
	return nil
}

func runLaunch(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stdout, launchUsage)
		if len(args) == 0 {
			return exitUsage
		}
		return 0
	}
	if args[0] != "lint" {
		fmt.Fprintln(stderr, launchUsage)
		return exitUsage
	}
	fs := flag.NewFlagSet("launch lint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprintln(stderr, launchUsage) }
	kind := fs.String("kind", "", "launch kind")
	briefPath := fs.String("brief", "", "brief file")
	repo := fs.String("repo", "", "owner/name")
	worktree := fs.String("worktree", "", "worktree")
	host := fs.String("host", "", "target host")
	local := fs.String("local", "", "local host")
	task := fs.String("task", "", "task text")
	item := fs.Int("item", 0, "item number")
	templatePath := fs.String("template", "", "launch template")
	repoRootFlag := fs.String("repo-root", "", "repository root")
	asJSON := fs.Bool("json", false, "print JSON")
	var creates launchCreates
	fs.Var(&creates, "creates", "path the worker will create")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}
	if fs.NArg() != 0 || *briefPath == "" || *kind == "" {
		fs.Usage()
		return exitUsage
	}
	brief, err := readBrief(*briefPath, stdin)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUsage
	}
	root := *repoRootFlag
	if root == "" {
		root, err = repoRoot("")
		if err != nil {
			root, _ = os.Getwd()
		}
	}
	tplFile := *templatePath
	if tplFile == "" {
		tplFile, _, err = templateFile(root, nil)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitUsage
		}
	}
	tpl, err := launch.Load(tplFile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUsage
	}
	headerItem, headerRepo, headerWT, headerHost, headerKind, headerOK := launch.ParseHeader(brief)
	if *repo == "" && headerOK {
		*repo = headerRepo
	}
	if *worktree == "" && headerOK {
		*worktree = headerWT
	}
	if *host == "" && headerOK {
		*host = headerHost
	}
	if *item == 0 && headerOK {
		*item = headerItem
	}
	if *kind == "" && headerOK {
		*kind = headerKind
	}
	if *task == "" {
		*task = launch.TaskFromBrief(brief)
	}
	if *local == "" {
		*local = *host
	}
	if !headerOK {
		const msg = "brief has no header: expected a first line like \"Item N. Repo R. Worktree W. Host H. Kind K.\" (a tag line may come first)"
		if *asJSON {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"ok": false, "errors": []string{msg}, "warnings": []string{}})
		} else {
			fmt.Fprintln(stdout, msg)
		}
		return 1
	}
	if *repo == "" || *worktree == "" || *host == "" {
		fmt.Fprintln(stderr, "launch lint needs --repo, --worktree and --host, or a brief header that names them")
		return exitUsage
	}
	got := launch.Lint(launch.Input{
		Template: tpl, Brief: brief, Task: *task, Kind: *kind, Repo: *repo,
		Worktree: *worktree, Host: *host, Local: *local, Item: *item,
		Creates: creates, Root: root, FallbackRepo: filepath.Base(root),
	})
	if *asJSON {
		enc := json.NewEncoder(stdout)
		_ = enc.Encode(map[string]any{"ok": len(got.Errors) == 0, "errors": got.Errors, "warnings": got.Warnings})
	} else {
		for _, w := range got.Warnings {
			fmt.Fprintln(stderr, w)
		}
		for _, e := range got.Errors {
			fmt.Fprintln(stdout, e)
		}
	}
	if len(got.Errors) > 0 {
		return 1
	}
	return 0
}

func readBrief(path string, stdin io.Reader) (string, error) {
	if path == "-" {
		data, err := io.ReadAll(stdin)
		return string(data), err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
