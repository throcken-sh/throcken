<!-- SPDX-License-Identifier: Apache-2.0 -->
# The rules

Agents forget. A correction given in one session is gone in the next. The rules are how Throcken keeps it: when a mistake happens twice, it becomes an entry in a registry, and where possible a check that blocks the mistake instead of a sentence an agent is asked to remember.

Each capability below has one label. **In the package** means you can install it today. **On main** means merged, not in a release yet; build from source to use it. **In our setup** means Level 19 runs it daily in a private repo and it cannot be installed yet. **Planned** means designed and not running.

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

| Capability | Label |
| --- | --- |
| Rules registry and validator | In our setup |
| Launch check: one command builds the brief from a template, lints it and starts the worker; a failed lint starts nothing | In our setup |
| Hook that blocks a tool call that breaks a rule, with a log of bypass attempts | In our setup (drafted, not yet installed) |
| Claims and path leases enforced on every commit by the merge gate | In the package |
| An append-only decisions log checked by the gate (`waggle decide`) | In the package |
| `waggle rules`: a registry for your own repo, with a validator | On main |
| `waggle launch lint`: the launch check | On main |
| `waggle hook`: blocks a tool call that breaks a rule and logs bypasses | On main |
| `waggle newrepo check`: test gate, config drift, mobile history and keyboard Done | On main |

The merge gate is the rule that already ships: a commit that leaves its task's lease fails the required check. The registry extends the same idea to how work is launched.

## Limits

A check on files shows that the pieces exist and agree. It does not show that the behavior was observed. A rule held as prose is a request, not a block, and the registry says so by class.
