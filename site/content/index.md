<!-- SPDX-License-Identifier: Apache-2.0 -->
# Documentation

Throcken coordinates contributors and their coding agents in a shared Git repository. A coordinator records which directories each task may change. The merge gate checks every commit against that record.

Start with the [quick start](/docs/quick-start/) to install the gate. The current release still uses the `waggle` command, `.waggle/` directory and `refs/waggle/` namespace. Copy commands and configuration keys exactly as shown.

## Plan work

- [Why Throcken](/docs/why-waggle/) explains how claims complement branch protection.
- [Project roles](/docs/hive/) describes who plans, implements and approves changes.
- [Claims and leases](/docs/claims-and-leases/) covers task ownership and file boundaries.

## Run the gate

- [Gate specification](/docs/gate/)
- [Configuration](/docs/config/)
- [CLI reference](/docs/cli/)
- [Recipes](/docs/recipes/)
- [Troubleshooting](/docs/troubleshooting/)

## Set priorities

The development branch includes [reputation scoring](/docs/nectar/) and [priority voting](/docs/quorum/). These features are still awaiting release.
