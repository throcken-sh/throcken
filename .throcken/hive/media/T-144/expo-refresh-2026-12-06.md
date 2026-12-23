<!-- SPDX-License-Identifier: MIT-0 -->
# T-144: Expo numbers refreshed on 2026-12-06

Read by the queen on 2026-12-06 from a shallow clone of l19-ltd/Expo main `45dca46` (read only). This note replaces the counts and line numbers in the T-144 brief, which were read at `ff7f521` on 2026-11-27. The rulings are D-427. Nothing in the brief's design changes; where the brief says 97, read 88.

## TODO.md today

- 788 lines (was 465). 612 rows with a T- id: 89 with an open box (`- [ ]`), 522 done.
- Of the 89 open boxes, `T-198` (`:214`) still says `done` in its status segment and is not open work. **88 rows are open work.**
- `T-927` (`:499`) reads `merged (PR 376)` in its status segment. `mapStatus` reads it as pending. Expo's dev-mgr decides before the snapshot whether it is done (then it stays in TODO.md, checked) or open (then it moves). The checks below assume it moves; if dev-mgr ticks it, every 88 becomes 87.
- Highest id `T-931`. No duplicate ids. One letter suffix exists (`T-923b`), which `dash.ts` accepts (`T-\d+[a-z]?`). Expo ids are no longer in creation order past `T-306`, so the brief's "next free id after T-306" is now the next id dev-mgr hands out (T-932 or later).

## Where the open rows sit

| Heading | Open boxes | Shown on the dashboard today |
| --- | ---: | --- |
| `## Later` | 52 | yes |
| `## Supabase exit build` | 14 | no |
| `## Share your kitchen, release 2` | 6 | no |
| `## Taste from your ratings` | 5 | no |
| `## 2026.11.1` | 4 | yes |
| `## Unsorted` | 3 | no |
| `## 2026.10.12` | 2 (one is T-198) | yes |
| `## 2026.11.5` | 1 | yes |
| `## TestFlight build 1 fixes` | 1 | no |
| `## Exit prep and store readiness` | 1 | no |

59 open boxes are shown today (58 open rows plus T-198) and 30 are hidden. Two new non-release headings (`Share your kitchen, release 2`, `Taste from your ratings`) join the four the brief named, so six headings get a `section-<slug>` label, not four.

## Statuses of the 88

48 `todo`, 1 `ready`, 30 in review (27 `in review`, 2 `review`, 1 `in review: PR #358`), 3 in progress (2 `in progress`, 1 `in progress, not done (...)`), `T-927` `merged (PR 376)`, `T-036` `code slice merged 263b8f6 (...)`, and 4 rows with no status segment at all: `T-928` to `T-931` (`:500-503`) put `kind: feature` where the status goes and have no size-status-release triple after the title. The move maps a missing status to To Do and keeps the row verbatim in its `## Moved from TODO.md` block. `T-440` (`:613`) ends in a bare ` ·` and has no `kind:`.

Sizes (all 89 boxes): 51 S, 32 M, 6 L. Kinds: 30 chore, 26 feature, 17 enhancement, 15 fix, 1 missing.

## Row content

- 60 titles are over 120 bytes (longest 904), so 60 front matter titles are cut and carry the full title first in `## Description`.
- 51 rows hold backticks; none holds `$(`. The longest row is 2,961 bytes.
- `priority:` appears on 5 open rows (P1 1, P3 4).

## Expo files the PR touches, today's lines

- `.claude/dashboard/dash.ts` (2,192 lines): `RELEASE_NAME` `:101`, `mapStatus` `:234`, `parseMergedSha` `:265`, `syncTodo` `:277` to `:323` (heading regex `:286`, own-release override `:299`, the drop of unseen features `:320`), `parseTodoLines` `:1254`, `loadItemDocs` `:1362`, `itemTitle` `:1396`. `mapStatus` still maps only the exact word `review` to in progress, so the reader writes `review` for an In Review task.
- `.claude/agents/dev-mgr.md`: the Backlog section is `:83` to `:105`.
- `.claude/bin/commit-docs.sh`: `allowed()` is `:14` to `:20`, the list at `:16` to `:17`.
- Mentions left for dev-mgr's next docs pass: `CLAUDE.md:39, :58, :114, :126`; `ceo.md:31, :33, :99`; `ops.md:13, :37, :39, :82, :148`; `pm.md:54`; `dev.md:14`.

## Issues, labels, CI

- One open issue, #373 ("Import guard: same error for an internal hostname and a nonexistent one", 2026-12-04). F (Q-T144-5) stands: no issues made by hand; #373 is the trial's first real issue source.
- Labels are GitHub's defaults (no `claimed`, `waggle-task` or `priority:`).
- `.github/workflows` now holds `apphost-dev.yml`, `e2e.yml`, `load-probe.yml`, `release.yml` and `test.yml`. No `backlog/` folder and no Waggle config exist.

## Checks, restated for 88

Section 9's five checks hold with these numbers: before, `grep -c '^- \[ \]'` on the base `TODO.md` is 89; after, `TODO.md` has 1 open box (T-198) and `backlog/tasks/` has 88 files, 89 in all. Check (5) compares the 58 visible open rows.
