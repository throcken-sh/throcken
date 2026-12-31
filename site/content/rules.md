<!-- SPDX-License-Identifier: Apache-2.0 -->
# The rules

Agents forget. A correction given in one session is gone in the next. The rules are how Throcken keeps it: when a mistake happens twice, it becomes an entry in a registry, and where possible a check that blocks the mistake instead of a sentence an agent is asked to remember.

## One registry, four classes

Each rule has an id, a source, a class and the check that enforces it. The class says how the rule is held:

- **a:** enforced by a named check in code. It is enforced, drafted or proposed.
- **b:** a default clause the launch template must carry, such as sign-off and no AI attribution.
- **c:** judgment kept in prose. The registry caps how many, so the prose stays short.
- **d:** stale or duplicate, kept with a reason until retired.

A validator checks the registry in CI, so a rule cannot name a check that does not exist.

## From a mistake to a rule

1. A mistake happens a second time.
2. Someone adds a rule with its source, the date and what went wrong.
3. If a check can catch it, the rule points at that check. If not, it goes in the launch template or stays as capped prose.
4. A launch that breaks a rule fails before any agent starts. The failure is logged.

## What blocks

- **The merge gate:** a commit that leaves its task's lease fails the required check.
- **A decisions log** checked by the gate, written with `throcken decide`.
- **`throcken rules`:** a registry for your own repository, with a validator.
- **`throcken launch lint`:** checks a task brief against the clauses your rules require. A failed lint starts nothing.
- **`throcken hook`:** blocks an agent's tool call that breaks a rule, and logs each block and bypass.
- **`throcken newrepo check`:** checks a new project for a test gate, a config drift script, and tests for browser history and the keyboard's Done key.

We run a private version of the registry and launch check on every one of our repositories: the same rules are checked before each launch, whichever repository it is for. The [walk-through](/docs/using-the-harness/) runs the CLI commands from an empty repository. [Working with your agent](/docs/working-with-your-agent/#a-rule-blocks-a-command) shows what a block looks like from your side.

## Limits

A check on files shows that the pieces exist and agree. It does not show that the behavior was observed. A rule held as prose is a request, not a block, and the registry says so by class.
