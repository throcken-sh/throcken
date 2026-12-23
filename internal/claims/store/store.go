// SPDX-License-Identifier: Apache-2.0

// Package store is the one place that creates and releases
// refs/throcken/claims/<key> refs and appends to refs/throcken/claim-log. It runs
// git and decides nothing about who may claim: the rules live in
// internal/claims.
//
// Shape. A claim ref points at a commit whose tree is exactly one blob,
// claim.json (the bytes of Record.Render), with message "claim <key>". A
// create commit has no parent; a later takeover or renew commit has the old
// claim as its parent. The log ref points at a chain of commits, each with one entry.json
// (the bytes of LogEntry.Render), message "log <key> <reason>", whose parent is
// the previous tip. Author and committer are "throcken <throcken@localhost>", both
// dates are the store's clock, nothing is signed. Every write is one atomic
// push and every ref in it has a lease on the oid the caller read.
//
// The listing mirrors commits it has to fetch into refs/throcken/claims-seen/,
// never into refs/throcken/claims/, so the local object database is the cache.
package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

// Errors. Each is wrapped with the key, never a login or a path.
var (
	ErrExists      = errors.New("claim already exists")
	ErrLost        = errors.New("claim moved or is gone")
	ErrNotHolder   = errors.New("caller is not the holder")
	ErrNotTakeable = errors.New("claim is not past expiry plus grace")
	ErrReason      = errors.New("reason is not allowed here")
	ErrHiveKey     = errors.New("hive keys are not written by this layer")
	ErrTooMany     = errors.New("too many claim refs")
)

// HeldError is a lost Create. Held is nil when the existing ref is unreadable,
// and then Rule says why. Error() never carries the holder.
type HeldError struct {
	Key  string
	Held *Claim
	Rule string
}

func (e *HeldError) Error() string {
	if e.Held == nil {
		return "claim " + e.Key + " exists and is unreadable: " + e.Rule
	}
	return "claim " + e.Key + " is held"
}

// Unwrap makes errors.Is(err, ErrExists) true.
func (e *HeldError) Unwrap() error { return ErrExists }

// Options configures a Store. RepoDir (a git repository the commits are built
// in) and Remote (a remote name of that repository) are required.
type Options struct {
	RepoDir, Remote, GitBinary string
	ExtraEnv                   []string
	Now                        func() time.Time // nil means time.Now
}

// Store is safe for concurrent use.
type Store struct {
	repoDir, remote, gitBin string
	extraEnv                []string
	now                     func() time.Time
	memo                    memo

	pushes, fetches, blobReads, blobBytes atomic.Int64 // counters for tests
}

// New validates o and runs no git.
func New(o Options) (*Store, error) {
	if o.RepoDir == "" {
		return nil, errors.New("claims store: RepoDir is required")
	}
	if !remotePat.MatchString(o.Remote) {
		return nil, errors.New("claims store: Remote is required and must be a plain remote name")
	}
	s := &Store{repoDir: o.RepoDir, remote: o.Remote, gitBin: o.GitBinary,
		extraEnv: slices.Clone(o.ExtraEnv), now: o.Now}
	if s.gitBin == "" {
		s.gitBin = "git"
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s, nil
}

func wrap(key string, err error) error { return fmt.Errorf("%s: %w", key, err) }

// asciiEqualFold compares logins with A to Z folded and nothing else.
func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if x >= 'A' && x <= 'Z' {
			x += 'a' - 'A'
		}
		if y >= 'A' && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// preflightCreate checks rec and returns its ref, before any git runs.
func preflightCreate(rec claims.Record) (string, error) {
	if claims.IsHiveKey(rec.Key) {
		return "", wrap(rec.Key, ErrHiveKey)
	}
	if err := rec.Validate(); err != nil {
		return "", err
	}
	return claims.RefName(rec.Key)
}

// checkClaim refuses a Claim value that does not name a writable ref.
func checkClaim(c Claim) (string, error) {
	ref, err := claims.RefName(c.Key)
	if err != nil {
		if claims.IsHiveKey(c.Key) {
			return "", wrap(c.Key, ErrHiveKey)
		}
		return "", err
	}
	if c.Ref != ref || !oidPat.MatchString(c.OID) || c.Record.Key != c.Key {
		return "", wrap(c.Key, errors.New("malformed Claim value"))
	}
	return ref, nil
}

// preflightRelease applies the who-and-why rules of Release.
func preflightRelease(c Claim, as, reason string, now time.Time) error {
	if _, err := checkClaim(c); err != nil {
		return err
	}
	switch reason {
	case claims.ReasonReleased, claims.ReasonMerged, claims.ReasonBackedOff:
		if !asciiEqualFold(as, c.Record.Holder) {
			return wrap(c.Key, ErrNotHolder)
		}
	case claims.ReasonExpired:
		if !c.Record.CanTakeOver(now) {
			return wrap(c.Key, ErrNotTakeable)
		}
	default: // including taken-over, which only Takeover writes
		return wrap(c.Key, ErrReason)
	}
	return nil
}

// preflightTakeover applies the who-and-when rules of Takeover: prev must name
// a writable ref, rec must be a valid record for the same key, and prev must be
// past expiry plus grace.
func preflightTakeover(prev Claim, rec claims.Record, now time.Time) error {
	if _, err := checkClaim(prev); err != nil {
		return err
	}
	if rec.Key != prev.Key {
		return wrap(prev.Key, errors.New("record key differs from the claim key"))
	}
	if !prev.Record.CanTakeOver(now) {
		return wrap(prev.Key, ErrNotTakeable)
	}
	return rec.Validate()
}

// Takeover replaces a claim that is past expiry plus grace. One atomic push
// moves the claim ref from prev.OID to a child commit of prev.OID holding rec
// and appends a taken-over entry for the previous holder to the log. A claim
// that moved meanwhile is ErrLost.
func (s *Store) Takeover(ctx context.Context, prev Claim, rec claims.Record) (Claim, error) {
	now := s.now()
	err := preflightTakeover(prev, rec, now)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return Claim{}, err
	}
	files, err := buildClaimFiles(rec)
	if err != nil {
		return Claim{}, err
	}
	oid, err := s.writeCommit(ctx, files, prev.OID, "claim "+rec.Key)
	if err != nil {
		return Claim{}, err
	}
	e := claims.LogEntry{V: claims.RecordVersion, Key: prev.Key, Holder: prev.Record.Holder,
		Reason: claims.ReasonTakenOver, At: now.UTC().Truncate(time.Second), Oid: prev.OID}
	if err := s.writeAndLog(ctx, prev.Key, prev.Ref, prev.OID, oid, e); err != nil {
		return Claim{}, err
	}
	return Claim{Key: rec.Key, Ref: prev.Ref, OID: oid, Record: rec}, nil
}

// Create writes a new claim: one push of a parentless commit that must not
// find the ref. A lost race is a *HeldError.
func (s *Store) Create(ctx context.Context, rec claims.Record) (Claim, error) {
	ref, err := preflightCreate(rec)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return Claim{}, err
	}
	files, err := buildClaimFiles(rec)
	if err != nil {
		return Claim{}, err
	}
	oid, err := s.writeCommit(ctx, files, "", "claim "+rec.Key)
	if err != nil {
		return Claim{}, err
	}
	out, err := s.pushWrites(ctx, []refWrite{{Ref: ref, New: oid}})
	if err == nil {
		return Claim{Key: rec.Key, Ref: ref, OID: oid, Record: rec}, nil
	}
	if ctx.Err() != nil || len(parsePorcelain(out)) == 0 {
		return Claim{}, err
	}
	return Claim{}, s.heldBy(ctx, rec.Key, ref)
}

// heldBy reads the ref that beat a Create once and describes its holder.
func (s *Store) heldBy(ctx context.Context, key, ref string) error {
	res, err := s.readRefs(ctx, ref)
	if err != nil {
		return err
	}
	oid, ok := res.Refs[key]
	if !ok {
		return wrap(key, ErrLost)
	}
	cl, bad, err := s.load(ctx, map[string]string{key: oid})
	if err != nil {
		return err
	}
	if len(cl) == 1 {
		return &HeldError{Key: key, Held: &cl[0]}
	}
	return &HeldError{Key: key, Rule: bad[0].Rule}
}

// Release deletes the claim ref and appends to the log in one atomic push.
// reason is released, merged or backed-off (as must be the holder) or expired
// (the claim must be past expiry plus grace, any caller).
func (s *Store) Release(ctx context.Context, c Claim, as, reason string) error {
	err := preflightRelease(c, as, reason, s.now())
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return err
	}
	e := claims.LogEntry{V: claims.RecordVersion, Key: c.Key, Holder: c.Record.Holder,
		Reason: reason, At: s.now().UTC().Truncate(time.Second), Oid: c.OID}
	return s.writeAndLog(ctx, c.Key, c.Ref, c.OID, "", e)
}

// writeAndLog moves claim ref from expected to next ("" deletes it) and
// appends e to the log in one atomic push, with a lease on both. A rejected
// push is classified by a fresh read: a moved claim is ErrLost and is never
// retried; a moved log tip alone is retried, at most maxRounds times.
func (s *Store) writeAndLog(ctx context.Context, key, ref, expected, next string, e claims.LogEntry) error {
	var last error
	for round := 0; round <= maxRounds; round++ {
		if round > 0 {
			if err := sleepBackoff(ctx); err != nil {
				return err
			}
		}
		cur, err := s.readRefs(ctx, ref, LogRef)
		if err != nil {
			return err
		}
		if cur.Refs[key] != expected {
			return wrap(key, ErrLost)
		}
		logOID, err := s.writeLogCommit(ctx, e, cur.LogOID)
		if err != nil {
			return err
		}
		out, err := s.pushWrites(ctx, []refWrite{
			{Ref: ref, New: next, Expected: expected},
			{Ref: LogRef, New: logOID, Expected: cur.LogOID},
		})
		if err == nil {
			return nil
		}
		if ctx.Err() != nil || len(parsePorcelain(out)) == 0 {
			return err
		}
		last = err
	}
	return wrap(key, fmt.Errorf("log tip kept moving: %w", last))
}
