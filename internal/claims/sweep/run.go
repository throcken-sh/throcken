// SPDX-License-Identifier: Apache-2.0

package sweep

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/store"
)

// Claims is what the sweep needs of the store; *store.Store satisfies it.
type Claims interface {
	List(ctx context.Context) (store.Snapshot, error)
	Release(ctx context.Context, c store.Claim, as, reason string) error
	ReadLog(ctx context.Context, max int) ([]store.LogItem, error)
}

// Mirror is what the sweep needs of the issue mirror: four idempotent,
// full-state operations.
type Mirror interface {
	Render(ctx context.Context, c store.Claim) error
	RenderHive(ctx context.Context, c claims.Claim) error
	Clear(ctx context.Context, key, reason string) error
	Vanished(ctx context.Context, key, lastOID string) error
}

// StateStore is the git side of the state ref. Read returns ErrDamaged with the
// oid when the ref holds something unreadable, and no data and no oid when the
// ref is absent.
type StateStore interface {
	Read(ctx context.Context) (data []byte, oid string, err error)
	Write(ctx context.Context, data []byte, expectOID string) (string, error)
}

// ErrTruncated is returned by Deps.Merged, together with the list it did read,
// when the page limit cut the list short. Run keeps the list and warns.
var ErrTruncated = errors.New("merged pull request list truncated")

// Deps is everything Run touches. Hive is built by the caller from the hive
// leases, so this package never imports comb.
type Deps struct {
	Claims Claims
	Mirror Mirror
	State  StateStore
	Hive   func(ctx context.Context) ([]claims.Claim, error)
	Now    func() time.Time
	Log    io.Writer
	// Merged lists the pull requests merged since a time. Nil means no release
	// on merge. It returns ErrTruncated with the partial list when the list was
	// cut short.
	Merged func(ctx context.Context, since time.Time) ([]Merged, error)
}

// Result counts what a run did (or, under dry-run, would do).
type Result struct {
	Expired, Released, Rendered, Vanished int
	Warnings                              []string
	StateWritten                          bool
	Reports                               []Report
}

func short(oid string) string { return oid[:min(12, len(oid))] }

// Run does one sweep: read, plan, act, write the state last. A List failure
// ends the run before any write.
func Run(ctx context.Context, d Deps, dry bool) (Result, error) {
	var res Result
	out := d.Log
	if out == nil {
		out = io.Discard
	}
	warn := func(format string, a ...any) { res.Warnings = append(res.Warnings, fmt.Sprintf(format, a...)) }
	now := d.Now().UTC().Truncate(time.Second)
	if c, ok := d.State.(interface{ setClock(func() time.Time) }); ok {
		c.setClock(d.Now)
	}

	data, stateOID, serr := d.State.Read(ctx)
	in := Input{Now: now, DryRun: dry}
	// Only a read that failed for another reason than damage leaves the oid
	// unknown, and then nothing is written.
	writeState := serr == nil || errors.Is(serr, ErrDamaged)
	switch {
	case serr == nil && data != nil:
		if st, perr := ParseState(data, now); perr == nil {
			in.State, in.StateOK = st, true
		}
	case !writeState:
		warn("read the state ref failed")
	}
	snap, err := d.Claims.List(ctx)
	if err != nil {
		return res, fmt.Errorf("list claims: %w", err)
	}
	in.Claims, in.Bad = snap.Claims, snap.Bad
	if d.Hive != nil {
		if in.Hive, err = d.Hive(ctx); err != nil {
			warn("read the hive claims failed")
		}
	}
	if d.Merged != nil && len(snap.Claims) > 0 {
		in.Merged, err = d.Merged(ctx, Since(now, in.State, in.StateOK))
		switch {
		case errors.Is(err, ErrTruncated):
			warn("merged pull request list truncated")
		case err != nil:
			in.Merged = nil
			warn("read the merged pull requests failed")
		}
	}
	named := slices.ContainsFunc(in.Merged, func(m Merged) bool { return m.Task != "" })
	if (in.StateOK && missing(in.State, snap)) || named {
		if in.Log, err = d.Claims.ReadLog(ctx, store.MaxLogRead); err != nil {
			in.StateOK, in.Merged = false, nil
			warn("read the claim log failed")
		}
	}

	act := Plan(in)
	for _, r := range act.Reports {
		fmt.Fprintf(out, "report %s %s %d\n", r.Kind, cmp.Or(r.Key, "-"), r.N)
	}
	res.Reports = act.Reports
	byKey := map[string]store.Claim{}
	for _, c := range in.Claims {
		byKey[c.Key] = c
	}
	hive := map[string]claims.Claim{}
	for _, h := range in.Hive {
		hive[h.Key] = h
	}
	step := func(verb, key, oid string, count *int, do func() error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if dry {
			fmt.Fprintf(out, "would %s %s %s\n", verb, key, short(oid))
			*count++
			return nil
		}
		if err := do(); err != nil {
			if ctx.Err() == nil {
				warn("%s %s failed", verb, key)
			}
			return nil
		}
		*count++
		return nil
	}

	for _, c := range act.Expire {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if dry {
			fmt.Fprintf(out, "would expire %s %s\n", c.Key, short(c.OID))
			res.Expired++
			continue
		}
		err := d.Claims.Release(ctx, c, "sweep", claims.ReasonExpired)
		switch {
		case err == nil:
			// Succeeded: counted and printed below even if the context
			// ended just after the deletion.
		case ctx.Err() != nil:
			return res, ctx.Err()
		case errors.Is(err, store.ErrLost):
			fmt.Fprintf(out, "skipped, moved %s\n", c.Key)
			continue
		default:
			warn("expire %s failed", c.Key)
			continue
		}
		res.Expired++
		fmt.Fprintf(out, "expired %s %s held-for %s\n", c.Key, short(c.OID), max(0, now.Sub(c.Record.ClaimedAt)).Truncate(time.Second))
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := d.Mirror.Clear(ctx, c.Key, claims.ReasonExpired); err != nil {
			warn("clear %s failed", c.Key)
		}
	}
	for _, r := range act.Release {
		c := r.Claim
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if dry {
			fmt.Fprintf(out, "would release %s %s %s\n", c.Key, short(c.OID), r.Reason)
			res.Released++
			continue
		}
		// The store wants the holder for a merge; the merged PR is the proof.
		err := d.Claims.Release(ctx, c, c.Record.Holder, r.Reason)
		switch {
		case err == nil:
		case ctx.Err() != nil:
			return res, ctx.Err()
		case errors.Is(err, store.ErrLost):
			fmt.Fprintf(out, "skipped, moved %s\n", c.Key)
			continue
		default:
			warn("release %s failed", c.Key)
			continue
		}
		res.Released++
		fmt.Fprintf(out, "released %s %s %s\n", c.Key, short(c.OID), r.Reason)
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := d.Mirror.Clear(ctx, c.Key, r.Reason); err != nil {
			warn("clear %s failed", c.Key)
		}
	}
	for _, key := range act.Render {
		var err error
		if c, ok := byKey[key]; ok {
			err = step("render", key, c.OID, &res.Rendered, func() error { return d.Mirror.Render(ctx, c) })
		} else {
			err = step("render", key, "", &res.Rendered, func() error { return d.Mirror.RenderHive(ctx, hive[key]) })
		}
		if err != nil {
			return res, err
		}
	}
	for _, v := range act.Vanished {
		err := step("announce vanished", v.Key, v.LastOID, &res.Vanished, func() error { return d.Mirror.Vanished(ctx, v.Key, v.LastOID) })
		if err != nil {
			return res, err
		}
	}

	if ctx.Err() != nil || dry || !writeState {
		return res, ctx.Err()
	}
	body, err := act.Next.Render()
	if err == nil {
		_, err = d.State.Write(ctx, body, stateOID)
	}
	if err != nil {
		warn("write the state ref failed")
		return res, nil
	}
	res.StateWritten = true
	return res, nil
}

// missing reports whether a state key has no ref in the snapshot, so the log
// is worth reading.
func missing(st State, snap store.Snapshot) bool {
	have := make(map[string]bool, len(snap.Claims)+len(snap.Bad))
	for _, c := range snap.Claims {
		have[c.Key] = true
	}
	for _, b := range snap.Bad {
		have[b.Key] = true
	}
	for k := range st.OIDs {
		if !have[k] {
			return true
		}
	}
	return false
}
