<!-- SPDX-License-Identifier: Apache-2.0 -->
# Quick start

Set up the Throcken gate once. After that you mostly talk to your agent, and [Working with your agent](/docs/working-with-your-agent/) shows what that looks like.

## What you get

A required GitHub check, `verify-leases-and-tiers`, that fails a pull request when a commit changes paths outside the [claim](/docs/claims-and-leases/) of the task it names, or when the claim does not name the pull request's branch. A claim lists the directories a task may change and the branches that may submit it. The gate reads claims from git and compares them with the commits.

## Before you start

- A GitHub repository you administer. The gate supports GitHub only.
- macOS or Linux for the installer. On Windows, download the ZIP from [GitHub releases](https://github.com/throcken-sh/throcken/releases).

## The setup, and who does each step

| Step | Who | Why |
| :--- | :--- | :--- |
| 1. Install the command | You, or your agent | You decide what runs on your machine, so read the installer first. |
| 2. Add the gate to the repository | You, or your agent | It is one command and one commit. You pick the mode. |
| 3. Require the check on GitHub | You | It needs admin rights on the repository, and it is a setting, not a command. |
| 4. Confirm with `throcken doctor` | You, or your agent | It reads your repository's rules and reports what is missing. |
| 5. Connect your agent | You | You decide what your agent is told and what it may run. |

To hand steps 1 and 2 to an agent with a shell, tell it:

> Follow https://github.com/throcken-sh/throcken/blob/main/INSTALL-AGENT.md in this repository.

That file is written for agents. It installs the command, runs `throcken init --gate-only` and commits the three files. Steps 3 and 5 are still yours.

## Install

Save the [installer](/install.sh) as `install.sh`, read it, then run it:

```sh
curl -fsSL https://throcken.dev/install.sh -o install.sh
less install.sh
sh install.sh
throcken version
```

It checks the release archive against `SHA256SUMS` and puts `throcken` in `~/.local/bin`, or in `/usr/local/bin` when `~/.local/bin` cannot be used. Set `THROCKEN_INSTALL_DIR` to choose another folder.

## Add the gate to a repository

In a clone of your repository:

```sh
throcken init --gate-only --mode guard
git add -A && git commit -m "Add the gate" && git push
```

`init` writes `.github/workflows/throcken-gate.yml`, `.throcken/control/config.yaml` and `.throcken/hive/DECISIONS.md`. The gate needs a GitHub remote named `origin`.

The mode is your decision. Pass `--mode guard` so a finding fails the check. In `open` mode the gate only warns. Without `--mode`, `init` asks on a terminal and uses `guard` otherwise.

In an existing repository, the pull request that adds the gate changes the workflow and `.throcken/`, so it fails its own gate. If a rule already requires the check, an admin merges it.

To gate a second repository, repeat the same steps in it. Each repository has its own claims.

## Require the check

In the repository's settings on GitHub, require the check `verify-leases-and-tiers` and require pull requests on `main`. Without both, the gate binds nothing.

## Confirm

```sh
throcken doctor
```

It checks that this clone can push claim refs and that a rule requires the check with up-to-date branches. It does not check that pull requests are required, required reviews, code-owner review or which app may post the check. [Troubleshooting](/docs/troubleshooting/#throcken-doctor) explains each line it can print.

## Connect your agent

The gate works with any agent that pushes a branch and opens a pull request. The agent needs three instructions. Put them in the project's `AGENTS.md` or `CLAUDE.md`, or in the prompt you give each worker:

```text
Start every commit subject with the id of your task, a colon and a space, for example "T-123: fix the parser".
Change only files under the directories of your task.
Never run throcken claim or throcken release, and never push to refs/throcken/.
```

The third line matters. The gate does not check who wrote a claim, so the agent that does a task must not be the one that writes its claim. [Working with your agent](/docs/working-with-your-agent/#start-a-task) says who does.

Two optional steps:

- **Point the agent at the reference.** Add a line such as `Throcken reference for agents: https://throcken.dev/llms.txt` to the same file. [For agents](/docs/agents/) says what an agent may run.
- **Block commands that break your rules.** If you use Claude Code and keep a [rules registry](/docs/rules/), `throcken hook install --write` adds a hook to `.claude/settings.json` that stops a command that breaks a rule before it runs. A new repository has no registry yet. [Using the Harness commands](/docs/using-the-harness/#rules) writes the first one.

The [recipes](/docs/recipes/) cover Claude Code agent teams and the Copilot cloud agent in more detail.

## What it does not do

The gate does not schedule or run agents and is not a sandbox. Its limits are written down in [the gate spec](/docs/gate/#10-limits-and-known-bypasses). The two to know on day one:

- **The required check can be forged.** A workflow or a token with the right permissions can post a passing check of the same name. Bind the check to GitHub Actions, give agents credentials limited to Contents and Pull requests, and require a person's approval. None of these is complete alone.
- **It binds only on PRs.** A merge that skips PRs skips the gate, and an admin bypass merges without it.

<span id="write-a-claim"></span>

## Next

- [Working with your agent](/docs/working-with-your-agent/): start a task and see what the gate does.
- [Run the gate by hand](/docs/by-hand/): the same flow from an empty folder, every command typed by you.
- [The gate](/docs/gate/): what each check does, with the code that does it.
- [Configuration](/docs/config/) and [CLI reference](/docs/cli/).
