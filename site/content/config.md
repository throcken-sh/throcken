<!-- SPDX-License-Identifier: Apache-2.0 -->
# Configuration

Throcken reads one file, `.throcken/control/config.yaml`. `throcken init --gate-only` seeds a small one; a full `throcken init` seeds a larger one. The file is capped at 64 KiB and uses a small YAML subset: mappings and scalars.

A key the running build does not know inside a section it reads (such as `forge`, `leases` or `gate`) fails the parse, and the gate exits 3, so a config written for a newer build fails closed on an older one. A top-level section the build does not know is ignored. The gate reads `gate.protected_paths` and `gate.approvers` from the **PR's base commit**, never from the head, so a PR cannot widen its own permissions.

## Gate-only install

```yaml
version: 1

throcken:
  pin: <commit-sha>

forge:
  provider: github
  remote: origin

gate:
  protected_paths: ""
  approvers: ""
```

## Keys

### `version`

Required. Must be `1`.

### `throcken`

`throcken.pin` is the Throcken build the repo runs: a release tag or a 40-hex commit. Change it only through `throcken upgrade`.

### `forge`

| Key | Values | Default | Meaning |
| :--- | :--- | :--- | :--- |
| `provider` | `github`, `none` | `github` | The forge adapter. The gate and `throcken init` support `github`; `none` is accepted for a repo with no forge. |
| `remote` | a git remote name | empty (local only) | Where claims are pushed and the gate fetches them from. Must match `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`. |
| `comb_mode` | `direct`, `relay` | `direct` | Claim ref mode. `relay` is accepted but not implemented in v0.1. |
| `merge_strategy` | `up_to_date`, `native_queue` | `up_to_date` | `native_queue` only makes `throcken doctor` skip the up-to-date check and print an informational finding. It does not make the gate run in a merge queue. |

### `leases`

| Key | Range | Default | Meaning |
| :--- | :--- | :--- | :--- |
| `default_ttl_minutes` | 1 to 10080 (7 days) | 120 | Claim lifetime when `--ttl` is not given. |
| `max_directories_per_claim` | 1 to 64 | 5 | Most directories one claim may lease. |

### `gate`

| Key | Format | Meaning |
| :--- | :--- | :--- |
| `protected_paths` | comma separated repo-relative paths, up to 64 | Paths whose change fails the check unless a listed approver's approval and a re-run pass it, the project owner's signature on the head commit passes it, or an admin bypasses. No wildcards, no absolute paths, no `..`. Raise-only: it adds to the hardcoded control paths and never removes one. |
| `approvers` | comma separated GitHub logins without `@`, up to 32 | Who may approve a change to a protected path. The first entry is the project owner, the only approver who can pass a change under `.throcken/hive/`. Compared with ASCII case folding. |

The gate spec has the full rules: [protected paths](/docs/gate/#5-risk-tiers-and-protected-paths) and [approvers](/docs/gate/#6-approvers).

### `quorum`

Optional: add the block only to change the defaults for [priority rounds](/docs/quorum/). Zero, negative or unknown keys fail the load and name the line.

| Key | Default | Meaning |
| :--- | :--- | :--- |
| `credits` | 100 | Credits each voter gets per round. Casting `v` votes on one item costs `v` squared. |
| `round_days` | 14 | Days a round stays open unless `throcken quorum open --closes` says otherwise. |

### `rules` and `hook`

Optional. They belong to the Harness commands and are read by `throcken rules`, `launch`, `hook` and `dispatch`. The [guide](/docs/using-the-harness/) shows each in use.

| Key | Format | Meaning |
| :--- | :--- | :--- |
| `rules.path` | a path inside the repository | Where the project rules file lives. Default `.throcken/control/rules.json`. |
| `rules.template` | a path inside the repository | Where the launch template lives. Default `.throcken/control/launch-template.json`. A template named here must exist, or `throcken dispatch` stops. |
| `rules.extra` | one comma-separated string of paths | Extra rules files, never committed, merged on top of the project file in the order listed: your private overlay. A relative path starts at the repository root. `THROCKEN_RULES_EXTRA` gives the same list and uses the operating system's path-list separator. A sequence is not accepted. |
| `hook.log` | a file path | Where `throcken hook` keeps its audit log. Default `bypass.jsonl` under `$XDG_STATE_HOME/throcken`, or `~/.local/state/throcken`. |

A path in `rules.path` and `rules.template` may not be absolute and may not leave the repository. The scaffolded gate runs `throcken rules check --if-configured --base <base> --head <head>`. When the base commit has a registry (`.throcken/control/rules.json`) or sets `rules.path` or `rules.template`, the check uses the base's `rules.path` and `rules.template`, and reports a `G01` finding for a change to `rules.path`, `rules.template` or `rules.extra` unless the first approver in `gate.approvers` signed the head commit. It compares the `rules.extra` lists but still loads the extra files the checkout lists. When the base has none of those, the first registry is checked by its own settings and needs no signature.

### `newrepo`

Optional: it tells `throcken newrepo check` about a repository that does not follow the scaffold layout. With no section, every check is on and `enforce` is `true`. An unknown key fails the load and names the line.

| Key | Format | Meaning |
| :--- | :--- | :--- |
| `enforce` | `true` or `false` | With `false`, findings print as advice and the command exits 0. |
| `desktop` | `true` or `false` | `true` marks a desktop app, so `mobile-history` and `keyboard-done` report `NA`. `false` runs them anyway. Left out, the check decides from the repository. |
| `exclude` | comma-separated folders, from the repository root | Folders that the history and keyboard checks do not read as source. Nothing is left out unless you list it. |
| `gate` | mapping | `enabled`, `entry`, `jobs`, `deploy_jobs`, `exempt`, `deploys`, `no_deploy_reason`, `merge_gate` (as `workflow.yml:job`) and `release_evidence` (only `external`). |
| `drift` | mapping | `enabled` and `scripts`, the repository paths of the scripts that compare production and staging config. |
| `history` | mapping | `enabled`, `web_specs` (history spec paths), and `ios` and `android`, each with a `driver` script and a `trace` file. A platform the repository does not have is skipped. |
| `keyboard_done` | mapping | `enabled` (default `true`) and `platforms`, see below. |

`newrepo.keyboard_done.platforms` is one comma-separated string of `web`, `ios` or `android`, for example `platforms: web, ios`. Leave the key out, or write `platforms: ""`, for every platform that has a text input. A platform you leave out is skipped. `platforms: []` and a bare `platforms:` fail the load and the command exits 2.

A `keyboard-done` PASS is static. For each selected platform that has a text input, the check found a pattern for a Done or action key somewhere in the source and a pattern for pressing that key somewhere in the tests. It does not tie the key or the test to that input, and it does not mean anyone ran the app and watched the key work. A bare `<input>`, an `enterkeyhint="done"` on an unrelated button in another file and a `press("Enter")` in a menu test together pass. `throcken newrepo check --release` does not change this check. A file named like `.tsx`, with nothing before the suffix, is a dotfile and is not read as a source. The same holds for `mobile-history`. The [guide](/docs/using-the-harness/#new-repo-checks) has a worked example.

## Key files beside the config

Both files use the `ssh-keygen` allowed_signers format and are read from `main` or the PR base, never from a PR's head.

- `.throcken/control/allowed_signers` holds the project owner's SSH public key under the project owner's login. With it on the base branch, the project owner's signature on a PR head commit passes Tier 3 paths ([signed approval](/docs/gate/#signed-project-owner-approval)).
- `.throcken/control/keepers` is the Quorum registry: one line per voter key, limited to the `throcken-quorum-ballot`, `throcken-quorum-round` and `throcken-quorum-veto` namespaces ([keys and the registry](/docs/quorum/#keys-and-the-registry)).

## Full install keys

A full `throcken init` (not `--gate-only`) also writes sections the project workflow uses: `hive` (profile and delivery mode), `daemon`, `runtimes`, `context`, `pace` and `cell`. The gate does not consume them. The build parses them for well-formedness and otherwise ignores them, so they are not part of the gate's contract.

## Local preferences

`.throcken/control/local.yaml` is gitignored and holds one person's preferences, such as `keeper_id` (the default claim owner) and the runtime. It is never read by the gate.
