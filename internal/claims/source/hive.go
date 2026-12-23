// SPDX-License-Identifier: Apache-2.0

package source

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/layout"
)

const (
	hiveStageKey   = "- **Stage:** "
	hiveMaxStage   = 64
	hiveLeasePlain = "- **Lease (rw):** "
	hiveMaxSpans   = 5
)

var hiveStageValues = []string{"backlog", "ready", "in-progress", "done"}

var hiveName = regexp.MustCompile(`^T-[1-9][0-9]{0,5}\.md$`)

type hive struct{ t Tree }

// NewHive returns the source of hive tasks: .throcken/hive/tasks/T-<n>.md files
// with exactly one "- **Stage:** ready" line.
func NewHive(t Tree) Source { return hive{t} }

func (hive) Name() string { return claims.SourceHive }

func (h hive) Read(ctx context.Context) (Result, error) {
	var res Result
	entries, err := h.t.ReadDir(layout.TasksDir)
	if err != nil {
		return res, errors.New("hive tasks directory could not be read")
	}
	if len(entries) > MaxDirEntries {
		entries = entries[:MaxDirEntries]
		res.addSkip(claims.SourceHive, layout.TasksDir, SkipTooMany)
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if e.Kind == KindDir || !hiveName.MatchString(e.Name) {
			continue
		}
		path := layout.TasksDir + "/" + e.Name
		task, offered, reason := h.readTask(e, path)
		if reason != "" {
			res.addSkip(claims.SourceHive, path, reason)
		} else if offered {
			res.Tasks = append(res.Tasks, task)
		}
	}
	return res, nil
}

// readTask reads one task file. A non-empty reason means it is skipped; offered
// is false for a task whose stage is not ready.
func (h hive) readTask(e Entry, path string) (Task, bool, string) {
	switch {
	case e.Kind != KindFile:
		return Task{}, false, SkipNotRegular
	case e.Size > MaxFileBytes:
		return Task{}, false, SkipTooLarge
	}
	data, err := h.t.Read(e)
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return Task{}, false, SkipTooLarge
		}
		return Task{}, false, SkipUnreadable
	}
	id := strings.TrimSuffix(e.Name, ".md")
	key, err := claims.KeyFor(claims.SourceHive, id)
	if err != nil {
		return Task{}, false, SkipBadName
	}
	lines := strings.Split(string(data), "\n")
	stage, ok := hiveStage(lines)
	if !ok {
		return Task{}, false, SkipBadStage
	}
	if stage != "ready" {
		return Task{}, false, ""
	}
	t := Task{
		Candidate: claims.Candidate{Key: key, Source: claims.SourceHive, ID: id, Bucket: claims.BucketNone},
		File:      path,
		Paths:     hivePaths(lines),
	}
	if title, ok := strings.CutPrefix(hiveHeading(lines), "# "+id+": "); ok {
		t.Title = claims.CapText(title, maxTitleBytes)
	}
	return t, true, ""
}

// hiveHeading returns the first line outside a fenced code block that starts
// "# ", or "". A fence opens on a line of three or more backticks or tildes
// (after at most 3 spaces) and closes on one of the same character, at least as
// long; an unclosed fence runs to the end of the file.
func hiveHeading(lines []string) string {
	var fc byte
	n := 0
	for _, l := range lines {
		s := strings.TrimLeft(l, " ")
		if len(l)-len(s) <= 3 && len(s) >= 3 && (s[0] == '`' || s[0] == '~') {
			run := len(s) - len(strings.TrimLeft(s, s[:1]))
			if fc == 0 && run >= 3 {
				fc, n = s[0], run
				continue
			}
			if fc == s[0] && run >= n {
				fc = 0
				continue
			}
		}
		if fc == 0 && strings.HasPrefix(l, "# ") {
			return l
		}
	}
	return ""
}

// hiveStage reads the stage like cmd/throcken taskStage: any line that looks like
// a stage line must be exact, and there must be at most one. ok is false for a
// malformed or repeated stage line. A file with none has an empty stage.
func hiveStage(lines []string) (stage string, ok bool) {
	found := false
	for _, l := range lines {
		c := strings.ToLower(strings.TrimLeft(l, " \t"))
		if !strings.HasPrefix(c, "- **stage") && !strings.HasPrefix(c, "stage:") {
			continue
		}
		v, good := strings.CutPrefix(l, hiveStageKey)
		if !good || len(l) > hiveMaxStage || !slices.Contains(hiveStageValues, v) || found {
			return "", false
		}
		stage, found = v, true
	}
	return stage, true
}

// hivePaths returns the known paths of the one plain lease line, or nil.
func hivePaths(lines []string) []string {
	var line string
	n := 0
	for _, l := range lines {
		if rest, ok := strings.CutPrefix(l, hiveLeasePlain); ok {
			line = rest
			n++
		}
	}
	if n != 1 {
		return nil
	}
	parts := strings.Split(line, "`")
	var spans []string
	for i := 1; i+1 < len(parts); i += 2 {
		spans = append(spans, parts[i])
	}
	if len(spans) == 0 || len(spans) > hiveMaxSpans {
		return nil
	}
	paths, err := claims.NormalizePaths(spans)
	if err != nil || len(paths) == 0 {
		return nil
	}
	return paths
}
