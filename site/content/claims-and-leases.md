<!-- SPDX-License-Identifier: Apache-2.0 -->
# Claims and leases

A **claim** is the record that a task is being worked on. A **lease** is the list of directories in it. The gate compares every commit in a PR with the claim of the task that commit names.

This page is the full set of rules. For what a claim looks like from your side of the conversation, read [Working with your agent](/docs/working-with-your-agent/).

## An example

A task may change `src/checkout/` and `src/payments/`. A pull request has four commits. Three stay inside those directories and pass. The fourth edits `infra/prod/database.tf`, so the check fails. It blocks the merge when it is required, until that commit is removed or the claim is widened.

![A pull request with four commits: three inside the claim pass, one outside it fails, and blocks the merge when the check is required.](../../../assets/brand/diagrams/checkout-example-narrow.svg)

## Who writes a claim

A coordinator records the task, directories and branches before assigning a worker. A worker never authorizes its own changes. `throcken dispatch` acquires the claim as part of dispatch. In a gate-only installation, you or your orchestrator run `throcken claim` directly.

## What a claim holds

A claim is a git ref, `refs/throcken/claims/ticket-<n>`, in the repo's remote. It holds:

- the task id (`T-<id>`),
- an owner, usually a GitHub login,
- an expiry,
- a gate level, `light` or `full`,
- the lease: up to `leases.max_directories_per_claim` directories (5 by default),
- the branch list: up to 4 PR branches the claim accepts.

The gate does not check who wrote a claim or when. Use separate credentials to write claims. Remember that anyone who can push `refs/throcken/claims/*` can write a lease.

## Writing and giving back a claim

The coordinator runs these commands, or a trusted person does when there is no coordinator.

```
throcken claim <task> --dirs <a,b> --gate light|full [--branch <name>]... [--ttl <duration>] [--owner <id>] [--base <rev>] [--repo <dir>] [--json]
throcken release <task> [--branch <name>] [--unmerged] [--owner <id>] [--repo <dir>] [--json]
```

- `--owner` is required in a repo that has only the gate installed. With a full install it defaults to `keeper_id` in `.throcken/control/local.yaml`.
- `--branch` names a PR branch the claim accepts; repeat it, up to 4. With none, a new claim records `t-<nnn>`. Given flags replace the stored list; a same-owner renewal without flags keeps it. A re-claim after the claim expired starts a new list, so repeat every `--branch`.
- `--ttl` sets the lifetime in whole minutes. The default is `leases.default_ttl_minutes` (120). An expired claim is accepted by the gate with a warning, not a failure.
- A claim write does not trigger the workflow. After the branch list changes, re-run the failed check.
- Claims must stay until the PR merges. After a squash or rebase merge, run `throcken release T-<id> --unmerged`.
- A claim is refused when its directories overlap another active claim's, compared on whole path segments: `internal` overlaps `internal/comb`, and `internal/comb` does not overlap `internal/combx`. The comparison folds ASCII letter case, so `Internal/Comb` overlaps `internal/comb`, and `throcken status` warns about two older claims that differ only in case.
- A claim for a Backlog.md task on a github.com remote also opens a window issue titled `[<id>] <title>`, labelled `throcken-task`. Its body is the task file read at the default branch head, not your working tree, under the banner `Mirrored from <file> at <sha>. Edit the file. Edits made here are overwritten.` and shown as quoted text, cut at 60000 bytes. A later claim, scope or takeover reopens a closed window and re-renders it when the file changed. A release closes it once the task reaches its last status or leaves `tasks/`. If the task's `references` name exactly one issue of this repo, that issue is the window and its body is never edited. If the file cannot be read or the issue cannot be written, the claim still succeeds and prints a warning.
- `throcken release` also records who held the task, which [Reputation](/docs/nectar/) reads. `--co <id>` names another contributor who shares the credit, up to 4.

A claim whose owner is gone, or a malformed claim ref, blocks its task until it is cleared. The first login in `gate.approvers` clears it with `throcken force-release`, which looks first and deletes on a second run that is recorded in an audit ref. See [`throcken force-release`](/docs/cli/#throcken-force-release).

## How a commit names its task

A commit binds to a task in one of three ways. The first one present wins, and two that name different tasks fail with `ticket conflict`.

1. A subject that starts `T-<id>: `.
2. A `Throcken-Ticket: T-<id>` trailer.
3. A PR branch named `throcken/T-<id>` or `t-<id>`, with an optional `-suffix`.

A commit that names no task fails. The task is chosen by the commit's author, which is why the claim's branch list matters.

## What the gate checks against a claim

- **The branch.** The claim of the task a commit names must list the PR's head branch exactly. A claim with no branch fails every commit that names its task, with `claim names no branch; renew it with throcken claim --branch`. Renew it with `--branch` and re-run the check.
- **The lease.** Every commit is checked, not only the final diff. A path outside the lease fails, with exact case, and so does a new symlink or submodule. The only merge commit accepted is an update from the base branch.
- **Size.** A PR over 500 commits, or a commit that changes over 5000 paths, fails with `PR too large for the gate; split it`.
- **A missing claim** fails with `no claim for <id>; claims must stay until merge`.

## What a claim cannot lease

`throcken claim` refuses directories the gate would fail anyway:

- anything under `.throcken/`,
- Tier 3 control paths (`.github/workflows/`, `.gitlab-ci.yml`, `.devcontainer/`, `go.mod`, `go.sum`, `go.work`, `go.work.sum`, `vendor/`),
- paths listed in [`gate.protected_paths`](/docs/config/#gate),
- Tier 2 paths (`CLAUDE.md`, `AGENTS.md`, `.throcken/hive/`) under a `light` claim: use `--gate full` for those.

Protected paths and approvals are covered in the gate spec: [risk tiers and protected paths](/docs/gate/#5-risk-tiers-and-protected-paths) and [approvers](/docs/gate/#6-approvers).

## Who writes the claim

Never the agent that does the task. The [recipes](/docs/recipes/#who-writes-the-claim) say how to keep `throcken claim` and approver credentials away from agents.
