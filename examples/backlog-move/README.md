<!-- SPDX-License-Identifier: Apache-2.0 -->
# Move a TODO.md list into Backlog.md

Copy-in how-to. It installs nothing and ships no converter.

## What the move is, and when to use it

A repo keeps open work in a `TODO.md` style list, one line per task, such as
`- [ ] T-12 · title · size · status · release · kind: fix · ...`. Throcken claims
work by Backlog.md task id, so open rows become Backlog.md tasks first. Use this
once per repo, before its first claim. Only open rows move (`- [ ]`). Worked
example: the dogfood repo (Expo), N open rows, prefix `expo`.

Flags are in `CLI-INSTRUCTIONS.md`, except `--task-prefix` (`backlog init --help`)
and `--ordinal` (`backlog task create --help`). `statuses`, `priorities` and
`labels` are edited in the config file, per `ADVANCED-CONFIG.md`; its key for the
default status is `defaultStatus`.

## Init and config

`backlog init --task-prefix expo` (ids `EXPO-1`, `EXPO-2`, ...; the claim key
comes from the front matter `id`). In `backlog/config.yml` set:

- `statuses: [To Do, In Progress, In Review, Blocked, Done]`, `defaultStatus: To Do`
- `priorities: [high, medium, low]`
- `labels`: `ready`, `size-s`, `size-m`, `size-l`, the kinds the list uses, and one
  `release-<value>` per release (`release-later` for a backlog heading)

Create has no `--id`: Backlog.md allocates the number. The old id goes first in
the title (`T-12 Fix the sync`), so it stays greppable.

## Field mapping

| Old row | Backlog.md | Note |
| --- | --- | --- |
| id | title prefix | `T-12 title`, not the task id |
| title | `title`, cut at a word to 120 bytes | the `T-12 ` prefix counts; a cut title ends `...`; full title first in `## Description` |
| size S, M, L | label `size-s`, `size-m`, `size-l` | |
| status | `-s` | todo and ready: To Do (ready adds label `ready`); in progress: In Progress; in review and review: In Review; blocked: Blocked |
| no status word | no `-s` (default, To Do) | an unmapped status word stops the builder |
| `priority: P1, P2, P3` | `--priority high, medium, low` | no priority stays unset |
| `kind:` | label (`feature`, `fix`, ...) | |
| release heading or field | label `release-<value>` | a heading that is not a release also gets `section-<slug>` |
| `depends:` | `--dep` | only when the whole text is ids of moved rows; else all of it stays in the body |
| `spec:`, `brief:` | `--ref` repo paths | |
| row order | `--ordinal` 1000, 2000, ... in file order | |
| other `key: value` fields | body `## Row fields`, one line each | not mapped, not lost |
| the row | body `## Moved from TODO.md`, verbatim in a code block | the check below |

Assignee, dates and milestone are not set. Free text after a status word goes in
a `## Status note` line. All body sections go in `--desc=...` (multi-line, as in
`CLI-INSTRUCTIONS.md`), so a leading `-` is data.

## Build the commands

Use a throwaway script outside the repo. Call the CLI with an argument array
(`subprocess.run([...])`, `execFile`), never a shell string built from row text
(backticks, `$(`, quotes, `---`). Row text is data.

1. Pass one: `backlog task create` per open row, in file order, no `--dep`; record
   the old id to `EXPO-n` map from each create.
2. Pass two: per row with `depends:`, `backlog task edit EXPO-n --dep EXPO-m --dep
   EXPO-k` (repeated flags) from the map; a target may come later in the file.
3. After each call, `backlog task view EXPO-n --plain`: compare id, title, status,
   priority, labels, ordinal (and `dependencies`, after pass two) with what was
   sent. A mismatch stops the run: delete that file, fix the call, rerun.

## Check

Run these on the base and the branch, paste the output in the PR, stop on any
failure. Run and paste them before anyone ticks an unchecked done row:

1. Count. `git show <base>:TODO.md | grep -c '^- \[ \]'` equals open boxes left in
   the old file plus files in `backlog/tasks/` (a fresh `backlog init` directory).
2. Ids. The sorted old ids of the moved rows equal the output of
   `sed -nE "s/^title: ['\"]?(T-[0-9]+[a-z]*) .*/\1/p" backlog/tasks/*.md | sort`
   (quoted or not); ending `| sort | uniq -d` instead prints nothing (none twice).
3. Verbatim. Each moved row, read with `IFS= read -r row` from the base copy,
   has exactly one match: `grep -Fxh -- "$row" backlog/tasks/*.md | wc -l` is 1.
   Zero or two is a stop, never a reason to edit the row.
4. Order. `grep -H '^ordinal:' backlog/tasks/*.md`, listed in the old file's
   order, is strictly increasing across the whole file, not per heading.
5. Readers. Any tool that reads the list shows the same rows on base and branch.

Freeze the old file from assignment to merge; re-run the checks against the merge
base. A row that changed meanwhile is replayed, not guessed.

## Roll back

One PR; revert it with `git revert -m 1 <merge>` (a squash merge needs no `-m`).
Rows return byte for byte; `git diff <base> -- TODO.md` is empty (freeze ended).

## What stays in the old file, and what is not defended

Done rows with evidence and `merged <sha>`, every heading, and any row that says
done but is unchecked (tick its box by hand after the checks). Add one pointer
line under the header: open rows live in `backlog/tasks/`. Not defended: anyone
with push access can edit a task file or the old list by hand; a claim is
cooperative and the people who run the move are trusted.
