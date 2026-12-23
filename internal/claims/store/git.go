// SPDX-License-Identifier: Apache-2.0

package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

const (
	// LogRef is the audit ref every release and takeover appends to.
	LogRef = "refs/throcken/claim-log"
	// MaxListed caps the new-kind claim refs one listing accepts.
	MaxListed = 1000
	// MaxRenewBatch caps the refs in one renew push (phase t-145b).
	MaxRenewBatch = 100
	// MaxBlobBytes caps the claim.json bytes read. It has the value of
	// comb.MaxLeaseBytes; a test pins that.
	MaxBlobBytes = 64 << 10

	claimPrefix = "refs/throcken/claims/" // comb.ClaimRefPrefix, pinned by a test
	lsPattern   = claimPrefix + "*"
	seenPrefix  = "refs/throcken/claims-seen/" // private mirror, never claimPrefix
	logSeenRef  = "refs/throcken/claim-log-seen"
	// commitSeenPrefix mirrors FetchCommit. It is outside seenPrefix so no
	// claim key (even "commit") can collide with it as a directory/file ref.
	commitSeenPrefix = "refs/throcken/claims-seen-commit/"
	maxLsRemote      = 4 << 20
	maxRounds        = 5
)

var (
	oidPat    = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	remotePat = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// gitError describes a failed git invocation.
type gitError struct {
	sub, stderr string
	err, ctxErr error
}

func (e *gitError) Error() string {
	msg := fmt.Sprintf("claims store: git %s: %v", e.sub, e.err)
	if e.stderr != "" {
		msg += ": " + e.stderr
	}
	return msg
}

func (e *gitError) Unwrap() []error {
	if e.ctxErr != nil {
		return []error{e.err, e.ctxErr}
	}
	return []error{e.err}
}

// scrubbedGitEnv is a literal copy of comb's list: parent variables that
// redirect which repository git works on. A test catches drift.
var scrubbedGitEnv = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_QUARANTINE_PATH",
	"GIT_NAMESPACE",
	"GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM",
	"GIT_REPLACE_REF_BASE", "GIT_NO_REPLACE_OBJECTS", "GIT_GRAFT_FILE", "GIT_SHALLOW_FILE",
}

// childEnv is parent minus scrubbedGitEnv, the fixed settings, extra, then call.
func childEnv(parent, extra, call []string) []string {
	out := make([]string, 0, len(parent)+3+len(extra)+len(call))
	for _, kv := range parent {
		key, _, _ := strings.Cut(kv, "=")
		scrubbed := false
		for _, s := range scrubbedGitEnv {
			scrubbed = scrubbed || strings.EqualFold(key, s)
		}
		if !scrubbed {
			out = append(out, kv)
		}
	}
	out = append(out, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "GIT_NO_REPLACE_OBJECTS=1")
	out = append(out, extra...)
	return append(out, call...)
}

// capWriter keeps at most max+1 bytes and drops the rest, so a hostile remote
// cannot grow memory and the child is never blocked on a full pipe.
type capWriter struct {
	buf bytes.Buffer
	max int
}

func (w *capWriter) Write(p []byte) (int, error) {
	if room := w.max + 1 - w.buf.Len(); room > 0 {
		w.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// run is the only place this package starts a process: exec.CommandContext
// with -C repoDir and separate argv entries, no shell. maxOut > 0 caps stdout
// at maxOut+1 bytes. Stdout is returned even on failure (push --porcelain
// reports there).
func (s *Store) run(ctx context.Context, stdin []byte, env []string, maxOut int, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, s.gitBin, append([]string{"-C", s.repoDir}, args...)...)
	cmd.Env = childEnv(os.Environ(), s.extraEnv, env)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	out := &capWriter{max: 1 << 40}
	if maxOut > 0 {
		out.max = maxOut
	}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = out, &stderr
	if err := cmd.Run(); err != nil {
		return out.buf.Bytes(), &gitError{sub: args[0], stderr: strings.TrimSpace(stderr.String()), err: err, ctxErr: ctx.Err()}
	}
	return out.buf.Bytes(), nil
}

func (s *Store) git(ctx context.Context, stdin []byte, env []string, args ...string) ([]byte, error) {
	return s.run(ctx, stdin, env, 0, args...)
}

// refWrite is one ref in a push. New "" deletes the ref; Expected "" means the
// ref must not exist. Every write carries its lease.
type refWrite struct{ Ref, New, Expected string }

// writableRef is the rule of brief 5.1: a flat, non-hive claim ref or the log.
func writableRef(ref string) bool {
	if ref == LogRef {
		return true
	}
	_, ok := claims.KeyFromRef(ref)
	return ok
}

// pushArgv builds the argv of one atomic push. It never emits a forced
// refspec, --force, --mirror, --prune or --delete.
func pushArgv(remote string, ws []refWrite) ([]string, error) {
	if !remotePat.MatchString(remote) {
		return nil, errors.New("claims store: invalid remote name")
	}
	if len(ws) == 0 {
		return nil, errors.New("claims store: empty push")
	}
	args := []string{"push", "--atomic", "--porcelain", "--no-verify"}
	var specs []string
	seen := map[string]bool{}
	for _, w := range ws {
		switch {
		case !writableRef(w.Ref) || seen[w.Ref]:
			return nil, errors.New("claims store: ref is not writable")
		case w.New != "" && !oidPat.MatchString(w.New), w.Expected != "" && !oidPat.MatchString(w.Expected):
			return nil, errors.New("claims store: invalid object id")
		case w.New == "" && (w.Expected == "" || w.Ref == LogRef):
			return nil, errors.New("claims store: unleased or unsafe delete")
		}
		seen[w.Ref] = true
		args = append(args, "--force-with-lease="+w.Ref+":"+w.Expected)
		specs = append(specs, w.New+":"+w.Ref)
	}
	return append(append(args, remote), specs...), nil
}

// parsePorcelain returns the destination refs of the "!" status lines of
// push --porcelain output. It reads only the status column.
func parsePorcelain(out []byte) []string {
	var rejected []string
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 2 || f[0] != "!" {
			continue
		}
		if i := strings.LastIndex(f[1], ":"); i >= 0 {
			rejected = append(rejected, f[1][i+1:])
		}
	}
	return rejected
}

// pushWrites runs one atomic push. The stdout is returned with the error so
// the caller can tell a rejection from a transport failure.
func (s *Store) pushWrites(ctx context.Context, ws []refWrite) ([]byte, error) {
	args, err := pushArgv(s.remote, ws)
	if err != nil {
		return nil, err
	}
	s.pushes.Add(1)
	return s.git(ctx, nil, nil, args...)
}

// lsResult is a parsed ls-remote listing.
type lsResult struct {
	Refs   map[string]string // key to oid, new-kind claims only
	LogOID string
	Hive   int    // ticket-<n> refs seen and skipped
	Head   string // remote HEAD oid when asked for and well formed, else ""
}

// parseLsRemote reads "<oid>\t<ref>" lines. Lines that are not a flat claim
// ref or the log ref with a lower-case hex oid are ignored.
func parseLsRemote(out []byte) (lsResult, error) {
	if len(out) > maxLsRemote {
		return lsResult{}, errors.New("claims store: ls-remote output over the cap")
	}
	res := lsResult{Refs: map[string]string{}}
	hive := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 2 || !oidPat.MatchString(f[0]) {
			continue
		}
		oid, ref := f[0], f[1]
		if ref == "HEAD" {
			if len(oid) == 40 {
				res.Head = oid
			}
		} else if ref == LogRef {
			res.LogOID = oid
		} else if key, ok := claims.KeyFromRef(ref); ok {
			res.Refs[key] = oid
		} else if k, ok := strings.CutPrefix(ref, claimPrefix); ok && claims.ValidKey(k) && claims.IsHiveKey(k) {
			hive[k] = true
		}
	}
	if len(res.Refs) > MaxListed {
		return lsResult{}, ErrTooMany
	}
	res.Hive = len(hive)
	return res, nil
}

// readRefs runs one ls-remote over patterns and parses it.
func (s *Store) readRefs(ctx context.Context, patterns ...string) (lsResult, error) {
	out, err := s.run(ctx, nil, nil, maxLsRemote, append([]string{"ls-remote", s.remote}, patterns...)...)
	if err != nil {
		return lsResult{}, err
	}
	return parseLsRemote(out)
}

// sleepBackoff waits 10 to 50 ms or until ctx is done.
func sleepBackoff(ctx context.Context) error {
	t := time.NewTimer(10*time.Millisecond + rand.N(40*time.Millisecond))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
