// SPDX-License-Identifier: Apache-2.0

package readings

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/throcken-sh/throcken/internal/route"
)

const (
	// Keep is how long a reading stays in the file, in seconds: 8 days.
	Keep = 8 * 24 * 3600
	// maxOutput bounds what is read from a reader. A reading line is far
	// smaller, so more than this is never a valid answer.
	maxOutput = 64 << 10
)

// InvalidError is a reader answer that is not one valid reading line.
// Reason is this package's own words. Nothing the reader printed is in it:
// a reader that fails may print a credential, and no way of cutting or
// masking a line can promise to hide one. The error gives only the size of
// the answer, which is enough to tell an empty answer from a page of text.
type InvalidError struct {
	Reason string
	// Lines and Bytes are the lines that are not blank and the bytes the
	// reader printed. Both are counts, never content.
	Lines int
	Bytes int
}

func (e *InvalidError) Error() string {
	if e.Bytes == 0 {
		return e.Reason
	}
	lines := "lines"
	if e.Lines == 1 {
		lines = "line"
	}
	return fmt.Sprintf("%s (it printed %d bytes in %d %s, not shown: run the reader by hand to see them)", e.Reason, e.Bytes, e.Lines, lines)
}

// Check says whether a reading can be stored for plan at time now. It
// refuses what a decision could never use: another plan's name, a time in
// the future or older than Keep, no window, a used figure outside 0 to 100
// and a reset that has passed.
func Check(r route.Reading, plan string, now int64) error {
	switch {
	case r.Plan != plan:
		return errors.New("the reading names another plan")
	case r.At > now+route.Skew:
		return errors.New("the reading time is in the future")
	case r.At < now-Keep:
		return errors.New("the reading is over 8 days old")
	case len(r.Windows) == 0:
		return errors.New("the reading has no window")
	}
	for _, w := range r.Windows {
		if !(w.Used >= 0 && w.Used <= 100) {
			return errors.New("a window has a used figure outside 0 to 100")
		}
		if w.Reset <= now {
			return errors.New("a window has a reset that has passed")
		}
	}
	return nil
}

// Parse reads what a reader printed for plan. It wants exactly one line
// that is not blank, and that line must be a reading Check accepts. Anything
// else is an *InvalidError.
func Parse(out []byte, plan string, now int64) (route.Reading, error) {
	var lines [][]byte
	for _, l := range bytes.Split(out, []byte("\n")) {
		if l = bytes.TrimSpace(l); len(l) > 0 {
			lines = append(lines, l)
		}
	}
	invalid := func(reason string) (route.Reading, error) {
		return route.Reading{}, &InvalidError{Reason: reason, Lines: len(lines), Bytes: len(out)}
	}
	if len(lines) == 0 {
		return route.Reading{}, &InvalidError{Reason: "the reader printed nothing"}
	}
	if len(lines) != 1 {
		return invalid("the reader did not print exactly one reading line")
	}
	got, err := route.ParseReadings(lines[0])
	if err != nil || len(got) != 1 {
		return invalid("the reader did not print a reading line")
	}
	if err := Check(got[0], plan, now); err != nil {
		return invalid(err.Error())
	}
	return got[0], nil
}
