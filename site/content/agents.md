<!-- SPDX-License-Identifier: Apache-2.0 -->
# For agents

This page is for a coding agent working in a repository that uses Throcken. People can read it too, but [Working with your agent](/docs/working-with-your-agent/) is the page written for them. The same list of pages, as plain text, is at [/llms.txt](/llms.txt).

## Read these first

1. The repository's own `AGENTS.md`, and `CONTRIBUTING.md` and `.throcken/control/THROCKEN.md` when they exist. They win over this page.
2. This page, to learn which commands are yours to run.
3. [Troubleshooting](/docs/troubleshooting/), when a command or the gate prints a failure line.

To install the command in a repository that does not have it, follow [INSTALL-AGENT.md](https://github.com/throcken-sh/throcken/blob/main/INSTALL-AGENT.md).

## Know your role

What you may run depends on whether you do the task or coordinate it. If nobody told you that you are a coordinator, you are a worker.

### If you are the worker

- Start every commit subject with the id of your task, a colon and a space, such as `T-123: fix the parser`. A `Throcken-Ticket: T-123` trailer also binds the commit. A commit that names no task fails the gate.
- Work on the branch the claim names. A pull request from any other branch fails with `claim does not name this pull request's branch`.
- Change only files under the directories of your claim. The gate checks every commit, so a later commit that undoes a stray edit does not pass it.
- Never run `throcken claim` or `throcken release`, and never push to `refs/throcken/`. A worker does not write or change its own claim. If the task needs another directory, stop and tell the person.
- Do not change `.github/workflows/`, `.gitlab-ci.yml`, `.devcontainer/`, `.throcken/`, `go.mod`, `go.sum`, `go.work`, `go.work.sum` or `vendor/` unless the task says so. No claim can lease them. A change under `.throcken/hive/`, the project's records, passes with the project owner's approval at the head commit. A change to any other path in the list passes only with the project owner's signature on the head commit or an admin merge.
- You may run `throcken gate verify --base <base> --head HEAD --branch <the PR branch>` before you open the pull request. Fetch the claim refs first: `git fetch origin '+refs/throcken/claims/*:refs/throcken/claims/*'`. Without `--branch` the branch check is skipped. A local run skips the approver and trailer checks and does not replace the required check.
- You may read: `throcken claims`, `throcken status`, `throcken hives status`, `throcken rules list`, `throcken rules explain <id>` and `throcken version`.

### If you are the coordinator

- Write the claim before the worker starts, with its directories and its pull request branch: `throcken claim <task> --dirs <a,b> --gate light|full --owner <login> --branch <name>`. In a full install, `throcken dispatch <ticket> --role builder|forager --dir <path>... --gate light|full --no-cell` writes the claim, starts the worker and checks its changes against the claim.
- `throcken dispatch` exits `0` on a clean run or a recorded review verdict, `1` when the run failed, `2` on a usage error, `3` on an environment error, `4` when the claim was refused and `5` when it needs the person. Bring every nonzero exit to the person. Never rerun with other flags to get past a refusal.
- After a claim's branch list or directories change, re-run the failed check. A claim write does not start the workflow.
- Release a claim only after its pull request merged: `throcken release <task>`, with `--unmerged` after a squash or rebase merge.
- You may run the first step of `throcken force-release`, which only looks. The second step, with `--oid`, deletes a claim. Only the project owner runs it, from their own shell.

### Leave these to the person

- Approving a pull request, posting a `throcken-approve <head commit SHA>` comment, or signing a commit as the project owner. The comment takes the full 40-character commit id on a line by itself. You may tell the person that id.
- `throcken force-release` with `--oid`, `throcken quorum veto`, `throcken quorum open` and `close`, and `throcken vote`. They act with the person's identity or SSH key.
- `throcken hook install --write`, `throcken upgrade --apply`, `throcken migrate` and `throcken uninstall --apply`, unless the person asked for exactly that.
- Requiring the check or changing any other setting on GitHub.

## When something refuses you

- **The gate fails.** Read the line after `leases: FAIL:` or `tiers: FAIL:`, find it in [Troubleshooting](/docs/troubleshooting/), and report the cause and the fix. Do not rename the branch, rewrite the task id or edit the workflow to get past it.
- **A hook denies a command.** The deny names a rule in square brackets, such as `[no-force-push]`. `throcken rules explain <id>` says what the rule is. Do what the rule says. Each block and each run in a bypass mode is logged.
- **A claim is refused.** `throcken claim` exits `4`. The message says who holds the task, or that the directories overlap an active lease. Pick other work or ask the person.

## Claims on GitHub issues, with only `gh`

Some repositories use cooperative claims on issues instead of, or next to, the gate. The convention is a section in the repository's `AGENTS.md`: read the issue first, skip it if it shows a live claim or an assignee, assign yourself, add the `claimed` label and post one claim comment, and remove all three when the work ends. The full text is [the claims example](https://github.com/throcken-sh/throcken/blob/main/examples/agents-md-claims.md). A cooperative claim stops honest agents from colliding. The merge gate does not read it, so a gated pull request still needs a claim for its task.

## Reference pages

- [CLI reference](/docs/cli/): every command, flag and exit code, and [who runs each command](/docs/cli/#who-runs-each-command).
- [Claims and leases](/docs/claims-and-leases/): what a claim holds and what the gate checks against it.
- [The gate](/docs/gate/): each check, with the code that does it, and the known limits.
- [Configuration](/docs/config/): every key in `.throcken/control/config.yaml`.
- [Using the Harness commands](/docs/using-the-harness/): `throcken rules`, `hook`, `launch lint`, `newrepo check`, `route` and `usage`.
- [Troubleshooting](/docs/troubleshooting/): every failure line with its exit code, cause and fix.
- [Run the gate by hand](/docs/by-hand/): the whole flow as commands.
- [Recipes](/docs/recipes/): Claude Code agent teams, the Copilot cloud agent and gate-run receipts.
- [Glossary](/docs/glossary/).

## What Throcken does not do for you

It does not run or schedule you, and it is not a sandbox. It stops a change from merging, not from being written. The [roadmap](/docs/roadmap/) says which parts exist today. Do not tell a person that a planned part is available.
