<!-- SPDX-License-Identifier: Apache-2.0 -->
# Recipe: gate-run receipts after a merge

Read [what every recipe assumes](README.md) first. Receipts feed the reputation score. The merge check never reads them. A **receipt** is the record of who owned a task when it merged. `throcken release` writes one. A fork contributor, or a claim that expired, rarely runs `release`, so their merges would have no receipt. `throcken nectar gate-receipt` writes one after the merge instead.

## The command

```
throcken nectar gate-receipt --before <sha> --after <sha> [--actor <id>] [--repo <dir>] [--json]
```

`--before` and `--after` are main before and after a push (the `before` and `after` of a GitHub `push` event; an all-zero `before` looks at `after` only). `--actor` is who ran the push and is recorded as `released_by`; it defaults to `$GITHUB_ACTOR`. A GitHub App actor ends in `[bot]`, which a contributor id cannot hold, so that suffix is recorded as `-bot` (`github-merge-queue[bot]` becomes `github-merge-queue-bot`). An actor that is still not a valid contributor id after that is refused with exit 2.

For each commit on the first-parent line of `before..after` that binds to a task (a `T-<id>: ` subject or a `Throcken-Ticket:` trailer), it writes one receipt with source `gate_run` and merge proof `binding` when:

- the task still has a live claim, and
- no receipt names that commit, and the task has no receipt yet.

The skip is per task, not per commit, because the receipts backend keeps one receipt per ticket: a later merge of a ticket that already has a receipt gets none.

Commits of one task that land one after the other (a rebase merge) count as one merge, named by the last commit. A task with no live claim gets no receipt and stays unattributed. The command never releases or changes a claim.

The forge is asked once per merge, for the pull request whose merge commit is that commit, and its number, author, head branch and approvers are recorded. With no `gh` or `GITHUB_TOKEN`, or on an API error (one warning), those fields stay null and the receipt is marked `incomplete`; the merge itself is still recorded. If the forge finds a pull request whose head branch is not one of the claim's branches, its fields are not recorded and the receipt is marked `incomplete` too. If the forge answers that no pull request merged as that commit (a direct push), the forge fields stay null and the receipt is not marked `incomplete`.

Running it again over the same range writes nothing. If a `throcken release` lands first, that receipt stands. All receipts of one run go in one atomic append.

Exit codes: 0 done, including nothing to write; 1 interrupted; 2 usage; 3 environment.

## Permissions

A job that runs this needs **push rights to `refs/throcken/receipts/*`**. On GitHub Actions that is `contents: write` for the job's token, plus `pull-requests: read` for the forge read. Check out the pushed `main` only, never pull request code. If a ruleset protects `refs/throcken/receipts/**`, it must let that job append (no deletes, no rewinds, but a fast-forward from the job's token). Anyone who can push `refs/throcken/*` can also add, rewind or delete receipts ([L3](../gate.md#10-limits-and-known-bypasses)), so a reader treats receipts as a record, not proof.

The [gate workflow](../gate.md#13-the-calling-workflow) shows how to record receipts on pushes to `main`. If your pinned workflow lacks the receipt job, run the command from your own job or by hand.
