// SPDX-License-Identifier: Apache-2.0

package route

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
)

// Window is one usage window of a plan at the moment of a reading.
type Window struct {
	// Used is the percentage of the window's included usage spent, 0 to 100.
	Used float64 `json:"used"`
	// Reset is when the window starts again, in Unix seconds.
	Reset int64 `json:"reset"`
}

// Reading is one look at a plan's meter. Whatever produced it, a provider's
// own usage command or a number typed by hand, it has the same shape.
type Reading struct {
	// Plan is the registry id the reading belongs to.
	Plan string `json:"plan"`
	// At is when the meter was read, in Unix seconds.
	At int64 `json:"at"`
	// Billed is true when the meter shows usage that is charged on top of
	// the plan. A billed plan is never routed to.
	Billed bool `json:"billed,omitempty"`
	// Windows maps a window name, such as "session" or "weekly", to its state.
	Windows map[string]Window `json:"windows"`
}

// maxLine bounds one line of a readings file.
const maxLine = 1 << 20

// ParseReadings reads a JSON Lines file of readings. Blank lines are
// skipped. Any other line that is not one valid reading is an error that
// names the line, because a half-read file must not look like spare usage.
func ParseReadings(data []byte) ([]Reading, error) {
	var out []Reading
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	n := 0
	for sc.Scan() {
		n++
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var r Reading
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&r); err != nil {
			return nil, fmt.Errorf("readings: line %d: %w", n, err)
		}
		if dec.More() {
			return nil, fmt.Errorf("readings: line %d: more than one value", n)
		}
		if r.Plan == "" {
			return nil, fmt.Errorf("readings: line %d: no plan", n)
		}
		if r.At <= 0 {
			return nil, fmt.Errorf("readings: line %d: no reading time", n)
		}
		for name, w := range r.Windows {
			if name == "" || math.IsNaN(w.Used) || math.IsInf(w.Used, 0) {
				return nil, fmt.Errorf("readings: line %d: window %q is not readable", n, name)
			}
		}
		out = append(out, r)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("readings: line %d: %w", n+1, err)
	}
	return out, nil
}
