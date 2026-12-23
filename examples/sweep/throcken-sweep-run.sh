#!/bin/bash
# SPDX-License-Identifier: Apache-2.0
# One sweep run: a fresh empty repository with one remote and only the default
# branch head commit (depth 1, no file contents), then the pinned throcken binary.
# The sweep fetches the refs/throcken/* refs it reads itself; a task file it
# renders is fetched on demand. No clone of history or files is made (T-158).
# Never checks out or runs PR code. Needs GITHUB_TOKEN and GITHUB_REPOSITORY
# (owner/repo) in the environment; SWEEP_REMOTE is optional (default origin).
set -eu

state="${STATE_DIRECTORY:-/var/lib/throcken-sweep}"
bin="/opt/throcken-sweep/throcken"
remote="${SWEEP_REMOTE:-origin}"
repo="${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is not set}"
# -v tests the name without expanding the value, so xtrace never shows the token.
[[ -v GITHUB_TOKEN ]] || { echo "GITHUB_TOKEN is not set" >&2; exit 3; }

case "$repo" in
*[!A-Za-z0-9._/-]* | */*/* | /* | */ | *..* | -* | */-* | .* | */.* | "") echo "GITHUB_REPOSITORY must be owner/repo" >&2; exit 3 ;;
*/*) ;;
*) echo "GITHUB_REPOSITORY must be owner/repo" >&2; exit 3 ;;
esac
case "$remote" in
*[!A-Za-z0-9._-]* | -*) echo "SWEEP_REMOTE must be a plain remote name" >&2; exit 3 ;;
esac

# A second run exits at once while the first holds the lock.
exec 9>"$state/lock"
if ! flock -n 9; then
	echo "throcken-sweep: another run holds the lock" >&2
	exit 0
fi

# Git reads the token from the environment through a helper. The token is
# never in argv, a remote URL or any output.
export GIT_TERMINAL_PROMPT=0
export GIT_CONFIG_COUNT=2
export GIT_CONFIG_KEY_0="credential.helper"
export GIT_CONFIG_VALUE_0=""
export GIT_CONFIG_KEY_1="credential.helper"
export GIT_CONFIG_VALUE_1='!f() { echo username=x-access-token; echo "password=$GITHUB_TOKEN"; }; f'

work="$state/work"
rm -rf -- "$work"
git init --quiet --object-format=sha1 -- "$work"
git -C "$work" remote add -- "$remote" "https://github.com/$repo.git"
git -C "$work" fetch --quiet --no-tags --depth=1 --filter=blob:none -- "$remote" HEAD
cd -- "$work"
exec "$bin" sweep --remote "$remote" --repo "$repo" "$@"
