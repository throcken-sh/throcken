<!-- SPDX-License-Identifier: Apache-2.0 -->
# Project roles and release status

<span id="many-keepers-on-one-repo"></span>

Each contributor can run a separate team of agents on the same repository. Teams share claims and merge checks. They keep their own credentials.

## From task to merge

1. A contributor agrees on a task with a coordinator. A planner writes a brief.
2. An investigator reproduces the problem and identifies the directories the fix needs.
3. The coordinator records the task, the allowed directories and the branch in a [claim](/docs/claims-and-leases/).
4. A builder works inside that scope and opens a pull request.
5. A reviewer checks the change. The gate checks each commit. The builder resolves any findings before merge.

## The merge gate

The **gate** is a required GitHub check named `verify-leases-and-tiers`. It reads the claims and the commits and fails a pull request that leaves its task's lease. It also protects the paths that steer the project, and it keeps an append-only decisions log. It works with any agent that pushes a branch and opens a pull request. Read [the gate](/docs/gate/) for every rule and [claims and leases](/docs/claims-and-leases/) for the records it checks.

## Reputation and voting

Throcken scores contributions that survive 30 days on `main`. A release record ties each task to its contributors. Reverting the work removes the credit. See [reputation scoring](/docs/nectar/) for the rules.

In a [priority vote](/docs/quorum/), each voter's weight is the square root of their score. Anyone with a clone can verify the signed ballots and recompute the tally. The project owner can veto an item or a round with `waggle quorum veto`. The veto must cite a recorded decision and leaves scores intact.

## Built today and coming

| Piece | What it is | Status |
| --- | --- | --- |
| Claims and path leases | A per-task record in git refs of which directories a task may change | In the package |
| The merge gate | A required check: commits stay inside the lease, bind to a task, protect control paths | In the package |
| Approvers and the project owner | Listed contributors sign off on protected paths; the project owner alone passes changes to the project's steering files | In the package |
| Decisions log | An append-only record of project decisions, checked by the gate, written with `waggle decide` | In the package |
| `waggle dispatch` | Claims a task, runs a worker in its own worktree, checks its changes against the claim | In the package (runs Claude Code today) |
| Role templates | Coordinator, planner, investigator, builder and reviewer instructions, written by `waggle init` | In the package |
| Release records | `waggle release` records who held each task; `--co` shares the credit; `waggle nectar backfill` fills in older merges | In the package |
| Guidance for many contributors on one repo | Identity, contention, stale claims and review between contributors, in the [team guide](https://github.com/throcken-sh/throcken/blob/main/docs/multi-keeper.md) | In the package |
| `waggle force-release` | The project owner clears a stuck or malformed claim, in two runs, with an audit record | In the package |
| Signed project owner approval | The project owner's SSH signature on a PR's head commit passes Tier 3 paths | In the package |
| Case-folded claim overlap | Claims whose directories differ only in letter case overlap; `waggle status` warns about older pairs | In the package |
| Reputation | Reputation from merged work that survives 30 days on `main`, scored by `waggle nectar` | In the package |
| Quorum | Quadratic voting on roadmap and issue priority, weight is the square root of reputation | In the package |
| Project owner veto | `waggle quorum veto`: a veto over Quorum results, held by the project owner | In the package |
| `waggle pace` | Agent pace profiles (serial, steady, max) rendered for each agent tool; not subscription pacing | In the package |
| The [Harness](/docs/harness/) router and pacing | Picks a model per job from a subscription registry and paces usage to each reset | In our setup |
| The [rules](/docs/rules/) registry, launch check and hook | A repeated mistake becomes an enforced rule: `waggle rules`, `waggle launch lint` and `waggle hook` | In the package |
| New-repo checks | Test gate, config drift, mobile history and keyboard Done checks for a new repo | In the package |
| Contributors without push access claiming for themselves | Today a maintainer writes the claim for a fork | Coming soon |
| Coordinators opening issues from contributor conversations | Today a coordinator can do this with the GitHub tools it already has; Throcken does not do it itself | Roadmap |

"In the package" means it is in the released CLI. "On main" means merged to `main` but not in a release yet; build from source to use it. "In our setup" means Level 19 runs it in its own private repo and it cannot be installed yet. "Planned" means designed and not running. "Coming soon" means the next steps on a part that already works in a smaller form. "Roadmap" means designed on paper, with a plan and no code. Dates are not promised.

## Where to go next

- New to Throcken? The [quick start](/docs/quick-start/) takes a repo to a required check in about ten minutes.
- Want the reasons behind it? [Why Throcken](/docs/why-waggle/) answers the questions teams ask first.
- Unsure what a term means? The [glossary](/docs/glossary/) has every one.
