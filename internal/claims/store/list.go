// SPDX-License-Identifier: Apache-2.0

package store

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/throcken-sh/throcken/internal/claims"
)

// Claim is one readable claim and the commit that holds it.
type Claim struct {
	Key, Ref, OID string
	Record        claims.Record
}

// Bad is a ref that is not a readable claim. Rule names the rule that failed,
// never a value read from the remote.
type Bad struct{ Key, OID, Rule string }

// Snapshot is one listing. Both slices are sorted by key in byte order.
type Snapshot struct {
	Claims []Claim
	Bad    []Bad
	LogOID string
	Hive   int
	Head   string // remote default branch head, 40 lower-case hex; "" when the remote has none
}

// entry is the outcome of reading one claim commit.
type entry struct {
	rec  claims.Record
	rule string // empty when rec is valid
}

type memoKey struct{ key, oid string }

// memo caches parse results by (key, oid). A commit is immutable, so a hit
// needs no fetch and no blob read.
type memo struct {
	mu     sync.Mutex
	m      map[memoKey]entry
	parses int
}

func (c *memo) get(key, oid string) (entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[memoKey{key, oid}]
	return e, ok
}

func (c *memo) put(key, oid string, e entry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[memoKey]entry{}
	}
	c.m[memoKey{key, oid}] = e
}

// parse decodes data once per (key, oid).
func (c *memo) parse(key, oid string, data []byte) entry {
	if e, ok := c.get(key, oid); ok {
		return e
	}
	rec, err := claims.ParseRecord(data, key)
	e := entry{rec: rec}
	if err != nil {
		e = entry{rule: ruleOf(err)}
	}
	c.mu.Lock()
	c.parses++
	c.mu.Unlock()
	c.put(key, oid, e)
	return e
}

// prune drops every entry that is not in refs (key to oid).
func (c *memo) prune(refs map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.m {
		if refs[k.key] != k.oid {
			delete(c.m, k)
		}
	}
}

// ruleOf names the failed rule without any remote value.
func ruleOf(err error) string {
	var re *claims.RecordError
	if errors.As(err, &re) {
		return re.Field + ": " + re.Rule
	}
	return "unreadable"
}

// List reads every claim ref in one ls-remote, fetches the commits not yet
// held into the private mirror and reads claim.json from each. A bad ref is
// reported in Bad; it never fails the listing.
func (s *Store) List(ctx context.Context) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	res, err := s.readRefs(ctx, "HEAD", lsPattern, LogRef)
	if err != nil {
		return Snapshot{}, err
	}
	s.memo.prune(res.Refs)
	cl, bad, err := s.load(ctx, res.Refs)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Claims: cl, Bad: bad, LogOID: res.LogOID, Hive: res.Hive, Head: res.Head}, nil
}

// ErrFetchByOID means the server refused a fetch of one commit by oid. There is
// no fallback to a branch name.
var ErrFetchByOID = errors.New("claims store: server refused fetch by object id")

var strictOID = regexp.MustCompile(`^[0-9a-f]{40}$`)

// FetchCommit fetches the one commit oid into the private mirror, under
// refs/throcken/claims-seen-commit/, outside every claim key's mirror and never
// under refs/throcken/claims/. oid must be
// 40 lower-case hex; anything else fails before git runs.
func (s *Store) FetchCommit(ctx context.Context, oid string) error {
	if !strictOID.MatchString(oid) {
		return errors.New("claims store: invalid object id")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.fetches.Add(1)
	// Fetch without a destination ref so a failure here is the server's
	// refusal, then pin the commit locally; a local ref failure is not one.
	if _, err := s.git(ctx, nil, nil, "fetch", "--no-tags", "--quiet", s.remote, oid); err != nil {
		if ctx.Err() == nil {
			return fmt.Errorf("%w: %w", ErrFetchByOID, err)
		}
		return err
	}
	if _, err := s.git(ctx, nil, nil, "update-ref", commitSeenPrefix+oid, oid); err != nil {
		return fmt.Errorf("claims store: mirror fetched commit: %w", err)
	}
	return nil
}

type item struct{ key, oid string }

// load reads the claim commits of refs (key to oid), sorted by key.
func (s *Store) load(ctx context.Context, refs map[string]string) ([]Claim, []Bad, error) {
	keys := make([]string, 0, len(refs))
	for k := range refs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var todo []item
	got := map[string]entry{}
	for _, k := range keys {
		if e, ok := s.memo.get(k, refs[k]); ok {
			got[k] = e
		} else {
			todo = append(todo, item{k, refs[k]})
		}
	}
	if len(todo) > 0 {
		es, err := s.readAll(ctx, todo)
		if err != nil {
			return nil, nil, err
		}
		for i, it := range todo {
			got[it.key] = es[i]
		}
	}
	var cl []Claim
	var bad []Bad
	for _, k := range keys {
		e := got[k]
		if e.rule != "" {
			bad = append(bad, Bad{Key: k, OID: refs[k], Rule: e.rule})
			continue
		}
		ref, _ := claims.RefName(k)
		cl = append(cl, Claim{Key: k, Ref: ref, OID: refs[k], Record: e.rec})
	}
	return cl, bad, nil
}

// checked is one line of cat-file --batch-check. typ is "" for a missing object.
type checked struct {
	oid, typ string
	size     int
}

// batchCheck asks cat-file --batch-check about names, one answer per name.
func (s *Store) batchCheck(ctx context.Context, names []string) ([]checked, error) {
	out, err := s.git(ctx, []byte(strings.Join(names, "\n")+"\n"), nil, "cat-file", "--batch-check")
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(names) {
		return nil, errors.New("claims store: short cat-file --batch-check output")
	}
	res := make([]checked, len(lines))
	for i, l := range lines {
		if f := strings.Fields(l); len(f) == 3 {
			size, err := strconv.Atoi(f[2])
			if err != nil || size < 0 {
				return nil, errors.New("claims store: bad cat-file --batch-check size")
			}
			res[i] = checked{oid: f[0], typ: f[1], size: size}
		}
	}
	return res, nil
}

// readAll returns one entry per item. It fetches what the local object
// database lacks (by ref name), checks sizes before reading and never fails
// on a hostile ref.
func (s *Store) readAll(ctx context.Context, todo []item) ([]entry, error) {
	oids := make([]string, len(todo))
	for i, it := range todo {
		oids[i] = it.oid
	}
	types, err := s.batchCheck(ctx, oids)
	if err != nil {
		return nil, err
	}
	var miss []int
	for i, t := range types {
		if t.typ == "" {
			miss = append(miss, i)
		}
	}
	if len(miss) > 0 {
		if err := s.fetchSeen(ctx, todo, miss); err != nil {
			return nil, err
		}
		again := make([]string, len(miss))
		for j, i := range miss {
			again[j] = oids[i]
		}
		re, err := s.batchCheck(ctx, again)
		if err != nil {
			return nil, err
		}
		for j, i := range miss {
			types[i] = re[j]
		}
	}
	out := make([]entry, len(todo))
	var commits []int
	for i, t := range types {
		switch {
		case t.typ == "":
			out[i] = entry{rule: "object missing"} // not memoized: the caller lists again
		case t.typ != "commit":
			out[i] = entry{rule: "not a commit"}
		default:
			commits = append(commits, i)
		}
		if t.typ != "" && t.typ != "commit" {
			s.memo.put(todo[i].key, todo[i].oid, out[i])
		}
	}
	return out, s.readClaimFiles(ctx, todo, out, commits)
}

// readClaimFiles fills out[i] for each i in commits from <oid>:claim.json.
func (s *Store) readClaimFiles(ctx context.Context, todo []item, out []entry, commits []int) error {
	if len(commits) == 0 {
		return nil
	}
	names := make([]string, len(commits))
	for j, i := range commits {
		names[j] = todo[i].oid + ":" + claimFile
	}
	sizes, err := s.batchCheck(ctx, names)
	if err != nil {
		return err
	}
	var read []int
	var blobs bytes.Buffer
	for j, i := range commits {
		c := sizes[j]
		switch {
		case c.typ != "blob":
			out[i] = entry{rule: "no claim.json"}
		case c.size > MaxBlobBytes:
			out[i] = entry{rule: "over size cap"}
		default:
			read = append(read, i)
			blobs.WriteString(c.oid + "\n")
			continue
		}
		s.memo.put(todo[i].key, todo[i].oid, out[i])
	}
	if len(read) == 0 {
		return nil
	}
	data, err := s.git(ctx, blobs.Bytes(), nil, "cat-file", "--batch")
	if err != nil {
		return err
	}
	rd := bufio.NewReader(bytes.NewReader(data))
	for _, i := range read {
		header, err := rd.ReadString('\n')
		f := strings.Fields(header)
		if err != nil || len(f) != 3 || f[1] != "blob" {
			return errors.New("claims store: unexpected cat-file --batch output")
		}
		size, err := strconv.Atoi(f[2])
		if err != nil || size < 0 || size > MaxBlobBytes {
			return errors.New("claims store: unexpected cat-file --batch size")
		}
		body := make([]byte, size+1)
		if _, err := io.ReadFull(rd, body); err != nil {
			return fmt.Errorf("claims store: short cat-file --batch output: %w", err)
		}
		s.blobReads.Add(1)
		s.blobBytes.Add(int64(size))
		out[i] = s.memo.parse(todo[i].key, todo[i].oid, body[:size])
	}
	return nil
}

// MaxLogRead caps the commits one ReadLog walks.
const MaxLogRead = 1000

// LogItem is one audit entry and the commit that holds it.
type LogItem struct {
	OID   string
	Entry claims.LogEntry
}

// ReadLog walks the log newest first through at most max commits (capped at
// MaxLogRead) and returns the readable entries. A commit without a readable
// entry.json is skipped. An absent log is an empty list.
func (s *Store) ReadLog(ctx context.Context, max int) ([]LogItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if max <= 0 {
		return nil, nil
	}
	res, err := s.readRefs(ctx, LogRef)
	if err != nil || res.LogOID == "" {
		return nil, err
	}
	if err := s.haveLogTip(ctx, res.LogOID); err != nil {
		return nil, err
	}
	out, err := s.git(ctx, nil, nil, "rev-list", "--first-parent", "--max-count="+strconv.Itoa(min(max, MaxLogRead)), res.LogOID, "--")
	if err != nil {
		return nil, err
	}
	var items []LogItem
	for _, oid := range strings.Fields(string(out)) {
		if !oidPat.MatchString(oid) {
			return nil, errors.New("claims store: bad rev-list output")
		}
		data, ok, err := s.readBlob(ctx, oid+":"+logFile)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if e, err := claims.ParseLogEntry(data); err == nil {
			items = append(items, LogItem{OID: oid, Entry: e})
		}
	}
	return items, nil
}

// readBlob reads the blob named by spec when it is one within MaxBlobBytes;
// the size is checked before the content is read.
func (s *Store) readBlob(ctx context.Context, spec string) ([]byte, bool, error) {
	c, err := s.batchCheck(ctx, []string{spec})
	if err != nil || c[0].typ != "blob" || c[0].size > MaxBlobBytes {
		return nil, false, err
	}
	data, err := s.git(ctx, nil, nil, "cat-file", "blob", c[0].oid)
	if err != nil {
		return nil, false, err
	}
	s.blobReads.Add(1)
	s.blobBytes.Add(int64(len(data)))
	return data, len(data) == c[0].size, nil
}

// fetchSeen fetches the refs of todo[miss] by name into the private mirror.
// One batch is tried first; if it fails (a ref moved or went away) each ref is
// tried alone and the ones that still fail stay missing.
func (s *Store) fetchSeen(ctx context.Context, todo []item, miss []int) error {
	var specs []string
	for _, i := range miss {
		specs = append(specs, "+"+claimPrefix+todo[i].key+":"+seenPrefix+todo[i].key)
	}
	for chunk := range slices.Chunk(specs, 200) {
		s.fetches.Add(int64(len(chunk)))
		args := append([]string{"fetch", "--no-tags", "--quiet", s.remote}, chunk...)
		if _, err := s.git(ctx, nil, nil, args...); err == nil {
			continue
		} else if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		for _, spec := range chunk {
			if _, err := s.git(ctx, nil, nil, "fetch", "--no-tags", "--quiet", s.remote, spec); err != nil && ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}
	return nil
}
