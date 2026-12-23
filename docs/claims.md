<!-- SPDX-License-Identifier: Apache-2.0 -->
# Throcken claims: specification

**Release status.** v0.1.9 includes cooperative claims for GitHub issues and Backlog.md, renewal, scope changes, listing, release, task selection and reconciliation. v0.1.10 adds claims setup and remote inference for `next`. [Run a local example](../examples/claims/README.md). A ticket lease is still required for the [gate](gate.md). See [product direction](direction.md) for longer-term plans.

Backlog.md (or a GitHub issue, or a hive task) says what the work is. Throcken says who holds it now, until when, and what it touches.

Plain terms: a **task** is a unit of work in its source. A **claim** says who holds a task, until when, and which **paths** it touches. The **holder** is a GitHub login; the **lead** is the agent or person working under it.

## 1. Keys and ref names

A claim is keyed on an opaque task key. An adapter turns each source's own id into a key. The claim store never parses one.

| Source | Id it reads | Key | Ref |
| --- | --- | --- | --- |
| Backlog.md | front matter `id`, never the file name | `bl-<id>`, lower case: `BACK-260` is `bl-back-260`, `task-4.1` is `bl-task-4.1` | `refs/throcken/claims/bl-back-260` |
| GitHub issue in this repo | the issue number | `gh-<n>` | `refs/throcken/claims/gh-123` |
| Throcken hive task | `T-<n>` | `ticket-<n>` | `refs/throcken/claims/ticket-124` |

Key rules:

- Lower case always, characters `[a-z0-9._-]` only.
- No `..`, no trailing `.` or `.lock`, at most 100 bytes.
- An id that does not fit becomes `h-<first 20 hex of sha256(source ":" id)>`. The record keeps the original id.
- Ids never come from "next integer in a file".

`ticket-<n>` refs keep today's name and today's `lease.json` record, so the existing gate keeps reading them. Today's code (`throcken claim`, `throcken dispatch`) claims, renews and releases them. The claims layer reads them for listing, overlap, `next` and the mirror and never writes them. Keys may be typed as the source shows them (`BACK-260`, `#123`, `T-124`).

## 2. The claim record, v1

One flat ref per task, `refs/throcken/claims/<key>`, nothing under it. The lead holds the claim; workers are a display field. The ref points at a commit whose tree holds one `claim.json`. All times are UTC at second precision.

| Field | Type | Cap or note | Required |
| --- | --- | --- | --- |
| `v` | number | always 1 | yes |
| `key` | string | section 1 rules | yes, and it must equal the key of `source` and `task`, and the ref name |
| `source` | string | `backlog` or `github` | yes |
| `task` | string | the source's own id | yes, at most 200 bytes |
| `title` | string | 120 bytes | optional, may be empty |
| `holder` | string | a GitHub login | yes |
| `lead` | string | the lead's name, for example `team-a-lead` | yes, 1 to 64 bytes |
| `workers` | list of strings | 8 short names | optional, starts as `[]`; each name at most 32 bytes |
| `paths` | list of strings | 5 (section 5) | optional, starts as `[]` |
| `scoped_at` | time | used only for the overlap tie-break (section 5); hive leases have none; set when `paths` first becomes non-empty, and reset by a scope change that widens it (section 5) | yes when `paths` is not empty, and not before `claimed_at`; an empty `paths` has none |
| `claimed_at` | time |  | yes |
| `renewed_at` | time |  | yes, not before `claimed_at` |
| `expires_at` | time | at most 24 hours after `renewed_at` (section 4) | yes, not before `renewed_at` |
| `issue` | number | the mirrored issue, if any | optional |
| `branch` | string | 200 bytes | optional |

Example:

```json
{
  "v": 1,
  "key": "bl-back-260",
  "source": "backlog",
  "task": "BACK-260",
  "title": "Add retry to the export job",
  "holder": "example-user",
  "lead": "team-a-lead",
  "workers": ["w1", "w2"],
  "paths": ["src/export/retry.ts"],
  "scoped_at": "2026-12-01T09:20:00Z",
  "claimed_at": "2026-12-01T09:15:00Z",
  "renewed_at": "2026-12-01T09:45:00Z",
  "expires_at": "2026-12-01T11:45:00Z",
  "issue": 301,
  "branch": "back-260-retry"
}
```

Record rules (T-127, phase `t-127`):

- A holder matches a GitHub login (`[bot]` suffix allowed). `key` must be the key that section 1 gives `source` and `task`, and it must equal the ref name it was read from; a record that fails either is malformed.
- Times are read as RFC 3339 at any offset and written as UTC with a `Z` and no fraction. `scoped_at` is never before `claimed_at`. A non-empty `paths` needs a `scoped_at`, and an empty `paths` has none. `paths` is stored already cleaned, sorted and without duplicates, and may be empty.
- Display fields (`title`, `lead`, worker names, `branch`) are strict on write: over the cap or holding a control character is an error. On read they are cut to the cap and stripped of control characters instead of failing, and only the first 8 workers are kept, so an over-long title written by another client cannot hide a claim. The holder, key, paths and times are never repaired on read.
- A record over 64 KiB, with more than one JSON value, or with a wrong type is refused before any field is used. Unknown fields are ignored on read and dropped when the record is rewritten, so an older client that rewrites a record loses a field it does not know.
- A reader flags a time more than the grace after its own clock as skewed. The flag is for the sweep report; it never changes whether a claim is held.

## 3. Ref operations

- **Atomic create.** `git push --atomic --force-with-lease=<ref>: origin <commit>:<ref>`. The push fails if the ref exists, and the loser is told who holds it.
- **Takeover** only after expiry plus grace, with the expected old value: `--force-with-lease=<ref>:<oid it read>`. A takeover is a child commit of the expired claim, so its history stays. Two takers race on the old oid and one wins.
- **Batch renew.** `throcken renew --mine` renews every claim the caller holds in one atomic push, each ref with its own expected old value. If a ref moved, the push is retried without it and that claim is reported lost.
- **Release.** `throcken release <key>` deletes the ref with its expected old value and, in the same atomic push, appends an entry to `refs/throcken/claim-log`.
- **Log entry fields:** key, holder, reason, time. The reason is one of `released`, `merged`, `backed-off`, `taken-over`, `expired`. The entry is one JSON object on one line plus a newline: `v` (1), `key`, `holder`, `reason`, `at` (UTC, second precision) and, when known, `oid` (the claim commit it closes, 40 lower-case hex). It is read with the same size cap as a record.
- **Ref and log shape.** A claim ref points at a commit whose tree is one file, `claim.json`, with the message `claim <key>`. A create commit has no parent; a renew or takeover commit has the previous claim commit as its parent. `refs/throcken/claim-log` points at a chain of commits, newest first, each with one file, `entry.json` (the entry above), the message `log <key> <reason>`, and the previous tip as its parent. Every write is one atomic push with an expected old value on each ref it moves.
- **Release on merge.** A merged PR that names the task, by a `Throcken-Task: <key>` trailer or `Closes #<n>` for an issue task, is released by the sweep (section 7a) without a command.
- **Do I still hold this?** `throcken claims --check <key>` exits 0 only if the caller's claim is live and its oid is the one it last wrote. Dispatch and the queen run it before every push to a PR branch and before opening a PR; a lost claim stops the work.

## 4. Lease timing

- Default lease 2 hours, renewed every 30 minutes.
- Maximum 24 hours, enforced when written and when read. A reader treats a record whose `expires_at` is more than 24 hours after `renewed_at` as expiring at `renewed_at` plus 24 hours.
- Grace is 10 minutes after `expires_at`, before anyone may take over or sweep.
- A claim in its grace window still counts as held, for `next` and for overlap.

## 5. Scope and the overlap check

Scope is optional at claim time. A claim starts with `paths: []` and gains paths with `throcken scope <key> --paths a,b`. Paths are literal repo-relative paths, no globs, at most 5, never `.throcken/`, compared on segment boundaries and with ASCII case folding.

Git makes each ref atomic but not the set, so overlap is checked after the write:

1. Write the claim or the scope change.
2. Re-list with one `ls-remote` of `refs/throcken/claims/*`, fetching only claim commits not already cached.
3. Compare this claim's paths with every other live claim, hive leases included.
4. If an overlapping claim wins, back off. A claim made with paths deletes itself (log reason `backed-off`). A scope change reverts to the previous scope and the claim stays.
5. Report the holder of the winning claim.

**Which paths overlap.** Two paths overlap when, after ASCII case folding, they are equal or one is a prefix of the other on a segment boundary: `internal/comb` overlaps `internal/comb/x` and `Internal/Comb`, not `internal/combx`. Only ASCII letters fold. A claim with no paths overlaps nothing.

**Who counts as held.** A new-kind claim is held while live or in grace. A hive lease is held while its `expires_at` is after now, with no grace, as today's `throcken claim` reads it.

**A live hive lease (`ticket-<n>`) always wins.** Between two new-kind claims, the winner is the smaller `scoped_at`, then the smaller key in byte order, so every reader of one snapshot picks the same winner.

**The scope change rule.** `scoped_at` is set to the time of the change when `paths` goes from empty to non-empty. A later change keeps it when every new path equals or lies inside an old path (the scope narrowed or stayed). It resets to the time of the change when any new path is not covered by an old one (the scope widened), so a claim cannot widen over a path another claim scoped first and keep its old priority. Clearing `paths` clears `scoped_at`. A scope change that loses the overlap reverts to the old record, which restores the old `scoped_at`.

Two writers whose pushes and re-lists interleave can each miss the other. The next renew runs the check again, so a double hold between two new-kind claims lasts at most one renewal interval. A double hold against a hive lease ends when the new-kind claim backs off at its next renew (a hive lease written after the new claim still wins, since today's `throcken claim` checks only other `ticket-` refs). `claims --check` before a push catches either sooner.

## 6. The issue mirror

The ref is the truth. The issue is a one-way window onto it and is never read back for claim state.

- **Labels:** `claimed` on a claimed issue, `throcken-task` on window issues.
- **Sticky comment** (an issue task, `gh-<n>`): found by the hidden marker `<!-- throcken:claim v1 key=gh-123 -->` and edited in place. It renders the full current state, never a delta: holder, lead, workers, paths, expiry, "as of" time and the claim commit's short oid. On release it reads "released (merged in #456)" and the label goes. The assignee is set only when GitHub can assign that login, and removed on release only if Throcken set it. Throcken never edits an issue body it did not create.
- **Hidden state line:** line 2 of a sticky comment is `<!-- throcken:mirror assigned=<login or -> expires=<time or -> -->`. It records the assignee Throcken set and the expiry the comment shows, so a release removes only an assignee Throcken set and a renewal compares against the shown expiry. It is not claim state.
- **Author rule:** Throcken edits or deletes only a sticky or window whose author is the writer's own login. A marker in a comment or issue by anyone else is ignored and never edited or deleted. With two stickies of its own for one key it keeps the one with the smallest id and deletes the other.
- **Labels by first use:** `claimed` and `throcken-task` are not set up in advance. GitHub creates a missing label the first time Throcken adds it.
- **Window issue** (a Backlog.md or hive task): created on the first claim (the CLI opens it for a Backlog.md claim and the sweep for a hive claim, since today's code writes those), title `[BACK-260] <title>`, label `throcken-task`, marker `<!-- throcken:task key=bl-back-260 -->`, body rendered from the task file at the default branch head under this banner: "Mirrored from `backlog/tasks/back-260 - Title.md` at `<sha>`. Edit the file. Edits made here are overwritten." If the task's `references` name exactly one issue in this repo, that issue is the window and its body is left alone. The window closes when the task reaches its last status or leaves `tasks/`.
- **Window body:** the task file is shown as quoted text inside a code fence longer than any backtick run in it, so a mention, link or forged marker in the file is inert. The body is cut at 60000 bytes and ends with a note that it was cut. A later claim, scope change or takeover reopens a closed window, and re-renders the body when the file's sha differs from the one in the banner. A renewal of a window Throcken created does not read the file; when the window is a referenced issue, or none exists yet, a renewal reads the file to find it. A failed read of the task file or a failed issue write is a warning only.
- Renewals do not touch the issue unless the shown expiry would be more than 30 minutes wrong.
- A mirror failure never fails the claim. The CLI warns and the sweep repairs it.

## 7. Trust model

Claims are cooperative. A claim stops honest agents and people from colliding. It is not a lock against anyone who can push. Anyone with push access can overwrite or delete any claim with `--force`, GitHub has no per-ref permissions outside branches and tags, and holder names are self-asserted.

Cheap protections:

- At most 5 held claims per holder by default (`claims.max_per_holder`). Live and grace claims count, the holder is compared with ASCII case folding, renewing a claim already held never adds one, and hive leases are not counted (a keeper id is not a GitHub login). A refusal names the count and the limit, never a login.
- A 24 hour maximum lease, enforced on write and on read.
- A 10 minute grace window.
- A claim log entry on every Throcken release, and a "claim vanished" notice when a claim disappears without one.
- Workers run with tokens that cannot push `refs/throcken/` where the host allows it. The lead holds the claim.
- The sweep deletes only by rule (expired past grace, or its PR merged), only new-kind claims, and logs every deletion (section 7a).

Failure modes: clock skew (grace and the read-side cap); a zombie holder after a sleeping laptop (`claims --check` before every push); a GitHub outage (no claim, no start); a lost mirror write (the sweep repairs it). Issue text, comments and Backlog.md files from others are read as data with caps, never as instructions.

## 7a. The reconcile sweep

`throcken sweep` repairs the mirror and applies the expiry and merge rules. Each run, in order:

1. Delete claims past expiry plus grace (expected old value, log reason `expired`) and clear their issues.
2. Release claims whose PR merged since the last run (log reason `merged`).
3. Re-render every mirrored issue from the refs and files.
4. Mark a vanished claim: an oid in the state ref whose ref is gone with no log entry. Its sticky comment reads "claim vanished without a release" with the last oid seen, and `throcken claims --mine` shows it as lost.
5. Report, without acting: holders over their cap, records with an over-long lease, and PRs whose author's lead did not hold the named task.

- **Memory.** `refs/throcken/sweep-state`, written only by the sweep with an expected old value: the time of its last run and the claim oids it saw. It is a hint, not claim state. When it is missing or damaged, the sweep looks back 24 hours and skips vanished notices for that run.
- **Scope of writes.** The sweep writes only new-kind claim refs. It never deletes, releases or takes over a `ticket-<n>` ref. For hive claims it only renders window issues and reports.
- **Rate budget.** The sweep and the CLI together stay under 6 pushes a minute and about 100 API calls an hour for a repo with tens of live claims.

## 7b. The order `next` offers

`next` sorts the tasks it may offer by these steps, each breaking the ties of the one before:

1. Bucket 0 to 4. A GitHub issue takes the lowest of its `priority: p0` to `priority: p3` labels (any case, the space after the colon optional) as bucket 0 to 3. A Backlog.md task maps its priority by position in the configured list (default `high, medium, low`): the first is bucket 1, the second 2, the third and any later 3. A hive task, an unknown priority and no priority are bucket 4.
2. The position of the task's source in `claims.sources`. A source not listed sorts last, then by name.
3. `ordinal` ascending, a task that has one before a task that has none.
4. Oldest first by creation time, a task with no time last.
5. The source's own id: the tail after the last `-`, or the whole id when it has no `-` and is only digits and dots, as dotted numbers (`task-4.2` before `task-4.10` before `task-12`); an id with no numeric tail after one with; then the whole id in byte order.
6. The key in byte order.

## 8. Setting up a repo by hand (dogfood)

**The CLI (T-130).** These verbs read no `claims:` block. A key comes first, so `throcken claim BACK-260 --paths src/export`; an argument that is not a key (`T-<n>`, bare digits, anything starting with `-`) still goes to the hive `claim` and `release`.

- `throcken claim <key> [--paths a,b] [--lead <name>] [--workers w1,w2] [--title <text>] [--branch <name>] [--ttl <duration>] [--owner <login>] [--max-per-holder <n>] [--repo <dir>] [--json]` claims a key nobody holds, then runs the overlap check of section 5.
- `throcken scope <key> --paths a,b [--owner <login>] [--repo <dir>] [--json]` sets the paths of your live claim on a key, and `--paths ""` clears them. It refuses before writing when the new paths lose an overlap, and after the write it runs the check of section 5 and, on a loss, writes the previous record back and keeps the claim. A claim in grace or already lost is refused with the message that renew comes first.
- `throcken renew --mine [--ttl <duration>] [--owner <login>] [--repo <dir>] [--json]` renews every live or grace claim you hold in one push, then runs the overlap check on the renewed claims and backs off a loser. A claim that moved or is gone is printed with its key and the cause, a claim past grace is reported `expired` and not renewed, and either makes the exit 4. A bare `renew` is a usage error.
- `throcken release <key> [--merged] [--owner <login>] [--repo <dir>] [--json]` gives the claim back.
- `throcken claims [--mine] [--check <key>] [--owner <login>] [--repo <dir>] [--json]` lists claims, hive leases and unreadable refs; `--check` is the "do I still hold this" test of section 3.
- A key is typed as the source shows it: `BACK-260`, `#123`, `gh-123`, or a `bl-` key. A Backlog.md id is two or more letters, a dash and digits. An `h-` key needs the id, so type the id.
- The holder is `--owner`, else `keeper_id` in `.throcken/control/local.yaml`. The remote is `forge.remote` when the config names one, else `origin`.
- Exit codes: 0 done, 1 interrupted, 2 usage, 3 environment, 4 refused. Error codes: `already_claimed`, `overlap`, `holder_cap`, `lost`, `not_holder`, `expired`, `bad_ref`, `invalid_key`, `usage`, `environment`, `interrupted`.
- `claim` takes over a key whose claim is past expiry and grace: a child commit of the old claim and a `taken-over` entry in the log. In grace or live, the claim is `already_claimed`.
- A hash-shaped argument (`#<digits>`, `gh-<digits>`) is refused with `invalid_key` unless it is a GitHub issue number (1 to 9 digits, no leading zero), and so is a hand-typed `bl-` or `h-` key that is not a valid key as listed.

**Proposed configuration.** The sweep command is available. The settings below describe design goals. `claims.max_per_holder` is planned and not read: today the cap is `--max-per-holder` (default 5) and lease length is `--ttl`.

Put a `claims:` block in a root `throcken.yml` for a claims-only repo, or in `.throcken/control/config.yaml` for a hive repo. The loader reads exactly one and fails if both exist (the approved Q-T124-10 recommendation).

The block holds these settings:

- `sources`: which sources to read and their order (default `backlog, github, hive`; `claims.sources`).
- The Backlog.md folder override.
- Lease timing (section 4).
- The holder cap (`claims.max_per_holder`, default 5).
- The two labels.
- The sweep interval (default 15 minutes).

Only `claims.sources` and `claims.max_per_holder` are named in the design. The other key names are not specified here; a later config ticket decides.

### Set up with `throcken init --claims`

**Since v0.1.10.** In v0.1.9, use the CLI directly and provide `GITHUB_TOKEN` and set `GITHUB_REPOSITORY=owner/repo` for GitHub issue discovery with `next`. From v0.1.10, `next` can infer the repository from the claims remote.

`throcken init --claims [--no-labels]` sets up a repo for claims only. It adds no hive, no gate and no ruleset. It works in the current directory and has no `--repo` flag. It prints `Initializing Throcken claims...` and then one line per step. It commits nothing.

What it writes:

- `throcken.yml` at the repo root, seeded with `version: 1` and a `claims:` block of `sources: backlog, github` and `max_per_holder: 5`. This seeds the file for a claims-only repo. Keep using CLI flags for the holder cap and lease length. It prints `[create] throcken.yml`.
- One block in `AGENTS.md`, between the marker lines `<!-- throcken:claims:start -->` and `<!-- throcken:claims:end -->`. The block tells agents how to claim with only `gh`, how to claim Backlog.md tasks with `throcken claim`, and who owns steering files. A new file prints `[create] AGENTS.md (throcken block)`. An existing file prints `[edit  ] AGENTS.md (throcken block)`, and only the text between the markers changes. Malformed markers and a symlink are refused before anything is written.
- If the repo has a `CLAUDE.md`, it prints a note that Claude Code reads `CLAUDE.md` and not `AGENTS.md`. It does not edit `CLAUDE.md`.

The config choice depends on the repo:

- A hive repo already has `.throcken/control/config.yaml`. Init writes no `throcken.yml` there. It prints `[note]` and the `claims:` block to add to that file by hand.
- If both files exist, it prints a `[warn]` that neither was changed. Remove one of them.
- If `throcken.yml` already exists, it prints `[skip]   throcken.yml (seeded)` and leaves it alone. It warns if the file does not parse.
- A repo with the old layout (`.throcken/control/roles` or the old `config.yaml` path) is refused.

Labels. Init creates `claimed` and `throcken-task` on the `origin` remote when GitHub auth is available, from `gh auth login` or `GITHUB_TOKEN`. The token needs write access to issues on the repo. It prints `labels: <owner>/<repo> (creating a label needs write access to issues on this repo)` and then `[create] label <name>` or `[skip]   label <name> (exists)` for each. A 422 on create counts as already there. A label that fails prints `[warn]   label <name>: <error>`, and the run still exits 0.

Without auth, or without a `github.com` origin, the files are still written. Init prints `[warn]   labels not created: no GitHub auth (run gh auth login, or set GITHUB_TOKEN)`. For a missing remote the cause is `no origin remote, or it is not a github.com remote`. Then it prints `Create the labels by hand:` and the two `gh label create` commands, one per label. Exit is 0.

`--no-labels` skips the label calls and prints the same two `gh label create` commands. Use it when you create labels another way. `--no-labels` without `--claims` is a usage error: `throcken init: --no-labels needs --claims`, exit 2.

A rerun is safe. The `AGENTS.md` block is replaced in place, so a current block prints `[skip]   AGENTS.md (throcken block up to date)`. An existing `throcken.yml` is skipped. Labels that exist print `[skip]`.

These flags do not combine with `--claims`: `--gate-only`, `--mode`, `--profile`, `--delivery`, `--forge`, `--comb-mode`, `--runtime` and `--force`. Init prints `throcken init: --claims cannot be combined with --<flag>` and exits 2.

Exit codes: 0 done (a label warning is still 0), 1 init failed (`throcken init failed: <error>`), 2 usage.

At the end init prints the sweep setup. It says that `throcken sweep` expires stale claims, repairs the issue mirror and announces vanished claims, and that nothing else runs it. It says to run it from a timer every 15 minutes, with `GITHUB_TOKEN` (a fine-grained token limited to the repo's contents and issues) and `GITHUB_REPOSITORY=<owner/repo>`. The repo shows as `<owner/repo>` when labels were not created. It suggests `throcken sweep --dry-run` first, and points to the systemd timer, service and wrapper in `examples/sweep/`. You create and store the token. Init never asks for it.

By hand, create the two labels, `claimed` and `throcken-task`, in the repo. Run `throcken sweep` from a timer every 15 minutes, with a fine-grained token limited to the repo's contents and issues. Do not use a GitHub-hosted scheduled workflow: it is delayed under load and a custom ref push triggers none.

## 9. `throcken next`

`throcken next [--claim] [--source backlog|github|hive] [--label <l>]... [--paths a,b] [--lead <name>] [--owner <login>] [--max-per-holder <n>] [--repo <dir>] [--json]` prints the top task nobody holds, from Backlog.md, GitHub issues and hive tasks, in the order of section 7b. Without `--claim` it writes nothing: no ref, no log entry, no label.

**Where it reads.** One `git ls-remote` of the remote's `HEAD`, `refs/throcken/claims/*` and `refs/throcken/claim-log` gives the default branch head and every claim. The head commit is fetched if it is not local, and the Backlog.md and hive task files are read from that commit, never from the working tree, the index or another branch. A three-day-old checkout cannot hand out finished work. A run makes one `ls-remote` however many tasks there are. The hive leases come from the claim namespace as `throcken claims` reads them. Issues come from one paginated list when `GITHUB_TOKEN` is set. The repository is `GITHUB_REPOSITORY` when that is set, else the owner and repo of the claims remote (`forge.remote`, default `origin`) when its URL is a `github.com` HTTPS or SSH URL; `next` then prints `throcken next: github issues from <owner>/<repo> (remote <name>)` on stderr. A remote on another host, such as GitHub Enterprise, or one that does not parse is skipped, and the token is never sent to a host named by a remote. Without a token or a repository the issue source is skipped with a warning, and `--source github` without them is an environment error. A source that fails is a warning and the others are still offered. A repo with no `.throcken/hive/tasks` has no hive source and no hive warning. Backlog.md front matter is read as plain scalars and lists. A block scalar value (`title: >-` and its indented lines, which Backlog.md writes for any long title) is not read. A block-scalar `title` or `labels` is left empty and the task is still offered. A block-scalar `id`, `status`, `dependencies`, `priority` or `ordinal`, and front matter that cannot be read at all, put the file in `source_skips` as `bad-front-matter`.

**Which tasks are offered.** A task is left out, with its reason in the `skipped` list of `--json`, when:

1. `held`: a live claim, a claim in grace, a hive lease on `ticket-<n>` or one of your own claims holds its key. A claim past expiry and grace does not hold it, so the task is offered and `--claim` takes it over.
2. `bad_ref`: the claim ref on its key is unreadable. It fails closed, as `throcken claim` would refuse it.
3. `overlap`: the task states paths and they overlap a held claim (section 5). A task with no known paths is never left out for overlap. A hive task is held by its `ticket-<n>` key (a live hive lease), and like any task with known paths it is skipped as `overlap` when its lease line overlaps a held claim; most hive tasks have no known paths and are never skipped for overlap.
4. `label`, `paths` or `source`: a filter did not keep it. `--label` (repeat up to 5 times) keeps a task that has every label, with ASCII case folding. `--paths` keeps a task whose known paths overlap one of the given paths, or whose paths are unknown; it is a focus and does not change what `--claim` writes. `--source` reads one source.
5. `bad_task`: the task's id is empty or longer than the claim record's task limit, so no claim could be written for it. It is never offered, and `skipped` and warnings name it by its key only, never by the raw id, so one bad task file does not stop `next` or `next --claim`.

**`--claim`.** It claims the first offered task in the same command, with the same checks as `throcken claim`. On `already_claimed`, `overlap`, `lost`, `expired` or `bad_ref` it tries the next offered task, at most 5 tries, and never the same key twice. It stops at once on `holder_cap`, `usage`, `environment`, `interrupted` and any other error. A hive task is never tried: it is printed with a note to claim it with `throcken claim T-<n>`, and the loop goes on to the next task. The claim is scoped to the task's own known paths and carries its title. Each failed try is listed, on stderr as `throcken next: tried <key>: <code>` and in JSON as `tried[]` with `key` and `code`; an `already_claimed` try also names the login that holds the key, as `(held by <login>)` and as `holder` (T-159, `cmd/throcken/next.go`, test `TestNextTriedHolder`).

**With the gate installed.** A key such as `bl-task-1` is a cooperative claim. The merge gate reads claims for `T-<id>` tickets only, so a pull request for that task fails its leases check with "commit has no T-<id>: prefix, Throcken-Ticket: trailer or ticket branch". When the checkout has `.github/workflows/throcken-gate.yml`, `--claim` still writes the cooperative claim and then prints a warning on stderr (and in `warnings` with `--json`) that says so and names `throcken claim T-<id>` (T-215, test `TestNextClaimSaysWhenTheGateCannotUseIt`).

**Output.** Text prints one line: key, source, title, the known paths if any, and the bucket as `p0` to `p3` or `none`; with `--claim` a second line gives the claim. Warnings and one line per lost try go to stderr. `--json` prints one object: `version`, `command`, `ok`, `task` (or `null`), `claimed` (or `null`), `tried` (`{key, code}` per try, plus `holder` on `already_claimed`), `skipped` (at most 50, with `truncated`), `source_skips` (at most 50), `warnings` and, on failure, `error`.

**Exit codes.** 0 when it answered (a read with nothing to offer is 0, with `"task": null`), 1 interrupted, 2 usage, 3 environment, 4 refused. `--claim` that offers nothing, or loses its tries, is exit 4 with the code `nothing_to_claim` and the `tried` list. The other error codes are those of section 8.
