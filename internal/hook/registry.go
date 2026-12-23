// SPDX-License-Identifier: Apache-2.0

package hook

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/throcken-sh/throcken/internal/rules"
)

// Pattern matches a simple command containing any one of the named arguments.
type Pattern struct {
	Finding    `json:"-"`
	Command    string   `json:"command"`
	Subcommand string   `json:"subcommand"`
	ArgsAny    []string `json:"args_any"`
}

// Evaluate binds enforced hook checks to their registry IDs and messages.
// The two generic checks also run without a project registry.
func Evaluate(command string, reg rules.Registry) (*Finding, error) {
	var policy Policy
	bindings := map[string]Finding{}
	for _, r := range reg.Rules {
		if r.String("class") != "a" || r.String("status") != "enforced" {
			continue
		}
		check := reg.Checks[r.String("check")]
		name, ok := strings.CutPrefix(check.String("impl"), "hook:")
		if !ok {
			continue
		}
		f := Finding{r.String("id"), check.String("message")}
		bad := fmt.Errorf("invalid or duplicate hook check for %s", f.Rule)
		if _, exists := bindings[name]; exists {
			return nil, bad
		}
		switch name {
		case "raw-worker-start", "update-branch":
		case "apply-wrong-role":
			policy.ApplyAssign = check.String("apply_assign")
			if k, v, ok := strings.Cut(policy.ApplyAssign, "="); !ok || k == "" || v == "" {
				return nil, bad
			}
		case "wrong-account-merge":
			policy.MergeWrapper = check.String("merge_wrapper")
			if policy.MergeWrapper == "" || strings.Contains(policy.MergeWrapper, "/") {
				return nil, bad
			}
		default:
			var p Pattern
			if json.Unmarshal(check.Fields["match"], &p) != nil || p.Command == "" || len(p.ArgsAny) == 0 {
				return nil, bad
			}
			if f.Message == "" {
				f.Message = r.String("summary")
			}
			p.Finding = f
			policy.Patterns = append(policy.Patterns, p)
			continue
		}
		bindings[name] = f
	}
	found := Deny(command, policy)
	if found != nil {
		if f, ok := bindings[found.Rule]; ok {
			found.Rule = f.Rule
			if f.Message != "" {
				found.Message = f.Message
			}
		}
	}
	return found, nil
}
