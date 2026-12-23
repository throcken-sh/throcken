// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
)

var (
	// githubRemotePat is anchored on the host. It takes the three github.com
	// forms of T-161 and drops https user info. Group 1 is set for https only.
	githubRemotePat = regexp.MustCompile(`^(?:(https://)(?:[^/@]+@)?(?i:github\.com)/|git@(?i:github\.com):|ssh://git@(?i:github\.com)/)(.*)$`)
	// remoteHostPat finds the host of a URL that githubRemotePat rejected.
	remoteHostPat = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*://(?:[^/@]*@)?|[^@/:]+@)([^/:]+)`)
	hostNamePat   = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)
)

// githubRemoteRepo turns a github.com remote URL into owner/repo. It returns an
// empty repo for any other URL; host is then the URL's host, lower case, when it
// has one that is safe to print. It never returns user info.
func githubRemoteRepo(raw string) (repo, host string) {
	m := githubRemotePat.FindStringSubmatch(raw)
	if m == nil {
		if h := remoteHostPat.FindStringSubmatch(raw); h != nil && hostNamePat.MatchString(h[1]) {
			host = strings.ToLower(h[1])
		}
		return "", host
	}
	path := m[2]
	if p, ok := strings.CutSuffix(path, "/"); ok && m[1] != "" {
		path = p // one suffix only: a trailing slash or .git, never both
	} else {
		path = strings.TrimSuffix(path, ".git")
	}
	_, name, _ := strings.Cut(path, "/")
	if !sweepRepoPat.MatchString(path) || name == "." || name == ".." || strings.HasSuffix(name, ".git") {
		return "", "github.com"
	}
	return path, ""
}

// nextRemoteURL reads the URL of a remote, with insteadOf rewrites applied. It
// runs no network call. Tests replace it.
var nextRemoteURL = func(ctx context.Context, root, remote string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "remote", "get-url", remote)
	cmd.Dir = root
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// nextRepoFromRemote returns owner/repo of the remote, or why not as the tail of
// the skip warning. It never quotes the URL.
func nextRepoFromRemote(ctx context.Context, root, remote string) (repo, why string) {
	raw, err := nextRemoteURL(ctx, root, remote)
	if err != nil {
		return "", "is not a github.com URL"
	}
	repo, host := githubRemoteRepo(raw)
	switch {
	case repo != "":
		return repo, ""
	case host == "github.com":
		return "", "is not a supported github.com URL"
	case host != "":
		return "", "is not a github.com URL (host " + host + ")"
	}
	return "", "is not a github.com URL"
}
