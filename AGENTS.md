<!-- SPDX-License-Identifier: Apache-2.0 -->
# Agent guide

For this repository, follow the ticket rules below. For cooperative issue claims, [try the local example](examples/claims/README.md). A gated pull request needs a separate ticket lease.

This file is for agents working in this repository.

## Install

If you do not have the `throcken` CLI, follow [INSTALL-AGENT.md](INSTALL-AGENT.md). This repository already has the gate, so skip `throcken init --gate-only` unless you are setting up a different repository.

## How to work here

Read `CONTRIBUTING.md` and `.throcken/control/THROCKEN.md`.

A queen or keeper writes the claim before work starts. Stay inside the claim's directories and branches. Every commit must name its ticket (`T-<id>:` in the subject, a `Throcken-Ticket:` trailer, or a `t-<id>` / `throcken/T-<id>` branch) and include a DCO sign-off.

Do not edit `.throcken/hive` or `.throcken/control` unless the ticket and current rules allow it.
