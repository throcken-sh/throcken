// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A brief with a tag line above the header lints as it is, with the header
// fields read from the header and not from flags.
func TestLaunchLintAcceptsMarkerLine(t *testing.T) {
	root := t.TempDir()
	writeRuleFile(t, root, "template.json", `{"version":1,"hosts":["laptop"],"clauses":[{"id":"sign-off","rule":"sign-off","text":"Sign off every commit.","require":"Sign off"}]}`)
	brief := "BRIEF-TAG id=0123abcdef\nItem 5. Repo acme/site. Worktree current. Host laptop. Kind build.\n\nAdd a retry to the sync job. Check that the tests pass.\n\nStanding rules:\n- Sign off every commit.\n"
	writeRuleFile(t, root, "brief.md", brief)
	run := func(file string) (int, string) {
		var out, errb strings.Builder
		code := runMain([]string{"launch", "lint", "--kind", "build", "--brief", root + "/" + file, "--template", root + "/template.json", "--repo-root", root}, nil, &out, &errb, func(string) string { return "" })
		return code, out.String() + errb.String()
	}
	if code, got := run("brief.md"); code != 0 {
		t.Fatalf("exit %d: %s", code, got)
	}
	writeRuleFile(t, root, "bad.md", strings.Replace(brief, "- Sign off every commit.\n", "", 1))
	if code, got := run("bad.md"); code != 1 || !strings.Contains(got, "clause-missing: sign-off") {
		t.Fatalf("exit %d: %s", code, got)
	}
}

// Prose with no header is not a brief, even when every flag is given.
func TestLaunchLintNeedsHeader(t *testing.T) {
	root := t.TempDir()
	writeRuleFile(t, root, "template.json", `{"version":1,"hosts":["laptop"],"clauses":[]}`)
	writeRuleFile(t, root, "prose.md", "Please add a retry to the sync job and check that the tests pass.\n")
	args := []string{"launch", "lint", "--kind", "build", "--item", "5", "--repo", "acme/site", "--worktree", "current", "--host", "laptop", "--brief", root + "/prose.md", "--template", root + "/template.json", "--repo-root", root}
	var out, errb strings.Builder
	code := runMain(args, nil, &out, &errb, func(string) string { return "" })
	if code == 0 || !strings.Contains(out.String(), "no header") {
		t.Fatalf("exit %d: %s%s", code, out.String(), errb.String())
	}
	// With --json the finding is JSON a consumer can parse.
	out.Reset()
	errb.Reset()
	if code := runMain(append(args, "--json"), nil, &out, &errb, func(string) string { return "" }); code != 1 {
		t.Fatalf("exit %d: %s%s", code, out.String(), errb.String())
	}
	var got struct {
		OK     bool
		Errors []string
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil || got.OK || len(got.Errors) != 1 || !strings.Contains(got.Errors[0], "no header") {
		t.Fatalf("%v: %q", err, out.String())
	}
}
