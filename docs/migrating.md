<!-- SPDX-License-Identifier: Apache-2.0 -->
# Moving a repository from Waggle to Throcken

The project was renamed from Waggle to Throcken. The command, the control folder, the refs and the trailer names changed with it. This page says what changed and how to move a repository that was set up under the old names.

A repository that pins an old build keeps working as it is. Its gate workflow runs the pinned build, which reads the old names. Move it when you move its pin.

## What changed

| Before | Now |
| --- | --- |
| `waggle` command, `cmd/waggle` | `throcken`, `cmd/throcken` |
| `github.com/waggle-sh/waggle` | `github.com/throcken-sh/throcken` |
| `.waggle/` | `.throcken/` |
| `.waggle/control/WAGGLE.md` | `.throcken/control/THROCKEN.md` |
| `waggle.yml` (claims only) | `throcken.yml` |
| `.github/workflows/waggle-gate.yml` | `.github/workflows/throcken-gate.yml` |
| `refs/waggle/*` | `refs/throcken/*` |
| `Waggle-Ticket`, `Waggle-Risk-Tier`, `Waggle-Verdict` | `Throcken-Ticket`, `Throcken-Risk-Tier`, `Throcken-Verdict` |
| `waggle-approve <head>` | `throcken-approve <head>` |
| `WAGGLE_*` environment variables | `THROCKEN_*` |

The required check keeps its name, `verify-leases-and-tiers`, so no branch rule changes.

## What still reads the old names

- **History.** Commits already on the default branch keep their meaning: scoring, release records and quorum still read a `Waggle-Ticket` trailer there.
- **`throcken migrate`** reads the old folder, the old gate workflow, `waggle.yml` and `refs/waggle/*` in order to move them.
- **The old folder stays protected.** A path under `.waggle/` is still a Tier 3 path (the exact-case `.waggle/hive/` is its one Tier 2 part), so nothing slips in under the old name.

Nothing else does. The gate no longer reads these on a pull request:

- **The old folder at the base.** A base that still holds `.waggle/` stops the gate with exit 3 and a message that names `throcken migrate`. The config, the signer file and the decisions log are read from `.throcken/` only.
- **The old trailers.** A `Waggle-Ticket` trailer on a pull request's commit binds no task, and the `Waggle-` trailers in a pull request description are not read.
- **The old approve line.** `waggle-approve <head>` approves nothing. Write `throcken-approve <head>`.

v0.2.0 is the last release whose gate reads the old names on a pull request; every release after it does not. The `throcken` command does not read `.waggle/`, `waggle.yml`, `refs/waggle/*` or `WAGGLE_*` variables. In a repository that still has the old folder it stops with one message that names this page's command. There is no `waggle` command in new builds; an old build keeps working in a repository that has not moved.

## Move a repository

Use `throcken` v0.2.0 for the move. Its gate reads the old folder at the base, so it can check the pull request that moves it. A later build cannot: its gate stops on a base that still holds `.waggle/`. Move with v0.2.0 first, then upgrade to the current release in a second pull request.

1. On a new branch, with a clean work tree, move the folder:

   ```
   throcken migrate
   ```

   It renames `.waggle/` to `.throcken/` with `git mv`, renames `WAGGLE.md`, the gate workflow and `waggle.yml`, and rewrites the lines that name them in the config, `CLAUDE.md`, `AGENTS.md`, `.gitignore` and `CODEOWNERS`. It changes no other text. The change is staged, not committed. `--dry-run` prints the plan and changes nothing. A second run finds nothing to do. With both `.waggle/` and `.throcken/` present it stops and changes nothing.

2. Commit the move, then re-render the managed files and move the pin to this build, and commit that too:

   ```
   git commit -s -m "T-<id>: Move to the Throcken names"
   throcken upgrade --apply
   git add -A && git commit -s -m "T-<id>: Re-render the managed files"
   ```

   `throcken upgrade` needs a clean work tree, so the move is committed first. Both commits go in one pull request: the old gate workflow would keep running the old build, which looks for the config under `.waggle/` and finds none once the move has merged.

3. Open the pull request. It changes `.github/workflows/` and the control folder, so it needs the project owner's signature on its head commit, and the files under the hive folder need the project owner's approve line at that head (the gate guide, sections 5 and 6). The v0.2.0 gate reads the base, which still has `.waggle/`, and passes the move when the decisions log arrives byte for byte or with appended entries.

4. After the merge, copy the refs once:

   ```
   throcken migrate --refs
   ```

   It copies every `refs/waggle/*` ref on the remote (claims, release records, audit and round refs) to the same name under `refs/throcken/*` and checks each copy against a fresh listing. A claim keeps its holder, lease, branch list and expiry, because the copy is the same commit. A name that already holds another commit under `refs/throcken/` is reported as a conflict and left alone, and the command exits 1. The old refs stay. Run it again with `--prune` when nothing reads them any more; it deletes only refs whose copy it checked. `--dry-run` prints the plan.

   Do this before the next pull request is checked: the new gate reads claims only from `refs/throcken/claims/*`.

5. Update what sets `WAGGLE_*` variables (CI variables, shell profiles, service files) to the `THROCKEN_*` names, and replace `waggle` with `throcken` in your own scripts and agent instructions.

## Other checkouts of a moved repository

Git moves the tracked files when a checkout pulls the move. The untracked ones stay behind under `.waggle/`: `control/local.yaml`, `control/handoffs/`, `control/usage.jsonl` and the worktrees. Until they move, `throcken` stops in that checkout and says so. Run this once in each checkout and each worktree:

```
throcken migrate
```

With both folders present and no tracked file left under `.waggle/`, it moves each untracked file to the same place under `.throcken/`, moves each worktree with `git worktree move`, and removes `.waggle/` when it is empty. A file that already exists under `.throcken/` is kept where it is and listed, and the command exits 1 so you can settle it by hand. It never touches a tracked file.

## Open pull requests

A pull request opened before the move keeps its claim, which is found after step 4. While the gate is pinned to v0.2.0 its `Waggle-Ticket` trailers still bind and an approve line can use either name. After the pin moves past v0.2.0, the gate reads every commit of the branch on its own, so a new commit with a `Throcken-Ticket` trailer does not make up for an earlier commit that carries only `Waggle-Ticket`: the range still fails. Rewrite those commits instead and push the branch again. To change the trailer on each commit in place, run `git rebase --exec "git log -1 --format=%B | sed 's/^Waggle-Ticket:/Throcken-Ticket:/' | git commit --amend -q -F -" <base>` with the pull request's base branch as `<base>`. To keep one commit, run `git reset --soft <base>` and commit again with a `Throcken-Ticket` trailer. Both ways pass the gate (`TestGateLegacyCommitsRewritten`). Then use the `Throcken-` trailers in the description and post `throcken-approve <head>`. An approve line posted before the move no longer counts in any case, because the base changed after it; post a new one.
