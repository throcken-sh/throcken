<!-- SPDX-License-Identifier: Apache-2.0 -->
# From a checkout fix to a measured outcome

A shopper taps Pay twice on a slow connection. Alex wants to prevent duplicate orders. The team decides to disable the button while a payment is pending and let shoppers retry after a failure. How can another developer find out why the button changed and whether the fix worked?

## Available in v0.1.9

Alex claims issue 123 for `src/checkout`. Sam sees the claim with `throcken claims` and picks up a separate test fixture. These cooperative records tell the team who holds a task, where they plan to edit and when to check again. They depend on trusted writers.

For a gated change, the coordinator uses a ticket such as `T-123` and leases the directories to the PR branch. An issue claim alone cannot pass this check. The [gate](gate.md) checks the branch and each commit against the ticket, including changes that disappear from the final diff. Use guard mode and require the check and pull requests in GitHub to enforce it.

A guard reviews the implementation against the brief. Did the builder test two fast taps and a failed payment followed by a retry? A passing path check cannot answer that. The team can use `throcken dispatch` with Claude Code for a builder or guard (`--role guard`), record the decision with `throcken decide` and link the test results in the review. Today the team connects that evidence to the release and checks duplicate orders separately.

## Planned project graph

The goal is to follow a question in either direction. From a change, Sam could trace the review back to the task, decision and original goal. From the goal, Alex could follow the changes through reviews and releases to outcomes, such as duplicate orders per thousand checkouts before and after release.

The pilot is scoped to a read-only index. Source records stay authoritative. The planned graph would link to source records and respect their permissions. A contributor could see the public fix without learning about a restricted customer report. Missing evidence would stay unknown. A merge alone would say nothing about whether duplicate orders fell.

## Planned Throcken Harness

What if Alex claims the retry test but no worker starts it? The Harness would set a deadline to check for progress. Before any retry, it would verify who owns the task, look for a running test and check what the first attempt changed. It would respect existing holds and avoid launching a second copy. If ownership or progress remained unclear at the deadline, it would ask the team to investigate.

To mark the task complete, the Harness would check the test result against the goal. Did the shopper’s retry succeed with exactly one order?

If a model hits its quota halfway through the retry test, the Harness would save the branch, last test result and remaining work. An authorized worker on another machine could recheck the claim and current head, then resume with an allowed model. If capacity is unavailable, the task would wait for a reset.

For teams sharing a plan, the aim is to spread useful work across the week and use the included allowance close to reset without paying for overages. Plan for review time, run independent tests while a model is unavailable and defer lower-priority work when the budget is tight. A handoff would preserve permissions and required approvals.

These are plans. The claims pilot evaluates coordination. It does not establish that the graph, task recovery or scheduling are available.
