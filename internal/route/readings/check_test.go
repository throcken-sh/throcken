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
		"printed nothing":                   " \n\n",
		"printed 2 lines":                   good + "\n" + good,
		"printed 3 lines":                   "Usage report\n" + good + "\nbye",
		"did not print a reading line":      "weekly: 40% used",
		"did not print a reading line: \"{": strings.Replace(good, `"plan"`, `"token":"x","plan"`, 1),
		"did not print a reading line: \"[": "[" + good + "]",
		"names another plan":                line("beta", now, 40, now+3600),
		"in the future":                     line("alpha", now+121, 40, now+3600),
		"over 8 days old":                   line("alpha", now-Keep-1, 40, now+3600),
		"has no window":                     fmt.Sprintf(`{"plan":"alpha","at":%d,"windows":{}}`, now),
		"has no window: ":                   fmt.Sprintf(`{"plan":"alpha","at":%d}`, now),
		"used figure outside 0 to 100":      line("alpha", now, 100.5, now+3600),
		"used figure outside 0 to 100: ":    line("alpha", now, -1, now+3600),
		"a reset that has passed":           line("alpha", now, 40, now),
		"did not print a reading line:":     good + " " + good,
	} {
		_, err := Parse([]byte(out), "alpha", now)
		var inv *InvalidError
		if !errors.As(err, &inv) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	// A reading 2 minutes ahead is inside the skew a decision allows.
	if _, err := Parse([]byte(line("alpha", now+120, 40, now+3600)), "alpha", now); err != nil {
		t.Errorf("skew: %v", err)
	}
}

// At most MaxExcerpt bytes of an invalid line reach the error, and only of
// its first line (T-219 acceptance 4).
func TestInvalidLineIsCutAt200Bytes(t *testing.T) {
	head := strings.Repeat("word ", MaxExcerpt/5)
	_, err := Parse([]byte(head+"SECRET-TAIL"), "alpha", now)
	var inv *InvalidError
	if !errors.As(err, &inv) || inv.Excerpt != head || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("one long line: %v", err)
	}
	_, err = Parse([]byte("first\nSECRET second line\n"), "alpha", now)
	if !errors.As(err, &inv) || inv.Excerpt != "first" || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("two lines: %v", err)
	}
}

// What is shown of an invalid line is made safe to print: a long unbroken
// run, which is what a key or a token looks like, is hidden, a character
// that is not printable becomes a question mark, and a cut never leaves half
// a character. A reading line itself has no run long enough to hide.
func TestExcerptIsSanitized(t *testing.T) {
	for in, want := range map[string]string{
		"error: token sk-live_0123456789abcdefABCDEF expired":                     "error: token [hidden] expired",
		"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl": "Authorization: Bearer [hidden]",
		"key=AKIA0123456789ABCDEF&x=1":                                            "[hidden]&x=1",
		"nineteen chars 0123456789abcdefghi stay":                                 "nineteen chars 0123456789abcdefghi stay",
		"twenty chars 0123456789abcdefghij go":                                    "twenty chars [hidden] go",
		"a\x1b[2Jb\x00c\td":                                                       "a?[2Jb?c?d",
		"caf\u00e9 \u202e reversed":                                               "caf\u00e9 ? reversed",
		"bad \xff utf8":                                                           "bad ? utf8",
		strings.Repeat("a", MaxExcerpt+50):                                        "[hidden]",
		strings.Repeat("ab ", 66) + "a\u00e9zzzz":                                 strings.Repeat("ab ", 66) + "a",
	} {
		if got := excerpt([]byte(in)); got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
	}
	good := line("alpha", now, 40.25, now+3600)
	if got := excerpt([]byte(good)); got != good {
		t.Errorf("a reading line must stay readable: %q", got)
	}
	_, err := Parse([]byte("login failed for key sk-live_0123456789abcdefABCDEF\n"), "alpha", now)
	if err == nil || strings.Contains(err.Error(), "0123456789") || !strings.Contains(err.Error(), "login failed for key [hidden]") {
		t.Fatalf("got %v", err)
	}
}
