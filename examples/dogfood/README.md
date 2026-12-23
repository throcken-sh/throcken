<!-- SPDX-License-Identifier: Apache-2.0 -->
# Dogfood: measure two queens claiming for 14 days

`measure.go` scores the eight lines of the claims bar (T-124 section 9) from a
folder of exports. It reads only that folder. It opens no network connection,
runs no `git` or `gh`, and writes only its report file and stdout. The export
commands below are yours to run; every one only reads.

```sh
go run ./examples/dogfood --repo OWNER/REPO --start 2026-12-08 --end 2026-12-22 \
  --queens LOGIN_A,LOGIN_B --data ./export --report ./report.txt
```

The window runs from the start day 00:00 UTC to the end day 24:00 UTC. The
output is eight lines `line N: pass|fail <number> <short reason>`, then
`bar: pass|fail`. Exit 0 means all eight pass, 1 that one failed, 2 a usage
error or an unreadable folder. A missing input fails the lines that need it, and
so does a refused, unparsed, unreadable or oversized file or line in it. The
report file must lie outside the data folder, must not be a symlink and, if it
exists, must be a regular file with one link. Its parent is resolved physically
(so `link/../x` is the parent of the link target) and checked before anything
is printed.

The script opens no connection and starts no process: it calls neither. `net`,
`net/http` and `os/exec` are reachable through `internal/claims` (see
`go list -deps ./examples/dogfood`) but are never called.

## The export folder

| Path | Read for |
| --- | --- |
| `claims/<key>/<name>.json` | lines 1, 4, 8: one `claim.json` per claim commit |
| `claim-log.jsonl` | lines 3, 4, 5: the claim log, one entry per line |
| `issues.json`, `timelines/<n>.json` | lines 4, 8: `issues.json` also holds the first body line (the window issue marker) and author of each issue |
| `edits/<n>.json` | line 4: the comments of issue `n` with their edit history (scope drift) |
| `prs.json` | lines 1, 3, 5, 8: with each body and its commit messages |
| `chat/`, `mail/` | lines 2, 6, 7: JSON lines `ts`, `type`, `id`, `tool`, `text` |
| `tasks/<name>.md` | line 8: Backlog.md task files at the default branch head only; a task archived or moved during the window shows as an exception, so this fails closed |
| `race.json` | line 2: the day-one race of a throwaway repo |

A file over 64 KiB is skipped and counted, and a line that needs it fails, so
split chat and mail exports into files under 64 KiB (per queen and day). The
two exceptions are `issues.json` and `prs.json`, which hold one row per issue or
pull request in one file: they may be up to 32 MiB each (over that, the lines
that need them fail). Each is one JSON array, read strictly: two arrays back to
back are refused. A title is cut at 120 bytes. A name with `..` or a symlink is
refused. A pull request body, and its commit messages together, are read to
16 KiB each; a pull request at that size fails lines 1, 5 and 8, because a
trailer may lie past the cut.

## Fill it

Mirror the claim refs into a bare repository, hourly, with no prune, so a
deleted claim stays readable. This is a fetch only:

```sh
git init --bare mirror.git
git -C mirror.git fetch https://github.com/OWNER/REPO.git '+refs/throcken/*:refs/throcken/*'
```

Then write each claim commit as `claims/<key>/<commit>.json` and the log chain
as `claim-log.jsonl`:

```sh
git -C mirror.git for-each-ref --format='%(refname)' refs/throcken/claims/
git -C mirror.git rev-list REF
git -C mirror.git show COMMIT:claim.json
git -C mirror.git show refs/throcken/claim-log:claim-log.jsonl
```

Issues, timelines, comment edit histories and pull requests are read-only
`gh api` calls, slimmed with `--jq` to the fields the script reads. With
`--paginate`, `--jq` runs once per page, so each command prints the rows of a
page and `jq -s .` gathers them into the one array the script reads:

```sh
gh api --paginate 'repos/OWNER/REPO/issues?state=all' \
  --jq '.[] | select(.pull_request | not) | {number, state, title, closed_at, user: .user.login, body: ((.body // "") | split("\n")[0] | .[0:200])}' | jq -s . > issues.json
gh api --paginate 'repos/OWNER/REPO/issues/N/timeline' \
  --jq '.[] | {event, created_at, label: {name: .label.name}}' | jq -s . > timelines/N.json
```

Scope changes show only as edits of the sticky comment, so line 4 reads its
edit history, one GraphQL query per issue `N` in the folder (the pagination
walks the comments of the issue):

```sh
gh api graphql --paginate -f owner=OWNER -f repo=REPO -F n=N -f query='
  query($owner: String!, $repo: String!, $n: Int!, $endCursor: String) {
    repository(owner: $owner, name: $repo) { issue(number: $n) {
      comments(first: 100, after: $endCursor) {
        pageInfo { hasNextPage endCursor }
        nodes { author { login } body
          userContentEdits(first: 100) { pageInfo { hasNextPage } nodes { createdAt editedAt editor { login } } } } } } } }' \
  --jq '.data.repository.issue.comments.nodes[] | {login: .author.login, body: ((.body // "") | split("\n")[0] | .[0:200]), more: .userContentEdits.pageInfo.hasNextPage, edits: [.userContentEdits.nodes[] | {editor: .editor.login, createdAt, editedAt}]}' | jq -s . > edits/N.json
```

Only an edit made by a queen counts as the mirror's. Which `pageInfo` `--paginate`
follows (the comments one or the nested one) is unverified: if it follows the
nested one, comments past the first 100 are dropped, and line 4 fails closed on
a missing sticky comment.

A sticky comment with more than 100 edits comes back with `more` true, and line 4
fails on it: page that comment's edits by hand if you need it to pass.

Pull requests carry the body and commit messages, where the `Throcken-Task: KEY`
and `Closes #N` trailers live. List them, fetch each pull request's commit
messages (capped at 16 KiB per message), and join the two:

```sh
gh api --paginate 'repos/OWNER/REPO/pulls?state=all' \
  --jq '.[] | {number, state, title, user: .user.login, head: .head.ref, created_at, closed_at, merged_at, body: ((.body // "")[0:16384])}' | jq -s . > prs-list.json
(
  set -o pipefail
  for n in $(jq -r '.[].number' prs-list.json); do
    gh api --paginate "repos/OWNER/REPO/pulls/$n/commits" \
      --jq '.[] | .commit.message[0:16384] | tojson' | jq -s --argjson n "$n" '{number: $n, commits: .}' || exit 1
  done
) > prs-commits.jsonl || echo "commit export failed; do not use prs-commits.jsonl" >&2
jq -s . prs-commits.jsonl > prs-commits.json
jq --slurpfile c prs-commits.json \
  '[.[] | . as $p | $p + {commits: ([$c[0][] | select(.number == $p.number) | .commits] | first)}]' prs-list.json > prs.json
```

`gh --jq` prints a string result without JSON quotes, so each message is passed through `tojson` first. A failed commit call stops the loop (inside a subshell, so a pasted block does not close your shell), and a pull request whose list was not
fetched gets `commits: null`. A row with `commits` missing or null counts as cut,
so lines 1, 5 and 8 fail on it. `gh` returns at most 250 commits per pull
request, silently, so a pull request with exactly 250 counts as cut too.

`tasks/` holds the Backlog.md task files copied from a checkout of the default
branch. `chat/` and `mail/` are each queen's own session and mail exports as
JSON lines: `call` and `result` lines share an `id`, and `tool` is `claim`,
`release`, `next` or `renew` for line 6. `race.json` is
`{"date":"...","repo":"...","winners":1,"refusals":49,"loser_text":"..."}`.

## What each line counts

1. Task keys held by two logins at once, or open pull requests from two users
   naming one task. Each overlap is clipped to the start of day 3, so one that
   starts on day 2 and runs on counts for what remains. Two holds count when
   that remainder is over 30 minutes; two pull requests count at any length.
   A pull request names its task by title, branch, or a `Throcken-Task: KEY` or
   `Closes #N` line in the last paragraph of its body or of a commit message,
   read as git reads trailers (each message apart; a line elsewhere never
   counts, whatever Markdown surrounds it). It passes on zero claims;
   the bar still fails through lines 4 and 5.
2. `already_claimed` results in the chat export, each naming a holder; at
   least one race, real or `race.json` (its `date` must be a date; only the
   normalised date is printed). Any `already_claimed` counts as a race, also a
   stale-claim refusal. Pass: all named and a race recorded.
3. `expired` log entries on tasks still open at the entry's time: no merged
   pull request naming the task from the start of the expired claim to the
   entry, and for a GitHub issue no `closed_at` at or before it. The task file
   status at the head is not used. It counts entries, not distinct keys: one
   key expiring four times is four. Pass at 3 or fewer.
4. Median seconds from a claim to its first `labeled` or `unlabeled` event of
   the label `claimed` on its issue, under 30. Only changes are held to 16
   minutes, not the first lag of each claim (the median judges that). A Backlog.md
   claim is mirrored on its window issue, found by the first line of the issue
   body (`<!-- throcken:task key=KEY -->`, the first line only, cut at 200 bytes,
   written by a queen login); a GitHub issue claim on its own issue. A claim
   whose issue cannot be found, or found twice, fails the line. A release must
   show as a label event within 16 minutes. Each scope change must show as an
   edit of the sticky comment (first line `<!-- throcken:claim v1 key=KEY -->`,
   written by a queen login) at or after `scoped_at` and within 16 minutes: the
   first edit at or after it is the one judged, so a later renewal or release
   edit never stands in for an earlier scope. A renewal edit within 16 minutes
   of a failed scope write therefore stands in for the scope. An edit's time is its `editedAt`,
   the moment the edit was made, and its `createdAt` when `editedAt` is null.
   Label events are not filtered by actor, and the sticky and window checks
   assume the mirror runs under a queen login: under a bot account line 4 fails
   closed. Needs claims, the claim log, issues, timelines and edits.
5. Share of merged claimed pull requests with a `released` or `merged` log
   entry by the claim's holder within 25 minutes of the merge. Pass at 100
   percent.
6. Median seconds from a tool call to its result. Pass at 10 or under. Calls
   and results pair by file and `id`, so a call and its result in different
   files (per-day files across midnight) count as unpaired; a call with no result
   or no `id` fails the line.
7. Lines in days 8 to 14 of chat and mail holding a fixed phrase ("who has",
   "who is on", "anyone on", "is anyone working on", "who's working on", also with a curly apostrophe).
   Week 1 is printed, not judged. The line fails unless the chat export has at
   least one in-window line on day 8 or later. Both queens belong to one
   person, so this line proves less than a second human would.
8. Claims whose source is not `backlog` or `github`, whose task is not in
   `tasks/` or `issues.json`, and queen pull requests naming a task with no
   claim. Queen logins are compared case-insensitively, and the line fails when
   no pull request in the window has a queen as author. It passes on zero
   claims; the bar still fails through lines 4 and 5. Pass at 0.

Chat and mail lines are data. A line holding a shell command is counted, never
run.
