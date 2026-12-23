Guard (AWS) review at 2817a16:

**Verdict: must-fix.** Build, vet and `go test -race -count=1 ./examples/... ./internal/license/...` pass; `gofmt -l examples` is empty. The lease is `examples/dogfood/` only, SPDX is `Apache-2.0` (matches the `examples/**` rule), there is no em or en dash, and the fixtures hold only `queen-a`/`queen-b`/`example/*`. The thresholds and window edges are right: window is day 0 00:00Z to day 14 24:00Z (`end+day`, exclusive), median under 30 s and 10 s or less, drift over 16 min fails, 25 min merge slack inclusive, and an even-count median is correct. The problems are fail-closed gaps and weakened lines.

## Must-fix

1. **measure.go:544 (and 819-832). `race.json` forges output lines.** `d.race.Date` goes into the line 2 reason uncapped, with control characters kept. A `date` of `"x\nline 3: pass 0 ok"` adds forged lines to stdout and the report. `Repo` is capped, `Date` is not. Fix: require `ptime(date+"T00:00:00Z")` to parse and print only the normalised date. Also pass failing keys and `badRecs` (raw directory names, which can hold a newline) through `claims.CapText` before they reach the report, and add a test.
2. **measure.go:120, 129, 191, 255, 315, 336. Refused or unparsed input never fails a line.** `d.refused` and `d.unparsed` are only printed. A symlinked `chat/x.jsonl`, a malformed chat or mail line, a malformed `claim-log.jsonl` line, or an unparsable timeline or task file is dropped silently. The dropped line can be the "who has" hit (7), the unnamed refusal (2), the `expired` entry (3) or the slow call (6). Brief section 3 says a missing or unreadable input fails the lines that need it. Fix: count refused, unparsed and unreadable files per input and make `need()` fail on any, as it does for `skipped`. Add one test per input.
3. **measure.go:705-724. Line 7 passes on no evidence.** An existing but empty `chat/` or `mail/`, or exports with no lines in days 8 to 14, give `0` and pass. Fix: fail line 7 unless chat has at least one in-window line on day 8 or later (the run must cover week 2), and test the empty-folder case.
4. **measure.go:550-577, 587. Line 3 is close to vacuous.** The deviation "tasks/ at head only" excludes any expiry whose task is Done or whose issue is closed at export time. Nearly every task is finished by day 14, so an expiry on day 4 while open is not counted. The brief asks for no merged PR "at the entry's time". Fix: count an expiry as closed only by a merged PR at or before `e.At`, or by `closed_at` on the issue (export it in `issues.json`). Drop the head-of-`tasks/` shortcut for line 3, or have the export keep `tasks/` as of the entry. `TestB3` cannot tell the two reasons apart (`bl-demo-1` is both Done and merged); add a case with Done and no PR.
5. **measure.go:250-266, 594-602. Line 4 counts any timeline event.** Any `created_at` or `updated_at` of any event type at or after the claim counts as the mirror. A human comment, an assignment or a reference within 30 s passes, and a sticky comment's `updated_at` is shared by every edit. The brief says the first `claimed` label or sticky comment event. Fix: export and match `event=="labeled"` with label `claimed`, or the sticky comment marker, and only count those. Update the README export `--jq` and add a test where an unrelated event is the only one near the claim and line 4 fails.
6. **measure.go:661-665. Line 5 accepts any log entry.** `expired`, `backed-off` or `taken-over` within 25 min of the merge counts as released, and the holder is not checked. Fix: require reason `released` or `merged`, and the holder of the claim.
7. **measure.go:752, 871-873. Line 8 PR check can be vacuous.** `--queens` is compared case-sensitively with the PR `user`, and nothing checks that any PR matched a queen. A mistyped or differently cased login skips every PR and the "PR without a claim" check passes. Fix: lower-case both sides and fail when no PR in the window has a queen as author.
8. **measure.go:684-696. Line 6 pairs calls and results by `id` across all files.** The two queens' exports will reuse ids such as `1`, so one call can be overwritten or paired with the other queen's result. Fix: key by file (or `file+id`). Unpaired calls (no result) are also dropped silently, so a hung call never counts; count them as over the cap or fail.

## Deviations in the PR body

- tasks/ at head only: acceptable for line 8, not for line 3 (item 4).
- Timeline any-event: not acceptable (item 5).
- Skipped file fails the line, login as identity, line 5 with no evidence fails: acceptable. Inline-edit fixtures are fine, but see test notes.
- Lines 1 and 8 pass on zero claims (the bar still fails via 4 and 5). Acceptable, but say so in the README.

## Tests

- B1, B2, B5, B6, B7 and B8 fail for the stated reason. The B4 median case fails on median only (drift in that fixture is clean). B3 four-expired fails for the right reason, but see item 4.
- `TestMissingInputsFail` removes four inputs at once for lines 3, 4, 5 and 8, so it does not prove each input alone.
- Import scan: it checks only the direct imports of `measure.go`. `go list -deps ./examples/dogfood` shows `os/exec`, `net` and `net/http` reached through `internal/claims`. None is called, but "opens no connection and starts no process" holds only because they are not called; say that in the README.
- Read-only test: files are 0444, not 0555, and dirs are not made read-only; a root runner ignores that. The tree hash is the real proof and is fine. Report writing is never tested (a path inside the data folder, a symlink at `--report`).

## Nits

- Line 1 counts an overlap by its start day only, so one starting on day 2 and running into day 3 is not counted. State it.
- Line 1 does not need `claim-log.jsonl`; the brief lists it. A missing log only over-counts, so it fails closed, but it should say so.
- `who's working on` does not match a curly apostrophe.
- `--start` and `--end` are not required to span 14 days.
- `dayOf` truncates toward zero, so a time before `start` is day 0. Harmless today.
- The 64 KiB cap on a single `claim-log.jsonl` and on each chat file may trip in a real 14-day run; the README says to split chat, but the log cannot be split.
- Line 2 treats any `already_claimed` as a race. A stale-claim refusal is not one. Say so in the report.


Guard (AWS) confirming review at 01deeda:

**Verdict: must-fix.** `go build ./...`, `go vet ./...`, `gofmt -l .` (empty) and `go test -race -count=1 ./examples/... ./internal/license/...` pass. Thresholds and window edges are unchanged from 2817a16 (the diff touches no constant, no `lagMax`, `stepMax`, `driftMax`, `mergeSlack`, `holdMin`, 49 or 1, and no day edge). Probes and scratch files were under /tmp/wt-aws and are deleted.

## Round-1 items

For each fix I disabled its hunk in a worktree and ran the named test.

- AWS 2 (refused, unparsed, unreadable): `need()` now fails on `bad[in]`. With the check off, `TestBadInputsFail` fails in the chat, mail and symlink subcases. Correct, except for the gap in finding 2 below.
- AWS 3 (line 7 week 2): `TestB7NoWeekTwo` fails without the `week2Chat` guard. Correct.
- AWS 4 and Opus 2 (line 3 timing): `closed_at` is parsed with `ptime`. Missing, malformed or open-state `closed_at` gives the zero time, which is not counted as closed (checked in code). `TestB3Timing` fails when `!c.After(t)` is dropped. Correct.
- AWS 5 and Opus 1 (line 4 events): label events are limited to `claimed` labeled and unlabeled. The sticky comment needs a queen author and the marker, and its key must equal the claim key. `TestB4Events` fails when the author filter is dropped. The marker match agrees with `mirror.Marker`: first line, `\r` trimmed, same prefix and suffix. The `safeKey` difference only fails closed.
- AWS 5 (line 5), AWS 6 (reason and holder), AWS 7 (line 8) and AWS 8 (line 6): `TestB5Reason`, `TestB6Pairing` and `TestB8` each fail with their hunk reverted.
- `--report` inside the folder, or at a symlink: `TestReportPath` fails when `reportPathOK` is bypassed. The `..` case is not covered, see finding 1.
- AWS 1 (output injection): the new `staged` check requires the date to parse, and only the normalised date and the capped repo print. Stdout holds no key or directory name, and the report caps them via `capAll`. I could not revert this hunk cleanly: the old and new code differ in the `staged` condition, and a partial revert does not compile. I read the code instead and found it correct, so `TestNoForgedLines` is unconfirmed by revert.

## Must-fix

1. **measure.go:968-986, 1036. `--report` through a symlinked parent with `..` writes inside the data folder.** `reportPathOK` calls `filepath.Abs`, which cleans lexically, then checks that cleaned path. `run` then writes the original string, and the OS resolves `..` physically. Probe: `data/sub` exists, `out/link` is a symlink to `data/sub`, and `--report out/link/../x.md` passes the check (lexically `out/x.md`) but lands in `data/x.md`. Stat confirmed the file exists in the data folder. The round's stated rule, never to change what it reads, is broken by a path through a symlinked parent. Fix: split the parent off the raw string without cleaning (`strings.LastIndex` on the separator), resolve it with `EvalSymlinks`, which handles `..` physically, and pass the resolved `Join(parent, base)` to `os.WriteFile`. Then check and write the same path. Add a `TestReportPath` case for `link/../x.md`. A hard link at `--report` to a file in the folder also passes and truncates it. State that in the README or refuse a regular file with `Nlink > 1`.

2. **measure.go:701-703. Line 4 does not need `claim-log`.** `need(inClaims, inTimelines)` omits `inLog`, but `buildHolds` takes the release time (`h.closed`, `h.end`) from the log and line 4 checks release drift only when `h.closed` is set. A missing, oversized or partly unparsed `claim-log.jsonl` therefore silently drops every release drift check. Probe: with the log removed from the pass fixture, line 3 fails (`missing input claim-log`) and line 4 still prints `pass 15 median lag seconds, 0 changes over 16 minutes`. This is the same class as AWS item 2, left open for line 4. Fix: `d.need(inClaims, inLog, inTimelines)`. Add a case to `TestBadInputsFail` for the claim-log file alone on line 4. Check the other lines for the same gap: line 1 does not need the log either, but a missing log only lengthens holds, so it fails closed. Line 4 is the fail-open one.

## Nits

- Line 6 (measure.go:796): a call with an empty `id`, or a `call` line whose `tool` is not in `toolNames`, is dropped without a trace, so a hung call of that kind never counts. Count empty-id calls as unpaired. Also, calls and results are paired inside one chat file; if the chat files are per day (as the fixture name `queen-a-2026-12-10.jsonl` suggests), a call at 23:59 with its result after midnight shows as unpaired and fails the line. That is fail-closed, but say so in the README.
- Line 4 initial lag has no per-claim bound (measure.go:712-717): a claim never mirrored at claim time, with some unrelated mirror event days later, adds a huge lag to the list, and only the median can fail the line. This is the brief's median wording, so it is acceptable, but the README should say that only changes are held to 16 minutes.
- Line 4 label events are not filtered by actor (measure.go:327): a human adding or removing `claimed` within 30 s counts. Only the sticky comment is filtered by author. Low risk, worth a README line. The sticky-comment author filter also assumes the mirror writes as a queen login; if it runs as a bot account, the sticky events never match and line 4 fails closed.
- `--queens` with an empty element (`a,,b` or a trailing comma) puts `""` in `d.queens` (measure.go:1024-1026). A PR with no `user` then counts as a queen PR on line 8, and a timeline comment with no login counts as a sticky author. Skip empty entries and refuse an empty list.
- `done()` accepts any merged PR whose title or branch names the key, including one merged before the claim began (measure.go:660). Fail-open only for line 3 and low risk; a `merge >= h.claimed` bound would tighten it.
- Line 7 still misses the curly apostrophe in `who's working on` (earlier nit, unchanged), and one chat line on day 8 or later is enough to count week 2 as covered. A stricter rule would need chat lines from both queens.
- Line 3 counts expiry entries, not distinct keys, against the limit of 3 (measure.go:683). This is unchanged from round 1; say which it is in the README.
- When the report path is refused, stdout has already printed the lines and `bar: pass`, then the command exits 2. Check the report path before printing.


Guard (AWS) confirming review at 64c2dbf:

**Verdict: must-fix.** `go build ./...`, `go vet ./...`, `gofmt -l .` (empty) and `go test -race -count=1 ./examples/... ./internal/license/...` pass. `GOOS=linux`, `GOOS=windows` and `GOOS=darwin` `go vet ./examples/dogfood` pass (nlink_unix.go builds on darwin; nlink_other.go on windows). Thresholds are unchanged from T-124 section 9: the diff since 01deeda touches no `lagMax`, `stepMax`, `driftMax`, `mergeSlack`, `holdMin`, 49, 1 or 3 (the only new `3 * day` is the line 1 clip, and day 0 is the race day, so day 3 starts at `start+3*day`, consistent with `dayOf >= 8` for week 2). Scratch worktree was under TMPDIR and is removed.

## Round-2 items

For each fix I reverted its hunk in a scratch worktree and ran its test.

- **A (line 4).** Window issue from `mapWindow`: queen author, first line only (cut at 200 bytes), exact `mirror.WindowMarker(key)` equality, so case, whitespace, a trailing space or a marker for another key either maps to that other key or is refused. A second issue with the same marker makes the key unresolvable (-1). An unresolvable claim now lands in `late`. With `if h.issue == 0 { continue }` restored, `TestB4Backlog` fails (want fail, got pass). `need(... inLog, inIssues, inTimelines, inEdits)`: with the old `need(inClaims, inTimelines)`, `TestB4NeedsEveryInput` fails in the missing log, bad log line and bad edits file subcases. With the `More` check removed, `TestB4ScopeEdits/history_cut_short` fails. Correct. The sticky-comment match is the same as `mirror.go:201` (first line, `\r` trimmed). Edits use `editedAt`, else `createdAt`. A comment deleted and recreated loses the old history, so earlier scopes fail closed. A claim key whose `safeKey` differs from itself never matches, so it fails closed.
- **B (line 1).** `TestB1Clip` fails with the clip disabled (a day 2 start that runs on passes wrongly) and with the PR tolerance back to `holdMin` (two PRs, 10 minutes, pass wrongly). Correct and complete.
- **C (trailers).** `TestTrailers` fails with trailer matching off. The regex is line anchored, so a `> ` quoted line does not match (probed). The cap is flagged through `cut[inPRs]`. Correct, but see findings 1 and 2.
- **D (one array).** `decode` stays strict; the README commands use `.[]` plus `jq -s .`, so one array. `TestPRsFile` covers two arrays back to back. Correct. I could not run `gh` here, so the README commands are read, not run.
- **E (`--report`).** The parent is split from the raw string and resolved with `EvalSymlinks` (physical `..`), the check and write use the same `out`, and `run` checks before anything prints. With the `linkCount` test removed, `TestReportThroughLink` fails (hard link). The `link/../x.md` case lands outside the data folder and exits 2 with empty stdout. Dangling and final-component symlinks are refused by `Lstat`. `nlink_other.go` returns 0, so an existing file is refused there, which is fail-closed. Correct.
- **F (nits).** `TestNits` fails with the `done()` bound removed (merge before the claim began). The empty `--queens`, empty-id call, curly apostrophe and race.json subcases are covered by the same test.

## Must-fix

1. **measure.go:628-640 (`namedKeys`, used by `done`, line 3). A trailer or `Closes #n` inside a code block excuses an expiry.** The regexes are line anchored but not fence or indent aware. Probe: four `expired` entries for `bl-demo-1` (line 3: `fail 4`), plus one merged PR by anyone whose body is a docs note with `` ```\nWaggle-Task: bl-demo-1\n``` `` or a 4-space indented `Waggle-Task: bl-demo-1`: line 3 becomes `pass 0`. A `> Waggle-Task:` quote does not match (correct). A PR that documents the trailer syntax is plausible in this repo. Line 3 is the only line where a false match fails open (elsewhere it only adds names, which fails closed). Fix: skip text inside ``` fences and lines indented 4 or more spaces or a tab before matching, and add a `TestTrailers` case for fenced and indented trailers on line 3. If that is too much for an example, count a trailer for `done` only when it is in the last paragraph of a commit message or at the end of the body, as git trailers are.
2. **measure.go:441-466, README PR export. A pull request whose commit fetch failed reads as a PR with no trailers.** `commits` is an optional `[]string`. In the README loop, a failed or rate-limited `gh api .../commits` prints nothing, the loop goes on, and the join yields `commits: []` for that PR, so a merged PR named only by a commit trailer is left out of line 5's total (a missed release can read 100 percent) and a queen PR naming an unclaimed task is invisible to line 8. `gh api` also returns at most 250 commits per PR, silently. Fix: decode `commits` as `*[]string` and count a missing key as `cut[inPRs]++`; make the README loop stop on a failed call (`|| exit 1`) and have the join emit `null`, not `[]`, for a PR with no fetched list; say the 250-commit limit and fail PRs with 250 commits. Add a test for a PR row with no `commits` key.

## Nits

- `loadEdits` filters on the comment author only. The GraphQL `userContentEdits.editor` is not exported, so a human editing a queen's sticky comment within 16 minutes of a scope change counts as the mirror's edit. Export `editor.login` and require a queen, or say so in the README.
- Line 4 scope drift judges the first edit at or after `scoped_at` of that key, so a renewal edit that follows a failed scope write by under 16 minutes stands in for it. The README states the "first edit" rule; add this consequence.
- README GraphQL query: it has two `pageInfo` objects (comments and, nested, `userContentEdits`). I could not run `gh`, so I could not check which one `--paginate` follows. If it takes the nested one, comments past the first 100 are dropped; that only fails closed (a missing sticky comment fails the scope check), but check it on a real issue.
- `Closes #N` is checked against `issues.json`, which excludes pull requests, so `Closes #<a PR number>` is ignored; fine, but `gh-N` keys for issues not in `issues.json` are never named by `Closes`. Low risk.
- `README`: the `[0:16384]` jq slice counts characters, the script caps bytes; a multibyte body is flagged as cut and fails closed. No action.

Not verified: `gh` and the hive scan were not run in this cell.

Verdict: must-fix.


Guard (AWS) confirming review at 64c2dbf:

**Verdict: must-fix.** A "Guard (AWS) confirming review at 64c2dbf" is already on this PR. I re-read it and re-checked its two must-fixes against the code at 64c2dbf. This run did not repeat the revert-the-hunk test for each of A to F, so those results rest on the earlier review.

Checks run: `go build ./...`, `go vet ./...`, `gofmt -l .` (empty) and `go test -race -count=1 ./examples/... ./internal/license/...` all pass. I did not run the GOOS=linux, windows and darwin vet. The harness refused the `GOOS=` prefix on those commands, so only the native `go vet ./examples/dogfood` ran. The earlier review reports them passing.

## Must-fix (confirmed in code)

1. **measure.go:631-642 (`namedKeys`, used by `done` for line 3). A trailer or `Closes #n` inside a code fence or an indented block counts as a real one.** The `trailer` and `closesRef` regexes are line anchored (`(?im)^[ \t]*...`) but ignore fences and indentation. A merged PR whose body only documents `Waggle-Task: bl-demo-1` in a fenced or indented example excuses an expiry on line 3, which is a fail-open. Fix: drop fenced blocks and lines indented 4 or more spaces before matching, or accept a trailer only in the last paragraph. Add a `TestTrailers` case for line 3.
2. **measure.go:450-461, README PR export. A PR whose commit fetch failed reads as a PR with no commits.** `Commits []string` has no way to tell a missing key from an empty list. A merged PR named only by a commit trailer is then left out of line 5's total, and a queen PR naming an unclaimed task is invisible to line 8. Fix: decode `*[]string`, count a missing key in `cut[inPRs]`, make the README loop stop on a failed call, and have the join emit `null` for an unfetched list. Add a test for a PR row with no `commits` key.

## Nits

- `loadEdits` does not check who made an edit, so a human editing a queen's sticky comment counts as the mirror's edit. Export `editor.login`, or say so in the README.
- A renewal edit under 16 minutes after a failed scope write stands in for the scope on line 4. Add this to the README's first-edit rule.
- The README GraphQL query has a nested `pageInfo`. Check on a real issue which one `--paginate` follows.
- The `[0:16384]` jq slice counts characters and the script caps bytes. A multibyte body is flagged as cut, which fails closed.
- Opus's note that the budget stop (1400) is crossed at 1426 non-test lines still needs a Keeper card.

Not verified here: `gh` and the hive scan were not run.


Guard (AWS) confirming review at 0122eb3:

**Verdict: must-fix.** One fail-open hole is left in the trailer filter (finding 1). The rest of round 3 is confirmed.

Gates at 0122eb3: `go build ./...`, `go vet ./...`, `gofmt -l .` (empty) and `go test -race -count=1 ./examples/... ./internal/license/...` pass. Diff since 64c2dbf is 7 files, all under `examples/dogfood/`. No `lagMax`, `stepMax`, `driftMax`, `mergeSlack` or `holdMin` line is touched, so thresholds are unchanged. No em or en dash in the diff.

## Earlier must-fix items (revert test, in a scratch worktree)

- **64c2dbf #1 (fenced or indented trailer excuses an expiry).** With `unquoted` bypassed, `TestTrailerCode` fails in 6 cases (fenced body, fenced closes, fenced commit, indented body, tabbed body, indented commit). Fixed for the cases it covers, but see finding 1.
- **64c2dbf #2 (failed commit fetch reads as no trailers).** With the `Commits == nil` and `>= 250` checks removed, `TestCommitsFetched` fails in `missing`, `null` and `250`. The `*[]string` decode, null/missing as cut, and 250 as cut are all correct.
- **64c2dbf nit (human edits).** With the queen-editor check disabled, `TestB4ScopeEdits/human_edits` fails. Correct.
- **136a587 #1 (README `gh --jq` raw strings).** I ran `gh api --paginate repos/waggle-sh/waggle/pulls/443/commits --jq '.[] | .commit.message[0:16384] | tojson'` against waggle-sh/waggle. It prints one JSON-quoted string (`"T-159: next names the holder ... Waggle-Ticket: T-159"`), so `jq -s` can read it. Fixed. The final join (`select(.number == $p.number) | .commits] | first`) gives `null` for a PR with no fetched list, which counts as cut. I read it but could not run the `jq --slurpfile` join here (the sandbox refused the flag), nor a full loop over the repo. The subshell fixes the pasted-block `exit 1` issue.

## Findings

1. **must-fix: `unquoted` (measure.go:656-669) still fails open on line 3 for `~~~` fences and for a nested longer fence.** Probe of `unquoted` plus the `trailer` regex:
   - `~~~\nWaggle-Task: bl-a-1\n~~~` is kept whole and the trailer matches. A tilde fence is valid Markdown, so a docs PR that shows the trailer in one excuses an expiry as before.
   - A four-backtick fence that contains a three-backtick fence (the usual way to show a fenced example) toggles on the first line, off on the inner one, and so exposes the trailer inside it. It matches.
   - Fix: track the opening fence (character and run length) and close only on the same character with a run at least as long. Add `~~~` and nested-fence cases to `TestTrailerCode`.
2. **Unclosed fence: which way it errs.** `"```\ncode\n\nWaggle-Task: bl-a-1"` returns `""`, so everything after the opener is dropped. `p.text` is the body then `"\n\n"` then all commit messages joined, so an unclosed fence in the PR body also hides every commit trailer, and one in an early commit hides the later commits. Line 3 fails closed (evidence removed, so an expiry is not excused), which is fine. Lines 1, 5 and 8 only add names, so dropping a real trailer there hides a claim: a missed release in line 5, an unclaimed queen task in line 8. This is a fail-open on those lines, but only when an author leaves a fence open, and it is the CommonMark behaviour (an unclosed fence runs to the end of its block). Suggest running `unquoted` per body and per commit message, not on the joined text, so one open fence cannot swallow the others. Also, a final-paragraph real trailer after an unclosed fence is lost, and nothing flags it. Not a blocker alone; fold it into the fix for finding 1.
3. **CRLF.** `"x\r\n```\r\nWaggle-Task: bl-a-1\r\n```\r\n"` is handled (fence prefix still matches, trailer dropped). A plain CRLF trailer still matches (the regex allows `\r`). An indented CRLF line is dropped. No problem.

## Nits

- A line like "```code``` text" at line start toggles a fence open; this only errs closed on line 3 (see 2).
- The README sentence about the pageInfo question and the renewal-edit sentence run past the wrapped width of the lines around them (`README.md` lines near 118 and 166); cosmetic.
- The budget stop crossing is on the Head Keeper card (Q-T138-8) per the queen note.

Not verified: the hive scan, and a full README export over every PR in waggle-sh/waggle (one PR was fetched).

Verdict: must-fix. Not approved.

