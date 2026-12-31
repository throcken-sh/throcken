<!-- SPDX-License-Identifier: MIT-0 -->
# ROADMAP

Owned by the scout; Full gate. Vision bar: VISION.md (core items need a typed Head Keeper reason to cut).

## Releases

### Claims first (next release; T-124 under D-410 to D-412 and D-415 to D-417)

Product focus now: Waggle is the claims layer for Backlog.md and GitHub issues (D-416). Backlog.md, an issue or a hive task says what the work is; Waggle says who holds it now, until when, and what it touches. Claims are flat refs in the existing `refs/waggle/claims/` store keyed on an opaque task id, created atomically, taken over only after expiry with the expected old value, renewed in one push, released on merge, and checked for path overlap after the write (earliest wins). `waggle next` picks the top unheld, non-overlapping task in the sources' own priority order. The CLI mirrors each claim one way onto its GitHub issue (assignee, `claimed` label, one sticky comment), and a 15-minute sweep on our own runner repairs drift. Claims are cooperative among people who can push, with holder caps, a 24-hour maximum lease, a grace window and a "claim vanished" notice; the App, later, is the only writer for outsiders and `/claim`. GitHub first, Linear after the dogfood (D-412). Level 0 is an `AGENTS.md` convention; Level 2 is the gate as an opt-in check that a PR stays inside its claim, after the dogfood. Governance (D-415): owners set vision and roadmap, the tracker sets priority, config sets who may reprioritize, Quorum later. Two people's queens use it on one Level 19 repo for 14 days against a measured bar, then outreach starts and the D-235 clock restarts on three outside repos using claims. Plan of record: `.waggle/hive/tasks/T-124.md`. The version number is set at release.

Held (frozen: claims-first refocus, item 55, D-411): T-069, T-070, T-108 to T-112 and T-121. In-flight approved builds finish (T-116 phase 1 merged as #363).

In build order:

T-124 · Claims-first refocus brief, VISION amendment, this section · S · approved (D-417), merged #362 · claims first · records
T-125 · Claim spec and the Level 0 AGENTS.md section · S · merged (#366) · dogfood · docs
T-136 · Frozen comb skips claim refs it does not own · S · merged (#368, D-419); pin move pending · dogfood · product
T-127 · Pure claims core: keys, record, expiry, overlap, caps · M · ready (D-417) · dogfood · product
T-145 · Claim ref store: create, takeover, batch renew, release with log · M · ready (D-417) · dogfood · product
T-142 · Task sources and order: Backlog.md, hive tasks, GitHub issues · M · ready (D-417) · dogfood · product
T-130 · CLI: claim, scope, renew, release, claims · M · ready (D-417) · dogfood · product
T-128 · GitHub issue mirror, one way · M · ready (D-417) · dogfood · product
T-131 · waggle next · S · ready (D-417) · dogfood · product
T-132 · Reconcile sweep and its runner timer · M · ready (D-417) · dogfood · product
T-144 · The dogfood repo's backlog: Backlog.md files plus issues (Expo, two queens) · S · brief merged (#373, D-421); Q-T144-1 to Q-T144-8 open · dogfood · ops
T-138 · Dogfood: two people's queens on one repo for 14 days · S · ready (D-417) · dogfood · ops
T-126 · README leads with claims and the Backlog.md companion · S · merged (#371, D-421) · before outreach · docs
T-135 · waggle init --claims · S · proposed · before outreach · product
T-141 · Governance config: owners, reprioritizers, steering paths · S · proposed · after the dogfood starts · product
T-143 · Reprioritization check in the sweep · S · proposed · after the dogfood starts · product
T-129 · Linear source and mirror; first ticket after the dogfood (D-412) · M · proposed · after the dogfood · product
T-137 · Gate Level 2: report-only claim scope check · M · proposed · after the dogfood · product
T-134 · MCP server over the claims core · M · proposed · after the dogfood · product
T-139 · Public proof and outreach kit; restarts the D-235 clock · S · proposed · outreach · docs
T-140 · Hosted GitHub App · L · later, not built; after three outside repos (D-411) · unscheduled · product
T-133 · /claim and outsider claims, through the App only · M · later, after T-140 · unscheduled · product

### v0.1 Public Waggle Gate (in flight)

Ship the agent-agnostic merge gate (claims, per-commit lease check, protected paths, trailers, decisions log) and `waggle dispatch` as the reference client. Plan of record: docs/rfc-notes/repositioning.md section 5 (G1..G5), as amended by later tickets. Marketing may lead with the gate (D-287). The long product story stays multi-Keeper and honey (D-366).

### v0.2 Honey (Nectar + Quorum)

After the gate is public and claim/merge history exists in real repos:

- Nectar: reputation from merged commits that survive 30 days on main without revert, attributed through claim owners / keeper_id.
- Quorum: quadratic votes on roadmap and issue priority, weight = sqrt(Nectar), Head Keeper veto.
- Multi-Keeper hardening: contention docs, identity rules, and (when designed) relay or equivalent so contributors without push access can still claim.

Gate-first is sequencing, not a cut.

### v0.3 Quorum phase 3

RFC-0006 phase 3 on top of the v0.2 Quorum rounds. Sequencing, not a cut: every RFC phase 3 item stays in T-069. Phase A waits for T-054 phases A to D and one real round replayed (D-377).

T-069 · Quorum RFC phase 3 (area rounds, alias merge, collusion flags, commit-reveal) · L (four phases) · held (frozen: claims-first refocus, item 55, D-411) · v0.3 (named by the Head Keeper, D-378) · product

## Backlog (honey and multi-Keeper)

T-050 · Nectar design brief (scoring rules, revert window, attribution from claims) · S · merged (#234) · v0.2 · design
T-051 · Nectar scorer (git history + claim owners, 30-day survival, revert clawback) · M · merged (phases A to D2, #241 to #254) · v0.2 · product
T-052 · Nectar status surfaces (CLI / derived view; no public dashboard required) · M · merged (phases A and B, #258, #260) · v0.2 · product
T-053 · Quorum design brief (ballot store, sqrt weight, Head Keeper veto, Sybil notes) · S · merged (#235) · v0.2 · design
T-054 · Quorum voting MVP (roadmap/issue priority ballots; four phases, nothing cut) · L · code merged through phase D (#279); pin move merged (#295) · v0.2 · product
T-071 · Signed Head Keeper approval for protected paths (T-054 Quorum family; verify-leases-and-tiers accepts it so gate/, .github/workflows and control path PRs merge without an admin bypass) · M · merged (#273) · v0.1 (public gate; a gate change, sequenced after T-054 phase A) · product
T-055 · Multi-Keeper story restore (RFC + README/CONTRIBUTING cut-list unwind; relay design spike) · S · merged (#236) · v0.2 · docs+design
T-070 · Quorum RFC phase 2 (fork contributor export and import, relay transport with T-055) · TBD · held (frozen: claims-first refocus, item 55, D-411) · v0.2 · product
T-072 · waggle force-release (the Head Keeper clears a stuck or malformed claim, with an audit trail) · M · merged (phases A, B and the README line: #267, #271, #272) · v0.1 · product
T-073 · Case-folded claim overlap checks (carries out D-038; opened by T-072 Q-T072-5) · S to M · merged (phases A and B: #266, #274) · v0.1 · product
T-074 · Gate head tree collision check: Unicode normalization variants (T-073 Q-T073-8) · S to M · merged (#336) · v0.1 · product
T-075 · Doctor claims finding: collision count (T-073 Q-T073-5; after T-072 phase B and T-073 phase A) · S · merged (#305; scout brief #278) · v0.1 · product
T-081 · One claim sync per waggle status run (T-073 phase B guard note) · S · merged (#310) · v0.1 · product
T-082 · Status test for a failed claims read, drop dead CollisionsErr (T-073 phase B guard note, retargeted after T-081) · S · merged (#321) · v0.1 · product
T-083 · multi-keeper.md wording: the collision never grows (T-073 phase B guard note) · S · merged (#306) · v0.1 · docs
T-084 · waggle hives status shows case collisions (T-073 phase B guard note) · S · merged (#323) · v0.1 · product

## Backlog (public source release polish)

Ported on 2026-11-23 from dev-mgr's `docs/BACKLOG.md` (PR #294, superseded). Every ticket is decision-free and touches Tier 1 or Tier 2 paths only. Each is a stub: the scout writes the full brief (lease, target, stop and planned cut under D-185) before any dispatch.

T-087 · Top-level help and version flags, usage on the right stream · S · merged (#327) · v0.1 · product
T-088 · waggle init testable and strict about its arguments · S · merged (#332) · v0.1 · product
T-089 · Docs drift test: usage lines and command list · S · merged (#339) · v0.1 · product
T-090 · Claim and release error messages name the flag and the fix · S · merged (#330) · v0.1 · product
T-091 · Clear message when run outside a git repo or without a remote · S · merged (#341, #348) · v0.1 · product
T-092 · Gate tests: submodule end to end and rename out of a Tier 3 path · S · merged (#325) · v0.1 · product
T-093 · Gate tests: awkward path names and claim directory spelling · S · merged (#328) · v0.1 · product
T-094 · Test the install script offline · S · merged (#326) · v0.1 · product
T-095 · Docs cite source by line number: audit and guard · S · merged (#342) · v0.1 · docs
T-096 · Runnable gate walkthrough in examples/ · S · merged (#331) · v0.1 · docs
T-097 · Troubleshooting page built from real gate messages · S · merged (#333) · v0.1 · docs
T-098 · Empty states for status and doctor · S · merged (#329) · v0.1 · product
T-099 · Golden tests for --json output · S · merged (#335) · v0.1 · product
T-100 · One local check script that matches CI and the release matrix · S · merged (#320) · v0.1 · product
T-119 · Speed up product-ci with Go build and test caches · S · proposed · after v0.1.2 · product
T-122 · Encode tab and backslash in gate finding lines (D-398) · S · merged (#358) · v0.1 · product
T-123 · Gate collision check: directory against file with the same folded name (D-395) · S to M · merged (#360, D-413) · v0.1 · product

## Backlog (telemetry, insights and the held hive, D-389)

Opened from the T-103 RFC (section 7) under D-389. Release unscheduled; sequencing per T-103 RFC open question 11. Size is set by the scout at brief time unless a row gives one.

T-103 · Opt-in telemetry, the insights loop, and a held hive for GitHub Free (RFC and stubs) · S · approved (D-389) · unscheduled · design
T-104 · Telemetry schema v1 and privacy statement · TBD · merged (#346; protected paths #347, D-401, D-402) · unscheduled · product
T-105 · `telemetry:` config section and `waggle telemetry show` · TBD · merged (#353, D-405) · unscheduled · product
T-106 · Machine-readable ticket stage in task files · TBD · merged (#351, D-406) · unscheduled · product
T-107 · Gate counts artifact from `verify` · TBD · merged (#355, D-407) · unscheduled · product
T-108 · Weekly telemetry workflow and `waggle telemetry send` · TBD · held (frozen: claims-first refocus, item 55, D-411) · unscheduled · product
T-109 · Analyst phase 0 over the pilot repos, local only · TBD · held (frozen: claims-first refocus, item 55, D-411) · unscheduled · product
T-110 · `waggle-sh/insights` repo and collector · TBD · held (frozen: claims-first refocus, item 55, D-411) · unscheduled · infra
T-111 · Public rollup with k = 10 suppression · TBD · held (frozen: claims-first refocus, item 55, D-411) · unscheduled · product
T-112 · Analyst weekly job, proposals and rejection memory · TBD · held (frozen: claims-first refocus, item 55, D-411) · unscheduled · product
T-113 · `gate.mode: hold` in config and verify · TBD · merged (#344, v0.1.4; pin move #350, D-404) · unscheduled · product
T-114 · `waggle merge`: Waggle-owned merge path · TBD · proposed (stub) · unscheduled · product
T-115 · Post-merge audit and breach record · TBD · proposed (stub) · unscheduled · product
T-116 · `waggle doctor` capability probe and `hold` readiness · S to M (t-116), S (t-116b) · t-116 merged (#363, D-418); t-116b waits on T-114 and T-115 · unscheduled · product
T-117 · Docs for the held hive · TBD · proposed (stub) · unscheduled · product
T-118 · Pilot rollout from `open` to `hold` · TBD · proposed (stub) · unscheduled · rollout

## Security fixes

T-120 · Bind gate approvals to the exact head (GHSA-mcv7-2x6g-pmwc) · M · merged #334, v0.1.3 · v0.1 · product
T-121 · Receipts list an approver only when the review body names the merged head · S · held (frozen: claims-first refocus, item 55, D-411); built on branch receipts-approval-head, no PR; claim released (D-414) · v0.1 · product

## Still deferred (not honey)

- v0.2 roles weaver / nurse / studio / assembly: unspecified; open only when a measured job needs them.
- Lanes (`int-<release>-<n>`): frozen until a user needs shared Light-gate review.
- `waggled` / run.sock: frozen while dispatch + gate cover the path.
- Full Cell runtime (T-024): remains cut per D-231 unless a typed reverse card lands; lease-to-sandbox-settings stays the substitute for dispatch.

### Throcken rebrand (the Head Keeper, Dec 18 2026, Orca item 261 e17941, e17954, e17959; laptop only, through the gate with the Head Keeper)

T-169 · Throcken site: name, header mark and moonlit design on the landing pages · M · proposed, after T-168 · rebrand · product
T-170 · Throcken docs sweep: README, CONTRIBUTING, INSTALL-AGENT, AGENTS and docs · S · proposed · rebrand · docs
T-171 · Throcken CLI help text, binary unchanged · S · superseded by T-175 · rebrand · product
T-172 · Throcken site content sweep, the eight site-only guide pages · S · proposed, after T-169 and T-170 · rebrand · docs
T-173 · Throcken domain: register, make primary, redirect getwaggle.dev · S · proposed, after T-169, T-170 and T-172; domain and price confirmed before purchase · rebrand · ops
T-174 · Follow the throcken-sh/throcken rename: module path, install script, links · M · proposed, after the org rename · rebrand · ops
T-175 · Rename the command to throcken with a waggle shim for one release · M · proposed, after T-174 · rebrand · product
T-176 · Rename .waggle/ to .throcken/ with a migrate command · M · proposed, after T-175 · rebrand · product
T-177 · Rename claim refs, trailers, approve comment and check name, old names read for one release · M · proposed, after T-176 · rebrand · gate

### Throcken Harness package (the Head Keeper, Orca item 362, event e20254; design in docs/rfc-notes/harness-package.md)

Milestone 1 moves the generic part of the Harness into the CLI: the rules registry, the launch lint, the hook that blocks a launch and the new-repo checks. The earlier setup keeps working throughout and switches only after parity against a frozen Python baseline (design note section 8). The first router batch is on main: the route core (T-198), `throcken route` (T-218), usage readings (T-219), the pace report (T-220) and the guide (T-196). Adoption rows T-193 to T-195 are still open. The next router rows serve using every paid plan. The timeline that updates itself is a third equal part and has its own design row. Rows are in build order; each is exactly one PR.

T-178 · Rules registry spec: JSON schema, layers, and sanitized conformance fixtures (spec at internal/rules/SPEC.md) · S · merged (#482, d54540f7) · harness rules · docs
T-179 · `internal/rules`: load, merge layers, validate (no CLI yet) · M · merged (#484, e3a7af7f) · harness rules · product
T-180 · `waggle rules list`, `check`, `summary` and `explain` · S · merged (#486, 3fbfbae1) · harness rules · product
T-181 · Scaffold templates run `waggle rules check` in the gate · S · merged (#490, 152c462d) · harness rules · product
T-182 · `waggle rules add` with validation and diff output · S · merged (#491, 28c3154d) · harness rules · product
T-183 · `internal/hook`: shell command parser and deny matching, built from copied l19-hq fixtures first · M · merged (#493, e054d971) · harness hook · product
T-184 · `waggle hook pretooluse` and the bypass log · S · merged (#498, 13bb39fb) · harness hook · product
T-185 · `waggle hook audit` and `hook install` snippet · S · merged (#502, 2775011e) · harness hook · product
T-186 · Launch template and `waggle launch lint` · M · merged (#494, 770479ad) · harness launch · product
T-187 · `waggle dispatch` runs the launch lint before it claims · S · merged (#497, fdeaac1e) · harness launch · product
T-188 · `waggle newrepo check`, the `newrepo:` config section and the `gate` check · M · merged (#495, 02fa66fc) · harness newrepo · product
T-189 · `newrepo` check `config-drift` · S · merged (#500, da7fa6ff) · harness newrepo · product
T-190 · `newrepo` check `mobile-history` with platform params and skip-when-absent · M · merged (#503, 320effd2) · harness newrepo · product
T-191 · `newrepo` check `keyboard-done` with platform params and skip-when-absent · S · merged (#505, 98700a50) · harness newrepo · product
T-192 · l19-hq: tag the Python baseline, with `harness/newrepo.py` in the tag, and add parity CI for rules, hook and launch lint, run against the tag, not the working tree (l19-hq repo, tracked here) · M · merged (l19-hq #317, 6ca2ecdb, tag harness-baseline-1) · harness adoption · ops
T-193 · l19-hq: parity CI for the new-repo checks against the same baseline tag (l19-hq repo, tracked here) · S · proposed, after T-189, T-190, T-191 and T-192 · harness adoption · ops
T-194 · l19-hq: swap the Python entry points to wrappers and the hook settings to `waggle hook pretooluse`, with a rollback test; parity keeps running against the tag; routing stays (l19-hq repo, tracked here) · M · proposed, after T-193 and one green release window · harness adoption · ops
T-195 · l19-hq: delete the Python and retire the baseline tag and parity step, one release after T-194 (l19-hq repo, tracked here) · S · proposed, after T-194 and one release · harness adoption · ops
T-196 · Harness user guide and release notes: layers, private overlay, preset files. Also document `newrepo.keyboard_done` (`enabled`, and `platforms` as web, ios or android, empty meaning all, a platform left out is skipped), that keyboard-done is a static check so PASS means the Done or action key and a test of it exist and not that anyone observed them, that `--release` does not change it, and that a file named like `.tsx` is no longer read as a source (also applies to mobile-history) · S · merged (#510, a8c99fa3) · harness docs · docs
T-197 · Plan for the next router rows: scheduler, dispatch and the hook, then the rows the first briefs left out · S · proposed, this records batch · harness router · design
T-198 · The route core: plans, readings, pace and order · M · merged (#535, 55456cc5) · harness router · product
T-199 · Throcken site and docs: the Harness and the rules, hero "Agents forget. Throcken remembers." · M · in progress, homepage after T-169 · rebrand · docs
T-218 · `throcken route`: ask which plan takes a job · S · merged (#542, e5de5ff5) · harness router · product
T-219 · `throcken usage read` and `usage set`: readings without a provider in the binary · M · merged (#543, bdac3c18) · harness router · product
T-220 · `throcken pace report`: score each reset · S · merged (#544, 7c339151) · harness router · product
T-221 · macOS scheduler so `throcken usage read` runs on its own · S · proposed, after T-219 and T-220 · harness router · product
T-222 · `throcken dispatch` asks the router before a launch · M · proposed, after T-218 and T-221 · harness router · product
T-223 · The hook refuses a start that skipped the router · S · proposed, after T-222 · harness router · product
T-224 · Pace rule change judged by the scores from T-220 · S · proposed, after T-220 has scored resets · harness router · product
T-225 · Hosts and cooldowns on a plan · M · proposed, after T-218 · harness router · product
T-226 · A stronger model on the same plan · M · proposed, after T-218 and T-225 · harness router · product
T-227 · Learned job cost · M · proposed, after T-219 and T-220 · harness router · product
T-228 · Timeline design note: dateless milestones, backlog pull, live order with a reason · S · proposed · harness timeline · design
T-232 · Add `internal/timeline/` to the module map · S · proposed, after T-228 · harness timeline · hive
T-229 · Milestone file and loader: dateless outcomes, done test, backlog rows · S · proposed, after T-228 and T-232 · harness timeline · product
T-230 · Live milestone order that updates itself, with a reason for each move · M · proposed, after T-229 · harness timeline · product
T-231 · Print the live order and the next backlog row · S · proposed, after T-230 · harness timeline · product
T-242 · Project view with ownership and recovery: a read-only view of one project for one reader (owner, last checked result, next check, missed checks and why a recovery has to wait), read from claims, rows and pull requests, research never shown as finished work · M · proposed, the first dashboard view (the Keeper chose it, Oy item 283) · harness dashboard · product
T-233 · Linux scheduler so `throcken usage read` runs on its own · S · proposed, after T-221 · harness router · product
T-234 · Hook command parsing: use a real shell parser and deny forms it cannot resolve · M · proposed · harness hardening · product
T-235 · Gate: protect the files that rules.path, rules.template and rules.extra name · S · proposed · harness hardening · product
T-236 · Hook audit log: keep hook.log inside a safe place · S · proposed · harness hardening · product
T-237 · Gate: do not fail every PR when the base holds both control folder names · S · proposed · harness hardening · product
T-238 · rules.extra: confine each path to the repository · S · proposed · harness hardening · product
T-239 · migrate: refuse to write through a symlinked directory · S · proposed · harness hardening · product
T-240 · usage read: tighten the checkout test for plan files · S · proposed · harness hardening · product
T-241 · New animal on the site: homepage scene, head mark and icons · S · proposed · rebrand · docs
T-243 · Docs in two layers: a guide for the person, a reference for agents and technical readers, with /llms.txt · M · proposed, the Keeper approved the outline (Oy item 527) · docs · docs
