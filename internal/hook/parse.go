// SPDX-License-Identifier: Apache-2.0

package hook

import (
	"path"
	"regexp"
	"strings"
)

var assignPattern = regexp.MustCompile(`^[A-Za-z_]\w*=`)

// Command is one simple command after splitting, with leading assignments
// collected and a leading env skipped.
type Command struct {
	Assigns []string
	Words   []string
}

// Parse returns the simple commands in command, including those found
// inside substitutions. Quoted text stays inside its argument.
func Parse(command string) []Command {
	return parseCommands(command)
}

func parseCommands(command string) []Command {
	tokens, err := tokenize(command)
	var groups [][]string
	cur := []string{}
	for _, tok := range tokens {
		if isSeparator(tok) {
			groups = append(groups, cur)
			cur = []string{}
			continue
		}
		cur = append(cur, tok)
	}
	if err != nil {
		// The Python hook keeps groups already closed by a separator, then
		// replaces the unfinished group with a plain split of the whole
		// input, so separators in the raw text stay words.
		cur = strings.Fields(command)
	}
	groups = append(groups, cur)

	var out []Command
	for _, words := range groups {
		var assigns []string
		for len(words) > 0 && (assignPattern.MatchString(words[0]) || path.Base(words[0]) == "env") {
			if assignPattern.MatchString(words[0]) {
				assigns = append(assigns, words[0])
			}
			words = words[1:]
		}
		if len(words) > 0 {
			out = append(out, Command{Assigns: assigns, Words: words})
		}
	}
	for _, inner := range substitutions(command) {
		out = append(out, parseCommands(inner)...)
	}
	return out
}

func isSeparator(tok string) bool {
	// Python treats a token as a separator when every character is
	// punctuation. The empty set is a subset, so an empty quoted word
	// such as '' or "" closes the current group.
	for i := 0; i < len(tok); i++ {
		if !strings.ContainsRune(lexPunctuation, rune(tok[i])) {
			return false
		}
	}
	return true
}

// substitutions returns the bodies of $( ), backtick, <( ) and >( )
// substitutions. Single quotes hide them. Nested ones come out of the
// recursion in parseCommands.
func substitutions(command string) []string {
	var found []string
	i := 0
	n := len(command)
	for i < n {
		ch := command[i]
		if ch == '\\' {
			i += 2
			continue
		}
		if ch == '\'' {
			j := strings.IndexByte(command[i+1:], '\'')
			if j < 0 {
				i = n
			} else {
				i = i + 1 + j + 1
			}
			continue
		}
		if ch == '`' {
			j := i + 1
			for j < n && command[j] != '`' {
				if command[j] == '\\' {
					j += 2
				} else {
					j++
				}
			}
			end := j
			if end > n {
				end = n
			}
			found = append(found, command[i+1:end])
			i = j + 1
			continue
		}
		if (ch == '$' || ch == '<' || ch == '>') && i+1 < n && command[i+1] == '(' {
			depth := 1
			j := i + 2
			for j < n && depth > 0 {
				if command[j] == '(' {
					depth++
				} else if command[j] == ')' {
					depth--
				}
				j++
			}
			bodyEnd := j
			if depth == 0 {
				bodyEnd = j - 1
			}
			found = append(found, command[i+2:bodyEnd])
			i += 2
			continue
		}
		i++
	}
	return found
}
