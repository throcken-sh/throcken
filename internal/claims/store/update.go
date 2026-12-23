// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

// preflightUpdate checks an Update before any git runs: prev names a writable
// ref and is live at now, rec is a valid record for the same key, and the
// holder is unchanged (ASCII fold, as RenewMany compares).
func preflightUpdate(prev Claim, rec claims.Record, now time.Time) error {
	if _, err := checkClaim(prev); err != nil {
		return err
	}
	switch {
	case rec.Key != prev.Key:
		return wrap(prev.Key, errors.New("record key differs from the claim key"))
	case !asciiEqualFold(rec.Holder, prev.Record.Holder):
		return wrap(prev.Key, ErrNotHolder)
	case prev.Record.StateAt(now) != claims.StateLive:
		return wrap(prev.Key, ErrLost)
	}
	return rec.Validate()
}

// Update writes rec, a new record for the same key and holder, as a child
// commit of prev. One atomic push moves the claim ref from prev.OID to it. A
// claim that moved or is gone is ErrLost and is never retried. No claim-log
// entry is written: the T-145 brief names log entries for release and takeover
// only.
func (s *Store) Update(ctx context.Context, prev Claim, rec claims.Record) (Claim, error) {
	err := preflightUpdate(prev, rec, s.now())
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
	out, err := s.pushWrites(ctx, []refWrite{{Ref: prev.Ref, New: oid, Expected: prev.OID}})
	if err == nil {
		return Claim{Key: rec.Key, Ref: prev.Ref, OID: oid, Record: rec}, nil
	}
	if ctx.Err() == nil && len(parsePorcelain(out)) > 0 {
		return Claim{}, wrap(prev.Key, ErrLost)
	}
	return Claim{}, err
}
