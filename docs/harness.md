<!-- SPDX-License-Identifier: Apache-2.0 -->
# The Harness: rules, hook, launch lint and new-repo checks

**These commands ship in v0.1.11 and later.** An older release binary, such as v0.1.10, answers `unknown subcommand` to `waggle rules`, `waggle hook`, `waggle launch` and `waggle newrepo`. Install the latest release with the script in the [README quick start](https://github.com/throcken-sh/throcken#quick-start), or build from source (Go 1.23 or later):

```text
git clone https://github.com/throcken-sh/throcken.git
cd throcken
go build -o waggle ./cmd/waggle
```

Put the `waggle` binary on your `PATH`. Everything below was run with a binary built the way releases are built, in an empty repository, in the order shown.

## What the Harness is

The Harness is the part of Throcken that decides which model does which job, keeps your subscriptions from running dry or going unused, and keeps work moving when one provider stops. Claims and the merge gate say what an agent may change. The Harness says who works on it and when.

Each capability has one label. **In the package** means you can install it today. **On main** means merged, not in a release yet; build from source to use it. **In our setup** means Level 19 runs it daily in a private repo and it cannot be installed yet. **Planned** means designed and not running.

| Capability | Label |
| --- | --- |
| `waggle dispatch` runs a worker in its own worktree with a claim | In the package |
| `waggle pace` sets serial, steady or max agent pace for each tool | In the package |
| `waggle rules`: a rules registry for your own repo, with a validator | In the package |
| `waggle launch lint`: the launch check | In the package |
| `waggle hook`: blocks a tool call that breaks a rule and logs bypasses | In the package |
| `waggle newrepo check`: test gate, config drift, mobile history and keyboard Done | In the package |
| Our private registry, launch check and hook, wired to the router | In our setup |
| Subscription registry and router that picks a model per job kind | In our setup |
| Pacing against each plan's window, failover and cooldown across providers | In our setup |
| `waggle route` and a subscription registry in the package | Planned |

This page covers the four commands added in v0.1.11. They are the generic part of our own setup: the rules, the launch check, the hook and the new-repo checks. The router, pacing and failover are not in the package and not in this guide. The design note is `docs/rfc-notes/harness-package.md`.

All four commands run locally, read files in your repository, and send nothing over the network.

## Start from an empty repository

`waggle init --gate-only` writes a gate workflow, `.waggle/control/config.yaml` and `.waggle/hive/DECISIONS.md`. It does not write a rules registry or a launch template, so you create those below. Every block in this guide is meant to be pasted in order, in one shell.

```sh
mkdir demo && cd demo && git init -q
waggle init --gate-only
export XDG_STATE_HOME="$PWD/.state"   # keeps the hook log inside the demo
```

## Rules

A rule is one standing instruction with a class that says how it is held:

| Class | Meaning |
| --- | --- |
| a | Enforced by a named check in code. Status is `proposed`, `drafted` or `enforced`. |
| b | A default clause in the launch template. The launch lint requires it. |
| c | Judgment, kept in prose. The registry caps these at 15 unless a layer sets `limits.max_prose`. |
| d | Stale or duplicate. Kept with a reason until it is retired. |

The registry lives at `.waggle/control/rules.json`. A new repo has none, and `waggle rules check` exits 2 until you write one. This is the smallest useful file: one class b rule that the launch template below points back at.

```sh
cat > .waggle/control/rules.json <<'EOF'
{
  "version": 1,
  "rules": [
    {
      "id": "sign-off",
      "class": "b",
      "clause": "sign-off",
      "source": "CONTRIBUTING.md",
      "summary": "Every commit is signed off."
    }
  ]
}
EOF
```

The launch template is the other half of that rule. Write it now so the registry checks out:

```sh
cat > .waggle/control/launch-template.json <<'EOF'
{
  "version": 1,
  "hosts": ["laptop"],
  "clauses": [
    {
      "id": "sign-off",
      "rule": "sign-off",
      "text": "Sign off every commit with git commit -s.",
      "require": "git commit -s"
    }
  ]
}
EOF
```

Now read the registry. `check` prints one `<code> <id>: <message>` line per problem, so a script can match the stable codes, and exits 0 clean, 1 on problems and 2 when it cannot load.

```sh
waggle rules check
waggle rules list
waggle rules summary
waggle rules explain sign-off
```

The full file format and every problem code are in `internal/rules/SPEC.md`.

### A registry that already lives elsewhere

If your project already keeps these files outside `.waggle/control/`, name them in `config.yaml` instead of copying them:

```text
rules:
  path: config/rules.json
  template: config/launch-template.json
```

`rules.path` is the project registry and `rules.template` is the launch template that `rules check` and `launch lint` read. Both are paths inside the repository, and a link in the path is followed before that is checked, so a file or folder that links outside the repository is refused. `rules check`, `hook`, `launch lint` and the scaffolded gate follow links inside the repository. `dispatch` reads the template from the base revision's git objects and refuses a link at the template path even when it stays inside the repository. A file named this way must exist (the hook included, and also when the path is the default location), and `--template` on `launch lint` still overrides `rules.template`.

### Adding a rule

`waggle rules add` validates a rule and shows the diff before it writes. `--dry-run` shows the diff only. `--file` takes one rule as JSON, and `--layer project` (the default) or an extra file's path picks where it is written. Field flags (`--id`, `--class`, `--check`, `--clause` and the rest) build the same rule from the command line; `waggle rules add -h` lists them.

```sh
cat > rule.json <<'EOF'
{
  "id": "small-prs",
  "class": "c",
  "source": "CONTRIBUTING.md",
  "summary": "Keep pull requests small."
}
EOF
waggle rules add --dry-run --file rule.json
waggle rules add --file rule.json
waggle rules check
```

### Layers and a private overlay

A project often has rules it cannot commit: host names, account names, personal habits. Layers keep those out of the repository.

1. The **project file**, `.waggle/control/rules.json`, is committed and shared.
2. **Extra files** are never committed. List them under `rules.extra` in `.waggle/control/config.yaml`, or in the `WAGGLE_RULES_EXTRA` environment variable. The config file takes plain values only, so several paths are one comma-separated string, not a YAML sequence. The variable follows the operating system's path-list separator. A relative path starts at the repository root.

```sh
mkdir .private && echo ".private/" >> .gitignore
cat > .private/rules.json <<'EOF'
{
  "version": 1,
  "checks": {
    "deny-force-push": {
      "impl": "hook:deny-force-push",
      "message": "Never force push. Add a commit on top.",
      "match": { "command": "git", "subcommand": "push", "args_any": ["--force", "-f"] }
    }
  },
  "rules": [
    {
      "id": "no-force-push",
      "class": "a",
      "check": "deny-force-push",
      "status": "enforced",
      "source": "CONTRIBUTING.md",
      "summary": "Never force push."
    }
  ]
}
EOF
cat >> .waggle/control/config.yaml <<'EOF'

rules:
  extra: .private/rules.json
EOF
waggle rules list
```

The list now shows `no-force-push` from the `extra` layer. Extra files merge on top of the project file, in the order listed. A later layer can add a rule or a check and can raise a rule's status from `proposed` to `drafted` to `enforced`. It cannot lower a status, change a class, replace a check that already has an implementation, or delete anything. Each limit takes the strictest value any layer declares. The merged result is validated as one registry, so a private rule can point at a clause or check from the project file.

The format reserves a built-in layer under the project file. The CLI ships no built-in pack yet, so today you have the project file and your extra files.

Keep generic mechanism in the project file and anything about your own hosts, accounts or people in an extra file. The loader cannot tell the difference. Review keeps the line.

### Preset files

A preset is a rules file you share. To start from one, copy it to `.waggle/control/rules.json` for a shared baseline, or list it under `rules.extra` to layer it without committing it. Run `waggle rules check` afterward: it reports any problem in the merged registry.

### In the scaffolded gate

The gate workflow that `waggle init --gate-only` writes runs `waggle rules check --if-configured` on a pull request. A project with no registry (no `.waggle/control/rules.json` and no `rules.path` or `rules.template` in the config) is skipped and the step says so. A project that names a registry is checked, and when the file it names is missing the gate fails and prints which file. The step passes `--base` with the pull request's base commit, so `rules.path` and `rules.template` come from the base branch, not from the change: if the base names a registry or has `.waggle/control/rules.json`, that file is checked whatever the change does to the config, and a change that moves or removes the setting is judged by the base's (the output says `Judged by the base`). A change to `rules.path`, `rules.template` or `rules.extra` also fails the step with a `G01` finding, because once merged the new value would become the base and weaken the next change. It passes only when the first approver listed in `gate.approvers` signed the head commit, the same approval a Tier 3 path needs, and then the new files are checked as well. The step passes `--head` for that. `.waggle/control/config.yaml` is already a Tier 3 path, so the tier check stops the same change without the signature; the rules step makes the registry itself fail with it. A change that adds the first registry to a project whose base has none is checked by its own settings. A `waggle` build without `--base` uses the checkout's settings, one without `--if-configured` falls back to checking `.waggle/control/rules.json` when it exists, and one with no `rules` command skips the check entirely. `waggle dispatch` reads the launch template that `rules.template` names, from the base revision, and stops when a template named there is missing. The claim, lease and merge checks themselves do not change. The scaffolded gate has no new-repo step. Run `waggle newrepo check` yourself, or from your own workflow.

## The hook

The hook reads a coding agent's tool call before it runs. If the shell command breaks a rule, it answers with a deny that names the rule. Otherwise it prints nothing and the call goes ahead.

The parser reads a command the way a shell does. Quoted text, such as a commit message or a pull request body, is never read as a command. Command substitutions are read too, a leading `env` and `NAME=value` assignments are skipped, and `;`, `&`, `|` and newlines separate commands.

Two denies always run, with no registry at all: starting a worker with `orca orchestration worker-start` or `start-worker` directly, and `gh pr update-branch` (or `gh api` on an `update-branch` route), which makes an unsigned merge commit on a DCO branch. Every other deny comes from your registry. A rule becomes a deny when it is class a, its status is `enforced`, and its check has an `impl` of `hook:<name>`. `apply-wrong-role` and `wrong-account-merge` need a parameter on the check (`apply_assign` and `merge_wrapper`). Any other name is a pattern you write as data, as the `deny-force-push` check above does. The force-push command is allowed until that rule is in a registry, and now it is:

```sh
echo '{"tool_name":"Bash","tool_input":{"command":"git push --force origin main"}}' | waggle hook pretooluse
echo '{"tool_name":"Bash","tool_input":{"command":"git commit -m \"never git push --force\""}}' | waggle hook pretooluse
echo "exit $?"
```

The first call prints a deny that names `[no-force-push]`. The second, a quoted mention of the same words, prints nothing. A hook that cannot read its input or its rules denies the call instead of allowing it, and input above 1 MiB is denied.

### Register and audit it

```sh
waggle hook install
waggle hook audit
```

`hook install` prints the settings snippet and the file it goes in, `<repo>/.claude/settings.json` unless you pass `--settings <file>`. Pass `--write` to merge it. The merge keeps every other setting in the file.

Each block, and each run in `bypassPermissions` mode, appends one line to a local log: `bypass.jsonl` under `$XDG_STATE_HOME/waggle`, or `~/.local/state/waggle` when that variable is unset. Set `hook.log` in `config.yaml` to move it. A bypass mode is recorded for audit and never skips a deny rule. `hook audit` filters by `--action`, `--rule`, `--since`, `--until` and `--limit`, and prints JSON with `--json`. The log stays on your machine and telemetry never reads it.

## Launch lint

A launch brief is the text you hand a worker. The lint checks it against `.waggle/control/launch-template.json`. A brief starts with a header line, then the task, then the standing rules the template requires:

```sh
cat > brief.md <<'EOF'
Item 1. Repo acme/site. Worktree current. Host laptop. Kind build.

Add a contact page to the site. Check that the page tests pass.

Standing rules:
- Sign off every commit with git commit -s.
EOF
waggle launch lint --kind build --brief brief.md
echo "exit $?"
```

A clean brief prints nothing and exits 0. Drop the clause and the lint refuses it. Exit 1 means a finding, and 2 means the lint could not run, for example because the template or brief is missing:

```sh
printf 'Item 1. Repo acme/site. Worktree current. Host laptop. Kind build.\n\nAdd a contact page to the site. Check that the page tests pass.\n\nStanding rules:\n' > bad.md
waggle launch lint --kind build --brief bad.md || echo "exit $?"
```

The second command prints `clause-missing: sign-off (rule sign-off)`. The worktree is a selector (`new-child`, `new-top-level`, `current` or `active`) or an absolute path. The lint also reports a task that is too short, AI attribution wording, an em or en dash, an unknown host, a blocked repository, a missing item number and a named path that does not exist. A brief with no acceptance check gets a warning, and warnings do not fail the command. The format and every finding are in `internal/launch/SPEC.md`.

The lint skips blank lines and one tag line such as `NAME id=0123abcd` above the header, since some assemblers write one. Any other text above the header means the header is not found.

The lint reads the last `Standing rules:` marker, so a task cannot forge the clause section.

`waggle dispatch` runs the same lint before it claims a ticket, but only when `.waggle/control/launch-template.json` exists on the base revision. A repository with no template still dispatches ordinary Markdown briefs.

## New-repo checks

`waggle newrepo check [--release] [--json] [PATH]` runs a set of checks over a repository and exits 1 on a finding.

| Check | What a pass means |
| --- | --- |
| `gate` | A gate entry exists and sits in the needs chain of every deploy job. |
| `config-drift` | A repo with an auth dependency has a script that compares production and staging config. |
| `mobile-history` | A repo with a web UI or a native shell has a history test for it. |
| `keyboard-done` | An app with a text input shows a Done or action key and has a test that presses it. |

A check that does not apply reports `NA`. A platform the repo does not have is skipped, not failed. The checks are on by default. A `newrepo:` section in `config.yaml` maps a repo that does not follow the scaffold layout. Add one to the demo and run the checks:

```sh
cat >> .waggle/control/config.yaml <<'EOF'

newrepo:
  enforce: true
  gate:
    enabled: true
  drift:
    enabled: true
    scripts: scripts/check-drift.sh
  history:
    enabled: true
    web_specs: e2e/history.spec.ts
    ios:
      driver: scripts/gate/native-history.sh
      trace: docs/gate/native-history-ios.json
  keyboard_done:
    enabled: true
    platforms: web, ios
EOF
waggle newrepo check || echo "exit $?"
```

The demo has no gate entry (a `scripts/gate/run.*` file or an npm `gate` script) for the check to find, so `gate` prints `FAIL` and the command exits 1. The other three print `NA` because the demo has no auth dependency, no web UI and no text input. With `enforce: false` the command prints findings as advice and exits 0.

Add a gate entry and run it again:

```sh
mkdir -p scripts/gate && printf '#!/bin/sh\nexit 0\n' > scripts/gate/run.sh
waggle newrepo check || echo "exit $?"
```

`gate` now prints `UNKNOWN`: it found the entry, and the demo has no deploy job for the gate to protect, so there is nothing to confirm. The command exits 0. Run it with `--release` and an `UNKNOWN` fails too.

### Desktop apps and source folders

A desktop app has no mobile history and no on-screen keyboard, so `mobile-history` and `keyboard-done` report `NA` for it. The checks decide it from the repo: a dependency on `electron`, `electron-builder`, `electron-vite`, `@tauri-apps/api` or `@tauri-apps/cli`, or a `src-tauri` directory, with no `ios/` or `android/` shell. Set `newrepo.desktop: true` to say it is one, or `false` to run the checks anyway.

Both checks read every folder by default, including `node_modules`, `build` and `out`, so a mockup page with a text input under `design/` is reported. A check that quietly skipped a real page would be worse than a false alarm, so no folder is left out unless you say so. Name the dependency and build folders you do not want read (for example `node_modules, build, out`). `newrepo.exclude` names folders, as paths from the repo root, that the two checks do not read as source, as a comma-separated string:

```text
newrepo:
  desktop: true
  exclude: design, docs
```

### `keyboard_done`

- `enabled` turns the check on or off. It is on by default.
- `platforms` lists `web`, `ios` or `android`. An empty list means every platform that has a text input. A platform you leave out is skipped.
- **A PASS is static.** It means the code gives the keyboard a Done or action key and a test of that key exists. It does not mean anyone ran the app and watched the key work.
- `--release` does not change this check. It tightens the checks that read release evidence.
- A file named like `.tsx`, with no name before the suffix, is a dotfile and is no longer read as a source. The same fix applies to `mobile-history`.
