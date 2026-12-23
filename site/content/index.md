<!-- SPDX-License-Identifier: Apache-2.0 -->
# Documentation

Throcken is the Harness and the rules for a team of coding agents. The Harness picks a model for each job and paces your subscriptions. The rules turn a mistake that happened twice into a check that blocks it. Under both sit claims and a merge gate: a coordinator records which directories each task may change, and the gate checks every commit against that record.

Every page marks what a capability is today with one of four labels:

- **In the package:** you can install it now. The current release is v0.1.11.
- **On main:** merged, not in a release yet. Build from source to use it.
- **In our setup:** Level 19 runs it every day in its own private repo. You cannot install it yet.
- **Planned:** designed, not running.

The current release still uses the `waggle` command, `.waggle/` directory and `refs/waggle/` namespace. Copy commands and configuration keys exactly as shown.

## Start here

- [Quick start](/docs/quick-start/) installs the gate.
- [Troubleshooting](/docs/troubleshooting/) lists every failure message with its fix.
- [Why Throcken](/docs/why-waggle/) explains how claims complement branch protection.

## The Harness and the rules

- [The Harness](/docs/harness/) covers the right model for each job, usage paced to each reset, and milestones pulled by priority.
- [The rules](/docs/rules/) covers how a recurring mistake becomes an enforced rule.

## Plan work

- [Project roles](/docs/hive/) describes who plans, implements and approves changes, and what is built today.
- [Claims and leases](/docs/claims-and-leases/) covers task ownership and file boundaries.

## Run the gate

- [Gate specification](/docs/gate/)
- [Configuration](/docs/config/)
- [CLI reference](/docs/cli/)
- [Recipes](/docs/recipes/)
- [Troubleshooting](/docs/troubleshooting/)

## Set priorities

[Reputation scoring](/docs/nectar/) and [priority voting](/docs/quorum/) are **in the package**.
