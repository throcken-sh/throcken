<!-- SPDX-License-Identifier: Apache-2.0 -->
# Project roles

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

In a [priority vote](/docs/quorum/), each voter's weight is the square root of their score. Anyone with a clone can verify the signed ballots and recompute the tally. The project owner can veto an item or a round with `throcken quorum veto`. The veto must cite a recorded decision and leaves scores intact.

## Where to go next

- What works today and what is planned is on the [roadmap](/docs/roadmap/).
- New to Throcken? The [quick start](/docs/quick-start/) takes a repo to a required check in about ten minutes, and [Working with your agent](/docs/working-with-your-agent/) shows who runs what after that.
- Want the reasons behind it? [Why Throcken](/docs/why-throcken/) answers the questions teams ask first.
- Unsure what a term means? The [glossary](/docs/glossary/) has every one.
