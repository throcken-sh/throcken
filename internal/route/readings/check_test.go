// SPDX-License-Identifier: Apache-2.0

package readings

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

const now = int64(1800000000)

func line(plan string, at int64, used float64, reset int64) string {
	return fmt.Sprintf(`{"plan":%q,"at":%d,"windows":{"weekly":{"used":%v,"reset":%d}}}`, plan, at, used, reset)
}

func TestParseTakesExactlyOneValidLine(t *testing.T) {
	good := line("alpha", now-5, 40, now+3600)
	for _, out := range []string{good, good + "\n", "\n  " + good + "  \n\n"} {
		r, err := Parse([]byte(out), "alpha", now)
		if err != nil || r.Plan != "alpha" || r.At != now-5 || r.Windows["weekly"].Used != 40 {
			t.Fatalf("%q: %+v %v", out, r, err)
		}
	}
	for want, out := range map[string]string{
		"printed nothing":                         " \n\n",
		"did not print exactly one reading line":  good + "\n" + good,
		"did not print exactly one reading line ": "Usage report\n" + good + "\nbye",
		"did not print a reading line":            "weekly: 40% used",
		"did not print a reading line ":           strings.Replace(good, `"plan"`, `"token":"x","plan"`, 1),
		"did not print a reading line  ":          "[" + good + "]",
		"names another plan":                      line("beta", now, 40, now+3600),
		"in the future":                           line("alpha", now+121, 40, now+3600),
		"over 8 days old":                         line("alpha", now-Keep-1, 40, now+3600),
		"has no window":                           fmt.Sprintf(`{"plan":"alpha","at":%d,"windows":{}}`, now),
		"has no window ":                          fmt.Sprintf(`{"plan":"alpha","at":%d}`, now),
		"used figure outside 0 to 100":            line("alpha", now, 100.5, now+3600),
		"used figure outside 0 to 100 ":           line("alpha", now, -1, now+3600),
		"a reset that has passed":                 line("alpha", now, 40, now),
		"did not print a reading line   ":         good + " " + good,
	} {
		_, err := Parse([]byte(out), "alpha", now)
		var inv *InvalidError
		if !errors.As(err, &inv) || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	// A reading 2 minutes ahead is inside the skew a decision allows.
	if _, err := Parse([]byte(line("alpha", now+120, 40, now+3600)), "alpha", now); err != nil {
		t.Errorf("skew: %v", err)
	}
}

// Nothing a reader printed is in the error, whatever it looks like: not a
// long token, not a short one, not one split by other characters, and no
// control character. The error gives the size of the answer only.
func TestInvalidAnswerIsNeverShown(t *testing.T) {
	for _, out := range []string{
		"error: token sk-live_0123456789abcdefABCDEF expired",
		"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl",
		"pin 4711",
		"password: hunter2",
		"user:pa%40ss@host~x",
		"a\x1b[2Jb\x00c\u202e",
		"bad \xff utf8 " + strings.Repeat("\u00e9", 150),
		"first row\nsecond pw=abc\n",
		line("beta", now, 40, now+3600),
		strings.Replace(line("alpha", now, 40, now+3600), `"plan"`, `"token":"abc123","plan"`, 1),
	} {
		_, err := Parse([]byte(out), "alpha", now)
		var inv *InvalidError
		if !errors.As(err, &inv) {
			t.Fatalf("%q: %v", out, err)
		}
		msg := err.Error()
		for _, piece := range strings.FieldsFunc(out, func(r rune) bool { return r == ' ' || r == '\n' }) {
			if len(piece) >= 3 && strings.Contains(msg, piece) {
				t.Errorf("the error shows %q of the answer %q: %s", piece, out, msg)
			}
		}
		for _, r := range msg {
			if r < 0x20 || r == 0x7f || r > 0x7e {
				t.Errorf("the error for %q holds the character %U: %q", out, r, msg)
			}
		}
		if inv.Bytes != len(out) || !strings.Contains(msg, fmt.Sprintf("it printed %d bytes in %d line", len(out), inv.Lines)) || !strings.Contains(msg, "not shown") {
			t.Errorf("%q: the error must give the size: %s", out, msg)
		}
	}
	_, err := Parse([]byte("one\n\n two \nthree\n"), "alpha", now)
	var inv *InvalidError
	if !errors.As(err, &inv) || inv.Lines != 3 || inv.Reason != "the reader did not print exactly one reading line" {
		t.Fatalf("got %v", err)
	}
}
