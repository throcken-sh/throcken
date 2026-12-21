// SPDX-License-Identifier: Apache-2.0

package launch

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const (
	// Marker separates the task from the clause section. The last marker wins.
	Marker  = "Standing rules:"
	minTask = 12
)

// Clause is one default line in a launch template.
type Clause struct {
	ID        string   `json:"id"`
	Rule      string   `json:"rule"`
	Text      string   `json:"text"`
	Require   string   `json:"require"`
	Kinds     []string `json:"kinds"`
	KindsFrom string   `json:"kinds_from"`
	Repos     []string `json:"repos"`
	Review    bool     `json:"review"`
}

// Template is a version 1 launch template.
type Template struct {
	File           string
	Doc            string   `json:"_doc"`
	Version        int      `json:"version"`
	BlockedRepos   []string `json:"blocked_repos"`
	BlockedMessage string   `json:"blocked_message"`
	Hosts          []string `json:"hosts"`
	AccountKinds   []string `json:"account_kinds"`
	Clauses        []Clause `json:"clauses"`
	lists          map[string][]string
}

// Load reads a launch template from path.
func Load(path string) (*Template, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data, path)
}

// Parse reads a launch template from JSON bytes.
func Parse(data []byte, path string) (*Template, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s: invalid JSON", path)
	}
	var t Template
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("%s: expected a launch template object", path)
	}
	if t.Version != 0 && t.Version != 1 {
		return nil, fmt.Errorf("%s: version must be 1", path)
	}
	if len(t.Hosts) == 0 {
		return nil, fmt.Errorf("%s: hosts is required", path)
	}
	if t.Clauses == nil {
		return nil, fmt.Errorf("%s: clauses is required", path)
	}
	t.File = path
	t.lists = map[string][]string{}
	for key, val := range raw {
		var list []string
		if json.Unmarshal(val, &list) == nil {
			t.lists[key] = list
		}
	}
	for i, c := range t.Clauses {
		if c.ID == "" || c.Rule == "" || c.Text == "" || c.Require == "" {
			return nil, fmt.Errorf("%s: clause %d needs id, rule, text and require", path, i)
		}
	}
	return &t, nil
}

func (t *Template) list(name string) []string {
	if t.lists != nil {
		if v, ok := t.lists[name]; ok {
			return v
		}
	}
	switch name {
	case "account_kinds":
		return t.AccountKinds
	case "hosts":
		return t.Hosts
	case "blocked_repos":
		return t.BlockedRepos
	}
	return nil
}

// routeKind maps a launch kind onto the kind the clause selector uses.
// Aliases match the reference lint: pr-review routes to review, and
// security-review routes to review-high-stakes.
func routeKind(kind string) string {
	switch kind {
	case "pr-review":
		return "review"
	case "security-review":
		return "review-high-stakes"
	default:
		return kind
	}
}

func isReviewName(kind string) bool {
	return kind == "review" || strings.HasPrefix(kind, "review-")
}

// IsReview reports whether kind is a review kind, including routed aliases.
func IsReview(kind string) bool {
	return isReviewName(kind) || isReviewName(routeKind(kind))
}

// RepoName returns the last path segment of repo, lowercased.
func RepoName(repo string) string {
	repo = strings.TrimSpace(repo)
	if i := strings.LastIndex(repo, "/"); i >= 0 {
		repo = repo[i+1:]
	}
	return strings.ToLower(repo)
}

func applicable(c Clause, t *Template, kind, repo string) bool {
	kinds := c.Kinds
	if c.KindsFrom != "" {
		kinds = t.list(c.KindsFrom)
	}
	if len(kinds) > 0 && !contains(kinds, kind) {
		return false
	}
	if len(c.Repos) > 0 {
		name := RepoName(repo)
		ok := false
		for _, x := range c.Repos {
			if strings.Contains(name, x) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if c.Review && !IsReview(kind) {
		return false
	}
	return true
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// RequiredIDs returns the clause ids this launch must carry.
func RequiredIDs(t *Template, kind, repo string) []string {
	var ids []string
	for _, c := range t.Clauses {
		if applicable(c, t, kind, repo) {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

func clauseLine(c Clause, item string) string {
	return "- " + strings.ReplaceAll(c.Text, "{item}", item)
}

// Assemble builds the brief: header, task, marker, then every applicable clause.
func Assemble(t *Template, kind, repo, worktree, host string, item int, task string) (string, []string) {
	itemText := fmt.Sprintf("%d", item)
	lines := []string{
		fmt.Sprintf("Item %s. Repo %s. Worktree %s. Host %s. Kind %s.", itemText, repo, worktree, host, kind),
		"",
		strings.TrimSpace(task),
		"",
		Marker,
	}
	var used []string
	for _, c := range t.Clauses {
		if applicable(c, t, kind, repo) {
			lines = append(lines, clauseLine(c, itemText))
			used = append(used, c.ID)
		}
	}
	return strings.Join(lines, "\n") + "\n", used
}

// SplitBrief returns the task part and the clause lines. The last marker wins.
func SplitBrief(brief string) (string, []string) {
	sep := "\n" + Marker + "\n"
	i := strings.LastIndex(brief, sep)
	if i < 0 {
		return brief, nil
	}
	tail := brief[i+len(sep):]
	if tail == "" {
		return brief[:i], nil
	}
	return brief[:i], strings.Split(strings.TrimSuffix(tail, "\n"), "\n")
}
