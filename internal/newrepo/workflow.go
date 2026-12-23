// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"regexp"
	"strings"
)

var (
	jobsHeader   = regexp.MustCompile(`(?m)^jobs:\s*$`)
	jobIDLine    = regexp.MustCompile(`^  ([A-Za-z0-9_-]+):\s*(#.*)?$`)
	needsLine    = regexp.MustCompile(`(?m)^ {4}needs:[ \t]*(.*)$`)
	needsItem    = regexp.MustCompile(`^\s{6}-\s*([A-Za-z0-9_-]+)`)
	ifLine       = regexp.MustCompile(`^(\s*)(?:- )?if:[ \t]*(.*)$`)
	foldedScalar = regexp.MustCompile(`^[>|][+-]?\d*$`)
	stepItem     = regexp.MustCompile(`^ {6}- `)
	localGateUse = regexp.MustCompile(`(?m)^ {4}uses:[ \t]*` + regexp.QuoteMeta(localGate) + `[ \t]*$`)
	yamlRedirect = regexp.MustCompile(`^\s*(?:[\w.-]+:\s*)?[&*][\w-]+|^\s*<<:`)
	deploySignal = regexp.MustCompile(
		`aws-actions/configure-aws-credentials|aws-actions/amazon-ecr-login|docker/login-action` +
			`|cloudflare/wrangler-action|actions/deploy-pages|id-token:\s*write` +
			`|\baws\s+s3\s+(sync|cp|mv|rm)\b|\baws\s+cloudfront\s+create-invalidation\b` +
			`|\b(docker|podman)\s+(push|login)\b|\bnpm\s+publish\b|\btofu\s+apply\b|\bwrangler\s+(deploy|publish)\b` +
			`|\bxcrun\s+altool\b|\bfastlane\s+(pilot|deliver)\b`,
	)
	unsafeIf = regexp.MustCompile(`\balways\s*\(|\bcancelled\s*\(|\bfailure\s*\(|\bsuccess\s*\(\s*\)\s*\|\|`)
	prOn     = regexp.MustCompile(`(?m)^on:.*\bpull_request\b|^\s+pull_request:`)
)

const localGate = "./.github/workflows/gate.yml"

// jobsOf splits a workflow into job id to block text. Job ids are the
// two-space indented keys under jobs:.
func jobsOf(text string) map[string]string {
	loc := jobsHeader.FindStringIndex(text)
	if loc == nil {
		return map[string]string{}
	}
	out := map[string][]string{}
	cur := ""
	for _, line := range strings.Split(text[loc[1]:], "\n") {
		if m := jobIDLine.FindStringSubmatch(line); m != nil {
			cur = m[1]
			out[cur] = []string{}
			continue
		}
		if cur != "" && (strings.HasPrefix(line, "   ") || strings.TrimSpace(line) == "") {
			out[cur] = append(out[cur], line)
			continue
		}
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, " ") {
			break
		}
	}
	joined := make(map[string]string, len(out))
	for k, lines := range out {
		joined[k] = strings.Join(lines, "\n")
	}
	return joined
}

// jobOrder returns job ids in file order.
func jobOrder(text string) []string {
	loc := jobsHeader.FindStringIndex(text)
	if loc == nil {
		return nil
	}
	var order []string
	for _, line := range strings.Split(text[loc[1]:], "\n") {
		if m := jobIDLine.FindStringSubmatch(line); m != nil {
			order = append(order, m[1])
			continue
		}
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "  ") {
			break
		}
	}
	return order
}

func needsOf(block string) []string {
	m := needsLine.FindStringSubmatchIndex(block)
	if m == nil {
		return nil
	}
	first := strings.TrimSpace(block[m[2]:m[3]])
	if strings.HasPrefix(first, "[") {
		var names []string
		for _, x := range strings.Split(strings.Trim(first, "[]"), ",") {
			x = strings.TrimSpace(strings.Trim(strings.TrimSpace(x), `"'`))
			if x != "" {
				names = append(names, x)
			}
		}
		return names
	}
	if first != "" {
		return []string{strings.Trim(first, `"'`)}
	}
	var names []string
	rest := strings.TrimLeft(block[m[1]:], "\n")
	for _, line := range strings.Split(rest, "\n") {
		item := needsItem.FindStringSubmatch(line)
		if item == nil {
			break
		}
		names = append(names, item[1])
	}
	return names
}

type condition struct {
	indent int
	text   string
}

// conditions returns every if: in a job block. Folded and literal scalars
// are joined from their continuation lines.
func conditions(block string) []condition {
	lines := strings.Split(block, "\n")
	var out []condition
	for i, line := range lines {
		m := ifLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		indent, value := len(m[1]), strings.TrimSpace(m[2])
		if foldedScalar.MatchString(value) {
			var parts []string
			for _, nxt := range lines[i+1:] {
				if strings.TrimSpace(nxt) != "" && (len(nxt)-len(strings.TrimLeft(nxt, " \t"))) <= indent {
					break
				}
				parts = append(parts, strings.TrimSpace(nxt))
			}
			var kept []string
			for _, p := range parts {
				if p != "" {
					kept = append(kept, p)
				}
			}
			value = strings.Join(kept, " ")
		}
		out = append(out, condition{indent: indent, text: value})
	}
	return out
}

func stepsOf(block string) []string {
	var parts []string
	var cur []string
	for _, line := range strings.Split(block, "\n") {
		if stepItem.MatchString(line) {
			if len(cur) > 0 {
				parts = append(parts, strings.Join(cur, "\n"))
			}
			cur = []string{line}
			continue
		}
		if len(cur) > 0 {
			cur = append(cur, line)
		}
	}
	if len(cur) > 0 {
		parts = append(parts, strings.Join(cur, "\n"))
	}
	return parts
}

// blockScalarStart matches a line that opens a literal or folded block scalar:
// the value after a key or a sequence dash is only | or >, with optional
// chomping and indent indicators and an optional comment.
var blockScalarStart = regexp.MustCompile(`(?:^|[:\-])\s+[>|][+-]?\d*[+-]?\s*(?:#.*)?$`)

// hasYAMLRedirect reports whether the workflow uses a YAML anchor, alias or
// merge key. The text inside a literal or folded block scalar (a run: | script,
// an if: > expression) is data, not YAML, so it is skipped by indentation: a
// block ends at the first non-blank line indented no deeper than the key that
// opened it. A shell case pattern such as *-counts*) in a run script is not an
// alias.
func hasYAMLRedirect(text string) bool {
	blockIndent := -1 // indent of the node that opened the block scalar, -1 outside one
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if blockIndent >= 0 {
			if indent > blockIndent {
				continue
			}
			blockIndent = -1
		}
		if yamlRedirect.MatchString(line) {
			return true
		}
		if blockScalarStart.MatchString(line) {
			blockIndent = nodeIndent(line)
		}
	}
	return false
}

// nodeIndent is the column of the mapping key on a line, counting any leading
// sequence dashes ("- run: |" has its key two columns in).
func nodeIndent(line string) int {
	rest := strings.TrimLeft(line, " ")
	col := len(line) - len(rest)
	for strings.HasPrefix(rest, "- ") {
		rest = strings.TrimLeft(rest[2:], " ")
		col = len(line) - len(rest)
	}
	return col
}
