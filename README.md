<!-- SPDX-License-Identifier: Apache-2.0 -->
# Throcken

**Agents forget. Throcken remember.**

Throcken is our Harness for teams of coding agents. It is named after the throcken, or billy-bumblers, of Mid-World in Stephen King's Dark Tower books. Throcken is not affiliated with or endorsed by Stephen King or his publishers.

Throcken runs a team of coding agents across many repositories. It keeps them out of each other's way, puts the plans you pay for to work, and keeps the timeline up to date as work lands.

Claims, the gate and the rules install today. The other two parts run our own projects and come next. Docs, the quick start and the roadmap are at [throcken.dev](https://throcken.dev). The command is called `throcken`.

Start with cooperative claims for Backlog.md or GitHub issues. For enforcement, use ticket leases and require the GitHub gate. A guard can review the implementation separately. [Follow a checkout fix from claim to review](docs/direction.md).

## Claim a task today: the Level 0 convention

A **claim** says who holds a **task**, until when, and which **paths** it touches. On a GitHub issue it shows as an assignee, a `claimed` label and one comment that names the holder, the paths and the expiry. The convention in [examples/agents-md-claims.md](examples/agents-md-claims.md) is a section you copy into your own `AGENTS.md`. It works today and needs only `gh`:

1. Read the issue first. Skip it if it shows a live claim or an assignee.
2. To claim, assign yourself, add the `claimed` label and post one claim comment.
3. Keep that comment current while you work, and renew the expiry before it passes.
4. When the work is merged, abandoned or handed off, remove the assignee, the label and the comment.

Claims are cooperative. A claim stops honest agents and people from colliding. It is not a lock against anyone who can push. Anyone with push access can overwrite or delete any claim with `git push --force`, and holder names are self-asserted ([trust model](docs/claims.md#7-trust-model)).

## What ships today, and what is in progress

| Piece | Status |
| --- | --- |
| The Level 0 convention (`gh` only, above) | Ships today |
| The gate: a required GitHub check that fails a PR whose commits change paths outside the claim of the task they name | Ships today; see the [quick start](#quick-start) |
| `throcken claim` and `throcken release` for task ids such as `T-001` | Ships today; see [Writing a claim](#writing-a-claim) |
| Backlog.md and GitHub issue claims, including `scope`, `renew`, `release`, `claims`, `next` and `sweep` | Available in the published CLI. [Try a local example](examples/claims/README.md). |
| `throcken init --claims` and GitHub repository inference from the remote for `next` | Shipped in v0.1.10. |

The gate is a required check named `verify-leases-and-tiers`. It works with any agent that pushes a branch and opens a PR. Each person runs their own agents on their own plan, so nobody shares agent credentials.

## Documentation

Start at [throcken.dev](https://throcken.dev) and its [docs](https://throcken.dev/docs). In this repo:
- [Claims spec](docs/claims.md) and [product direction](docs/direction.md)
- [Claims spec](docs/claims.md): the claims layer in progress
- [Glossary](docs/glossary.md): the project's own words, such as hive, queen and Nectar
- [Gate spec](docs/gate.md)
- [Several keepers on one repo](docs/multi-keeper.md)
- [Nectar: the reputation score](docs/nectar.md) and [Quorum: priority rounds](docs/quorum.md)
- [Recipes](docs/recipes/README.md)
- [Troubleshooting: the failure lines the gate, doctor and claim print](docs/troubleshooting.md)
- [Gate walkthrough: a runnable pass and fail, no GitHub needed](examples/gate-walkthrough/README.md)
- [Contributing: product layer and repo records](CONTRIBUTING.md)

## Quick start

Install the `throcken` CLI (macOS or Linux, amd64 or arm64):

```sh
curl -fsSL https://throcken.dev/install.sh -o install.sh
less install.sh
sh install.sh
throcken version
```

The script downloads the latest release archive for your OS and CPU, checks it against the release's `SHA256SUMS`, and installs `throcken` to `~/.local/bin` (or `/usr/local/bin` when that is not writable). Set `THROCKEN_VERSION` to a release number to pin it or `THROCKEN_INSTALL_DIR` to choose the directory. With Go installed, `go install github.com/throcken-sh/throcken/cmd/throcken@latest` works too; that build prints a `-dev` version, since only release builds stamp it. On Windows, download the `.zip` from the [releases page](https://github.com/throcken-sh/throcken/releases).

Then gate your own GitHub repo:

```sh
cd your-repo
throcken init --gate-only --mode guard     # writes the gate workflow, a small config and DECISIONS.md
git add .github .throcken && git commit -m "Add Throcken gate" && git push
# on GitHub: require the check verify-leases-and-tiers, and PRs, on your default branch
throcken doctor               # checks claim refs can be pushed and the check is required
throcken claim T-001 --dirs src --gate light --branch t-001 --owner <your-github-login>
```

Now a PR from branch `t-001` whose commits start with `T-001: ` passes while they change only `src/`, and fails once one touches anything else. The install commit changes `.github/workflows/` and `.throcken/`, which the gate always protects, so if you push it as a PR coordinate installation with the repository owner before requiring the check. [Install](#install) has the details, and [Writing a claim](#writing-a-claim) covers the flags.

## Status

"Built" means available in the published CLI. Roadmap items are plans without promised dates.

| Piece | Status |
| --- | --- |
| Claims and path leases, the merge gate, approvers and the Head Keeper, the decisions log (`throcken decide`), role templates | Built |
| `throcken dispatch` (claims a task, runs a worker in its own worktree, checks its changes against the claim) | Built, runs Claude Code today |
| Release records (`throcken release` records who held each task, and `--co` shares the credit) and `throcken nectar backfill` | Built |
| Guidance for many keepers on one repo | Built: the [multi-keeper guide](docs/multi-keeper.md) covers identity, contention, stale claims and review between keepers |
| `throcken force-release` (the Head Keeper clears a stuck or malformed claim, with an audit record) | Built |
| Signed Head Keeper approval (an SSH signature on the PR head commit passes Tier 3 paths) | Built |
| Claim overlap compared with letter case folded, and a `throcken status` warning for older claims that differ only in case | Built |
| Nectar scoring: [`throcken nectar`](docs/nectar.md), `nectar explain`, and receipts written after a merge by `nectar gate-receipt` | Built |
| Quorum: [`throcken vote` and `throcken quorum`](docs/quorum.md) | Built |
| Master Keeper veto | Built, as `throcken quorum veto`, held by the Head Keeper |
| Contributors without push access claiming for themselves | Roadmap. Today a maintainer writes the claim for a fork |
| Queens opening issues from keeper conversations | Roadmap. Today a queen can use the GitHub tools she already has |

The [gate spec](docs/gate.md) describes what the gate code does today. The recipes have not been run end to end with each tool.

## What the gate checks

Each check links the [gate spec](docs/gate.md) section that cites the code behind it.

1. **Each commit names its task, and the task's claim names this PR's branch.** A commit names its task by a `T-<id>: ` subject, a `Throcken-Ticket:` trailer, or a `throcken/T-<id>` or `t-<id>` branch; a commit naming none, or two different tasks, fails. The task is chosen by the commit's author, so the claim's branch list is what ties it to the PR: a commit fails unless its task's claim lists the PR's head branch, and a claim that names no branch fails every commit that names its task whenever the PR's head branch is known ([binding](docs/gate.md#2-binding-a-commit-to-a-task), [branch check](docs/gate.md#3-the-claims-branch-check)).
2. **Each commit stays inside its task's lease.** The lease is the directory list in the task's claim. Every commit is checked, not only the final diff, with exact case and no new symlink or submodule; only a merge from the base branch is accepted ([lease check](docs/gate.md#4-the-per-commit-lease-check)). The gate does not check who wrote a claim or when, so a person or the orchestrator writes it, with its branch list, before the work, never from the agent's credentials.
3. **Protected paths.** Control paths (`.github/workflows/`, `.gitlab-ci.yml`, `.devcontainer/`, `.throcken/`, `go.mod`, `go.sum`, `go.work`, `go.work.sum` and `vendor/`) fail whatever the claim says. An approval does not pass them, except that the Head Keeper (the first entry of `gate.approvers`) can approve a change under `.throcken/hive/`; an admin can bypass the check. In v0.1.9, the Head Keeper's SSH signature on the PR head commit also passes every Tier 3 path, once `.throcken/control/allowed_signers` on the base branch holds the Head Keeper's key ([signed approval](docs/gate.md#signed-head-keeper-approval)). Paths your repo lists in `gate.protected_paths` fail too, unless a listed approver approved the PR at its exact head commit (a review or comment that includes the line `throcken-approve <sha>`; a plain Approve no longer counts since v0.1.3) and someone with Write re-ran the failed check ([approvers](docs/gate.md#6-approvers)), or an admin bypasses ([protected paths](docs/gate.md#5-risk-tiers-and-protected-paths)). A forged check can also merge them ([limits](#what-the-gate-does-not-do)).
4. **Intent Packet trailers.** `Throcken-Ticket`, `Throcken-Risk-Tier` and `Throcken-Verdict` in the last paragraph of the PR description are compared with the commits and changed paths, as warnings only. They never fail the gate ([trailers](docs/gate.md#7-trailers)).
5. **Decisions log.** `.throcken/hive/DECISIONS.md` accepts only appended, well-formed entries, judged on the PR's net change. No claim can lease `.throcken/`, so an append also needs the Head Keeper's approval at the PR's exact head commit and a re-run of the failed check, or an admin merge, unless the check is forged. The approval never passes an edit to an existing entry ([limits](#what-the-gate-does-not-do); [decisions log](docs/gate.md#8-the-decisions-log)).

## What the gate does not do

It does not schedule or run agents, and it is not a sandbox. The limits below are described in the [gate spec](docs/gate.md#10-limits-and-known-bypasses).

- The required check can be forged. A workflow on any branch that declares write permissions can delete the gate's failing run and post a passing check of the same name, and the PR then merges with no admin rights. A token that can both delete Actions runs and write commit statuses can do the same with a commit status and no workflow file. This was shown with test workflows, not with the real gate. Three things help, and none is complete alone. Binding the check to GitHub Actions closes the status route only. Limit agent credentials to Contents and Pull requests. A token with Contents write alone was refused a new workflow file (Pull requests write added was not tested), but it pushed a copy of one already on another branch, and the copy ran, so this holds only while no such workflow exists on any branch. A required review blocks a merge with no approval, but it does not protect the check: a check can be forged after the approval, with no new push (that order was not run). See [L11](docs/gate.md#10-limits-and-known-bypasses).
- It binds only on PRs that must pass `verify-leases-and-tiers` as a required check on a branch that requires PRs. A merge that skips PRs skips the gate.
- Anyone who can push to a branch a claim names can add commits under that claim.
- Whoever can push claim refs can write a lease and its branch list, an agent included if it has your git credentials.
- A PR that edits the gate workflow runs its own copy. Code-owner review on `.github/workflows/**` mitigates this; it does not fix it.
- An admin bypass merges without the gate.
- Once the required check is bound to GitHub Actions, a commit status from another app or person did not count, on a test rule. A check from a workflow in the repository still counts, since it comes from GitHub Actions too.

## Install

1. Get `throcken`. The [Quick start](#quick-start) script installs a release: tagged releases carry `throcken_<version>_<os>_<arch>` archives and a `SHA256SUMS` file, and the script checks the download against its `SHA256SUMS` line. To build from source instead, use a clean clone of a pushed commit, checked out at `<commit-sha>`: `go build -o <path outside the clone>/throcken ./cmd/throcken`. Run `init` and `upgrade` from that build. `throcken version` prints the version you have.
2. In your repo, run `throcken init --gate-only`. It writes `.github/workflows/throcken-gate.yml`, `.throcken/control/config.yaml` and `.throcken/hive/DECISIONS.md`, and refuses a forge other than GitHub. On a terminal it asks whether this is a solo repo, where you are the only one who merges: yes seeds `gate.mode: open`, which reports gate findings as warnings and lets the merge go ahead; no (the default) seeds `guard`, which fails the check on them. `--mode guard|open|hold` answers without the question, and with no terminal it writes `guard`.
3. Commit those files. The install PR changes the workflow and `.throcken/`, so it fails its own gate. If a rule already requires the check, stop and coordinate installation with the repository owner.
4. Require the check `verify-leases-and-tiers`, and PRs, on your default branch.
5. Run `throcken doctor`. It checks that this clone can push claim refs and that a rule requires the check with up-to-date branches. It does not check that PRs are required, required reviews, code-owner review, or which app may post the check, and the required check can still be forged ([L11](docs/gate.md#10-limits-and-known-bypasses)).

The full workflow is in the [gate spec](docs/gate.md#13-the-calling-workflow). A pin is written `<commit-sha>`; for a release tag, read the commit with `git rev-parse vX.Y.Z^{commit}`.

## Writing a claim

```
Usage: throcken claim <task> --dirs <a,b> --gate light|full [--branch <name>]... [--ttl <duration>] [--owner <id>] [--base <rev>] [--repo <dir>] [--json]
Usage: throcken release <task> [--branch <name>] [--unmerged] [--co <id>]... [--owner <id>] [--repo <dir>] [--json]
Usage: throcken force-release <task> | --ref <ref> [--oid <id> --reason <text>] [--owner <id>] [--repo <dir>] [--json]
```

These are the usage lines `throcken claim -h`, `throcken release -h` and `throcken force-release -h` print (`cmd/throcken/claim.go:201, 275`, `cmd/throcken/force.go:40`).

- `--owner` is required in a repo that has only the gate installed. Its help reads `claim owner, usually your GitHub login; required without .throcken/local.yaml, else defaults to its keeper_id`; the file Throcken reads is `.throcken/control/local.yaml`.
- `--branch` names a PR branch the claim accepts; repeat it, up to 4. With none, a new claim records `t-<nnn>`. Given flags replace the stored list, and a same-owner renewal without flags keeps it. A re-claim after the claim expired starts a new list, so repeat every `--branch`.
- A claim write does not trigger the workflow: after the list changes, re-run the failed check.
- A claim with no branch fails with `<id>: claim names no branch; renew it with throcken claim --branch`. Renew it with `--branch` and re-run the check.
- A claim is refused when its directories overlap another active claim. In v0.1.9, that comparison folds ASCII letter case, so `Internal/Comb` overlaps `internal/comb`, as it does on a macOS or Windows checkout, and `throcken status` warns about two older claims that differ only in case. `throcken status` syncs claims once per run, and the claims table and the case warning read that one sync.
- In v0.1.9, a claim for a Backlog.md task on a github.com remote also opens a window issue titled `[<id>] <title>` (label `throcken-task`). Its body is the task file read at the default branch head, not your working tree, under the banner `Mirrored from <file> at <sha>. Edit the file. Edits made here are overwritten.` and shown as quoted text, cut at 60000 bytes. A later claim, scope or takeover reopens a closed window and re-renders it when the file changed; a release closes it once the task reaches its last status or leaves `tasks/`. If the task's `references` name exactly one issue of this repo, that issue is the window and its body is never edited. If the file cannot be read or the issue cannot be written, the claim still succeeds and prints a warning ([spec](docs/claims.md#6-the-issue-mirror)).
- `throcken release` deletes the claim and records who held the task, which Nectar reads. `--co <id>` names another keeper who shares the credit, up to 4.
- `throcken force-release` clears a stuck or malformed claim. Only the first login in `gate.approvers`, read from main on the remote, can run it. The first run only prints what it would delete and the exact second command; the second, with `--oid` and `--reason`, deletes the ref if it has not moved and records who cleared it and why in `refs/throcken/audit/force-releases` ([multi-keeper guide](docs/multi-keeper.md#4-stale-claims-and-expiry)).
- A `light` claim fails on Tier 2 paths (`CLAUDE.md`, `AGENTS.md`, `.throcken/hive/`); use `full` for those ([gate spec](docs/gate.md#5-risk-tiers-and-protected-paths)). Claims must stay until the PR merges. After a squash or rebase merge, run `throcken release T-<id> --unmerged`.

## Recipes

How to run the gate under the agent you already use, in [docs/recipes](docs/recipes/README.md): [Claude Code agent teams](docs/recipes/claude-code-agent-teams.md), [GitHub Copilot cloud agent](docs/recipes/copilot-cloud-agent.md), and [gate-run receipts after a merge](docs/recipes/gate-run-receipts.md).

## License
The Throcken CLI (`throcken`) is licensed under the Apache License 2.0 (`LICENSE`, `NOTICE`). The templates `throcken init` writes into your repository (everything from `internal/scaffold/templates/`: your `.throcken/` files and `.github/workflows/throcken-gate.yml`) are licensed under MIT-0 (`LICENSES/MIT-0.txt`): use, change and relicense them with no attribution. Copyright 2026 Level 19 Ventures, LLC. Contributions are accepted under the Developer Certificate of Origin (see `CONTRIBUTING.md`).
