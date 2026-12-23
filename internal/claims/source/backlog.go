// SPDX-License-Identifier: Apache-2.0

package source

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/throcken-sh/throcken/internal/claims"
)

// BacklogConfig is the folder in use and the settings Backlog.md keeps in its
// config file.
type BacklogConfig struct {
	Folder        string
	Statuses      []string
	DefaultStatus string
	TaskPrefix    string
	Priorities    []string
}

func defaultBacklogConfig(folder string) BacklogConfig {
	st := []string{"To Do", "In Progress", "Done"}
	return BacklogConfig{Folder: folder, Statuses: st, DefaultStatus: st[0]}
}

var backlogFolders = [...]string{"backlog", ".backlog"}

// validBacklogDir is the rule for a backlog_directory value.
func validBacklogDir(d string) bool {
	if d == "" || len(d) > maxPathBytes {
		return false
	}
	segs := strings.Split(d, "/")
	if len(segs) > 3 {
		return false
	}
	for _, s := range segs {
		if s == "" || s == "." || s == ".." || asciiLower(s) == ".git" || asciiLower(s) == ".throcken" {
			return false
		}
		for i := 0; i < len(s); i++ {
			c := s[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
				c == '.' || c == '_' || c == '-') {
				return false
			}
		}
	}
	return true
}

// readEntry reads one named regular file of entries, within the caps.
func readEntry(t Tree, entries []Entry, names ...string) (Entry, []byte, bool, error) {
	for _, n := range names {
		for _, e := range entries {
			if e.Name != n {
				continue
			}
			if e.Kind != KindFile {
				return e, nil, true, ErrNotFound
			}
			b, err := t.Read(e)
			return e, b, true, err
		}
	}
	return Entry{}, nil, false, nil
}

// parseYAMLFile parses a config file, which may or may not carry "---" lines.
func parseYAMLFile(b []byte) (FrontMatter, error) {
	if !strings.HasPrefix(string(b), "---") {
		b = append(append([]byte("---\n"), b...), "\n---\n"...)
	}
	// A refused value only matters for the keys the caller asks for.
	return ParseFrontMatter(b)
}

func hasDir(entries []Entry, name string) bool {
	for _, e := range entries {
		if e.Name == name && e.Kind == KindDir {
			return true
		}
	}
	return false
}

// ResolveBacklog finds the Backlog.md folder and its config. false with a nil
// error means the repository has none.
func ResolveBacklog(t Tree) (BacklogConfig, bool, []Skip, error) {
	var skips []Skip
	root, err := t.ReadDir("")
	if err != nil {
		return BacklogConfig{}, false, nil, err
	}
	listing := map[string][]Entry{}
	list := func(dir string) ([]Entry, error) {
		if e, ok := listing[dir]; ok {
			return e, nil
		}
		e, err := t.ReadDir(dir)
		if errors.Is(err, ErrNotFound) {
			e, err = nil, nil
		}
		listing[dir] = e
		return e, err
	}
	pick := func(folder string) (BacklogConfig, bool, error) {
		cfg := defaultBacklogConfig(folder)
		entries, err := list(folder)
		if err != nil {
			return cfg, false, err
		}
		e, data, found, err := readEntry(t, entries, "config.yml", "config.yaml")
		if !found {
			return cfg, true, nil
		}
		ref := folder + "/" + e.Name
		if err != nil {
			skips = append(skips, Skip{Source: claims.SourceBacklog, Ref: claims.CapText(ref, maxRefBytes), Reason: SkipUnreadable})
			return cfg, true, nil
		}
		fm, perr := parseYAMLFile(data)
		bad := !fm.usable() || perr != nil && (fm.refused("statuses") || fm.refused("default_status") ||
			fm.refused("task_prefix") || fm.refused("priorities"))
		if bad {
			skips = append(skips, Skip{Source: claims.SourceBacklog, Ref: claims.CapText(ref, maxRefBytes), Reason: SkipUnreadable})
			return cfg, true, nil
		}
		if l, ok := fm.List("statuses"); ok && len(l) > 0 {
			cfg.Statuses, cfg.DefaultStatus = l, l[0]
		}
		if s, ok := fm.Scalar("default_status"); ok && s != "" {
			cfg.DefaultStatus = s
		}
		cfg.TaskPrefix, _ = fm.Scalar("task_prefix")
		cfg.Priorities, _ = fm.List("priorities")
		return cfg, true, nil
	}

	// 1: a folder holding a config file.
	for _, f := range backlogFolders {
		if !hasDir(root, f) {
			continue
		}
		entries, err := list(f)
		if err != nil {
			return BacklogConfig{}, false, nil, err
		}
		if hasFile(entries, "config.yml") || hasFile(entries, "config.yaml") {
			cfg, ok, err := pick(f)
			return cfg, ok, skips, err
		}
	}
	// 2: backlog.config.yml names a folder.
	if e, data, found, err := readEntry(t, root, "backlog.config.yml"); found {
		if err == nil {
			if fm, perr := parseYAMLFile(data); fm.usable() && !(perr != nil && fm.refused("backlog_directory")) {
				if d, ok := fm.Scalar("backlog_directory"); ok {
					if !validBacklogDir(d) {
						skips = append(skips, Skip{Source: claims.SourceBacklog, Ref: claims.CapText(e.Name, maxRefBytes), Reason: SkipBadFolder})
					} else if entries, err := list(d); err != nil {
						return BacklogConfig{}, false, nil, err
					} else if entries != nil {
						cfg, ok, err := pick(d)
						return cfg, ok, skips, err
					}
				}
			}
		}
	}
	// 3: the first folder that holds tasks/.
	for _, f := range backlogFolders {
		if !hasDir(root, f) {
			continue
		}
		entries, err := list(f)
		if err != nil {
			return BacklogConfig{}, false, nil, err
		}
		if hasDir(entries, "tasks") {
			cfg, ok, err := pick(f)
			return cfg, ok, skips, err
		}
	}
	return BacklogConfig{}, false, skips, nil
}

func hasFile(entries []Entry, name string) bool {
	for _, e := range entries {
		if e.Name == name && e.Kind == KindFile {
			return true
		}
	}
	return false
}

type backlog struct{ t Tree }

// NewBacklog reads the tasks of the repository's Backlog.md folder.
func NewBacklog(t Tree) Source { return backlog{t} }

func (backlog) Name() string { return claims.SourceBacklog }

// parsedTask is one task file that parsed.
type parsedTask struct {
	task    Task
	status  string
	deps    []string
	file    string
	idLower string
}

func goodName(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (b backlog) Read(ctx context.Context) (Result, error) {
	var res Result
	cfg, ok, skips, err := ResolveBacklog(b.t)
	if err != nil {
		return Result{}, errors.New("backlog folder could not be read")
	}
	for _, k := range skips {
		res.addSkip(k.Source, k.Ref, k.Reason)
	}
	if !ok {
		return res, nil
	}
	tasksDir := cfg.Folder + "/tasks"
	entries, err := b.t.ReadDir(tasksDir)
	if err != nil {
		return res, errors.New("backlog tasks directory could not be read")
	}
	if len(entries) > MaxDirEntries {
		entries = entries[:MaxDirEntries]
		res.addSkip(claims.SourceBacklog, tasksDir, SkipTooMany)
	}
	var parsed []parsedTask
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if e.Kind == KindDir || !strings.HasSuffix(e.Name, ".md") {
			continue
		}
		path := tasksDir + "/" + e.Name
		p, reason := b.readTask(e, path, cfg)
		if reason != "" {
			res.addSkip(claims.SourceBacklog, path, reason)
			continue
		}
		parsed = append(parsed, p)
	}
	// Two files with one key are both left out.
	count := map[string]int{}
	for _, p := range parsed {
		count[p.task.Key]++
	}
	finished := map[string]bool{}
	last := ""
	if n := len(cfg.Statuses); n > 0 {
		last = cfg.Statuses[n-1]
	}
	var offered []parsedTask
	for _, p := range parsed {
		if count[p.task.Key] > 1 {
			res.addSkip(claims.SourceBacklog, p.file, SkipDuplicateID)
			continue
		}
		if asciiLower(p.status) == asciiLower(last) {
			finished[p.idLower] = true
		}
		if asciiLower(p.status) == asciiLower(cfg.DefaultStatus) {
			offered = append(offered, p)
		}
	}
	needDone := false
	for _, p := range offered {
		needDone = needDone || len(p.deps) > 0
	}
	if needDone {
		b.readCompleted(ctx, cfg.Folder+"/completed", finished, &res)
	}
	for _, p := range offered {
		if allFinished(p.deps, finished) {
			res.Tasks = append(res.Tasks, p.task)
		}
	}
	return res, nil
}

func allFinished(deps []string, finished map[string]bool) bool {
	for _, d := range deps {
		if !finished[asciiLower(strings.TrimSpace(d))] {
			return false
		}
	}
	return true
}

// readTask reads one task file; a non-empty reason means it is skipped.
func (b backlog) readTask(e Entry, path string, cfg BacklogConfig) (parsedTask, string) {
	switch {
	case !goodName(e.Name):
		return parsedTask{}, SkipBadName
	case e.Kind != KindFile:
		return parsedTask{}, SkipNotRegular
	case e.Size > MaxFileBytes:
		return parsedTask{}, SkipTooLarge
	}
	data, err := b.t.Read(e)
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return parsedTask{}, SkipTooLarge
		}
		return parsedTask{}, SkipUnreadable
	}
	fm, perr := ParseFrontMatter(data)
	if !fm.usable() {
		return parsedTask{}, SkipBadFrontMatter
	}
	if perr != nil {
		for _, k := range []string{"id", "status", "dependencies", "priority", "ordinal"} {
			if fm.refused(k) {
				return parsedTask{}, SkipBadFrontMatter
			}
		}
	}
	id, _ := fm.Scalar("id")
	if id == "" {
		return parsedTask{}, SkipNoID
	}
	key, err := claims.KeyFor(claims.SourceBacklog, id)
	if err != nil {
		return parsedTask{}, SkipNoID
	}
	status, _ := fm.Scalar("status")
	priority, _ := fm.Scalar("priority")
	title, _ := fm.Scalar("title")
	deps, ok := fm.List("dependencies")
	if !ok {
		if d, isScalar := fm.Scalar("dependencies"); isScalar && d != "" {
			deps = []string{d}
		}
	}
	t := Task{
		Candidate: claims.Candidate{
			Key: key, Source: claims.SourceBacklog, ID: id,
			Bucket:  claims.BacklogBucket(priority, cfg.Priorities),
			Ordinal: parseOrdinal(fm),
		},
		Title: claims.CapText(title, maxTitleBytes),
		File:  path,
	}
	if l, ok := fm.List("labels"); ok {
		t.Labels = capLabels(l)
	}
	if refs, ok := fm.List("references"); ok {
		for _, r := range refs {
			if len(t.References) == maxReferences {
				break
			}
			t.References = append(t.References, claims.CapText(r, maxReferenceBytes))
		}
	}
	return parsedTask{task: t, status: status, deps: deps, file: path, idLower: asciiLower(id)}, ""
}

func parseOrdinal(fm FrontMatter) *float64 {
	s, ok := fm.Scalar("ordinal")
	if !ok {
		return nil
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

// readCompleted adds the ids of the files in completed/ to finished.
func (b backlog) readCompleted(ctx context.Context, dir string, finished map[string]bool, res *Result) {
	entries, err := b.t.ReadDir(dir)
	if errors.Is(err, ErrNotFound) {
		return
	}
	if err != nil {
		res.addSkip(claims.SourceBacklog, dir, SkipUnreadable)
		return
	}
	entries = entries[:min(len(entries), MaxDirEntries)]
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		if e.Kind != KindFile || !strings.HasSuffix(e.Name, ".md") || e.Size > MaxFileBytes {
			continue
		}
		data, err := b.t.Read(e)
		if err != nil {
			continue
		}
		if fm, _ := ParseFrontMatter(data); fm.usable() {
			if id, ok := fm.Scalar("id"); ok && id != "" {
				finished[asciiLower(id)] = true
			}
		}
	}
}
