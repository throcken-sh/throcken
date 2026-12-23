// SPDX-License-Identifier: Apache-2.0

package sweep

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrDamaged means the state ref exists and holds something unreadable. The
// oid is still returned, so the next Write can replace it.
var ErrDamaged = errors.New("sweep state: ref is damaged")

// ErrStateLost means the remote refused the write because the ref moved.
var ErrStateLost = errors.New("sweep state: ref moved, write refused")

const (
	stateFile = "state.json"
	seenRef   = "refs/throcken/sweep-seen"
	maxOut    = 1 << 20
)

var remotePat = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// scrubbedGitEnv is the store's list: parent variables that redirect which
// repository git works on.
var scrubbedGitEnv = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_QUARANTINE_PATH",
	"GIT_NAMESPACE",
	"GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM",
	"GIT_REPLACE_REF_BASE", "GIT_NO_REPLACE_OBJECTS", "GIT_GRAFT_FILE", "GIT_SHALLOW_FILE",
}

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
	return append(append(out, extra...), call...)
}

type gitState struct {
	repoDir, remote, bin string
	extraEnv             []string
	now                  func() time.Time // the run's clock; set by Run, time.Now when nil
}

// setClock makes the state commit carry the run's clock (section 5.4).
func (g *gitState) setClock(now func() time.Time) { g.now = now }

// NewGitState is the real StateStore. remote must be a plain remote name.
func NewGitState(repoDir, remote, gitBinary string, extraEnv []string) (StateStore, error) {
	if repoDir == "" || !remotePat.MatchString(remote) {
		return nil, errors.New("sweep state: a repository and a plain remote name are required")
	}
	if gitBinary == "" {
		gitBinary = "git"
	}
	return &gitState{repoDir: repoDir, remote: remote, bin: gitBinary, extraEnv: append([]string(nil), extraEnv...)}, nil
}

// run is the only place this package starts a process: exec.CommandContext
// with -C repoDir and separate argv entries, no shell. Stdout is capped.
func (g *gitState) run(ctx context.Context, stdin []byte, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, g.bin, append([]string{"-C", g.repoDir}, args...)...)
	cmd.Env = childEnv(os.Environ(), g.extraEnv, env)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout = &limitWriter{&out}
	if err := cmd.Run(); err != nil {
		return out.Bytes(), fmt.Errorf("sweep state: git %s: %w", args[0], errors.Join(err, ctx.Err()))
	}
	return out.Bytes(), nil
}

// limitWriter keeps at most maxOut bytes and drops the rest.
type limitWriter struct{ b *bytes.Buffer }

func (w *limitWriter) Write(p []byte) (int, error) {
	if room := maxOut - w.b.Len(); room > 0 {
		w.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// Read returns state.json of the commit the state ref points at. An absent ref
// is no data, no oid and no error. The blob size is checked before it is read.
func (g *gitState) Read(ctx context.Context) ([]byte, string, error) {
	out, err := g.run(ctx, nil, nil, "ls-remote", g.remote, StateRef)
	if err != nil {
		return nil, "", err
	}
	var oid string
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Split(line, "\t"); len(f) == 2 && f[1] == StateRef && oidPat.MatchString(f[0]) {
			oid = f[0]
		}
	}
	if oid == "" {
		return nil, "", nil
	}
	if _, err := g.run(ctx, nil, nil, "fetch", "--no-tags", "--quiet", g.remote, "+"+StateRef+":"+seenRef); err != nil {
		return nil, oid, damaged(ctx)
	}
	chk, err := g.run(ctx, []byte(oid+":"+stateFile+"\n"), nil, "cat-file", "--batch-check")
	f := strings.Fields(string(chk))
	size, serr := 0, errors.New("short")
	if len(f) == 3 {
		size, serr = strconv.Atoi(f[2])
	}
	if err != nil || serr != nil || f[1] != "blob" || size > MaxStateBytes || !oidPat.MatchString(f[0]) {
		return nil, oid, damaged(ctx)
	}
	data, err := g.run(ctx, nil, nil, "cat-file", "blob", f[0])
	if err != nil || len(data) != size {
		return nil, oid, damaged(ctx)
	}
	return data, oid, nil
}

// damaged is ErrDamaged, unless the context ended, which is the error.
func damaged(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return ErrDamaged
}

// pushArgv builds the argv of the one push. It emits only StateRef, with one
// lease, and never a forced refspec, --force, --mirror, --prune or --delete.
func pushArgv(remote, newOID, expect string) ([]string, error) {
	if !remotePat.MatchString(remote) {
		return nil, errors.New("sweep state: invalid remote name")
	}
	if !oidPat.MatchString(newOID) || (expect != "" && !oidPat.MatchString(expect)) {
		return nil, errors.New("sweep state: invalid object id")
	}
	return []string{"push", "--atomic", "--porcelain", "--no-verify",
		"--force-with-lease=" + StateRef + ":" + expect, remote, newOID + ":" + StateRef}, nil
}

// Write commits data as the one state.json of a new parentless commit and
// pushes it with a lease on expect ("" means the ref must not exist).
func (g *gitState) Write(ctx context.Context, data []byte, expect string) (string, error) {
	if len(data) > MaxStateBytes {
		return "", errors.New("sweep state: over the size cap")
	}
	blob, err := g.run(ctx, data, nil, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	tree, err := g.run(ctx, []byte("100644 blob "+strings.TrimSpace(string(blob))+"\t"+stateFile+"\n"), nil, "mktree")
	if err != nil {
		return "", err
	}
	now := g.now
	if now == nil {
		now = time.Now
	}
	at := now().UTC().Format(time.RFC3339)
	ident := []string{"GIT_AUTHOR_NAME=throcken", "GIT_AUTHOR_EMAIL=throcken@localhost", "GIT_COMMITTER_NAME=throcken",
		"GIT_COMMITTER_EMAIL=throcken@localhost", "GIT_AUTHOR_DATE=" + at, "GIT_COMMITTER_DATE=" + at}
	commit, err := g.run(ctx, nil, ident, "commit-tree", "--no-gpg-sign", strings.TrimSpace(string(tree)), "-m", "sweep state")
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(string(commit))
	args, err := pushArgv(g.remote, oid, expect)
	if err != nil {
		return "", err
	}
	out, err := g.run(ctx, nil, nil, args...)
	if err != nil {
		if strings.Contains("\n"+string(out), "\n!\t") {
			return "", ErrStateLost
		}
		return "", err
	}
	return oid, nil
}
