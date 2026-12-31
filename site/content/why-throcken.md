<!-- SPDX-License-Identifier: Apache-2.0 -->
# Why Throcken

One contributor can keep a plan in their head. When five contributors run agents against the same repository, each needs a way to see what the others have claimed.

## The problem

- **Overlapping edits.** Your agents and a teammate's agents change the same files. One side overwrites the other, or the two pull requests conflict and someone untangles them by hand.
- **The same work, twice.** Nothing shared records that a task is taken, so another contributor's agent starts it too.
- **Pull requests that wander.** A teammate's agent asked to fix the parser also "tidies" the CI workflow and a lockfile. Nothing says in advance what it may touch, so the diff is large and the stray change is easy to miss in review.
- **Nobody knows who is on what.** Each contributor's agents know only their own work. Branches pile up. To find out whose agent is on which task, a person reads the diffs and asks around.

Throcken gives each task a **claim**. It records who owns the work, which directories may change and which branches may submit it. A required GitHub check enforces the claim on every commit.

## The name

Throcken is the name of our Harness for teams of coding agents. It comes from Stephen King's Dark Tower books. A [recap of one of the books](https://reactormag.com/a-read-of-the-dark-tower-redux-constant-reader-tackles-the-wind-through-the-keyhole-the-wind-through-the-keyhole-part-6/) describes six "throcken", or bumblers, gathering around Tim in a half circle. That is the plural behind the headline "Throcken remember". Everywhere else on this site Throcken is the product and takes a singular verb.

Throcken is not affiliated with or endorsed by Stephen King or his publishers.

## Many repositories, one team

Most teams of agents work across several repositories. Claims and the gate are per repository, because that is where agents collide. The rest of Throcken spans all of them: one ranked queue, one set of rules checked before every launch, one registry of the plans you pay for, and one view of what is ready, blocked or waiting. The [roadmap](/docs/roadmap/) says which of those parts you can install today.

## Project roles

A coordinator writes the claim before the worker starts. A separate reviewer checks the result. The project owner decides which paths need additional approval. See [project roles](/docs/hive/) for the full workflow.

## How is this different from branch protection or CODEOWNERS?

Branch protection and CODEOWNERS are rules per path. They apply the same way to every pull request: "changes to `billing/` need a review from the billing team." They do not know what a pull request was supposed to do.

A claim is per task. It says "T-123 may change `internal/parser` and `docs`, from branch `t-123`." The gate checks every commit in the pull request against the claim of the task that commit names, not only the final diff. So it catches an agent that drifts into a path nobody thought to protect, which no per-path rule can do.

They work together. The gate needs branch protection (or a ruleset) to require pull requests and the `verify-leases-and-tiers` check, or it binds nothing. Code-owner review on `.github/workflows/**` is one of the settings the [recipes](/docs/recipes/#what-every-recipe-assumes) ask for, so a pull request cannot quietly edit the gate's own workflow.

## Who writes the claims?

A trusted coordinator writes the claim before assigning the work.

In the full Throcken setup, each contributor talks with their own coordinator. The contributor and the coordinator agree on the task. Today the coordinator writes the claim and starts a worker with `throcken dispatch`, which records the claim before the worker runs. **Planned:** the coordinator opening GitHub issues from the contributor's conversation. That is not built yet, and Throcken does not open issues today. The worker never writes its own claim.

People can also skip the coordinator entirely. Open an issue by hand, write the claim yourself with `throcken claim`, and point any agent at it. [Working with your agent](/docs/working-with-your-agent/#start-a-task) shows both ways, and [Run the gate by hand](/docs/by-hand/#write-a-claim) has the command.

One honest caveat: the gate does not check who wrote a claim. Anyone who can push `refs/throcken/claims/*` can write one. So keep `throcken claim` and claim-writing credentials away from your worker agents. The [recipes](/docs/recipes/#who-writes-the-claim) show how for each tool.

## Can two contributors' agents end up on the same work?

Not quietly. A task has one claim at a time. If someone else holds an unexpired claim on T-123, `throcken claim T-123` is refused and tells you who holds it and until when. A claim whose directories overlap another active claim is refused too, so two tasks cannot both lease `internal/parser`.

The overlap check runs when the claim is written. Two claims written at the same instant can both slip through. The gate is the backstop: every commit still has to stay inside its own task's lease to merge.

And because claims are git refs in your repo, everyone on the team reads the same list of who is on what. In a full install, `throcken status` prints the active claims.

## What happens when an agent edits outside its lane?

The pull request fails the required check. The gate posts a line against the stray path, such as:

```
T-123: path is outside the claim directories
```

It checks each commit, so a later commit that reverts the stray edit does not hide it. A pull request from a branch the claim does not list fails too, with `claim does not name this pull request's branch`, and a commit that names no task fails closed.

Some paths fail no matter what the claim says. Workflows under `.github/workflows/`, `.gitlab-ci.yml`, `.devcontainer/`, Throcken's own `.throcken/` config, and Go's `go.mod`, `go.sum` and `vendor/` are hardcoded control paths. No claim can lease them and no approval passes them; only an admin merge does, or the project owner's SSH signature on the pull request's head commit.

If you run workers through `throcken dispatch`, it also checks the worker's changes against the claim when the run ends, so you hear about a stray edit early. Then you choose: widen the claim if the task needs it, or have the agent back the change out.

## What does a contributor approve?

The paths you decide matter. You list them in `gate.protected_paths` in `.throcken/control/config.yaml`, and you list your approvers' GitHub logins in `gate.approvers`. A change to a protected path fails the gate until a listed approver approves the pull request at its exact head commit and someone with write access re-runs the check. A push after the approval makes it stale.

GitHub does not let you approve your own pull request, so an approver who opened it posts a `throcken-approve <head commit SHA>` comment instead.

The first login in `gate.approvers` is the project owner. Only the project owner's approval passes a change under `.throcken/hive/`, the shared files that steer every later agent. The gate reads both lists from the base branch, so a pull request cannot add its author as an approver.

An approval never passes the hardcoded control paths above. Those need an admin merge, on purpose. The project owner can pass them instead by signing the pull request's head commit with an SSH key listed in `.throcken/control/allowed_signers` on the base branch. The full rules are in [Approvers](/docs/gate/#6-approvers).

## Does it work with Claude Code and other agents?

Yes. The gate does not run, prompt or schedule agents. It reads commits and claims, so it works with any agent that pushes a branch and opens a pull request. An agent only has to name its task in each commit, with a `T-123: ` subject prefix, a `Throcken-Ticket: T-123` trailer, or a branch named `t-123`.

There are recipes for [Claude Code agent teams](/docs/recipes/claude-code-agent-teams/) and the [GitHub Copilot cloud agent](/docs/recipes/copilot-cloud-agent/), plus one for [gate-run receipts](/docs/recipes/gate-run-receipts/) after a merge. We have not yet run each recipe end to end with each tool, and the recipes say so.

`throcken dispatch`, the runner the coordinator uses to start investigators and builders, runs Claude Code today.

A few limits to know: Throcken supports GitHub only, the gate does not run in GitHub's merge queue, and a merge that skips pull requests skips the gate.

## What about contributors who can't push to the repo?

Outside contributors, including anyone opening a pull request from a fork, cannot write claim refs to your repo. Today a maintainer writes the claim for them, naming the fork's branch as `<owner>/<repo>:<branch>`. The gate always reads claims from your repo, never from the fork.

**Planned:** a way for contributors without push access to request and hold their own claims. It is not built yet. Guidance for many contributors sharing one repo is written up in the [team guide](https://github.com/throcken-sh/throcken/blob/main/docs/multi-keeper.md).

## What are Reputation and Quorum?

Both build on the gate's records.

- **[Reputation](/docs/nectar/)** comes from merged work that survives 30 days on `main` without a revert. `throcken nectar` scores it from the merge history and the release records written when claims are given back. Anyone with a clone gets the same number.
- **[Quorum](/docs/quorum/)** is weighted voting on what gets picked up next. `throcken vote` casts a signed ballot, and each voter's weight is the square root of their reputation. The project owner can veto the result with `throcken quorum veto`.

Together they are **contributor standing**: the way a contributor, human or agent team, earns a say by shipping work that sticks. It matters most for open-source maintainers and for companies with many teams on one repo.

## Is it open source?

The `throcken` CLI and the gate are licensed Apache-2.0, and the templates `throcken init` writes into your repo are MIT-0, so you can use and change them freely.

These docs describe what the code does today, and the [gate spec](/docs/gate/) cites the code behind every rule.

## What Throcken does not do

It is not a sandbox and it does not stop an agent from writing a file. It stops the change from merging. The required check can be forged by a workflow or token with the right permissions, and an admin bypass merges without it. Every known limit is written down, with the tests that show it, in [the gate spec](/docs/gate/#10-limits-and-known-bypasses).

Ready to try it? The [quick start](/docs/quick-start/) takes a repo to a required check in about ten minutes, and [Working with your agent](/docs/working-with-your-agent/) shows what daily use looks like.
