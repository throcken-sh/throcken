#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# Shows the Throcken gate passing and failing on a throwaway repo, with no
# network and no GitHub. Everything happens in a mktemp directory that is
# removed on exit.
#
# Usage: run.sh <path-to-throcken-binary>
set -eu

if [ "$#" -ne 1 ]; then
	echo "usage: run.sh <path-to-throcken-binary>" >&2
	exit 2
fi
case $1 in
/*) throcken=$1 ;;
*) throcken=$(pwd)/$1 ;;
esac
if [ ! -x "$throcken" ]; then
	echo "run.sh: $throcken is not an executable file" >&2
	exit 2
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/throcken-gate-walkthrough.XXXXXX")
trap 'rm -rf "$work"' EXIT HUP INT TERM

# Keep git away from the user's own configuration and identity.
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0
export GIT_AUTHOR_NAME=Demo GIT_AUTHOR_EMAIL=demo@example.com
export GIT_COMMITTER_NAME=Demo GIT_COMMITTER_EMAIL=demo@example.com
# The gate reads these when it runs in GitHub Actions. Clear them so the
# walkthrough checks its own throwaway branch, not the CI job's pull request.
unset GITHUB_ACTIONS GITHUB_EVENT_NAME GITHUB_EVENT_PATH GITHUB_HEAD_REF GITHUB_REPOSITORY GITHUB_TOKEN

step() {
	printf '\n== %s\n' "$1"
}

step "bare repo as origin, and a clone"
git init --quiet --bare --initial-branch=main "$work/origin.git"
git clone --quiet "$work/origin.git" "$work/repo" 2>/dev/null
cd "$work/repo"
git checkout --quiet -b main

step "throcken init --gate-only, committed on main"
"$throcken" init --gate-only
git add .github .throcken
git commit --quiet -s -m "Install the Throcken gate"
git push --quiet origin main

step "throcken claim T-001 --dirs src --gate light --branch t-001 --owner demo"
"$throcken" claim T-001 --dirs src --gate light --branch t-001 --owner demo

step "commit T-001: add src/a.txt on branch t-001"
git checkout --quiet -b t-001
mkdir src
echo "first file" >src/a.txt
git add src/a.txt
git commit --quiet -s -m "T-001: add src/a.txt"

step "throcken gate verify --base main --head t-001 --branch t-001"
status=0
"$throcken" gate verify --base main --head t-001 --branch t-001 || status=$?
echo "exit $status"
[ "$status" -eq 0 ] || exit 1

step "commit T-001: touch README.md, outside the leased src/"
echo "demo" >README.md
git add README.md
git commit --quiet -s -m "T-001: touch README.md"

step "throcken gate verify --base main --head t-001 --branch t-001"
status=0
"$throcken" gate verify --base main --head t-001 --branch t-001 || status=$?
echo "exit $status"
[ "$status" -eq 1 ] || exit 1
