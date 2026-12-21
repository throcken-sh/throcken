// SPDX-License-Identifier: Apache-2.0

package hook

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	lexWhitespace  = " \t\r"
	lexPunctuation = ";&|\n"
)

// tokenize splits a command with the same quoting, punctuation, comment
// and escape rules as the Python hook's shlex lexer.
func tokenize(command string) ([]string, error) {
	var tokens []string
	i := 0
	n := len(command)
	for i < n {
		for i < n && strings.ContainsRune(lexWhitespace, rune(command[i])) {
			i++
		}
		if i >= n {
			break
		}
		if command[i] == '#' {
			for i < n && command[i] != '\n' {
				i++
			}
			if i < n && command[i] == '\n' {
				i++
			}
			continue
		}
		if strings.ContainsRune(lexPunctuation, rune(command[i])) {
			j := i + 1
			for j < n && strings.ContainsRune(lexPunctuation, rune(command[j])) {
				j++
			}
			tokens = append(tokens, command[i:j])
			i = j
			continue
		}
		tok, next, err := readWord(command, i)
		if err != nil {
			return tokens, err
		}
		tokens = append(tokens, tok)
		i = next
	}
	return tokens, nil
}

func readWord(command string, i int) (string, int, error) {
	var b strings.Builder
	n := len(command)
	for i < n {
		ch := command[i]
		if strings.ContainsRune(lexWhitespace, rune(ch)) ||
			strings.ContainsRune(lexPunctuation, rune(ch)) || ch == '#' {
			break
		}
		switch ch {
		case '\'':
			i++
			closed := false
			for i < n {
				if command[i] == '\'' {
					closed = true
					i++
					break
				}
				b.WriteByte(command[i])
				i++
			}
			if !closed {
				return "", 0, fmt.Errorf("no closing quotation")
			}
		case '"':
			i++
			closed := false
			for i < n {
				if command[i] == '"' {
					closed = true
					i++
					break
				}
				if command[i] == '\\' {
					if i+1 >= n {
						return "", 0, fmt.Errorf("no escaped character")
					}
					next := command[i+1]
					// Python shlex keeps the backslash inside double quotes
					// unless it escapes the quote or another backslash.
					if next != '"' && next != '\\' {
						b.WriteByte('\\')
					}
					b.WriteByte(next)
					i += 2
					continue
				}
				b.WriteByte(command[i])
				i++
			}
			if !closed {
				return "", 0, fmt.Errorf("no closing quotation")
			}
		case '\\':
			if i+1 >= n {
				return "", 0, fmt.Errorf("no escaped character")
			}
			_, size := utf8.DecodeRuneInString(command[i+1:])
			b.WriteString(command[i+1 : i+1+size])
			i += 1 + size
		default:
			b.WriteByte(ch)
			i++
		}
	}
	return b.String(), i, nil
}
