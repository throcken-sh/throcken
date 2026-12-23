<!-- SPDX-License-Identifier: Apache-2.0 -->
# Launch template and lint, version 1

Spec for row T-186 of the Throcken Harness package (`docs/rfc-notes/harness-package.md` section 6). It fixes the launch template shape that `internal/rules` already reads for class b (`id` and `rule`) and the findings `throcken launch lint` reports.

The format is the one l19-hq `ops/launch-template.json` uses, validated by the lint in `bin/launch.py` at the same revision as the rules registry. A version 1 l19-hq file loads unchanged. Policy text, hosts, blocked repo names and account names stay in the project file. This package ships the loader and the lint, not a filled-in operator template.

## 1. File

One JSON object. Default path `.throcken/control/launch-template.json`.

| Key | Type | Required | Meaning |
|---|---|---|---|
| `_doc` | string | no | Free text for readers. |
| `version` | integer | no | When present, must be `1`. |
| `blocked_repos` | array of strings | no | Repo names that refuse a launch. Matched against the last path segment, case insensitive. |
| `blocked_message` | string | no | Finding text for a blocked repo. `{repo}` is replaced with the repo argument. The default is generic. A project file may supply its own wording. |
| `hosts` | array of strings | yes | Host names the lint accepts. |
| `account_kinds` | array of strings | no | Kind names a clause can pull in with `kinds_from`. |
| `clauses` | array | yes | Default clauses, in emit order. |

Unknown keys are kept and ignored.

### 1.1 Clause

| Key | Type | Required | Meaning |
|---|---|---|---|
| `id` | string | yes | Clause id. Findings name this id. |
| `rule` | string | yes | Class b rule id in the registry. |
| `text` | string | yes | Clause body. `{item}` is replaced with the item number. |
| `require` | string | yes | Regular expression that must match the emitted clause line. |
| `kinds` | array of strings | no | Clause applies only to these kinds. |
| `kinds_from` | string | no | Name of a top-level string array used as `kinds`. |
| `repos` | array of strings | no | Clause applies when the repo name contains one of these substrings. |
| `review` | boolean | no | When true, the clause applies only to review kinds. |

The registry and the template validate each other: every class b rule names a clause, and every clause names a class b rule. That check stays in `throcken rules check`.

## 2. Brief shape

The assembler writes:

```
Item N. Repo owner/name. Worktree W. Host H. Kind K.

task text

Standing rules:
- clause text
```

The last `Standing rules:` marker wins, so a task cannot forge the clause section. Each required clause must appear after that marker as `- ` plus the formatted text, and the clause `require` pattern must match that line. Wording in the task cannot stand in for a dropped clause.

## 3. Lint findings

`throcken launch lint` prints one finding per line and exits 1 when any error exists. Warnings do not fail the command. Exit 2 means the command could not run (usage, missing brief, missing or unreadable template).

Errors, with the same text the Python lint uses:

| Finding | Condition |
|---|---|
| `task-text: task text is too short to brief a worker` | stripped task shorter than 12 Unicode code points |
| `no-ai-attribution: the task text contains AI attribution wording` | task matches attribution wording |
| `plain-voice: the task text contains an em or en dash` | task contains U+2014 or U+2013 |
| `clause-missing: ID (rule RULE)` | required clause line absent or `require` does not match |
| `host: H is not one of ...` | host not in `hosts` |
| `explicit-worktree-and-item: unknown worktree W` | worktree is not a known selector, prefix, or absolute path |
| `explicit-worktree-and-item: W must be an absolute path` | `path:` value is not absolute |
| `explicit-worktree-and-item: item must be a positive number` | item missing or less than 1 |
| `blocked-repos: ...` naming the repo | repo name is in `blocked_repos`. The text is `blocked_message` when the template sets it, otherwise a generic default. |
| `brief-paths-exist: worktree P does not exist on H` | explicit worktree directory is absent |
| `brief-paths-exist: P does not exist on H` | named path is absent |

Warnings:

| Finding | Condition |
|---|---|
| `portable-jobs: the task text names no acceptance check` | task has no check, verify, test, accept, acceptance, passes, green or confirm |
| `paths not checked: H is not this host` | `--host` differs from `--local`; path checks are skipped |
| `relative paths not checked, the worktree does not exist yet: ...` | selector worktree and repo is not the fallback repo |

## 4. Path checks

Path checks run only when `--host` equals `--local`. Absolute and `~` paths must exist. A project-relative path whose first segment is one of `ops`, `bin`, `docs`, `scripts`, `src`, `app`, `lib`, `test`, `tests`, `packages`, `components`, `pages`, `public`, `supabase`, `infra`, `prisma`, `.github` must exist under a base directory.

Clause lines are checked against the template root (the repository that holds the template). Task text is checked against an explicit worktree when that directory exists. For a selector worktree, task paths fall back to the template root only when the repo name equals the fallback repo name (default: the base name of the template root). Otherwise relative task paths are a warning.

`--creates PATH` exempts a path the worker will create. URLs and prose slashes are not paths.

## 5. Review kinds

A kind is a review when it is `review`, starts with `review-`, or routes to one of those names. `pr-review` routes to `review`. `security-review` routes to `review-high-stakes`. Review clauses are omitted for other kinds.

## 6. What this row does not do

- Routing, worker start, and the launch log stay in l19-hq until later rows.
- `throcken dispatch` calling the lint is T-187.
- Scaffolding the template into a new hive is a later row. T-181 holds `internal/scaffold`.
- User-facing command listing and the Harness guide are T-196.
