<!-- SPDX-License-Identifier: Apache-2.0 -->
# Rules registry file format, version 1

Spec for row T-178 of the Throcken Harness package (`docs/rfc-notes/harness-package.md`). It fixes the file format that `internal/rules` (T-179) loads and `throcken rules check` (T-180) validates. It ports no code.

The format is the one the l19-hq registry (`ops/rules.json`, validated by `bin/rules.py check`) uses at l19-hq PR 294, merge `87cc1011`, plus four additions named in section 3. A version 1 l19-hq file loads unchanged.

Machine-readable shape: `internal/rules/rules.schema.json`. Fixtures and their expected results: `internal/rules/testdata/index.json`.

## 1. File

One JSON object. Default path `.throcken/control/rules.json`.

| Key | Type | Required | Meaning |
|---|---|---|---|
| `$schema` | string | no | URL of the schema, for editors. Ignored by the loader. The schema `$id` is `https://raw.githubusercontent.com/throcken-sh/throcken/main/internal/rules/rules.schema.json`, which does not depend on the site domain. |
| `_doc` | string | no | Free text for readers. |
| `version` | integer | yes | Must be `1`. Anything else is problem V00. |
| `limits` | object | no | `max_prose`: cap on class c rules, default 15. |
| `sources` | array | no | Where rules were mapped from. |
| `checks` | object | no | Named checks, keyed by check name. |
| `rules` | array | yes | The rules. |

Unknown keys, at the top level and inside any object, are kept and ignored, and survive a load and save round trip. This is what lets l19-hq's `moved` and `_doc` fields travel through the package untouched.

### 1.1 `sources` entries

`path` (string, required) and `status` (`mapped` or `unread`, required). `note` is optional. An `unread` source is a place rules still need to be mapped from; `throcken rules summary` lists it and `rules check` does not fail on it.

### 1.2 `checks` entries

The key is the check name. The value has `impl` (required, string or null) and optional `note`.

`impl` is one of:

- `builtin:<name>`: a check compiled into the CLI.
- `hook:<name>`: a deny pattern the hook evaluates (design note section 4).
- `exec:<path>`: a project script, path relative to the repo root. Exit 0 passes, exit 1 means the rule is broken.
- A bare path with no scheme: read as `exec:<path>`. This keeps l19-hq files working. New files should write the scheme.
- `null`: no implementation yet. Only valid for a rule whose status is `proposed`.

Any other `scheme:` prefix is problem V16.

### 1.3 `rules` entries

Common keys: `id` (required), `class` (required), `source` (required), and one of `summary` or `reason` depending on class. `moved` is an optional integer.

- `id`: lowercase letters, digits and hyphens, starting with a letter or digit, at most 80 characters. Unique in the file. A nonempty id that breaks the pattern is V17.
- `class`: `a`, `b`, `c` or `d`.
- `source`: where the rule came from. Either free text, or `<path>:<line>` or `<path>:<line>-<line>` pointing into a file in the repo. Only the second form is line-checked (V04).
- `moved`: a rank. The ranks present must be exactly 1 to N with no gap or repeat (V15). It lets a report list the rules that moved from prose into code in order.

Per class:

| Class | Meaning | Also required | Required text |
|---|---|---|---|
| a | Enforced by a check in code | `check` (a key of `checks`), `status` (`enforced`, `drafted` or `proposed`) | `summary` |
| b | A default clause in the launch template | `clause` (an id in the launch template) | `summary` |
| c | Judgment, kept in prose | none | `summary` |
| d | Stale or duplicate, to be retired | none | `reason` |

## 2. The launch template, for class b

Class b rules point at clauses in a launch template file (default `.throcken/control/launch-template.json`, shape fixed by T-186). For validation this spec needs only each clause's `id` and `rule`. The registry and the template validate each other: every b rule names a clause, and every clause names a b rule.

## 3. Changes from the l19-hq version 1 file

1. `impl` accepts the typed forms in 1.2. Bare paths still load.
2. `limits.max_prose` makes the prose cap configurable. l19-hq's cap of 15 is the default.
3. `sources` entries carry a `status` of `mapped` or `unread`, as l19-hq's do. The schema now names the two values.
4. Layers (section 5) are new. l19-hq has one file.

Nothing l19-hq writes is rejected by these changes.

## 4. What the file never holds

The registry holds mechanism and generic rules. Hosts, account names, role names, and personal rules go in an overlay file the project loads from outside the repo (section 5, layer 3). The loader does not know the difference, so the line is kept by review and by `.throcken/control/scripts/scan-hive.sh`, which every PR that adds a fixture runs.

## 5. Layers

Up to three files merge in order, each later layer applied on top of the earlier merged result:

1. Built-in pack, compiled into the CLI. A project can drop a built-in rule by id in config. T-179 or a later row adds the pack.
2. Project file, `.throcken/control/rules.json`, committed.
3. Extra files, listed under `rules.extra:` in `.throcken/control/config.yaml` or in the `THROCKEN_RULES_EXTRA` environment variable, never committed to the repo.

Merge rules, applied per rule id and per check name:

- A new rule id or new check name is added, in first-seen order.
- A rule restated in a later layer keeps its class and may raise its status (`proposed` to `drafted` to `enforced`). Lowering the status is L01. Changing the class is L02.
- A check whose earlier `impl` is null may be given an implementation by a later layer. A check that already has an implementation may not be replaced (L03).
- Nothing is deleted by a later layer.

Order and precedence for everything else, so the loader result is the same for every caller:

- **Order.** Layers apply 1, 2, then the extra files in the order `rules.extra:` lists them. A path from the environment variable follows the config list, in the order given. Rules and checks keep the position where they were first seen.
- **`limits`.** Each limit is combined across layers by taking the strictest value. For `max_prose` that is the lowest value any layer declares, so a later layer cannot raise a cap an earlier layer set. A project cap of 1 with an extra layer declaring 2 and adding a second class c rule gives an effective cap of 1, and the merged registry reports V14. A layer that declares no `limits` leaves the others as they are.
- **`sources`.** Keyed by `path`, in first-seen order. A later layer may change `unread` to `mapped` but not `mapped` to `unread`. A later non-empty `note` replaces the earlier one.
- **Unknown keys.** At the top level, a later layer's value replaces an earlier one for the same key. Inside a restated rule or check, the governed keys follow the rules above and every other key is taken from the later layer when it has one, else kept from the earlier. Unknown keys never produce a problem.
- **Dropped built-in rules.** A rule dropped by id in config is removed before layer 2 applies, so a project can restate it.

The merged result is validated as one registry, so a rule in layer 3 that points at a clause or check from layer 2 resolves.

## 6. Validation

`throcken rules check` runs every rule below on the merged registry and prints one line per problem as `<code> <id>: <message>`, then exits 1 if any problem exists. Codes are stable so other tools can match them. V03 also names the missing key after the id. V00, V14 and V15 name no rule. Loader errors (6.1) use E01 and E02. Problem lines for rules l19-hq's `bin/rules.py` also checks are marked with the message it prints, which is the mapping T-192's parity comparison uses.

| Code | Condition | l19-hq message |
|---|---|---|
| V00 | `version` is not 1 | none (new) |
| V01 | A rule has no id or a duplicate id | `duplicate or missing rule id` |
| V02 | `class` is not a, b, c or d | `class must be a, b, c or d` |
| V03 | Required key missing: `source`, and `summary` (a, b, c) or `reason` (d) | `missing <key>` |
| V04 | `source` is `<path>:<line>` and the line is past the end of the file. Run only when a source root is supplied. | `source line N is past the end of <path>` |
| V05 | Class a: `check` is not a key of `checks` | `check X is not in checks` |
| V06 | Class a: `status` is not enforced, drafted or proposed | `status must be one of` |
| V07 | Class a: status is not `proposed` but the check has no `impl` | `status S but check C has no impl` |
| V08 | Class a: status is `proposed` but the check has an `impl` | `check C has an impl, so the rule is not only proposed` |
| V09 | Class b: `clause` is not in the launch template | `clause X is not in ops/launch-template.json` |
| V10 | Class b: the clause names a different rule | `clause C names rule R` |
| V11 | A template clause names a rule that is not in the registry. Reported against the clause id. | `clause C: rule R is not in the registry` |
| V12 | A template clause names a rule that is not class b. Reported against the clause id. | `clause C: rule R is not class b` |
| V13 | A check's `exec:` or bare path does not exist. Run only when an exec root is supplied. | `check N: impl P does not exist` |
| V14 | More class c rules than `limits.max_prose` | `more than 15 class c rules` |
| V15 | `moved` ranks are not exactly 1 to N | `moved ranks must be 1..N` |
| V16 | `impl` has an unknown scheme | none (new) |
| V17 | A nonempty `id` does not match the id pattern | none (new) |

V09 to V12 run only when a launch template is supplied. Layer problems from section 5 use codes L01 (status lowered), L02 (class changed) and L03 (check replaced), reported against the rule id or check name.

### 6.1 Loader errors and coded problems

Two kinds of finding reach a caller, and they never replace each other.

- **Coded problems** (V and L codes above) are about what the registry says. Every one is reported, in file order, whatever else is wrong. The JSON Schema is for editors and is not run by the loader, so a keyword such as `required` or an enum cannot hide V01, V02, V03 or V06.
- **Loader errors** are about whether the bytes can be read as a registry at all. Each prints as `<code> <path>: <message>` with a JSON path (`<root>` for the top level):
  - `E01`: the file is missing, unreadable or not valid JSON. Nothing else can be reported for that file. The CLI exits 2.
  - `E02`: a value has the wrong JSON type for a key the format defines, for example `rules` is an object, a rule is not an object, or `summary` is a number. The loader skips only that value (a whole rule when the rule itself is mistyped, else only the field) and reports coded problems for everything else, so a mistyped `summary` on one rule still lets V03 appear on another.

`rules check` exits 0 for no findings, 1 when any coded problem or `E02` exists, and 2 for `E01`, where it could not run. A rule skipped for `E02` counts as present for V01 and clause linking, so one bad field does not add a pile of follow-on problems.

V04 follows the reference validator exactly: only the first line number of a range (`path:10-20` checks 10) is compared with the file length, a line past the end is reported, and a source file that is absent is skipped without a problem. A `source` that is not in `<path>:<line>` form is never line-checked.

V14 uses the effective cap from section 5, which is 15 when no layer declares `limits.max_prose`. A registry with exactly 15 class c rules passes, and 16 gives V14, matching `bin/rules.py` at `87cc1011`.

## 7. Fixtures

`internal/rules/testdata/index.json` lists them and what each must produce.

- `valid/minimal.json`: the smallest legal file.
- `valid/full.json`: every class, every `impl` form, ranks 1 and 2, a limits block, an unread source and an unknown key.
- `valid/legacy-shaped.json`: the same field mix as the l19-hq version 1 file, with bare-path implementations and ranks spread over classes a and b, with generic content.
- `invalid/vNN-*.json`: one file per problem code, each producing exactly the problems the index lists.
- `layers/`: a base, an extra that merges cleanly, the expected merge, one failure each for L01, L02 and L03, and a limits pair showing the strictest cap wins.
- `loader/`: one fixture per loader error case, E01 and E02.
- `valid/prose-at-default-cap.json` and `invalid/v14-default-cap-16.json`: 15 and 16 class c rules with no `limits`, the default-cap parity case.

Fixtures are written for this repo. Their rules, ids and summaries are fictional (a small documentation site), not copied or paraphrased from any operator's policy, and carry no l19-hq host, account, person or policy text. `internal/rules/fixtures_test.go` fails on a fixture that does not parse or contains an en or em dash, on an index entry that names a missing file, on a fixture the index does not list, and on a spec problem code with no invalid fixture.

## 8. Not decided here

- The built-in pack contents.
- The launch template format beyond the two clause keys the registry reads (T-186).
- The CLI surface (T-180, T-182).
- The check-run protocol for `exec:` checks beyond exit codes (arguments and environment are settled when the first row that runs one lands).
