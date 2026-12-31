<!-- SPDX-License-Identifier: Apache-2.0 -->
# Documentation

Throcken is one way to run a team of coding agents across many repositories. Claims and a merge gate keep agents from colliding or breaking rules. In our own setup, a router spreads work over the plans we pay for and aims to use each one before it resets. A timeline reads the work itself, so the next job is always known.

The command line tool is open source. The router and timeline run all our own repositories from one private setup. It is not finished. The [roadmap](/docs/roadmap/) says what works today and what is planned.

## Two ways to read these docs

Most Throcken commands are run by an agent, by GitHub or by a hook, not typed by you. So the docs have two layers.

- **The guide is for you.** It covers what Throcken does, the setup you do once, what to say to your agent and what you will see. It shows conversations and outcomes, and only the few commands a person has to type.
- **The reference is for technical readers and for agents.** It lists every command, flag, file, failure message and exit code.

<span id="start-here"></span><span id="rules-and-plans"></span><span id="plan-work"></span>

## Guide

- [Quick start](/docs/quick-start/): the setup you do once. Install, add the gate, require the check, connect your agent.
- [Working with your agent](/docs/working-with-your-agent/): what to say, what the agent runs and what you see when a claim appears, the gate refuses a change or a rule blocks a command.
- [Why Throcken](/docs/why-throcken/) answers the questions teams ask first, such as how claims complement branch protection.
- [Project roles](/docs/hive/) describes who plans, implements and approves changes.
- [The rules](/docs/rules/) covers how a recurring mistake becomes a check that blocks it.
- [Roadmap](/docs/roadmap/) covers what works today and what is planned: model routing, usage pacing, failover and the self-updating timeline.

<span id="run-the-gate"></span><span id="set-priorities"></span>

## Reference

- [For agents](/docs/agents/) is the page an agent reads first. The same list, as plain text, is at [/llms.txt](/llms.txt).
- [CLI reference](/docs/cli/) lists every command and [who runs it](/docs/cli/#who-runs-each-command).
- [Run the gate by hand](/docs/by-hand/) walks through a claim, a local check and a release from an empty folder, with no agent.
- [Claims and leases](/docs/claims-and-leases/) covers task ownership and file boundaries.
- [Gate specification](/docs/gate/)
- [Configuration](/docs/config/)
- [Using the Harness commands](/docs/using-the-harness/) walks through `throcken rules`, `throcken hook`, `throcken launch lint` and `throcken newrepo check` from an empty repository.
- [Troubleshooting](/docs/troubleshooting/) lists every failure message with its fix.
- [Reputation scoring](/docs/nectar/) and [priority voting](/docs/quorum/) rank what to build next.
- [Glossary](/docs/glossary/)
- [Recipes](/docs/recipes/) for Claude Code agent teams, the Copilot cloud agent and gate-run receipts.

The command is `throcken`, with a `.throcken/` directory and a `refs/throcken/` namespace. Copy commands and configuration keys exactly as shown.
