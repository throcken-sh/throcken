<!-- SPDX-License-Identifier: Apache-2.0 -->
# Quick start

Set up Throcken as a required GitHub check. The current release still names its executable `waggle`. Keep that name in the commands below.

## What you get

On a repo where the check is required and PRs are required, the gate fails a PR whose commits change paths outside the claim of the task each commit names, or whose task's claim does not name the PR's branch. Each task gets a [claim](/docs/claims-and-leases/): the directories it may change and the branches its PR may come from. The gate reads the claims from git and compares them with the PR's commits.

## Before you start

- A GitHub repo you administer. v0.1 supports GitHub only (`waggle init` refuses any other forge).
- For a release install on macOS or Linux, use the [installer](/install.sh). Windows users can download the ZIP from [GitHub releases](https://github.com/throcken-sh/throcken/releases).
- For a source build, use Go and a clean clone of a **pushed** commit of Throcken. The Action ref written by `init` must exist on GitHub.

## Install

On macOS or Linux, save the [installer](/install.sh) as `install.sh` and inspect it before running it.

```sh
less install.sh
sh install.sh
```

The installer checks the release archive against `SHA256SUMS` before installing the CLI. Continue at step 2 if you installed a release.

1. Build `waggle` from a clean clone of a pushed commit, checked out at `<commit-sha>`: `go build -o <path outside the clone>/waggle ./cmd/waggle`. Build outside the clone: an untracked binary inside it makes the next build stamp a modified tree, and `init --gate-only` then refuses. Tagged releases carry `waggle_<version>_<os>_<arch>` archives and a `SHA256SUMS` file; check a download against its `SHA256SUMS` line.
2. In your repo, run `waggle init --gate-only`. It writes `.github/workflows/waggle-gate.yml`, `.waggle/control/config.yaml` and `.waggle/hive/DECISIONS.md`.
3. Commit those files. The install PR changes the workflow and `.waggle/`, so it fails its own gate. If a rule already requires the check, it needs an admin merge.
4. Require the check `verify-leases-and-tiers`, and PRs, on your default branch. Without both, the gate binds nothing.
5. Run `waggle doctor`. It checks that this clone can push claim refs and that a rule requires the check with up-to-date branches. It does not check that PRs are required, required reviews, code-owner review, or which app may post the check.

The full workflow is in the [gate spec](/docs/gate/#13-the-calling-workflow). A pin is written `<commit-sha>`; for a release tag, read the commit with `git rev-parse vX.Y.Z^{commit}`.

## Write a claim

Before starting a worker, you or a trusted coordinator record the directories and branch it can use.

```
waggle claim T-123 --dirs internal/parser,docs --gate light --owner <your GitHub login> --branch t-123
```

Then the agent works on branch `t-123` and names the task in every commit subject, `T-123: fix the tokenizer`. Open the PR. The gate runs `verify-leases-and-tiers`:

- a commit that touches `cmd/main.go` fails with `path is outside the claim directories`, because `cmd` is not in the lease;
- a PR from branch `fix-parser` fails with `claim does not name this pull request's branch`, because the claim lists only `t-123`.

When the PR merges, give the claim back: `waggle release T-123` (after a squash or rebase merge, `waggle release T-123 --unmerged`). The release records who held the task, which is what [Reputation](/docs/nectar/) scores. See [Claims and leases](/docs/claims-and-leases/) for every rule.

## What it does not do

The gate does not schedule or run agents and is not a sandbox. Its limits are written down in [the gate spec](/docs/gate/#10-limits-and-known-bypasses). The two to know on day one:

- **The required check can be forged.** A workflow or a token with the right permissions can post a passing check of the same name. Bind the check to GitHub Actions, give agents credentials limited to Contents and Pull requests, and require a person's approval. None of these is complete alone.
- **It binds only on PRs.** A merge that skips PRs skips the gate, and an admin bypass merges without it.

## Next

- [The gate](/docs/gate/): what each check does, with the code that does it
- [Claims and leases](/docs/claims-and-leases/)
- [Configuration](/docs/config/) and [CLI reference](/docs/cli/)
- [Recipes](/docs/recipes/) for Claude Code agent teams, the Copilot cloud agent and gate-run receipts
