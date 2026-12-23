<!-- SPDX-License-Identifier: Apache-2.0 -->
# Install Throcken (for agents)

For cooperative issue claims, [try the local example](examples/claims/README.md). A gated pull request needs a separate ticket lease.

Follow these steps in the repository you are working in. They work with any agent that has a shell, including Claude Code, Cursor, Codex, and Aider.

## 1. Install the CLI

```
curl -fsSL https://raw.githubusercontent.com/throcken-sh/throcken/main/install.sh | sh
```

If the script says the install directory is not on PATH, add it. Confirm with:

```
throcken version
```

## 2. Set up the gate

```
throcken init --gate-only
```

Commit these files:

- `.github/workflows/throcken-gate.yml`
- `.throcken/control/config.yaml`
- `.throcken/hive/DECISIONS.md`

On GitHub, require the check `verify-leases-and-tiers`, and require pull requests, on the default branch.

## 3. Follow the repo's agent guide

Read and follow `AGENTS.md` in this repository. Also follow `CONTRIBUTING.md` and `.throcken/control/THROCKEN.md` when those files exist. If `AGENTS.md` is missing, write a short one that points at this file, at claims, and at those guides, then follow it.

Stay inside existing claims and tickets. Do not invent process.
