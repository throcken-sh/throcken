<!-- SPDX-License-Identifier: Apache-2.0 -->
# Working with your agent

After the [setup](/docs/quick-start/), you rarely type a Throcken command. Your agent, GitHub or a hook runs them. This page shows what you say, what runs and what you see.

The conversations below are examples, and your agent will word things its own way. Lines in code font are what Throcken prints.

## Who runs what

| Who | What they do |
| :--- | :--- |
| You | Agree on the task, approve changes to protected paths, and merge. |
| A coordinator: a session you trust, or you | Writes the claim before work starts, and gives it back after the merge. |
| The worker: the agent that does the task | Edits files inside the claim and names the task in every commit. It never writes its own claim. |
| GitHub | Runs the gate on every pull request. |
| A hook in your agent tool | Stops a command that breaks one of your rules, if you set that up. |

The split between coordinator and worker is the one rule to keep. The gate does not check who wrote a claim. A worker that could write its own claim could give itself any directory.

## Start a task

A claim records who holds the task, which directories it may change and which branches may submit it. How it gets written depends on your setup.

**With a coordinator.** In a full install, you talk to a coordinator session and it starts the workers.

> **You:** Start T-123, the tokenizer fix. It needs `internal/parser` and `docs`.
>
> **Coordinator:** Starting a builder on T-123 with those two directories.

The coordinator runs `throcken dispatch T-123 --role builder --dir internal/parser --dir docs --gate light --no-cell`. Dispatch writes the claim before the worker runs, starts the worker in its own worktree, and checks the worker's changes against the claim when the run ends. `throcken dispatch` runs Claude Code only.

**With the gate only.** There is no coordinator, so the claim is the one command you type yourself, or give to a session that is not the worker:

```
throcken claim T-001 --dirs payments,tests --gate light --owner <your GitHub login> --branch t-001
```

It prints one line, such as:

```text
claimed T-001 for you until 2026-12-23T05:55:15Z: payments, tests (gate light, claim 87d2de897b7a)
```

Then tell the worker what it holds:

> **You:** Work on T-001 on branch `t-001`: round the tax to the cent. Change only `payments` and `tests`.

Task ids are padded to three digits, so write `T-001`, not `T-1`.

### What you see

The claim is a git ref in your repository, so everyone on the team reads the same list. If someone else holds an unexpired claim on the task, the claim is refused and the message says who holds it and until when. A claim whose directories overlap another active claim is refused too.

To see who holds what, ask the session you trust, or run it yourself:

> **You:** Who holds what in this repository?

It runs `throcken claims`, or `throcken status` in a full install. `throcken hives status` shows the same for every checkout you list in a registry file, and it only reads.

## The agent works

You do not run anything here. The worker commits on the claim's branch, and each commit subject starts with the task id:

```text
73846ce T-001: round tax to the cent
689bc24 T-001: test the rounding
```

A worker can run the gate on its own machine before it opens the pull request, with `throcken gate verify`. That local run is a preview. The required check on GitHub is the one that counts.

## The gate refuses a change

GitHub runs the gate on every pull request, as the check `verify-leases-and-tiers`. It reads each commit, not only the final diff. When a commit leaves the claim, the check fails and names the path:

```text
leases: FAIL: infra/db.tf: T-001: path is outside the claim directories
```

> **You:** The check failed on the pull request. What happened?
>
> **Agent:** The commit "T-001: update the production database" edits `infra/db.tf`. The claim for T-001 covers only `payments` and `tests`.

Then you choose one of two things.

- **The change does not belong in this task.** Tell the agent to take that commit out of the branch. A later commit that undoes the edit is not enough, because the gate checks every commit.
- **The task really needs that directory.** Widen the claim. The coordinator, or you, runs `throcken claim` again with the longer directory list. A claim write does not start the check, so re-run the failed check on the pull request.

A pull request from a branch the claim does not list fails too, with `claim does not name this pull request's branch`. A commit that names no task fails. [Troubleshooting](/docs/troubleshooting/) has every failure line with its fix, and it is the page to give your agent when a check fails.

## A protected path needs you

Some changes need a person, whatever the claim says.

- **Paths you protect.** You list them in `gate.protected_paths` and list your approvers in `gate.approvers`. A change to one fails the gate until a listed approver approves the pull request at its exact head commit and someone with write access re-runs the check. A push after the approval makes it stale.
- **Your own pull request.** GitHub does not let you approve your own pull request, so you post a comment instead: `throcken-approve <head commit SHA>`, on a line by itself, with the full 40-character commit id. A short id does not count.
- **Control paths.** Workflows under `.github/workflows/`, Throcken's own `.throcken/` config and a few others are fixed in the code. No claim can lease them and no approval passes them. Only an admin merge does, or the project owner's SSH signature on the head commit.
- **The project's records.** `.throcken/hive/` is the one part of `.throcken/` that an approval does pass. No claim can lease it either, so a change there, such as a new entry in the decisions log, waits for the project owner's approval at the head commit and a re-run of the check.

An agent can tell you that an approval is needed and what the head commit is. Giving the approval is yours. Keep approver credentials away from agents. The full rules are in [Approvers](/docs/gate/#6-approvers).

## A rule blocks a command

This part needs a [rules registry](/docs/rules/) and the hook from [step 5 of the setup](/docs/quick-start/#connect-your-agent).

You tell an agent once not to force push. You write that down as a rule. From then on the hook reads each command the agent is about to run, and stops one that breaks the rule:

> **Agent:** I tried `git push --force origin main` and it was blocked: `[no-force-push] Never force push. Add a commit on top.` I will add a commit instead.

Nobody types `throcken hook pretooluse`. Your agent tool calls it before each tool call. Each block is written to a log on your machine, and `throcken hook audit` counts them.

To add a rule, tell your agent what went wrong and ask it to propose the rule. It can run `throcken rules add --dry-run`, which shows the change and writes nothing. The rules file lives under `.throcken/control/`, which no claim can lease, so the change reaches `main` only through the project owner. [Using the Harness commands](/docs/using-the-harness/) has the file format.

## After the merge

When the pull request merges, the claim is given back. Its owner runs `throcken release T-001`, or `throcken release T-001 --unmerged` after a squash or rebase merge. `throcken dispatch` does not release a claim, so this step is the same in both setups. If you hand it to an agent, hand it to the session that wrote the claim, never to the worker:

> **You:** T-001 merged as a squash. Release it.

The release records who held the task, which is what [Reputation](/docs/nectar/) scores. Claims must stay until the pull request merges, so do not release early.

## The timeline

The timeline that updates itself runs our own repositories from a private setup. You cannot install it today. What you can install is the view above: `throcken claims`, `throcken status` and `throcken hives status` show who holds what. The [roadmap](/docs/roadmap/) says what is planned.

## What you still type yourself

Everything else on this site can be run by an agent or by automation. These are the commands a person runs, and why.

| Command | Why it is yours |
| :--- | :--- |
| `sh install.sh` | You decide what runs on your machine. Read the installer first. An agent can run it if you tell it to. |
| `throcken init --gate-only --mode <mode>` | It runs once, and the mode is your decision. An agent can run it if you tell it to. |
| `throcken doctor` | It confirms your setup. It is the quickest way to see what is missing. |
| `throcken hook install --write` | It changes what your agent tool may run. An agent should not edit its own guard. |
| `throcken claim`, in a gate-only setup | The worker must not write its own claim. You write it, or a session you trust does. |
| `throcken release` | The same person or session that wrote the claim gives it back. |
| `throcken force-release` with `--oid` | It deletes a claim, whoever owns it. Only the project owner may, from their own shell. A coordinator may run the first step, which only looks. |
| `throcken vote` and `throcken quorum open`, `close`, `veto` | They sign with your SSH key. |
| `throcken usage set` | You type in a number that you read off your plan's own usage page. It is on `main` and not in a release yet. |
| `throcken upgrade --apply`, `throcken migrate`, `throcken uninstall --apply` | They rewrite files the gate protects, and the pull request needs the project owner anyway. |

Two things you type are not commands: the `throcken-approve <head commit SHA>` comment, with the full 40-character commit id, and the settings on GitHub that require the check.

The full list of who runs each command is in the [CLI reference](/docs/cli/#who-runs-each-command).
