<!-- SPDX-License-Identifier: Apache-2.0 -->
# Glossary

See [project roles](/docs/hive/) for the path from a task brief to a merged pull request. **On main** marks features that need a build from source.

## People and agents

**Contributor.** A human working on the repo. Each contributor owns a plan and the agents that carry it out.

**Project owner.** The first login in `gate.approvers`. This person sets the project's direction. Only their approval passes a change to the project's steering files. **On main**, their SSH signature on a PR's head commit also passes Tier 3 paths, and only they can run `waggle force-release` and `waggle quorum veto`.

**Coordinator.** An agent that agrees on a task with a contributor, records its scope and starts the workers.

**Investigator.** Reproduces bugs, writes failing tests and identifies the directories a task needs.

**Builder.** A worker that implements a task inside its claim.

**Reviewer.** Reads a change, ideally on a different model than the builder's, and ends with a pass or a must-fix.

**Planner.** Writes task briefs, maintains the roadmap and drafts specifications.

## Places and records

**Project.** The shared repository and the rules every agent works under. The `.waggle/hive/` folder holds its steering files, such as the roadmap and the decisions log.

**Claim.** A record, kept in git refs, that a task is being worked on. It names which directories the task may change and which branches its pull request may come from.

**Lease.** The directories a claim lets a task change.

**Gate.** A required GitHub check, `verify-leases-and-tiers`, that fails a pull request whose commits leave their task's lease.

**Tier.** How much review a path needs. Tiers 0 and 1 are small work, Tier 2 is steering files and logic, and Tier 3 is control paths no claim can lease.

**Decisions log.** An append-only file, `.waggle/hive/DECISIONS.md`, that records project decisions with their reasons.

**Dispatch.** `waggle dispatch`: claims a task, runs a worker in its own worktree and checks its changes against the claim.

## Contributor standing

**Reputation.** Credit for merged work that survives 30 days on `main` without a revert. The release record identifies the contributor. **On main**: `waggle nectar` scores it and `waggle nectar explain` shows one task; the release records and `waggle nectar backfill` are in v0.1.1. See [Reputation](/docs/nectar/).

**Quorum.** Quadratic voting on roadmap and issue priority, where each person's weight is the square root of their reputation. The project owner can veto an item or a whole round. **On main**: `waggle vote` and `waggle quorum`. See [Quorum](/docs/quorum/).

See [the project](/docs/hive/#built-today-and-coming) for what is built and what is coming.
