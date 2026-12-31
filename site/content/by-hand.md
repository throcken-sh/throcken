<!-- SPDX-License-Identifier: Apache-2.0 -->
# Run the gate by hand

This page types every command, with no agent. Use it to see exactly what the gate does, to script it, or to debug a setup. For daily use, read [Working with your agent](/docs/working-with-your-agent/) instead.

Install `throcken` first, as the [quick start](/docs/quick-start/#install) shows. The example needs the GitHub CLI, `gh`, signed in.

## Add the gate, from an empty folder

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

## Write a claim

Before starting a worker, you or a trusted coordinator record the directories and branch it can use.

```
throcken claim T-123 --dirs internal/parser,docs --gate light --owner <your GitHub login> --branch t-123
```

Task ids are padded to three digits, so write `T-123` or `T-001`, not `T-1`. The work then happens on branch `t-123`, and every commit subject names the task, `T-123: fix the tokenizer`.

## Check before the pull request

You can run the same check on your machine:

```
throcken gate verify --base main --head HEAD --branch t-123
```

On GitHub the gate runs as `verify-leases-and-tiers`. Either way:

- a commit that touches `cmd/main.go` fails with `path is outside the claim directories`, because `cmd` is not in the lease;
- a PR from branch `fix-parser` fails with `claim does not name this pull request's branch`, because the claim lists only `t-123`.

A local run skips the approver and trailer checks. It does not replace the required check.

## Give the claim back

When the PR merges, give the claim back: `throcken release T-123` (after a squash or rebase merge, `throcken release T-123 --unmerged`; pass `--owner <your GitHub login>` if you have no `.throcken/control/local.yaml`). The release records who held the task, which is what [Reputation](/docs/nectar/) scores. See [Claims and leases](/docs/claims-and-leases/) for every rule.

## A runnable pass and fail, no GitHub needed

The repository has a script that makes a throwaway repository, writes a claim and runs the gate on one passing and one failing change: [the gate walkthrough](https://github.com/throcken-sh/throcken/tree/main/examples/gate-walkthrough).

## Next

- [CLI reference](/docs/cli/): every flag of the commands above.
- [Troubleshooting](/docs/troubleshooting/): every failure line with its fix.
- [The gate](/docs/gate/): what each check does, with the code that does it.
