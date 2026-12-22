// SPDX-License-Identifier: Apache-2.0

package launch

import "testing"

const preambleTask = "Add a retry to the sync job. Check that the tests pass."

// An assembler may write a tag line and blank lines above the header. The
// brief lints as it would without them.
func TestPreambleBeforeHeader(t *testing.T) {
	e := setup(t)
	body, _ := Assemble(e.tpl, "build", "org/hq", "current", "host-a", 1, preambleTask)
	for name, pre := range map[string]string{
		"marker":                  "BRIEF-TAG id=0123abcdef\n",
		"marker and blank":        "\nBRIEF-TAG id=0123abcdef\n\n",
		"blank lines":             "\n\n",
		"marker with CRLF":        "BRIEF-TAG id=0123abcdef\r\n\r\n",
		"lowercase marker, space": "  tag_1 id=Ab12  \n",
	} {
		t.Run(name, func(t *testing.T) {
			brief := pre + body
			item, repo, wt, host, kind, ok := ParseHeader(brief)
			if !ok || item != 1 || repo != "org/hq" || wt != "current" || host != "host-a" || kind != "build" {
				t.Fatalf("header: %d %q %q %q %q %v", item, repo, wt, host, kind, ok)
			}
			if got := TaskFromBrief(brief); got != TaskFromBrief(body) {
				t.Fatalf("task %q differs from %q", got, TaskFromBrief(body))
			}
			got := Lint(e.input(TaskFromBrief(brief), brief, "host-a", "host-a", "current", "org/hq", "build", 1, nil))
			if len(got.Errors) != 0 {
				t.Fatalf("errors: %v", got.Errors)
			}
		})
	}
}

// Only blank lines and one marker line are skipped. Other text above the
// header, a second marker or a marker below it is not.
func TestPreambleDoesNotHideOtherText(t *testing.T) {
	e := setup(t)
	body, _ := Assemble(e.tpl, "build", "org/hq", "current", "host-a", 1, preambleTask)
	for name, brief := range map[string]string{
		"prose above":    "Please do this first.\n" + body,
		"two markers":    "BRIEF-TAG id=01\nBRIEF-TAG id=02\n" + body,
		"not a marker":   "BRIEF-TAG id=\n" + body,
		"marker in body": body + "BRIEF-TAG id=01\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, _, _, _, _, ok := ParseHeader(brief)
			if name == "marker in body" {
				if !ok {
					t.Fatal("a marker below the header must not break it")
				}
				return
			}
			if ok {
				t.Fatal("the header must not be found")
			}
		})
	}
}
