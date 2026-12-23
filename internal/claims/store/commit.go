// SPDX-License-Identifier: Apache-2.0

package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

const (
	claimFile = "claim.json"
	logFile   = "entry.json"
)

// file is one blob of a claim or log commit tree.
type file struct {
	Name string
	Data []byte
}

// buildClaimFiles is the tree of a claim commit: one claim.json.
func buildClaimFiles(rec claims.Record) ([]file, error) {
	data, err := rec.Render()
	if err != nil {
		return nil, err
	}
	return []file{{claimFile, data}}, nil
}

// buildLogFiles is the tree of a log commit: one entry.json.
func buildLogFiles(e claims.LogEntry) ([]file, error) {
	data, err := e.Render()
	if err != nil {
		return nil, err
	}
	return []file{{logFile, data}}, nil
}

// commitArgs returns the commit-tree argv and the identity env: fixed name and
// email, both dates from now, no signature (brief 5.3).
func commitArgs(tree, parent, msg string, now time.Time) (args, env []string) {
	args = []string{"commit-tree", "--no-gpg-sign", tree}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	args = append(args, "-m", msg)
	date := fmt.Sprintf("@%d +0000", now.Unix())
	env = []string{
		"GIT_AUTHOR_NAME=throcken", "GIT_AUTHOR_EMAIL=throcken@localhost", "GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_NAME=throcken", "GIT_COMMITTER_EMAIL=throcken@localhost", "GIT_COMMITTER_DATE=" + date,
	}
	return args, env
}

// writeCommit stores files as blobs and a tree, then a commit with the given
// parent ("" for none), and returns the commit oid. No ref moves.
func (s *Store) writeCommit(ctx context.Context, files []file, parent, msg string) (string, error) {
	if parent != "" && !oidPat.MatchString(parent) {
		return "", errors.New("claims store: invalid parent object id")
	}
	var tree bytes.Buffer
	for _, f := range files {
		blob, err := s.gitOID(ctx, f.Data, nil, "hash-object", "-w", "--stdin")
		if err != nil {
			return "", err
		}
		tree.WriteString("100644 blob " + blob + "\t" + f.Name + "\n")
	}
	treeOID, err := s.gitOID(ctx, tree.Bytes(), nil, "mktree")
	if err != nil {
		return "", err
	}
	args, env := commitArgs(treeOID, parent, msg, s.now())
	return s.gitOID(ctx, nil, env, args...)
}

// gitOID runs git and returns its trimmed stdout, checked as an object id.
func (s *Store) gitOID(ctx context.Context, stdin []byte, env []string, args ...string) (string, error) {
	out, err := s.git(ctx, stdin, env, args...)
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(string(out))
	if !oidPat.MatchString(oid) {
		return "", fmt.Errorf("claims store: git %s returned an invalid object id", args[0])
	}
	return oid, nil
}

// writeLogCommit builds the log commit for e on top of tip ("" for the first).
// A tip another writer pushed is fetched first, into a private mirror ref, so
// git can use it as a parent.
func (s *Store) writeLogCommit(ctx context.Context, e claims.LogEntry, tip string) (string, error) {
	if err := s.haveLogTip(ctx, tip); err != nil {
		return "", err
	}
	files, err := buildLogFiles(e)
	if err != nil {
		return "", err
	}
	return s.writeCommit(ctx, files, tip, "log "+e.Key+" "+e.Reason)
}

// haveLogTip makes sure tip ("" is fine) is in the local object database,
// fetching the log into a private mirror ref when it is not.
func (s *Store) haveLogTip(ctx context.Context, tip string) error {
	if tip == "" {
		return nil
	}
	have, err := s.batchCheck(ctx, []string{tip})
	if err != nil || have[0].typ != "" {
		return err
	}
	_, err = s.git(ctx, nil, nil, "fetch", "--no-tags", "--quiet", s.remote, "+"+LogRef+":"+logSeenRef)
	return err
}
