// SPDX-License-Identifier: Apache-2.0

package hook

import (
	"path"
	"regexp"
	"strings"
)

var pythonHead = regexp.MustCompile(`^python3?(\.\d+)?$`)

var startWorkerOK = map[string]bool{
	"record-author": true,
	"record-review": true,
}

// Policy names the optional deny rules that a project loads from outside
// the package. Empty fields turn those rules off. The generic rules
// (raw worker start and update-branch) always run.
type Policy struct {
	ApplyAssign  string
	ApplyRule    string
	MergeWrapper string
	MergeRule    string
	Patterns     []Pattern
}

// Finding is the first deny rule a command breaks.
type Finding struct {
	Rule    string
	Message string
}

// Deny evaluates command against the generic deny rules and any rules
// named in policy. A nil finding means allow.
func Deny(command string, policy Policy) *Finding {
	cmds := Parse(command)
	expanded := append([]Command(nil), cmds...)
	for _, cmd := range cmds {
		if len(cmd.Words) < 3 {
			continue
		}
		head := path.Base(cmd.Words[0])
		if head != "bash" && head != "sh" && head != "zsh" {
			continue
		}
		if idx := indexOf(cmd.Words[1:len(cmd.Words)-1], "-c"); idx >= 0 {
			expanded = append(expanded, Parse(cmd.Words[idx+2])...)
		}
	}
	for _, cmd := range expanded {
		if rawStart(cmd.Words) {
			return &Finding{
				Rule:    "raw-worker-start",
				Message: "Raw worker-start skips the router and the brief template. Use the launch gate.",
			}
		}
	}
	for _, cmd := range expanded {
		if len(cmd.Words) == 0 {
			continue
		}
		head := path.Base(cmd.Words[0])
		if head == "gh" && updateBranch(cmd.Words) {
			return &Finding{
				Rule:    "update-branch",
				Message: "Never update a DCO branch through GitHub: it makes an unsigned merge commit. Merge main locally with a sign-off.",
			}
		}
		if policy.ApplyAssign != "" && (head == "tofu" || head == "terraform") && contains(cmd.Words, "apply") && !contains(cmd.Assigns, policy.ApplyAssign) {
			rule := policy.ApplyRule
			if rule == "" {
				rule = "apply-wrong-role"
			}
			return &Finding{
				Rule:    rule,
				Message: "Apply with the required profile assignment on the same command. Never an admin profile.",
			}
		}
		if policy.MergeWrapper != "" && head == policy.MergeWrapper && contains(cmd.Words, "merge") {
			rule := policy.MergeRule
			if rule == "" {
				rule = "wrong-account-merge"
			}
			return &Finding{
				Rule:    rule,
				Message: "Merges run as the allowed account, never through the other token wrapper.",
			}
		}
	}
	for _, p := range policy.Patterns {
		for _, cmd := range expanded {
			w := cmd.Words
			if len(w) == 0 || path.Base(w[0]) != p.Command || (p.Subcommand != "" && (len(w) < 2 || w[1] != p.Subcommand)) {
				continue
			}
			for _, arg := range p.ArgsAny {
				if contains(w[1:], arg) {
					return &Finding{p.Rule, p.Message}
				}
			}
		}
	}
	return nil
}

func rawStart(words []string) bool {
	if len(words) == 0 {
		return false
	}
	head, rest := path.Base(words[0]), words[1:]
	if strings.HasPrefix(head, "$") {
		return firstNonFlags(rest, 2, "orchestration", "worker-start")
	}
	if pythonHead.MatchString(head) && len(rest) > 0 {
		head, rest = path.Base(rest[0]), rest[1:]
	}
	if head == "orca" {
		return firstNonFlags(rest, 2, "orchestration", "worker-start")
	}
	if head == "start-worker" {
		if len(rest) > 0 && startWorkerOK[rest[0]] {
			return false
		}
		return true
	}
	return false
}

func updateBranch(words []string) bool {
	if len(words) >= 3 && words[1] == "pr" && words[2] == "update-branch" {
		return true
	}
	if len(words) >= 2 && words[1] == "api" {
		for _, w := range words {
			if strings.Contains(w, "update-branch") {
				return true
			}
		}
	}
	return false
}

func firstNonFlags(words []string, n int, want ...string) bool {
	var got []string
	for _, w := range words {
		if strings.HasPrefix(w, "-") {
			continue
		}
		got = append(got, w)
		if len(got) == n {
			break
		}
	}
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func indexOf(words []string, target string) int {
	for i, w := range words {
		if w == target {
			return i
		}
	}
	return -1
}

func contains(words []string, target string) bool {
	for _, w := range words {
		if w == target {
			return true
		}
	}
	return false
}
