// SPDX-License-Identifier: Apache-2.0

package hook

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"strings"
)

// Event is one line of the bypass log.
type Event struct {
	TS     int64  `json:"ts"`
	Action string `json:"action"`
	Rule   string `json:"rule"`
}

// Filter selects events. Empty strings and nil bounds match everything.
// Since is inclusive and Until is exclusive, both in Unix seconds. A bound
// of zero or less is a real cutoff, not an absent one.
type Filter struct {
	Action string
	Rule   string
	Since  *int64
	Until  *int64
}

// Report is the audited view of a log.
type Report struct {
	Events    []Event        // matching events, newest first
	Blocks    int            // matching block events
	Overrides int            // matching override events
	ByRule    map[string]int // matching events per rule
	Malformed int            // lines that were not valid events
}

// Audit reads the log at file. A missing file is an empty log. Lines that
// are not a JSON event with a positive ts and a known action are counted in
// Malformed and skipped, so one damaged line never hides the rest.
func Audit(file string, f Filter) (Report, error) {
	r := Report{ByRule: map[string]int{}}
	in, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	defer in.Close()
	rd := bufio.NewReader(in)
	for {
		line, err := rd.ReadString('\n')
		if strings.TrimSpace(line) != "" {
			var e Event
			if json.Unmarshal([]byte(line), &e) != nil || e.TS <= 0 || (e.Action != "block" && e.Action != "override") || e.Rule == "" {
				r.Malformed++
			} else if f.match(e) {
				r.Events = append(r.Events, e)
				r.ByRule[e.Rule]++
				if e.Action == "block" {
					r.Blocks++
				} else {
					r.Overrides++
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return r, err
		}
	}
	// Stable on the reversed slice keeps log order for equal timestamps, newest line first.
	for i, j := 0, len(r.Events)-1; i < j; i, j = i+1, j-1 {
		r.Events[i], r.Events[j] = r.Events[j], r.Events[i]
	}
	sort.SliceStable(r.Events, func(i, j int) bool { return r.Events[i].TS > r.Events[j].TS })
	return r, nil
}

func (f Filter) match(e Event) bool {
	return (f.Action == "" || f.Action == e.Action) &&
		(f.Rule == "" || f.Rule == e.Rule) &&
		(f.Since == nil || e.TS >= *f.Since) &&
		(f.Until == nil || e.TS < *f.Until)
}
