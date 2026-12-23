<!-- SPDX-License-Identifier: Apache-2.0 -->
# Quick start

Set up the Throcken gate as a required GitHub check, starting from an empty folder.

## What you get

A required GitHub check, `verify-leases-and-tiers`, that fails a pull request when a commit changes paths outside the [claim](/docs/claims-and-leases/) of the task it names, or when the claim does not name the pull request's branch. A claim lists the directories a task may change and the branches that may submit it. The gate reads claims from git and compares them with the commits.

## Before you start

- A GitHub repository you administer. The gate supports GitHub only.
- The GitHub CLI, `gh`, signed in, for the example below.
- macOS or Linux for the installer. On Windows, download the ZIP from [GitHub releases](https://github.com/throcken-sh/throcken/releases).

## Install

Save the [installer](/install.sh) as `install.sh`, read it, then run it:

```sh
curl -fsSL https://throcken.dev/install.sh -o install.sh
less install.sh
sh install.sh
throcken version
```

It checks the release archive against `SHA256SUMS` and puts `throcken` in `~/.local/bin`, or in `/usr/local/bin` when `~/.local/bin` cannot be used. Set `THROCKEN_INSTALL_DIR` to choose another folder. The command is called `throcken`; keep that name below.

## Add the gate to a repository

From an empty folder, with the GitHub CLI signed in:

```sh
mkdir shop && cd shop
git init -b main
gh repo create shop --private --source . --remote origin
throcken init --gate-only --mode guard
git add -A && git commit -m "Add the gate" && git push -u origin main
```

The gate needs a GitHub remote named `origin`; `gh repo create` makes one. `init` writes `.github/workflows/throcken-gate.yml`, `.throcken/control/config.yaml` and `.throcken/hive/DECISIONS.md`. Pass `--mode guard` so a finding fails the check. In `open` mode the gate only warns, and it would not block the example below. Without `--mode`, `init` asks on a terminal and uses `guard` otherwise.

Then, in the repository's settings, require the check `verify-leases-and-tiers` and require pull requests on `main`. Without both, the gate binds nothing. In an existing repository, the pull request that adds the gate changes the workflow and `.throcken/`, so it fails its own gate; if a rule already requires the check, an admin merges it.

Run `throcken doctor`. It checks that this clone can push claim refs and that a rule requires the check with up-to-date branches. It does not check that pull requests are required, required reviews, code-owner review or which app may post the check.

To gate a second repository, repeat the same steps in it. Each repository has its own claims.

## Write a claim

Before starting a worker, you or a trusted coordinator record the directories and branch it can use.

```
throcken claim T-123 --dirs internal/parser,docs --gate light --owner <your GitHub login> --branch t-123
```

Task ids are padded to three digits, so write `T-123` or `T-001`, not `T-1`. Then the agent works on branch `t-123` and names the task in every commit subject, `T-123: fix the tokenizer`. Before you open the pull request, you can run the same check on your machine:

```
throcken gate verify --base main --head HEAD --branch t-123
```

On GitHub the gate runs as `verify-leases-and-tiers`. Either way:

- a commit that touches `cmd/main.go` fails with `path is outside the claim directories`, because `cmd` is not in the lease;
- a PR from branch `fix-parser` fails with `claim does not name this pull request's branch`, because the claim lists only `t-123`.

When the PR merges, give the claim back: `throcken release T-123` (after a squash or rebase merge, `throcken release T-123 --unmerged`; pass `--owner <your GitHub login>` if you have no `.throcken/control/local.yaml`). The release records who held the task, which is what [Reputation](/docs/nectar/) scores. See [Claims and leases](/docs/claims-and-leases/) for every rule.

## What it does not do

The gate does not schedule or run agents and is not a sandbox. Its limits are written down in [the gate spec](/docs/gate/#10-limits-and-known-bypasses). The two to know on day one:

- **The required check can be forged.** A workflow or a token with the right permissions can post a passing check of the same name. Bind the check to GitHub Actions, give agents credentials limited to Contents and Pull requests, and require a person's approval. None of these is complete alone.
- **It binds only on PRs.** A merge that skips PRs skips the gate, and an admin bypass merges without it.

## Next

- [The gate](/docs/gate/): what each check does, with the code that does it
- [Claims and leases](/docs/claims-and-leases/)
- [Configuration](/docs/config/) and [CLI reference](/docs/cli/)
- [Recipes](/docs/recipes/) for Claude Code agent teams, the Copilot cloud agent and gate-run receipts
