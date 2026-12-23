// SPDX-License-Identifier: Apache-2.0

package source

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/forge"
)

const (
	maxPathsLineBytes = 2048
	windowMarker      = "<!-- throcken:task key="
	windowLabel       = "throcken-task"
	blockedLabel      = "blocked"
	maxIssueNumber    = 999999999
)

// IssueLister is what the issue reader needs; forge.IssueLister satisfies it.
type IssueLister interface {
	OpenIssues(ctx context.Context) (forge.IssueList, error)
}

type issues struct{ l IssueLister }

// NewIssues reads the open, unassigned issues a task may come from.
func NewIssues(l IssueLister) Source { return issues{l} }

func (issues) Name() string { return claims.SourceGitHub }

func (s issues) Read(ctx context.Context) (Result, error) {
	list, err := s.l.OpenIssues(ctx)
	if err != nil {
		// No text of the error is kept: it could carry issue text.
		return Result{}, errors.New("github issues could not be read")
	}
	res := Result{Truncated: list.Truncated}
	for _, is := range list.Issues {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if t, ok := issueTask(is); ok {
			res.Tasks = append(res.Tasks, t)
		}
	}
	return res, nil
}

// issueTask is the task of one issue; ok is false when it is not offered.
func issueTask(is forge.Issue) (Task, bool) {
	if is.Number < 1 || is.Number > maxIssueNumber || len(is.Assignees) > 0 {
		return Task{}, false
	}
	// A hiding label counts wherever it sits in the list.
	for _, l := range is.Labels {
		if lc := asciiLower(l); lc == blockedLabel || lc == windowLabel {
			return Task{}, false
		}
	}
	body := is.Body
	if len(body) > MaxFileBytes {
		body = body[:MaxFileBytes]
	}
	if hasWindowLine(body) {
		return Task{}, false
	}
	id := strconv.Itoa(is.Number)
	key, err := claims.KeyFor(claims.SourceGitHub, id)
	if err != nil {
		return Task{}, false
	}
	labels := capLabels(is.Labels)
	return Task{
		Candidate: claims.Candidate{
			Key: key, Source: claims.SourceGitHub, ID: id,
			Bucket:    claims.IssueBucket(labels),
			CreatedAt: is.CreatedAt,
		},
		Title:  claims.CapText(is.Title, maxTitleBytes),
		Paths:  issuePaths(body),
		Number: is.Number,
		Labels: labels,
	}, true
}

// capLabels keeps the first MaxLabels labels and drops any over MaxLabelBytes.
// It returns nil when none is left.
func capLabels(in []string) []string {
	var out []string
	for _, l := range in[:min(len(in), MaxLabels)] {
		if len(l) <= MaxLabelBytes {
			out = append(out, l)
		}
	}
	return out
}

// eachLine calls f with every line of s, without its line end, until f
// returns true.
func eachLine(s string, f func(string) bool) {
	for s != "" {
		line, rest, _ := strings.Cut(s, "\n")
		if f(strings.TrimSuffix(line, "\r")) {
			return
		}
		s = rest
	}
}

// hasWindowLine reports whether a body line starts the marker of a Throcken
// window issue.
func hasWindowLine(body string) bool {
	found := false
	eachLine(body, func(l string) bool {
		found = strings.HasPrefix(strings.TrimLeft(l, " \t"), windowMarker)
		return found
	})
	return found
}

// issuePaths reads the first body line that starts with "Paths:" at column 0.
// Any failure gives nil, never an error.
func issuePaths(body string) []string {
	var paths []string
	eachLine(body, func(l string) bool {
		if len(l) < len("paths:") || asciiLower(l[:len("paths:")]) != "paths:" {
			return false
		}
		if len(l) <= maxPathsLineBytes {
			parts := strings.Split(l[len("paths:"):], ",")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			if p, err := claims.NormalizePaths(parts); err == nil && len(p) > 0 {
				paths = p
			}
		}
		return true
	})
	return paths
}
