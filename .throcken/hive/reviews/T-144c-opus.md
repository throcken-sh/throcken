<!-- waggle-review v1 verdict=pass head=cfe68aae8a7905fd90135db4bf300b654dc75f5b -->

I've finished the review: the diff matches both briefs exactly and I found nothing blocking.

Risk-Tier: 3

**Intent Summary:** This is the signed records-and-control PR on branch `t-144c` (base `63cb42b`, head `cfe68aa`). It has two commits and touches only two hardcoded Tier 3 role templates (4 lines added, 1 removed):
- **`c13b8f8` (T-144):** in `.waggle/control/roles/scout.md:6`, ROADMAP.md moves from the scout's **Owns** list to a new **Drafts** clause: "the repo's owners merge it (T-124 section 8)". This matches the brief's "After" text in section 7 character for character.
- **`cfe68aa` (T-138):** adds a `## Claims` section to `.waggle/control/roles/queen.md` between "Dispatching workers" and "Handoff". It matches the T-138 brief, section 4 (lines 75-76), character for character, including where it goes.

T-138:14 and :157 call for both edits to share one signed control PR under D-427 answer G, which is how this PR is built.

What it affects: only agent instructions, no Go code. The new queen section applies only in repos whose AGENTS.md has a Claims section. This repo's AGENTS.md has none, so the hive's own queen behaves as before.

Every verb the section names exists in the CLI: `next --claim` (`cmd/waggle/main.go:167`), `scope <key> --paths` (`cmd/waggle/claims.go:1237`), `renew --mine` (`:1181`), `claims --check <key>` (`:939`) and `release <key>` (`:860`).

The added lines have no em or en dashes and name no person. No test reads the hive copies of these templates; the scaffold tests read `internal/scaffold/templates/`. The lease is not breached: `examples/backlog-move/` is unchanged, and the brief puts the `.waggle/control` edits in this separate signed PR on purpose.

**Blocking Issues (Must-Fix Only):** None.

**Non-blocking notes for the Keeper:**
1. `scout.md:3` still says the role "owns the roadmap and specs", which now conflicts with line 6. The brief only specified line 6, so this is not a spec violation. A one-word fix ("drafts the roadmap, owns specs") could go in this PR or a later one.
2. D-427, which T-138 cites as the ruling behind this split, is not yet in `.waggle/hive/DECISIONS.md` at this head; the latest entry is D-426. It should be recorded in the next records batch so the Head Keeper's signature has a ruling to point to.
3. `internal/scaffold/templates/roles/scout.md` still has the old "Owns ROADMAP.md" line, so new hives created with `waggle init` won't get this change. Neither brief asks for that, so it is out of scope here.
4. The branch carries two tickets (T-144 and T-138). As T-138:79 asks, the PR title should list both.
5. I did not run the Go build or tests, because the diff changes no Go files.

Verdict: pass