<!-- SPDX-License-Identifier: Apache-2.0 -->
# Documentation

Throcken is one way to run a team of coding agents across many repositories. Claims and a merge gate keep agents from colliding or breaking rules. In our own setup, a router spreads work over the plans we pay for and aims to use each one before it resets. A timeline reads the work itself, so the next job is always known.

The command line tool is open source. The router and timeline run all our own repositories from one private setup. It is not finished. The [roadmap](/docs/roadmap/) says what works today and what is planned.

The command is still `waggle`, with a `.waggle/` directory and a `refs/waggle/` namespace. Copy commands and configuration keys exactly as shown.

## Start here

- [Quick start](/docs/quick-start/) installs the gate.
- [Troubleshooting](/docs/troubleshooting/) lists every failure message with its fix.
- [Why Throcken](/docs/why-waggle/) explains how claims complement branch protection.

## Rules and plans

- [The rules](/docs/rules/) covers how a recurring mistake becomes a check that blocks it.
- [Using the Harness commands](/docs/using-the-harness/) walks through `waggle rules`, `waggle hook`, `waggle launch lint` and `waggle newrepo check` from an empty repository.
- [Roadmap](/docs/roadmap/) covers model routing, usage pacing, failover and the self-updating timeline.

## Plan work

- [Project roles](/docs/hive/) describes who plans, implements and approves changes.
- [Claims and leases](/docs/claims-and-leases/) covers task ownership and file boundaries.

## Run the gate

- [Gate specification](/docs/gate/)
- [Configuration](/docs/config/)
- [CLI reference](/docs/cli/)
- [Recipes](/docs/recipes/)
- [Troubleshooting](/docs/troubleshooting/)

## Set priorities

[Reputation scoring](/docs/nectar/) and [priority voting](/docs/quorum/) rank what to build next.
