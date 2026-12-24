// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var fencedBlock = regexp.MustCompile("(?s)```([a-z]*)\n(.*?)```")

// harnessTime matches a time as the route, usage and pace commands print it.
var harnessTime = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ`)

// harnessBlocks returns the fenced code blocks of the given language, in order.
func harnessBlocks(doc, lang string) []string {
	var out []string
	for _, m := range fencedBlock.FindAllStringSubmatch(doc, -1) {
		if m[1] == lang {
			out = append(out, m[2])
		}
	}
	return out
}

// TestHarnessDocExamples pastes every sh block of docs/harness.md, in order,
// into one shell that starts in an empty directory, with a binary built from
// this tree on PATH. It is a throwaway repository, never this one. The blocks
// must all succeed, and the output must show what the page says it shows.
func TestHarnessDocExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	root := driftRepoRoot(t)
	doc := driftRead(t, root, "docs/harness.md")
	blocks := harnessBlocks(doc, "sh")
	if len(blocks) < 10 {
		t.Fatalf("want the guide's sh examples, got %d blocks", len(blocks))
	}

	bin := buildCleanThrocken(t, root)

	work := t.TempDir()
	home := t.TempDir()
	cmd := exec.Command("sh", "-e", "-c", strings.Join(blocks, "\n"))
	cmd.Dir = work
	cmd.Env = []string{
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + home,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	}
	raw, err := cmd.CombinedOutput()
	out := string(raw)
	if err != nil {
		t.Fatalf("the guide's examples failed in an empty repo: %v\n%s", err, out)
	}
	for _, want := range []string{
		"sign-off\tproject\tb",
		"small-prs",
		"no-force-push\textra",
		"[no-force-push] Never force push. Add a commit on top.",
		"clause-missing: sign-off (rule sign-off)",
		"gate: no gate entry",
		"UNKNOWN gate: no deploy job detected",
		"exit 1",
		"exit 0",
		"route alpha: a-large on vendor-a, 58.0 points left, pace unknown",
		"no route for review\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output of the guide's examples lacks %q:\n%s", want, out)
		}
	}
	// The route and usage output the page shows is the output of its own
	// examples.
	// Times differ from run to run, so they are compared as a placeholder.
	shown := 0
	timed := harnessTime.ReplaceAllString(out, "<TIME>")
	for _, block := range harnessBlocks(doc, "text") {
		for _, start := range []string{"route ", "no route ", "fail  ", "read  ", "set   ", "alpha: "} {
			if strings.HasPrefix(block, start) {
				shown++
				if !strings.Contains(timed, harnessTime.ReplaceAllString(block, "<TIME>")) {
					t.Errorf("the page shows output its examples did not print:\n%s", block)
				}
			}
		}
	}
	if shown != 6 {
		t.Errorf("want the six route, usage and pace outputs of the page, got %d", shown)
	}
	// The guide has to show a reset that could not be scored (T-220).
	if !strings.Contains(out, "weekly: unmeasured, the last reading was 1440 minutes before the reset, 55% used") {
		t.Errorf("the guide's pace report must show an unmeasured reset:\n%s", out)
	}
	// The plan file of the demo sits in a checkout, so the first usage read
	// is refused and runs nothing.
	if !strings.Contains(out, "refusing to run reader commands from plans.json: it is inside the repository checkout ") {
		t.Errorf("the guide's first usage read must be refused:\n%s", out)
	}
	if strings.Count(out, "Never force push. Add a commit on top.") != 1 {
		t.Errorf("the quoted mention of the force push must not be denied:\n%s", out)
	}
}

// buildCleanThrocken builds the working tree into a directory and returns it.
// The tree is copied into a throwaway repository and committed first, so the
// binary carries a clean commit stamp, which throcken init needs to pin the gate
// even when the tree being tested has uncommitted edits.
func buildCleanThrocken(t *testing.T, root string) string {
	t.Helper()
	src := t.TempDir()
	list, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	for _, rel := range strings.Split(string(list), "\x00") {
		if rel == "" {
			continue
		}
		from := filepath.Join(root, rel)
		info, err := os.Lstat(from)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, data, info.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=doctest", "-c", "user.email=doctest@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		c.Dir = src
		c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	git("init", "-q")
	git("add", "-A")
	git("commit", "-q", "-m", "doc test snapshot")
	bin := t.TempDir()
	build := exec.Command("go", "build", "-buildvcs=true", "-o", filepath.Join(bin, "throcken"), "./cmd/throcken")
	build.Dir = src
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

// TestHarnessDocStatus fails when the page stops naming the commands it
// documents or stops saying that they run locally.
func TestHarnessDocStatus(t *testing.T) {
	doc := driftRead(t, driftRepoRoot(t), "docs/harness.md")
	for _, want := range []string{
		"throcken rules",
		"throcken hook",
		"throcken launch lint",
		"throcken newrepo check",
		"throcken route",
		"starts nothing",
		"throcken usage read",
		"throcken usage set",
		"throcken pace report",
		"A score needs a reading close to the reset",
		"Most subscriptions have no supported usage reader",
		"may break the day that text changes",
		"send nothing over the network",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("harness.md lacks %q", want)
		}
	}
}

// TestHarnessDocFlags fails when a flag the guide names is missing from the
// help of the command it is listed under.
func TestHarnessDocFlags(t *testing.T) {
	doc := driftRead(t, driftRepoRoot(t), "docs/harness.md")
	for cmd, flags := range map[string][]string{
		"hook":    {"--write", "--settings", "--action", "--rule", "--since", "--until", "--limit", "--json"},
		"rules":   {"--class", "--dry-run", "--file", "--layer", "--id", "--check", "--clause"},
		"launch":  {"--kind", "--brief"},
		"newrepo": {"--release", "--json"},
		"route":   {"--kind", "--exclude", "--plans", "--readings", "--json"},
		"usage":   {"--plan", "--timeout", "--allow-repo-file", "--window", "--used", "--reset", "--plans", "--readings"},
	} {
		help := driftHelp(t, cmd)
		if cmd == "rules" {
			help += driftHelp(t, "rules", "add")
		}
		for _, f := range flags {
			name := strings.TrimPrefix(f, "--")
			if !strings.Contains(doc, f) {
				t.Errorf("harness.md does not mention %s", f)
			}
			if !strings.Contains(help, f) && !strings.Contains(help, " -"+name) && !strings.Contains(help, "\n  -"+name) {
				t.Errorf("throcken %s -h does not list %s", cmd, f)
			}
		}
	}
	if !strings.HasPrefix(doc, "<!-- SPDX-License-Identifier: Apache-2.0 -->\n") {
		t.Error("harness.md must start with the SPDX header")
	}
	if strings.ContainsAny(doc, "\u2013\u2014") {
		t.Error("harness.md contains an en or em dash")
	}
}
