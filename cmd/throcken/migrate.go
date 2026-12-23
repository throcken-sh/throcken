// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/layout"
)

// The names a repository set up before the rename still carries (T-176,
// T-177). throcken migrate moves each to its current name.
const (
	legacyClaimsFile   = "waggle.yml"
	currentClaimsFile  = "throcken.yml"
	legacyRefPrefix    = "refs/waggle/"
	currentRefPrefix   = "refs/throcken/"
	legacyGateWorkflow = ".github/workflows/waggle-gate.yml"
	legacyMapFile      = "WAGGLE.md"
)

// migrateRewrites are the literal names the scaffold wrote into files outside
// the control folder, old then new. Only whole listed tokens change, so other
// text in those files stays as the repository wrote it.
var migrateRewrites = []string{
	legacyRoot + "/", layout.Root + "/",
	legacyMapFile, filepath.Base(layout.ThrockenMD),
	"waggle-gate.yml", filepath.Base(layout.GateWorkflow),
	"waggle:managed", "throcken:managed",
	"waggle:start", "throcken:start",
	"waggle:end", "throcken:end",
	"waggle:claims:start", "throcken:claims:start",
	"waggle:claims:end", "throcken:claims:end",
}

// migrateFiles are the files outside the control folder that may name it.
var migrateFiles = []string{"CLAUDE.md", "AGENTS.md", ".gitignore", ".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}

const migrateTimeout = 2 * time.Minute

// runMigrate implements `throcken migrate`. Without --refs it moves the
// control folder and the names that point at it, staged and not committed.
// With --refs it copies the claim, record and round refs to their new
// namespace. Exit codes: 0 done or nothing to do, 1 refused (nothing
// changed) or a ref could not be copied, 2 usage, 3 git or I/O failure.
func runMigrate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: throcken migrate [--repo <dir>] [--dry-run]")
		fmt.Fprintln(stderr, "       throcken migrate --refs [--remote <name>] [--prune] [--repo <dir>] [--dry-run]")
		fmt.Fprintf(stderr, "Move a repository set up under the old project name to the current names.\n")
		fmt.Fprintf(stderr, "Without --refs: rename %s/ to %s/ with git mv, with %s, the gate workflow, %s and the\n", legacyRoot, layout.Root, legacyMapFile, legacyClaimsFile)
		fmt.Fprintf(stderr, "lines that name them in CLAUDE.md, AGENTS.md, .gitignore and CODEOWNERS. The change is staged, not\n")
		fmt.Fprintf(stderr, "committed. A second run finds nothing to do. Commit it, then run throcken upgrade --apply and commit that.\n")
		fmt.Fprintf(stderr, "In a checkout that pulled the move it moves the untracked files left under %s/ instead.\n", legacyRoot)
		fmt.Fprintf(stderr, "With --refs: copy every %s* ref to %s* on the remote and check each copy. The old refs\n", legacyRefPrefix, currentRefPrefix)
		fmt.Fprintf(stderr, "stay unless --prune is given, which deletes only refs whose copy was checked.\n")
		fs.PrintDefaults()
	}
	repo := fs.String("repo", "", "Repository directory (default: the current work tree root)")
	refs := fs.Bool("refs", false, "Copy the refs instead of moving the folder")
	remote := fs.String("remote", "", "With --refs, the remote that holds the refs (default: forge.remote in the config, else origin; with no remote, this clone's own refs)")
	prune := fs.Bool("prune", false, "With --refs, delete each old ref after its copy was checked")
	dry := fs.Bool("dry-run", false, "Print what would change and change nothing")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "throcken migrate: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if !*refs && (*prune || *remote != "") {
		fmt.Fprintln(stderr, "throcken migrate: --prune and --remote need --refs")
		return 2
	}
	root, err := repoRoot(*repo)
	if err != nil {
		if code, ok := noRepoExit(stderr, "migrate", err); ok {
			return code
		}
		fmt.Fprintf(stderr, "throcken migrate failed: %v\n", err)
		return 3
	}
	ctx, cancel := context.WithTimeout(context.Background(), migrateTimeout)
	defer cancel()
	m := migrator{ctx: ctx, root: root, out: stdout, errw: stderr, dry: *dry}
	if *refs {
		return m.refs(*remote, *prune)
	}
	return m.folder()
}

type migrator struct {
	ctx  context.Context
	root string
	out  io.Writer
	errw io.Writer
	dry  bool
}

func (m migrator) git(args ...string) (string, error) {
	cmd := exec.CommandContext(m.ctx, "git", append([]string{"-C", m.root}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func (m migrator) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(m.root, filepath.FromSlash(rel)))
	return err == nil
}

func (m migrator) fail(code int, format string, a ...any) int {
	fmt.Fprintf(m.errw, "throcken migrate: "+format+"\n", a...)
	return code
}

// legacyState reports what a repository root still holds under the old
// names. both is set when an old name and its current name exist together.
func legacyState(root string) (legacy, both []string) {
	has := func(rel string) bool {
		_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		return err == nil
	}
	for _, p := range [][2]string{{legacyRoot, layout.Root}, {legacyClaimsFile, currentClaimsFile}} {
		switch {
		case has(p[0]) && has(p[1]):
			both = append(both, p[0]+" and "+p[1])
		case has(p[0]):
			legacy = append(legacy, p[0])
		}
	}
	return legacy, both
}

// folder moves the control folder and the names that point at it.
func (m migrator) folder() int {
	legacy, both := legacyState(m.root)
	if len(both) == 1 && both[0] == legacyRoot+" and "+layout.Root {
		// A checkout that pulled the move keeps its untracked files (local
		// settings, handoffs, the usage ledger, worktrees) in the old folder.
		if tracked, err := m.git("ls-files", "--", legacyRoot); err != nil {
			return m.fail(3, "%v", err)
		} else if strings.TrimSpace(tracked) == "" {
			return m.leftovers()
		}
	}
	if len(both) > 0 {
		return m.fail(1, "both %s exist; keep one and remove the other, nothing was changed", strings.Join(both, ", both "))
	}
	moves := [][2]string{}
	for _, p := range legacy {
		switch p {
		case legacyRoot:
			moves = append(moves, [2]string{legacyRoot, layout.Root})
		case legacyClaimsFile:
			moves = append(moves, [2]string{legacyClaimsFile, currentClaimsFile})
		}
	}
	if m.exists(legacyGateWorkflow) {
		if m.exists(layout.GateWorkflow) {
			return m.fail(1, "both %s and %s exist; keep one and remove the other, nothing was changed", legacyGateWorkflow, layout.GateWorkflow)
		}
		moves = append(moves, [2]string{legacyGateWorkflow, layout.GateWorkflow})
	}
	if len(moves) == 0 {
		fmt.Fprintf(m.out, "Nothing to do: no %s/, %s or %s here.\n", legacyRoot, legacyClaimsFile, legacyGateWorkflow)
		return 0
	}
	status, err := m.git("status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return m.fail(3, "%v", err)
	}
	if strings.TrimSpace(status) != "" {
		return m.fail(1, "the work tree has uncommitted changes; commit or set them aside first, nothing was changed")
	}
	for _, mv := range moves {
		if tracked, err := m.git("ls-files", "--", mv[0]); err != nil {
			return m.fail(3, "%v", err)
		} else if strings.TrimSpace(tracked) == "" {
			return m.fail(1, "%s is not tracked by git; add and commit it first, nothing was changed", mv[0])
		}
	}
	verb := "moved"
	if m.dry {
		verb = "would move"
	}
	for _, mv := range moves {
		if !m.dry {
			if _, err := m.git("mv", "--", mv[0], mv[1]); err != nil {
				return m.fail(3, "%v", err)
			}
		}
		fmt.Fprintf(m.out, "  [%s] %s -> %s\n", verb, mv[0], mv[1])
	}
	// The map file keeps its place inside the control folder under its new
	// name. In a dry run the folder has not moved, so it is looked up there.
	oldMap := layout.ControlDir + "/" + legacyMapFile
	mapAt := oldMap
	if m.dry {
		mapAt = legacyRoot + strings.TrimPrefix(oldMap, layout.Root)
	}
	if m.exists(mapAt) {
		if !m.dry {
			if _, err := m.git("mv", "--", oldMap, layout.ThrockenMD); err != nil {
				return m.fail(3, "%v", err)
			}
		}
		fmt.Fprintf(m.out, "  [%s] %s -> %s\n", verb, mapAt, layout.ThrockenMD)
	}
	// Names inside the files the scaffold wrote.
	files := append([]string{layout.Config, layout.GateWorkflow, currentClaimsFile}, migrateFiles...)
	for _, rel := range files {
		src := rel
		if m.dry {
			// Nothing moved, so read each file where it still is.
			for _, mv := range moves {
				if rel == mv[1] || strings.HasPrefix(rel, mv[1]+"/") {
					src = mv[0] + strings.TrimPrefix(rel, mv[1])
				}
			}
		}
		n, err := m.rewrite(src, rel == layout.Config)
		if err != nil {
			return m.fail(3, "%v", err)
		}
		if n > 0 {
			word := "rewrote"
			if m.dry {
				word = "would rewrite"
			}
			fmt.Fprintf(m.out, "  [%s] %s (%d names)\n", word, rel, n)
		}
	}
	if m.dry {
		fmt.Fprintln(m.out, "Dry run: nothing was changed.")
		return 0
	}
	fmt.Fprintf(m.out, "Moved to %s/. The change is staged, not committed.\n", layout.Root)
	fmt.Fprintln(m.out, "Next: commit it, then run throcken upgrade --apply (it needs a clean tree, and re-renders the gate workflow and")
	fmt.Fprintln(m.out, "the managed files from this build), and commit that too. Both commits go in one pull request.")
	fmt.Fprintf(m.out, "Then copy the refs once the change has merged: throcken migrate --refs\n")
	return 0
}

// leftovers moves the untracked files a checkout still holds under the old
// folder to the same place under the current one, after the tracked files
// moved in a commit. A file that already exists at its new place is left
// where it is. Worktrees are moved with git worktree move, so git keeps
// track of them. The old folder is removed once it is empty.
func (m migrator) leftovers() int {
	oldRoot := filepath.Join(m.root, legacyRoot)
	newRoot := filepath.Join(m.root, layout.Root)
	oldTrees := filepath.Join(oldRoot, filepath.Base(layout.Worktrees))
	var moved, kept int
	verb := "moved"
	if m.dry {
		verb = "would move"
	}
	if entries, err := os.ReadDir(oldTrees); err == nil {
		for _, e := range entries {
			from := filepath.Join(oldTrees, e.Name())
			to := filepath.Join(m.root, filepath.FromSlash(layout.Worktrees), e.Name())
			rel := legacyRoot + "/" + filepath.Base(layout.Worktrees) + "/" + e.Name()
			if _, err := os.Lstat(to); err == nil {
				fmt.Fprintf(m.errw, "  [kept] %s: %s/%s already exists\n", rel, layout.Worktrees, e.Name())
				kept++
				continue
			}
			if !m.dry {
				if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
					return m.fail(3, "%v", err)
				}
				if _, err := m.git("worktree", "move", from, to); err != nil {
					// Not a registered worktree: an ordinary folder moves as one.
					if err := os.Rename(from, to); err != nil {
						fmt.Fprintf(m.errw, "  [kept] %s: %v\n", rel, err)
						kept++
						continue
					}
				}
			}
			fmt.Fprintf(m.out, "  [%s] %s -> %s/%s\n", verb, rel, layout.Worktrees, e.Name())
			moved++
		}
	}
	err := filepath.WalkDir(oldRoot, func(p string, d iofs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p == oldTrees {
				return iofs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(oldRoot, p)
		if err != nil {
			return err
		}
		to := filepath.Join(newRoot, rel)
		shown := legacyRoot + "/" + filepath.ToSlash(rel)
		if _, err := os.Lstat(to); err == nil {
			fmt.Fprintf(m.errw, "  [kept] %s: %s/%s already exists\n", shown, layout.Root, filepath.ToSlash(rel))
			kept++
			return nil
		}
		if !m.dry {
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				return err
			}
			if err := os.Rename(p, to); err != nil {
				return err
			}
		}
		fmt.Fprintf(m.out, "  [%s] %s -> %s/%s\n", verb, shown, layout.Root, filepath.ToSlash(rel))
		moved++
		return nil
	})
	if err != nil {
		return m.fail(3, "%v", err)
	}
	if m.dry {
		fmt.Fprintf(m.out, "Dry run: %d untracked files or worktrees would move from %s/ to %s/. Nothing was changed.\n", moved, legacyRoot, layout.Root)
		return 0
	}
	// Remove the folders that are now empty, deepest first. A folder that
	// still holds something stays, and so does everything above it.
	var dirs []string
	_ = filepath.WalkDir(oldRoot, func(p string, d iofs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
	if kept > 0 || m.exists(legacyRoot) {
		return m.fail(1, "moved %d untracked files or worktrees to %s/; %s/ still holds the %d listed above, move or delete them by hand", moved, layout.Root, legacyRoot, kept)
	}
	fmt.Fprintf(m.out, "Moved %d untracked files or worktrees from %s/ to %s/ and removed %s/.\n", moved, legacyRoot, layout.Root, legacyRoot)
	return 0
}

// rewrite replaces the old names in one file and stages it. It returns how
// many names changed. In the config it also renames the top-level section
// that holds the pin. A missing file, a symlink or a file with a NUL byte is
// left alone.
func (m migrator) rewrite(rel string, isConfig bool) (int, error) {
	p := filepath.Join(m.root, filepath.FromSlash(rel))
	st, err := os.Lstat(p)
	if errors.Is(err, iofs.ErrNotExist) || (err == nil && !st.Mode().IsRegular()) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	data, err := os.ReadFile(p)
	if err != nil || bytes.IndexByte(data, 0) >= 0 {
		return 0, err
	}
	s, n := string(data), 0
	for i := 0; i+1 < len(migrateRewrites); i += 2 {
		n += strings.Count(s, migrateRewrites[i])
		s = strings.ReplaceAll(s, migrateRewrites[i], migrateRewrites[i+1])
	}
	if isConfig {
		lines := strings.Split(s, "\n")
		for i, l := range lines {
			if l == "waggle:" || strings.HasPrefix(l, "waggle: ") || strings.HasPrefix(l, "waggle:\t") || strings.HasPrefix(l, "waggle: #") {
				lines[i] = "throcken:" + strings.TrimPrefix(l, "waggle:")
				n++
			}
		}
		s = strings.Join(lines, "\n")
	}
	if n == 0 || m.dry {
		return n, nil
	}
	if err := os.WriteFile(p, []byte(s), st.Mode().Perm()); err != nil {
		return 0, err
	}
	if tracked, err := m.git("ls-files", "--", rel); err != nil {
		return 0, err
	} else if strings.TrimSpace(tracked) != "" {
		if _, err := m.git("add", "--", rel); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// refs copies every ref under the old namespace to the current one, on the
// remote when the repository has one and in this clone otherwise. An old ref
// whose new name already holds another commit is reported and left alone.
func (m migrator) refs(remote string, prune bool) int {
	if remote == "" {
		// A hive names its remote in the config. A repository without that
		// file (claims only, or not moved yet) uses origin when it has one.
		cfg, err := config.Load(filepath.Join(m.root, filepath.FromSlash(layout.Config)))
		switch {
		case err == nil:
			remote = cfg.Forge.Remote
		case errors.Is(err, iofs.ErrNotExist):
			if _, err := m.git("remote", "get-url", "origin"); err == nil {
				remote = "origin"
			}
		default:
			return m.fail(3, "%v", err)
		}
	}
	list := func(prefix string) (map[string]string, error) {
		var out string
		var err error
		if remote != "" {
			out, err = m.git("ls-remote", "--refs", remote, prefix+"*")
		} else {
			out, err = m.git("for-each-ref", "--format=%(objectname)\t%(refname)", prefix)
		}
		if err != nil {
			return nil, err
		}
		refs := map[string]string{}
		for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
			if oid, name, ok := strings.Cut(l, "\t"); ok && strings.HasPrefix(name, prefix) {
				refs[strings.TrimPrefix(name, prefix)] = oid
			}
		}
		return refs, nil
	}
	old, err := list(legacyRefPrefix)
	if err != nil {
		return m.fail(3, "%v", err)
	}
	where := "this clone"
	if remote != "" {
		where = remote
	}
	if len(old) == 0 {
		fmt.Fprintf(m.out, "Nothing to do: no %s* refs on %s.\n", legacyRefPrefix, where)
		return 0
	}
	cur, err := list(currentRefPrefix)
	if err != nil {
		return m.fail(3, "%v", err)
	}
	names := make([]string, 0, len(old))
	for n := range old {
		names = append(names, n)
	}
	sort.Strings(names)
	var copyNames, same, conflicts []string
	for _, n := range names {
		switch have, ok := cur[n]; {
		case !ok:
			copyNames = append(copyNames, n)
		case have == old[n]:
			same = append(same, n)
		default:
			conflicts = append(conflicts, n)
			fmt.Fprintf(m.errw, "  [conflict] %s%s and %s%s hold different commits; left alone\n", legacyRefPrefix, n, currentRefPrefix, n)
		}
	}
	if m.dry {
		for _, n := range copyNames {
			fmt.Fprintf(m.out, "  [would copy] %s%s -> %s%s\n", legacyRefPrefix, n, currentRefPrefix, n)
		}
		fmt.Fprintf(m.out, "Dry run on %s: %d to copy, %d already copied, %d in conflict. Nothing was changed.\n", where, len(copyNames), len(same), len(conflicts))
		return 0
	}
	if len(copyNames) > 0 {
		if remote != "" {
			// The objects come from the remote first, under a scratch
			// namespace that is removed again below.
			const scratch = "refs/throcken-migrate/"
			if _, err := m.git("fetch", "--quiet", "--no-tags", remote, "+"+legacyRefPrefix+"*:"+scratch+"*"); err != nil {
				return m.fail(3, "%v", err)
			}
			defer func() {
				out, _ := m.git("for-each-ref", "--format=%(refname)", scratch)
				for _, r := range strings.Fields(out) {
					_, _ = m.git("update-ref", "-d", r)
				}
			}()
			args := []string{"push", "--quiet", "--atomic"}
			for _, n := range copyNames {
				// An empty expected value means the push fails if the name appeared meanwhile.
				args = append(args, "--force-with-lease="+currentRefPrefix+n+":")
			}
			args = append(args, remote)
			for _, n := range copyNames {
				args = append(args, old[n]+":"+currentRefPrefix+n)
			}
			if _, err := m.git(args...); err != nil {
				return m.fail(3, "%v", err)
			}
		} else {
			for _, n := range copyNames {
				if _, err := m.git("update-ref", currentRefPrefix+n, old[n], strings.Repeat("0", len(old[n]))); err != nil {
					return m.fail(3, "%v", err)
				}
			}
		}
	}
	// Check every copy against a fresh listing before anything is deleted.
	cur, err = list(currentRefPrefix)
	if err != nil {
		return m.fail(3, "%v", err)
	}
	var checked []string
	for _, n := range names {
		if cur[n] == old[n] {
			checked = append(checked, n)
		}
	}
	for _, n := range copyNames {
		if cur[n] == old[n] {
			fmt.Fprintf(m.out, "  [copied] %s%s -> %s%s\n", legacyRefPrefix, n, currentRefPrefix, n)
		}
	}
	fmt.Fprintf(m.out, "%d of %d refs are under %s on %s with the same commits (%d copied now, %d already there).\n",
		len(checked), len(names), currentRefPrefix, where, len(copyNames), len(same))
	if prune && len(checked) > 0 {
		if remote != "" {
			args := []string{"push", "--quiet", "--atomic"}
			for _, n := range checked {
				// Delete only if the old ref still holds the commit that was copied.
				args = append(args, "--force-with-lease="+legacyRefPrefix+n+":"+old[n])
			}
			args = append(args, remote)
			for _, n := range checked {
				args = append(args, ":"+legacyRefPrefix+n)
			}
			if _, err := m.git(args...); err != nil {
				return m.fail(3, "%v", err)
			}
		} else {
			for _, n := range checked {
				if _, err := m.git("update-ref", "-d", legacyRefPrefix+n, old[n]); err != nil {
					return m.fail(3, "%v", err)
				}
			}
		}
		fmt.Fprintf(m.out, "Deleted %d old refs under %s on %s.\n", len(checked), legacyRefPrefix, where)
	} else if !prune {
		fmt.Fprintf(m.out, "The old refs under %s were kept. Delete them with --prune once nothing reads them.\n", legacyRefPrefix)
	}
	if len(conflicts) > 0 || len(checked) != len(names)-len(conflicts) {
		return m.fail(1, "%d refs were not copied", len(names)-len(checked))
	}
	return 0
}

// legacyRefusal returns the message for a command run in a repository that
// still uses the old names, or "" when the command may run. The gate, migrate
// and the commands that need no repository are exempt.
func legacyRefusal(command string, rest []string) string {
	switch command {
	case "gate", "migrate", "version", "hook", "launch", "hives", "telemetry", "newrepo":
		return ""
	}
	dir := "."
	for i, a := range rest {
		switch {
		case (a == "--repo" || a == "-repo") && i+1 < len(rest):
			dir = rest[i+1]
		case strings.HasPrefix(a, "--repo="):
			dir = strings.TrimPrefix(a, "--repo=")
		case strings.HasPrefix(a, "-repo="):
			dir = strings.TrimPrefix(a, "-repo=")
		}
	}
	root, err := repoRoot(dir)
	if err != nil {
		return ""
	}
	legacy, both := legacyState(root)
	switch {
	case len(both) > 0:
		return fmt.Sprintf("throcken %s: both %s exist in %s.\nRun throcken migrate here: it moves the untracked files a checkout keeps under %s/ after the move, and stops if tracked files are still there.", command, strings.Join(both, ", both "), root, legacyRoot)
	case len(legacy) > 0:
		return fmt.Sprintf("throcken %s: this repository still uses %s from before the rename to Throcken.\nRun throcken migrate here to move it, or keep using the waggle binary in this repository until it moves.", command, strings.Join(legacy, " and "))
	}
	return ""
}
