// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/throcken-sh/throcken/internal/claims"
)

// pullPageSize is how many pull request bodies one GraphQL page requests.
// GitHub caps a body at commentBodyMax characters, and JSON may encode each
// character as a 6-byte \uXXXX escape. One page plus commentPageWrapper must
// stay within maxBody (github_transport.go), as for comments. At most
// pullMaxPages pages are read; past that the list is Truncated.
const (
	pullPageSize = 2
	pullMaxPages = 50
	// pullBodyMax is the longest PR body kept; the rest is cut.
	pullBodyMax = 4096
)

// pullsQuery is built from pullPageSize so the request and the cap test cannot
// drift.
var pullsQuery = fmt.Sprintf(`query($owner: String!, $name: String!, $cursor: String) {
  repository(owner: $owner, name: $name) {
    pullRequests(states: MERGED, orderBy: {field: UPDATED_AT, direction: DESC}, first: %d, after: $cursor) {
      pageInfo { hasNextPage endCursor }
      nodes { number mergedAt updatedAt headRefName body author { login } }
    }
  }
}`, pullPageSize)

// PullSummary is a merged pull request as the sweep reads it. Body is cut to
// 4096 bytes and Branch (the head branch) to claims.MaxBranchBytes.
type PullSummary struct {
	Number   int
	Author   string
	Branch   string
	MergedAt time.Time
	Body     string
}

// PullList is the merged pull requests of a window. Truncated is true when the
// page limit cut the read short.
type PullList struct {
	Pulls     []PullSummary
	Truncated bool
}

// PullLister is implemented by a forge that can list merged pull requests.
// Only the github forge does.
type PullLister interface {
	MergedSince(ctx context.Context, since time.Time) (PullList, error)
}

type pullsResponse struct {
	Errors []any `json:"errors"`
	Data   struct {
		Repository *struct {
			PullRequests struct {
				PageInfo struct {
					HasNextPage bool    `json:"hasNextPage"`
					EndCursor   *string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []struct {
					Number    int     `json:"number"`
					MergedAt  *string `json:"mergedAt"`
					UpdatedAt *string `json:"updatedAt"`
					Body      string  `json:"body"`
					Branch    string  `json:"headRefName"`
					Author    *struct {
						Login string `json:"login"`
					} `json:"author"`
				} `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"repository"`
	} `json:"data"`
}

// MergedSince lists the pull requests merged at or after since, newest update
// first, from at most pullMaxPages pages of the merged list. It stops at the
// first page whose last item was last updated before since. Errors carry no
// GitHub text and no body.
func (g *github) MergedSince(ctx context.Context, since time.Time) (PullList, error) {
	var list PullList
	cursor := (*string)(nil)
	for page := 1; ; page++ {
		in := map[string]any{"query": pullsQuery, "variables": map[string]any{
			"owner": g.owner, "name": g.repo, "cursor": cursor}}
		var out pullsResponse
		if _, err := g.t.do(ctx, "POST", "/graphql", in, &out); err != nil {
			var ae *apiError
			if errors.As(err, &ae) {
				return PullList{}, fmt.Errorf("forge: merged pull requests: %w", &StatusError{Status: ae.Status})
			}
			return PullList{}, errors.New("forge: merged pull requests: read failed")
		}
		if len(out.Errors) > 0 {
			return PullList{}, errors.New("forge: merged pull requests: GraphQL returned errors")
		}
		if out.Data.Repository == nil {
			return PullList{}, errors.New("forge: merged pull requests: no such repository")
		}
		prs := out.Data.Repository.PullRequests
		for _, n := range prs.Nodes {
			if n.MergedAt == nil {
				continue
			}
			merged, err := time.Parse(time.RFC3339, *n.MergedAt)
			if err != nil || merged.Before(since) {
				continue
			}
			p := PullSummary{Number: n.Number, MergedAt: merged.UTC(), Body: cutBody(n.Body),
				Branch: claims.CapText(n.Branch, claims.MaxBranchBytes)}
			if n.Author != nil {
				p.Author = n.Author.Login
			}
			list.Pulls = append(list.Pulls, p)
		}
		pi := prs.PageInfo
		if !pi.HasNextPage {
			return list, nil
		}
		if k := len(prs.Nodes); k > 0 && prs.Nodes[k-1].UpdatedAt != nil {
			if u, err := time.Parse(time.RFC3339, *prs.Nodes[k-1].UpdatedAt); err == nil && u.Before(since) {
				return list, nil
			}
		}
		if page >= pullMaxPages {
			list.Truncated = true
			return list, nil
		}
		if pi.EndCursor == nil || *pi.EndCursor == "" || len(*pi.EndCursor) >= maxCursorSize {
			return PullList{}, errors.New("forge: merged pull requests: bad page cursor")
		}
		cursor = pi.EndCursor
	}
}

// cutBody keeps at most pullBodyMax bytes, without a split character.
func cutBody(s string) string {
	if len(s) <= pullBodyMax {
		return s
	}
	s = s[:pullBodyMax]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// NewTokenPullLister returns a PullLister for repository ("owner/repo") that
// talks to apiBase with token and never runs gh.
func NewTokenPullLister(repository, token, apiBase string) (PullLister, error) {
	owner, repo, ok := strings.Cut(repository, "/")
	if !ok || !ownerPattern.MatchString(owner) || !repoPattern.MatchString(repo) {
		return nil, fmt.Errorf("forge: repository must be owner/repo: %w", ErrForgeRemote)
	}
	if token == "" {
		return nil, fmt.Errorf("forge: no token: %w", ErrNoForgeAuth)
	}
	return &github{t: &tokenTransport{base: apiBase, token: token, client: tokenClient()},
		owner: owner, repo: repo, repoAPI: "/repos/" + owner + "/" + repo}, nil
}
