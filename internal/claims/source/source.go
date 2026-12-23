// SPDX-License-Identifier: Apache-2.0

// Package source reads the tasks `throcken next` may offer, always from a commit
// of the remote default branch and never from a working tree, and puts them in
// the bucketed order of the claims layer. It writes nothing and makes no claim
// decision: a caller drops what a live claim holds or overlaps.
package source

import (
	"context"
	"errors"
	"slices"

	"github.com/throcken-sh/throcken/internal/claims"
)

// Caps on what one source reads.
const (
	MaxFileBytes        = 65536
	MaxFrontMatterBytes = 16384
	MaxLineBytes        = 4096
	MaxListItems        = 100
	MaxDirEntries       = 5000
	MaxSkips            = 200
	MaxLabels           = 50
	MaxLabelBytes       = 100
)

const (
	maxPathBytes      = 255
	maxTitleBytes     = 120
	maxRefBytes       = 200
	maxReferences     = 10
	maxReferenceBytes = 200
)

// Skip reasons. Reasons never hold file or issue text.
const (
	SkipNoID           = "no-id"
	SkipBadFrontMatter = "bad-front-matter"
	SkipTooLarge       = "too-large"
	SkipNotRegular     = "not-regular"
	SkipDuplicateID    = "duplicate-id"
	SkipUnreadable     = "unreadable"
	SkipBadName        = "bad-name"
	SkipTooMany        = "too-many"
	SkipBadFolder      = "bad-folder"
	SkipBadStage       = "bad-stage"
)

// Task is one task next may offer. Paths is nil when the paths are not known.
type Task struct {
	claims.Candidate
	Title      string
	Paths      []string
	File       string
	Number     int
	References []string
	// Labels are Backlog.md labels or issue label names: at most MaxLabels,
	// each at most MaxLabelBytes bytes.
	Labels []string
}

// Skip is a malformed thing that was left out. Ref is a repo path or #<n>.
type Skip struct {
	Source, Ref, Reason string
}

// Result is what one source, or Gather, returns.
type Result struct {
	Tasks     []Task
	Skipped   []Skip
	Truncated bool
}

// Source reads tasks. An error means the source could not be read at all; a
// bad task is a Skip.
type Source interface {
	Name() string
	Read(ctx context.Context) (Result, error)
}

// addSkip records a skip, or sets Truncated once MaxSkips is reached.
func (r *Result) addSkip(source, ref, reason string) {
	if len(r.Skipped) >= MaxSkips {
		r.Truncated = true
		return
	}
	r.Skipped = append(r.Skipped, Skip{Source: source, Ref: claims.CapText(ref, maxRefBytes), Reason: reason})
}

// Order sorts tasks in place with claims.CompareCandidates.
func Order(tasks []Task, sources []string) {
	slices.SortStableFunc(tasks, func(a, b Task) int {
		return claims.CompareCandidates(a.Candidate, b.Candidate, sources)
	})
}

// Gather reads every source, merges the results and orders the tasks. A source
// that fails does not hide the others: its error, prefixed with its name, is
// joined into the returned error.
func Gather(ctx context.Context, srcs []Source, order []string) (Result, error) {
	var out Result
	var errs []error
	for _, s := range srcs {
		r, err := s.Read(ctx)
		if err != nil {
			errs = append(errs, errors.New(s.Name()+": "+err.Error()))
		}
		out.Tasks = append(out.Tasks, r.Tasks...)
		for _, k := range r.Skipped {
			if len(out.Skipped) >= MaxSkips {
				out.Truncated = true
				break
			}
			out.Skipped = append(out.Skipped, k)
		}
		out.Truncated = out.Truncated || r.Truncated
	}
	Order(out.Tasks, order)
	return out, errors.Join(errs...)
}

// asciiLower lower-cases A to Z only.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}
