// SPDX-License-Identifier: Apache-2.0

// Package sweep is the order of one reconcile run: expire claims nobody
// renewed, re-render every issue from the refs, tell a holder when a claim
// vanished, and remember what it saw in refs/throcken/sweep-state. It decides
// nothing about who holds what (internal/claims) and writes no claim except
// through the store. The mirror is a consumer-side interface here, so the
// package builds and tests against fakes.
package sweep

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
)

// StateRef is the one ref the sweep writes besides claim refs and the log.
const StateRef = "refs/throcken/sweep-state"

// Caps (brief sections 5.2 and 5.3).
const (
	Lookback        = 24 * time.Hour
	MaxExpirePerRun = 10
	MaxVanished     = 50
	MaxStateOIDs    = 1000
	MaxStateBytes   = 65536
)

const stateTime = "2006-01-02T15:04:05Z"

var oidPat = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// State is the memory between runs: the run time (UTC, second precision) and
// key to claim oid. It is a hint, never claim state.
type State struct {
	At   time.Time
	OIDs map[string]string
}

type stateWire struct {
	V    int               `json:"v"`
	At   string            `json:"at"`
	OIDs map[string]string `json:"oids"`
}

// ParseState reads state bytes strictly. Anything else is an error and the
// caller treats the state as missing.
func ParseState(data []byte, now time.Time) (State, error) {
	if len(data) > MaxStateBytes {
		return State{}, errors.New("sweep state: over the size cap")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var w stateWire
	if err := dec.Decode(&w); err != nil {
		return State{}, errors.New("sweep state: not one JSON object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return State{}, errors.New("sweep state: more than one JSON value")
	}
	at, err := time.Parse(stateTime, w.At)
	switch {
	case w.V != 1 || err != nil:
		return State{}, errors.New("sweep state: bad version or time")
	case at.After(now.Add(claims.Grace)):
		return State{}, errors.New("sweep state: time is in the future")
	case len(w.OIDs) > MaxStateOIDs:
		return State{}, errors.New("sweep state: too many entries")
	}
	for k, oid := range w.OIDs {
		if !claims.ValidKey(k) || claims.IsHiveKey(k) || !oidPat.MatchString(oid) {
			return State{}, errors.New("sweep state: bad entry")
		}
	}
	if w.OIDs == nil {
		w.OIDs = map[string]string{}
	}
	return State{At: at, OIDs: w.OIDs}, nil
}

// Render is the canonical bytes: keys sorted, one line and a newline.
func (s State) Render() ([]byte, error) {
	oids := s.OIDs
	if oids == nil {
		oids = map[string]string{}
	}
	data, err := json.Marshal(stateWire{V: 1, At: s.At.UTC().Format(stateTime), OIDs: oids})
	if err != nil {
		return nil, fmt.Errorf("sweep state: %w", err)
	}
	return append(data, '\n'), nil
}
