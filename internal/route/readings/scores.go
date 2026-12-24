// SPDX-License-Identifier: Apache-2.0

package readings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/throcken-sh/throcken/internal/route"
)

// KeepScores is how many scored resets the scores file keeps for a plan.
const KeepScores = 12

// ScoresVersion is the format of the scores file.
const ScoresVersion = 1

// Score is one scored reset as the scores file keeps it.
type Score struct {
	// Window is the usage window that was scored.
	Window string `json:"window"`
	route.Outcome
}

// Scores is the scores file: the last KeepScores scored resets of each plan,
// oldest first. It outlives the readings, which are dropped after Keep.
type Scores struct {
	Version int                `json:"version"`
	Plans   map[string][]Score `json:"plans"`
}

// ScoresPath is the scores file that belongs to a readings file: scores.json
// in the same directory.
func ScoresPath(readingsPath string) string {
	return filepath.Join(filepath.Dir(readingsPath), "scores.json")
}

// LoadScores reads the scores file. A missing file is no scores.
func LoadScores(path string) (Scores, error) {
	s := Scores{Version: ScoresVersion, Plans: map[string][]Score{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&s); err != nil {
		return s, fmt.Errorf("scores: %w", err)
	}
	if s.Version != ScoresVersion {
		return s, fmt.Errorf("scores: version %d is not supported, want %d", s.Version, ScoresVersion)
	}
	if s.Plans == nil {
		s.Plans = map[string][]Score{}
	}
	return s, nil
}

// Resets lists the resets already scored for a plan.
func (s Scores) Resets(plan string) []int64 {
	var out []int64
	for _, sc := range s.Plans[plan] {
		out = append(out, sc.Reset)
	}
	return out
}

// AddScores adds new scores to the file at path under a lock of its own,
// and returns the file as it then stands. A score for a reset
// the file already has, within an hour, is not added again, so two runs that
// scored the same reset keep one. Each plan keeps its newest KeepScores. A
// file that cannot be read is left as it is.
func AddScores(path string, add map[string][]Score) (Scores, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Scores{}, err
	}
	release, err := lock(path+".lock", lockWait)
	if err != nil {
		return Scores{}, err
	}
	defer release()
	s, err := LoadScores(path)
	if err != nil {
		return s, err
	}
	changed := false
	for plan, scores := range add {
		for _, sc := range scores {
			known := false
			for _, have := range s.Plans[plan] {
				if d := have.Reset - sc.Reset; d <= route.EarlyReset && d >= -route.EarlyReset {
					known = true
					break
				}
			}
			if !known {
				s.Plans[plan], changed = append(s.Plans[plan], sc), true
			}
		}
		list := s.Plans[plan]
		sort.SliceStable(list, func(i, j int) bool { return list[i].Reset < list[j].Reset })
		if len(list) > KeepScores {
			list = list[len(list)-KeepScores:]
		}
		s.Plans[plan] = list
	}
	if !changed {
		return s, nil
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return s, err
	}
	return s, replaceFile(path, append(data, '\n'))
}

// replaceFile writes data to a temporary file next to path and renames it
// over path, so a reader sees the old file or the new one.
func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
