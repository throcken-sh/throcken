<!-- SPDX-License-Identifier: Apache-2.0 -->
# Did the checkout fix work?

A shopper taps Pay twice on a slow connection and receives two orders. Alex proposes disabling the button until payment succeeds or fails. The team agrees that a failed payment must still allow a retry.

## Available in v0.1.9

Alex [claims the issue](/docs/claims-and-leases/#cooperative-task-claims) for `src/checkout`. Sam sees the claim and picks up a different task. For a gated pull request, the coordinator also writes a ticket lease naming the branch and allowed directories.

The [gate](/docs/gate/) checks each commit against that lease. Require pull requests and the check in GitHub and use guard mode to enforce the boundary. A guard reviews the behavior separately. Did the tests cover both a double tap and a retry? The team can run a builder or guard with Claude Code through [Waggle dispatch](/docs/cli/) and record the decision with `waggle decide`.

The team still needs to connect that evidence to a release and check whether duplicate orders fell. The claims pilot evaluates coordination. The following plans go further.

## Planned project graph

Sam could follow the goal of reducing duplicate orders through the decision, tasks, changes, reviews and releases to an outcome, such as duplicate orders per thousand checkouts. A missing measurement would leave the outcome unknown.

The pilot is scoped to a read-only index. The planned graph would link back to authoritative sources and honor project permissions. A public contributor could see the fix without learning about a restricted support report.

## Planned Waggle Harness

What if Alex claims the retry test but no worker starts it? The Harness would set a deadline to check for progress. Before any retry, it would verify who owns the task, look for a running test and check what the first attempt changed. It would respect existing holds and avoid launching a second copy. If ownership or progress remained unclear at the deadline, it would ask the team to investigate.

To mark the task complete, the Harness would check the test result against the goal. Did the shopper’s retry succeed with exactly one order?

If a model hits its quota during the retry test, the Harness would preserve the branch, last result and remaining steps. An authorized worker on another machine could verify the claim and commit before continuing with an approved model. If none is available, the task would wait for a reset.

For teams sharing a plan, the aim is to pace useful work across machines throughout the week. The Harness would schedule independent tests while a model is unavailable, leave time for review and use the included allowance close to reset without incurring overages. Handoffs would preserve permissions and approvals.
