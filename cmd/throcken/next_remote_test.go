// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/claims/source"
	"github.com/throcken-sh/throcken/internal/forge"
)

// nxRemoteFake replaces the remote reader; urls is keyed by remote name. It
// returns the names the reader was asked for.
func nxRemoteFake(t *testing.T, urls map[string]string, err error) *[]string {
	t.Helper()
	var asked []string
	old := nextRemoteURL
	nextRemoteURL = func(_ context.Context, _, remote string) (string, error) {
		asked = append(asked, remote)
		return urls[remote], err
	}
	t.Cleanup(func() { nextRemoteURL = old })
	return &asked
}

// nxRepoSeen replaces the issue lister and records the repository it opened.
func nxRepoSeen(t *testing.T, issues ...forge.Issue) *[]string {
	t.Helper()
	var seen []string
	old := newIssueLister
	newIssueLister = func(repository, token string) (source.IssueLister, error) {
		seen = append(seen, repository)
		return nxLister{list: forge.IssueList{Issues: issues}}, nil
	}
	t.Cleanup(func() { newIssueLister = old })
	return &seen
}

const nxNote = "throcken next: github issues from o/r (remote origin)"

var nxIssue7 = forge.Issue{Number: 7, Title: "Seven", Labels: []string{"priority: p0"}}

// T-161 acceptance test 1.
func TestNextRepoFromRemote(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	seen := nxRepoSeen(t, nxIssue7)
	nxRemoteFake(t, map[string]string{"origin": "https://github.com/o/r.git"}, nil)
	exit, j, errb := nxJ(t, nxVerb(map[string]string{"GITHUB_TOKEN": "t"}), "--repo", f.clone(t))
	if exit != 0 || j.key() != "gh-7" || len(j.Warnings) != 0 || !slices.Equal(*seen, []string{"o/r"}) || !strings.Contains(errb, nxNote+"\n") {
		t.Errorf("%d %q %v %v %q", exit, j.key(), j.Warnings, *seen, errb)
	}
}

// T-161 acceptance test 2: the variable wins and git is not asked.
func TestNextEnvBeatsRemote(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	seen := nxRepoSeen(t, nxIssue7)
	asked := nxRemoteFake(t, map[string]string{"origin": "https://github.com/o/r"}, nil)
	env := map[string]string{"GITHUB_TOKEN": "t", "GITHUB_REPOSITORY": "x/y"}
	exit, j, errb := nxJ(t, nxVerb(env), "--repo", f.clone(t))
	if exit != 0 || j.key() != "gh-7" || !slices.Equal(*seen, []string{"x/y"}) || len(*asked) != 0 || strings.Contains(errb, "github issues from") {
		t.Errorf("%d %q %v %v %q", exit, j.key(), *seen, *asked, errb)
	}
}

// T-161 acceptance test 4: other hosts keep the skip and never print the URL.
func TestNextEnterpriseRemoteKeepsSkip(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	nxRepoSeen(t, nxIssue7)
	op := f.clone(t)
	env := map[string]string{"GITHUB_TOKEN": "t"}
	pre := "github source skipped: GITHUB_REPOSITORY is not set and remote origin "
	for url, want := range map[string]string{
		"https://u:SECRET@ghe.example.com/o/r": pre + "is not a github.com URL (host ghe.example.com)",
		"http://github.com/o/r":                pre + "is not a supported github.com URL",
	} {
		nxRemoteFake(t, map[string]string{"origin": url}, nil)
		exit, out, errb := clRun(nxVerb(env), "--json", "--repo", op)
		if exit != 0 || !strings.Contains(out, `"`+want+`"`) || !strings.Contains(out, "bl-back-1") || strings.Contains(out+errb, "SECRET") || strings.Contains(errb, "github issues from") {
			t.Errorf("%s: %d %q %q", url, exit, out, errb)
		}
		if exit, j, _ := nxJ(t, nxVerb(env), "--repo", op, "--source", "github"); exit != 3 || j.Error.Code != "environment" {
			t.Errorf("%s --source github: %d %+v", url, exit, j.Error)
		}
	}
}

// T-161 acceptance test 5.
func TestNextRemoteNeedsToken(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	nxRepoSeen(t, nxIssue7)
	asked := nxRemoteFake(t, map[string]string{"origin": "https://github.com/o/r"}, nil)
	op := f.clone(t)
	exit, j, _ := nxJ(t, nxVerb(nil), "--repo", op)
	if exit != 0 || !slices.Equal(j.Warnings, []string{"github source skipped: GITHUB_TOKEN is not set"}) || len(*asked) != 0 {
		t.Errorf("%d %v %v", exit, j.Warnings, *asked)
	}
	if exit, j, _ := nxJ(t, nxVerb(nil), "--repo", op, "--source", "github"); exit != 3 || j.Error.Code != "environment" {
		t.Errorf("--source github: %d %+v", exit, j.Error)
	}
}

// T-161 acceptance test 6: the remote read is the claims remote.
func TestNextUsesClaimsRemote(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	seen := nxRepoSeen(t, nxIssue7)
	asked := nxRemoteFake(t, map[string]string{"upstream": "https://github.com/up/r", "origin": "https://github.com/or/r"}, nil)
	env := map[string]string{"GITHUB_TOKEN": "t"}
	cfg, err := os.ReadFile(filepath.Join(f.writer, ".throcken/control/config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ remote, repo string }{{"upstream", "up/r"}, {"origin", "or/r"}} {
		op := f.clone(t)
		clGit(t, op, "", "remote", "add", "upstream", f.remote)
		dir := filepath.Join(op, ".throcken/control")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		body := strings.Replace(string(cfg), "remote: origin", "remote: "+c.remote, 1)
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		*seen, *asked = nil, nil
		if exit, j, _ := nxJ(t, nxVerb(env), "--repo", op); exit != 0 || j.key() != "gh-7" || !slices.Equal(*seen, []string{c.repo}) || !slices.Equal(*asked, []string{c.remote}) {
			t.Errorf("%s: %d %q %v %v", c.remote, exit, j.key(), *seen, *asked)
		}
	}
}

// T-161 acceptance test 8: the note goes to stderr in both modes and stdout is unchanged.
func TestNextNoteBothModes(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	nxRepoSeen(t, nxIssue7)
	nxRemoteFake(t, map[string]string{"origin": "https://github.com/o/r"}, nil)
	op := f.clone(t)
	fromRemote := nxVerb(map[string]string{"GITHUB_TOKEN": "t"})
	_, textOut, textErr := clRun(fromRemote, "--repo", op)
	exit, jsonOut, jsonErr := clRun(fromRemote, "--json", "--repo", op)
	_, envOut, envErr := clRun(nxVerb(nxTokens), "--json", "--repo", op)
	if exit != 0 || !strings.Contains(textErr, nxNote) || !strings.Contains(jsonErr, nxNote) || strings.Contains(textOut+jsonOut, "github issues from") {
		t.Errorf("note: %d %q %q %q", exit, textOut, textErr, jsonErr)
	}
	if jsonOut != envOut || strings.Contains(envErr, "github issues from") {
		t.Errorf("stdout differs: %q vs %q (%q)", jsonOut, envOut, envErr)
	}
}

// T-161 acceptance test 11: a reader error keeps the plain skip.
func TestNextRemoteReaderError(t *testing.T) {
	f := nxFixture(t, nxBacklog(2))
	nxRepoSeen(t, nxIssue7)
	nxRemoteFake(t, nil, errors.New("no such remote SECRET"))
	op := f.clone(t)
	env := map[string]string{"GITHUB_TOKEN": "t"}
	want := "github source skipped: GITHUB_REPOSITORY is not set and remote origin is not a github.com URL"
	exit, j, errb := nxJ(t, nxVerb(env), "--repo", op)
	if exit != 0 || j.key() != "bl-back-1" || !slices.Equal(j.Warnings, []string{want}) || strings.Contains(errb, "SECRET") {
		t.Errorf("%d %q %v %q", exit, j.key(), j.Warnings, errb)
	}
	if exit, j, _ := nxJ(t, nxVerb(env), "--repo", op, "--source", "github"); exit != 3 || j.Error.Code != "environment" {
		t.Errorf("--source github: %d %+v", exit, j.Error)
	}
}

// T-161 acceptance test 3: the parser accepts the github.com forms only.
func TestNextRemoteURLForms(t *testing.T) {
	for _, u := range []string{
		"https://github.com/o/r", "https://github.com/o/r.git", "https://github.com/o/r/",
		"https://x-access-token:tok@github.com/o/r.git", "git@github.com:o/r", "git@github.com:o/r.git",
		"ssh://git@github.com/o/r", "ssh://git@github.com/o/r.git", "https://GitHub.com/o/r",
	} {
		if repo, _ := githubRemoteRepo(u); repo != "o/r" {
			t.Errorf("%q: got %q, want o/r", u, repo)
		}
	}
	for _, u := range []string{
		"https://ghe.example.com/o/r", "git@ghe.example.com:o/r", "https://notgithub.com/o/r",
		"https://github.com.evil.example/o/r", "https://evil.example/github.com/o/r", "http://github.com/o/r",
		"https://github.com/o", "https://github.com/o/r/extra", "https://github.com/o/..", "https://github.com/o/r.git/",
		"git@github.com:o/r/", "ssh://git@github.com/o/r/", "https://github.com/o/r.git.git", "o/.git",
		"https://github.com/o/.git", "https://github.com:8443/o/r", "ssh://git@github.com:22/o/r", "/srv/git/r.git", "",
	} {
		if repo, _ := githubRemoteRepo(u); repo != "" {
			t.Errorf("%q: accepted as %q", u, repo)
		}
	}
	if _, host := githubRemoteRepo("https://u:SECRET@Ghe.Example.com/o/r"); host != "ghe.example.com" {
		t.Errorf("host of a rejected URL: %q", host)
	}
	if _, host := githubRemoteRepo("https://bad_host!.example/o/r"); host != "" {
		t.Errorf("unsafe host printed: %q", host)
	}
}

// T-161 acceptance test 7: the real reader, with insteadOf as git applies it.
func TestNextRemoteReaderGit(t *testing.T) {
	clIsolate(t)
	dir := t.TempDir()
	clGit(t, dir, "", "init", "-q")
	clGit(t, dir, "", "remote", "add", "origin", "git@github.com:o/r.git")
	ctx := context.Background()
	raw, err := nextRemoteURL(ctx, dir, "origin")
	if repo, _ := githubRemoteRepo(raw); err != nil || repo != "o/r" {
		t.Errorf("origin: %q %v", raw, err)
	}
	if repo, why := nextRepoFromRemote(ctx, dir, "origin"); repo != "o/r" || why != "" {
		t.Errorf("origin repo: %q %q", repo, why)
	}
	if _, err := nextRemoteURL(ctx, dir, "nope"); err == nil {
		t.Error("a missing remote read as found")
	}
	if repo, why := nextRepoFromRemote(ctx, dir, "nope"); repo != "" || why != "is not a github.com URL" {
		t.Errorf("missing remote: %q %q", repo, why)
	}
	clGit(t, dir, "", "remote", "add", "short", "gh:p/q")
	clGit(t, dir, "", "config", "url.https://github.com/.insteadOf", "gh:")
	raw, err = nextRemoteURL(ctx, dir, "short")
	if repo, _ := githubRemoteRepo(raw); err != nil || !strings.HasPrefix(raw, "https://github.com/") || repo != "p/q" {
		t.Errorf("insteadOf: %q %q %v", raw, repo, err)
	}
}
