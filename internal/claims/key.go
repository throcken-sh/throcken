// SPDX-License-Identifier: Apache-2.0

// Package claims is the pure core of the claims layer: keys, the claim record
// and its liveness. It makes no git call and no network call.
package claims

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/throcken-sh/throcken/internal/comb"
)

// Source names. Only backlog and github are valid Record.Source values.
const (
	SourceBacklog = "backlog"
	SourceGitHub  = "github"
	SourceHive    = "hive"
)

// MaxKeyBytes is the key length cap.
const MaxKeyBytes = 100

// ErrInvalidKey is wrapped by every key failure.
var ErrInvalidKey = errors.New("invalid claim key")

var (
	githubIDPat = regexp.MustCompile(`^#?([1-9][0-9]{0,8})$`)
	hiveKeyPat  = regexp.MustCompile(`^ticket-[1-9][0-9]{0,5}$`)
	ghKeyPat    = regexp.MustCompile(`^gh-([1-9][0-9]{0,8})$`)
	hiveIDPat   = regexp.MustCompile(`^(?:T|ticket)-[0-9]+$`)
)

// ValidKey reports whether k is 1 to 100 bytes of [a-z0-9._-] with no "..",
// not ending in "." or ".lock".
func ValidKey(k string) bool {
	if len(k) < 1 || len(k) > MaxKeyBytes || strings.Contains(k, "..") ||
		strings.HasSuffix(k, ".") || strings.HasSuffix(k, ".lock") {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func invalidKey(format string, a ...any) error {
	return fmt.Errorf("%s: %w", fmt.Sprintf(format, a...), ErrInvalidKey)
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

// KeyFor turns a source's own task id into a claim key. Only Backlog.md ids
// fall back to a hash key; a github or hive id that is not a task id is an
// error.
func KeyFor(source, id string) (string, error) {
	switch source {
	case SourceBacklog:
		if k := "bl-" + asciiLower(id); ValidKey(k) {
			return k, nil
		}
		sum := sha256.Sum256([]byte(source + ":" + id))
		return "h-" + hex.EncodeToString(sum[:])[:20], nil
	case SourceGitHub:
		m := githubIDPat.FindStringSubmatch(id)
		if m == nil {
			return "", invalidKey("github id is not an issue number")
		}
		return "gh-" + m[1], nil
	case SourceHive:
		canon, err := comb.ParseTicketID(id)
		if err != nil {
			return "", invalidKey("hive id is not T-<n>")
		}
		n, err := strconv.Atoi(strings.TrimPrefix(canon, "T-"))
		if err != nil {
			return "", invalidKey("hive id is not T-<n>")
		}
		return "ticket-" + strconv.Itoa(n), nil
	}
	return "", invalidKey("unknown source")
}

// IsHiveKey reports whether key is a canonical ticket-<n> key. This layer
// never writes those.
func IsHiveKey(key string) bool { return hiveKeyPat.MatchString(key) }

// RefName returns refs/throcken/claims/<key> for a valid, non-hive key.
func RefName(key string) (string, error) {
	if !ValidKey(key) {
		return "", invalidKey("not a valid key")
	}
	if IsHiveKey(key) {
		return "", invalidKey("hive keys keep the comb ref name")
	}
	return comb.ClaimRefPrefix + key, nil
}

// KeyFromRef returns the key of a flat claim ref, false for a hive ref, an
// invalid key or a nested name.
func KeyFromRef(ref string) (string, bool) {
	key, ok := strings.CutPrefix(ref, comb.ClaimRefPrefix)
	if !ok || !ValidKey(key) || IsHiveKey(key) {
		return "", false
	}
	return key, true
}

// Task is a typed input resolved. ID is empty when the input was a key.
type Task struct {
	Source, ID, Key string
}

// ParseTyped resolves what a person typed: #123, gh-123, T-124, ticket-124,
// a bl- or h- key, or a Backlog.md id. Bare digits are ambiguous.
func ParseTyped(s string) (Task, error) {
	if m := githubIDPat.FindStringSubmatch(s); m != nil && strings.HasPrefix(s, "#") {
		return Task{Source: SourceGitHub, ID: s, Key: "gh-" + m[1]}, nil
	}
	if m := ghKeyPat.FindStringSubmatch(s); m != nil {
		return Task{Source: SourceGitHub, Key: s}, nil
	}
	if hiveIDPat.MatchString(s) {
		key, err := KeyFor(SourceHive, strings.Replace(s, "ticket-", "T-", 1))
		if err != nil {
			return Task{}, err
		}
		if strings.HasPrefix(s, "ticket-") {
			return Task{Source: SourceHive, Key: key}, nil
		}
		return Task{Source: SourceHive, ID: s, Key: key}, nil
	}
	if ValidKey(s) && (strings.HasPrefix(s, "bl-") || strings.HasPrefix(s, "h-")) {
		src := SourceBacklog
		if strings.HasPrefix(s, "h-") {
			src = ""
		}
		return Task{Source: src, Key: s}, nil
	}
	if s != "" && strings.Trim(s, "0123456789") == "" {
		return Task{}, invalidKey("ambiguous: write #123 or T-123")
	}
	k, err := KeyFor(SourceBacklog, s)
	if err != nil {
		return Task{}, err
	}
	return Task{Source: SourceBacklog, ID: s, Key: k}, nil
}
