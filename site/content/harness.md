<!-- SPDX-License-Identifier: Apache-2.0 -->
# The Harness

The Harness is the part of Throcken that decides which model does which job, keeps your subscriptions from running dry or going unused, and keeps work moving when one provider stops. Claims and the merge gate say what an agent may change. The Harness says who works on it and when.

Each capability below has one label. **In the package** means you can install it today. **On main** means merged, not in a release yet; build from source to use it. **In our setup** means Level 19 runs it daily in a private repo and it cannot be installed yet. **Planned** means designed and not running.

## The right model for each job

One registry lists every subscription a team pays for, one row per plan. A row names the provider, the plan, the default model, the job kinds it takes and how much of each window to keep free. The router reads each plan's live usage meter and returns the best row for the job, such as a build, a review or a hard design problem. A review can exclude the model that wrote the change. A row with an API key set, a different plan than registered, billed extra usage or less than its free margin left is skipped, so included usage is the only usage spent.

Adding a provider or a second seat is a new registry row, not new code.

| Capability | Label |
| --- | --- |
| Subscription registry and router that picks a model per job kind | In our setup |
| Review routed away from the author's model | In our setup |
| `waggle dispatch` runs a worker in its own worktree with a claim (Claude Code only) | In the package |
| `waggle status` reads the token and cost ledger for each ticket | In the package |
| A subscription registry and `waggle route` in the package | Planned |

## Usage paced to each reset

Each plan resets on its own schedule. A pace controller compares how much of a window is used with how much of it has passed, and sends work that suits the plan to the one that is behind. The aim is to use what you already pay for before it resets, without paying for overage.

| Capability | Label |
| --- | --- |
| Pacing against each plan's window and reset time | In our setup |
| `waggle pace` sets serial, steady or max agent pace for each tool | In the package |

`waggle pace` sets how fast agents run on one machine. It does not read subscription meters.

## Never stalled by one provider

When a provider returns a limit, an authentication error or a failed start, the run moves to the next eligible row and the failed row cools down. A zero-token check every five minutes watches runs that died and fails them over.

| Capability | Label |
| --- | --- |
| Failover and cooldown across registry rows | In our setup |
| Picking up an interrupted task on another machine after rechecking the claim and the current head | Planned (an offline pilot only) |

## Milestones pulled by priority

Work has no due dates. Each project has one current milestone with a finish line, an owner and a source for every value. Status comes from machine facts such as store state and pull requests, not from a summary an agent wrote. The next job is the highest-ranked item that is ready.

| Capability | Label |
| --- | --- |
| Dateless milestones in priority order | In our setup |
| A fact sheet per project and a searchable history of past decisions | In our setup |
| A work graph showing what each item waits on and what waits on it | Planned |
| A read-only search index over the work records | Planned |

## What moves into the package

The generic parts come first. The rules registry, the launch check, the hook and the new-repo checks are merged to `main` and wait for a release (see [the rules](/docs/rules/), and [Using the Harness commands](/docs/using-the-harness/) for a walk-through). The router and pacing follow in a second step, designed after the first ships. Nothing in this page is promised on a date. Level 19 keeps running its own setup the whole way.
