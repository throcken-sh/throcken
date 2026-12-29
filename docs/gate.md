<!-- SPDX-License-Identifier: Apache-2.0 -->
# Throcken Gate: specification

This page says what `throcken gate verify` checks, what it does not check, and how to install it. Every statement of what the gate enforces cites the code or test that does it, as `file:line` at the commit this page was written against. A line number can drift; the function named by the cite is the authority.

Plain terms used here:

- A **task** is a unit of work with an id of the form `T-<id>` (for example `T-123`).
- A **claim** is a record that a task is being worked on. It is stored as a git ref `refs/throcken/claims/ticket-<n>` and holds the task, an owner, an expiry, a gate level, a list of directories (the **lease**) and a list of branch names.
- A **lease** is the list of directories a task's commits may change.
- A **protected path** is a path whose change fails the gate's check, unless the project owner's signature on the PR head commit passes it, an admin bypasses the check or, for paths your repo lists, a listed approver's approval and a re-run pass it (section 6). L11 is the limit on this.
- An **approver** is a GitHub login listed in `gate.approvers`.
- The **project owner** is the first login in `gate.approvers` of the base config. Only the project owner's approval passes a change under `.throcken/hive/`, apart from a records-only batch that only adds files under `.throcken/hive/media/` or `.throcken/hive/reviews/` (section 6).
- A **required check** is a status that GitHub requires before a PR can merge. Here it is `verify-leases-and-tiers`.
- A **risk tier** is how much review a path needs: Tier 0 and 1 for small work, Tier 2 for steering files and logic, Tier 3 for control paths.
- A **light** or **full** claim is the gate level recorded in the claim. Its only effect on the gate is that a Tier 2 path fails under a `light` claim (`internal/comb/changecheck.go:97-100`). Separately, `throcken claim` refuses a `light` claim on a Tier 2 directory (`internal/comb/backend.go:468-474`); that is a refusal when the claim is written, not a gate check.

## 1. Inputs

- **Claim refs.** The gate reads `refs/throcken/claims/ticket-<n>` from the local clone (`cmd/throcken/gate_verify.go:234`, `cmd/throcken/gate_commits.go:369`). The workflow fetches them from `origin` before the gate runs (`internal/scaffold/templates/throcken-gate.yml.tmpl:29-30`, `gate/action.yml:37-41`). A lease and its branch list are part of the claim (`internal/comb/backend.go:88, 121-123`).
- **Base config.** `gate.protected_paths` and `gate.approvers` are read from `.throcken/control/config.yaml` at the PR base commit, never from the head. A broken base config is exit 3 (`cmd/throcken/gate_verify.go:265-303`; test `TestBaseConfigFaultsExit3`, `cmd/throcken/gate_bind_test.go:257`).
- **Range.** Every check compares `merge-base(base, head)` to head (`cmd/throcken/gate.go:51-56`). The clone needs full history (`fetch-depth: 0`); on a shallow clone with no merge-base the gate exits 3 (`cmd/throcken/gate_verify.go:229-233`).

## 2. Binding a commit to a task

A commit names its task in one of three ways: a subject that starts `T-<id>: `, a `Throcken-Ticket:` trailer, or a PR branch named `throcken/T-<id>` or `t-<id>` with an optional `-suffix` (`cmd/throcken/gate_commits.go:33-36, 51-64, 69-90`). The first source present wins. Two sources that name different tasks fail with `ticket conflict`, including a branch task that differs from a commit's subject or trailer. A commit that names none fails with `commit has no T-<id>: prefix, Throcken-Ticket: trailer or ticket branch` (`cmd/throcken/gate_commits.go:309-359`; tests `cmd/throcken/gate_bind_test.go`). A merge from the base branch with nothing to bind takes its first parent's task (`cmd/throcken/gate_commits.go:349-352`).

A commit whose subject starts `Head Keeper: ` is a maintainer commit: it always fails the lease check, so it needs an admin bypass, or a forged check (L11), to merge (`cmd/throcken/gate_commits.go:322-325`). The message is `commit <12 hex> "<subject>": maintainer commit (subject starts "Head Keeper: "): merge with an admin bypass`.

## 3. The claim's branch check

The task a commit names is author-chosen, so the claim's branch list is what ties the task to the PR.

- The gate reads the claim of whichever task the commit names. That claim must list the PR head branch, byte for byte. A fork branch matches only an entry written `<owner>/<repo>:<branch>` whose repository equals the event's head repository, ignoring case. Otherwise there is one `leases` failure with no path, `<id>: claim does not name this pull request's branch`, which no approval clears (`cmd/throcken/gate_commits.go:364-387, 392-418`; tests `cmd/throcken/branches_test.go`).
- A claim with no branch list fails every bound commit on every known head with `<id>: claim names no branch; renew it with throcken claim --branch`, which no approval clears. Renew the claim with `--branch` and re-run the check (`cmd/throcken/gate_commits.go:404-407`; tests `cmd/throcken/claim_branches_test.go:28`, `cmd/throcken/branches_test.go:202`).
- Under GitHub Actions the head is `--branch`, else `GITHUB_HEAD_REF`, else the event's head ref. A run with no readable pull request event (for example `pull_request_target`, `push` or `merge_group`) that passes no `--branch`, as the workflow and the Action pass none, treats the head as unknown and fails every bound commit (`<id>: pull request branch unknown`, or the does-not-name failure). A local run without `--branch` skips the branch check with one warning, `no pull request branch; claim branches not checked (pass --branch)` (`cmd/throcken/gate_verify.go:130-155`, `cmd/throcken/gate_approve.go:39-42`, `cmd/throcken/gate_commits.go:392-418`; tests `cmd/throcken/branches_test.go:215, 237-242`).
- A branch name over 255 bytes or with a control byte binds no task and is ignored with a warning (`cmd/throcken/gate_commits.go:51-54`, `cmd/throcken/gate_verify.go:140-147`).

## 4. The per-commit lease check

Every commit of the PR is checked, not only the final diff. Every path a commit changes must sit inside its task's claim directories, with exact case; a path that differs only in case fails, and so does a new symlink or submodule (`internal/comb/changecheck.go:79-91`). The finding for a stray path reads `<id>: path is outside the claim directories` (`internal/comb/changecheck.go:85`, `cmd/throcken/gate_commits.go:282`).

- A missing claim fails with `no claim for <id>; claims must stay until merge`; a malformed claim fails. An expired claim is accepted with a warning (`cmd/throcken/gate_commits.go:364-387`, warning at `:379-382`). The project owner's approval (section 6) waives the missing claim for a ticket only when every commit bound to it changes only task files under the exact-case `.throcken/hive/tasks/`; the gate then warns `no claim for <id>; waived by the Head Keeper <entry> at <12 hex>` (`cmd/throcken/gate_commits.go:306-312, 321-326, 414`; test `TestHeadKeeperWaivesMissingClaim`, `cmd/throcken/gate_keeper_test.go:237`).
- The only merge commit accepted is an update from the base branch (`cmd/throcken/gate_commits.go:237-245, 293-302`).
- A PR over 500 commits, or a single commit changing over 5000 paths, fails with `PR too large for the gate; split it` (`cmd/throcken/gate_commits.go:16-23, 211-212, 232-233`).
- A path outside the claim directories that is also a Tier 3 path (section 5) passes the lease check when the project owner signed the PR head commit (section 6, Signed project owner approval). The gate then warns `Tier 3 paths outside the claim approved by the Head Keeper's signature on head commit <12 hex>`. No other lease finding is dropped: a case difference, a symlink or submodule, an unbound commit, a missing claim (the signature does not waive it; only the project owner's review or comment does, for task files alone, above) and a claim that does not name the PR branch still fail (`cmd/throcken/gate_commits.go:136-158, 269-273`; test `TestSignedApprovalKeepsOtherChecks`, `cmd/throcken/gate_sign_test.go:237`).
- Head tree paths that are equal under case folding or Unicode normalization, or over 4096 bytes, fail. A pair that differs only in case reads `path collides with <path> on case-insensitive checkouts`; any other pair reads `path collides with <path> on checkouts that treat Unicode normalization forms as one name`. The normalization step decomposes the Latin-1 Supplement and Latin Extended-A letters (U+00C0 to U+017F) and Hangul syllables, then folds case. It does not cover other scripts, Latin Extended Additional (Vietnamese), Greek or Cyrillic precomposed letters, or the order of several marks on one letter, so such pairs still pass. A file, symlink or gitlink whose folded name is a directory of the head tree also fails, with `path collides with directory <dir> on case-insensitive checkouts` for a pure case difference and `path collides with directory <dir> on checkouts that treat Unicode normalization forms as one name` otherwise; whole path prefixes are compared (`docs` against `docs2/a` passes), a file and a directory of one byte name fail, and every such pair in the head tree fails, not only pairs the pull request touches. The finding names the file, never the directory, and a path gets one finding. A directory against a directory of the same folded name is not checked, and the limits above apply to directories too (`cmd/throcken/gate_commits.go:21, 428-459`, `cmd/throcken/gate_fold.go:7-151`).

## 5. Risk tiers and protected paths

- **Hardcoded control paths** fail whatever the claim says, with `Tier 3 path; only an admin bypass merges it, approval does not` (limit: L11). They are `.throcken/` (except the `.throcken/hive/` carve-out below), `.github/workflows/`, `.gitlab-ci.yml`, `.devcontainer/`, and the Go dependency inputs `go.mod`, `go.sum`, `go.work`, `go.work.sum` and `vendor/` (`internal/comb/backend.go:29-39`, `internal/comb/changecheck.go:93-94`). No review or approve comment passes them. The project owner's signature on the PR head commit does (section 6). The finding's text still says only an admin bypass merges it, because that text comes from `internal/comb`; a signed head drops the finding.
- **The old control folder name.** `.waggle/` was this folder's name before the project was renamed. Its paths are still classified exactly like `.throcken/`: Tier 3 in any letter case, with the exact-case `.waggle/hive/` as its one Tier 2 part, which no claim can lease and only the project owner's approval passes (section 6). The gate no longer reads rules from it: the config, the signer file and the decisions log come from `.throcken/` only, and a base that still holds `.waggle/` stops the gate with exit 3, alone or beside the new folder. A repository that has not moved pins v0.2.0, whose gate reads the old folder, for the pull request that moves it (`internal/comb/backend.go`, `HardcodedTier3Prefixes` and `InHiveCarveOut`; `baseControlDir` in `cmd/throcken/gate_verify.go`; tests `internal/comb/rename_test.go`, `TestKeeperPathLegacyFolder`, `TestGateRefusesLegacyBase`, `TestGateDecisionsRefuseTheOldPath`). The steps are in `docs/migrating.md`.
- **Paths your repo lists** in `gate.protected_paths` fail with `protected path (listed in .throcken/control/config.yaml); needs an admin bypass to merge` (limit: L11), or pass when a listed approver's approval at the head commit applies and someone with Write re-runs the failed check, or when the project owner signed the head commit (section 6) (`internal/comb/changecheck.go:95-96`).
- **Tier 2 paths** (`.throcken/hive/`, `CLAUDE.md`, `AGENTS.md`) fail under a `light` claim (`internal/comb/backend.go:49-53`, `internal/comb/changecheck.go:97-100`). `.throcken/hive/` is the one Tier 2 carve-out inside `.throcken/`. No claim can lease it (`internal/comb/backend.go:43, 458-462`), so every change there fails the lease check with `path is outside the claim directories`, unless the project owner's approval at the head commit and a re-run pass it (section 6). The carve-out matches exact case: a path under `.throcken/HIVE/` is Tier 3, and no review or approve comment passes it; only the project owner's signature does (`cmd/throcken/gate_approve.go:126-131`).
- **Stage-line exception (T-106).** A commit's change to `.throcken/hive/tasks/T-<n>.md` (exact case, directly under `tasks/`, `<n>` 3 to 6 digits) passes the lease and tier checks with no claim directory and no approval when it changes only the single line `- **Stage:** <value>`, adding, changing or removing it, and the new value is exactly `backlog`, `ready`, `in-progress` or `done`. Both blobs are read from git, at the commit and at its parent, never from the working tree, so each commit of the PR is checked alone. Every other line must be byte for byte unchanged, newlines included, and a changed line keeps its position. These never qualify and keep failing as above: a new file, a delete, a rename, any mode change (both modes must be `100644`), a non-task file under `.throcken/hive/`, a second stage line, or a stage line with a trailing space, a carriage return, a different case, an indent, a value outside the four, or a length over 64 bytes. A line that starts `- **stage` or `stage:` in any case counts as a stage line for this test, so a malformed one blocks it. Only the changed path is dropped: the commit must still bind a task with a readable claim naming the PR branch, and its other paths are checked as usual (`cmd/throcken/gate_stage.go:28-31, 46-56, 119-164, 166-201`, `cmd/throcken/gate_commits.go:262-266`; tests `cmd/throcken/gate_stage_test.go`). A task file covered by an entry in `gate.protected_paths` never qualifies, because that list only raises tiers.
- **`throcken claim` refuses** `.throcken/` directories, Tier 3 directories, Tier 2 directories under `light`, repo-listed paths, and a bad branch list: more than 4 entries, a duplicate, an entry over 255 bytes, an invalid fork repository in an `<owner>/<repo>:<branch>` entry, or a name that is not a valid printable-ASCII branch name (`internal/comb/backend.go:458-474, 487-544`; listed paths `internal/comb/git.go:601-605`; tests `cmd/throcken/claim_test.go`, `cmd/throcken/claim_branches_test.go`, `internal/comb/branches_test.go`).

These describe the gate's own check. A forged check (L11) can also merge such a change. A required review blocks that merge until a person approves.

## 6. Approvers

An approver is a listed GitHub login (ASCII case folded, up to 32 entries, no teams) whose approval counts: a latest counted review of APPROVED whose body has a whole line `throcken-approve <head>` (since v0.1.3, T-120), or an approve comment (below), at exactly the head commit and made strictly after the last change to the base, with no listed approver at CHANGES_REQUESTED. Such an approval passes only repo-listed paths outside the hardcoded Tier 3 prefixes, plus paths under `.throcken/hive/` when the approver is the project owner (below): only `tier3` and `outside_lease` findings on those paths are dropped (`cmd/throcken/gate_approve.go:111-250, 255-367`, `cmd/throcken/gate_commits.go:263-284`, `internal/config/config.go:76-83, 207-212, 311`, `internal/forge/reviews.go`, `internal/forge/comments.go`; tests `cmd/throcken/gate_approve_test.go`, `cmd/throcken/gate_comment_test.go`).

A review's body is what binds it to the head: the commit GitHub reports for a review no longer counts alone. The gate reads the body only for each listed approver's latest deciding review that is APPROVED at the head after the last base change, and never prints it. A review at the head without the line does not count, and the gate usually warns `an approving review counts only when its body has the line throcken-approve <head>`. A body it cannot read does not count, with the warning `an approving review's body could not be read; that review was not counted`. A body last edited by another account, or by an account GitHub no longer names, names nothing (`cmd/throcken/gate_approve.go`, `internal/forge/reviews.go`; tests `TestApprovedBy`, `TestApproverNamesHead`, `TestReviewBodyUnread`, `TestReviewBodyReadOnlyForCandidates`, `TestReviewApproves`). To approve, put the line in the review body or post it as a comment (below).

GitHub does not let you approve your own pull request, so a listed approver who opened the PR approves it with a comment instead. Post a comment on the PR's conversation with this line on its own:

```
throcken-approve <the full 40-character head commit SHA>
```

The comment counts as that login's approval of that commit under the same rules as a review. The SHA must be the PR head exactly, in lowercase, so a push makes the comment stale and you post a new one for the new head. The comment's creation time must be after the last change to the base. Editing an older comment does not move that time, so a base change needs a new comment. A counted CHANGES_REQUESTED from any listed approver still blocks, and no comment clears it, including one from the approver who requested the changes. A comment last edited by another account does not count. Other text in the comment is fine, but a line that quotes, prefixes or follows the SHA does not match. If the gate cannot read the comments, it decides from reviews alone and warns `PR comments could not be read; only reviews were checked`. It never prints a comment's text. A comment does not run the gate, so after posting it someone with Write re-runs the failed check (below).

The project owner is the first entry of `gate.approvers` in the base config. When the approval that passes the PR is the project owner's, by review or by comment, under the same rules (exactly the head commit, after the last base change, no listed approver at CHANGES_REQUESTED), the gate also drops `outside_lease` and `tier3` findings on paths under the exact-case `.throcken/hive/` (`cmd/throcken/gate_approve.go:126-139, 289-309`, `cmd/throcken/gate_commits.go:263-273`; tests `TestHeadKeeperHivePaths`, `cmd/throcken/gate_keeper_test.go:44`, and `TestApproveCommentHivePaths`, `cmd/throcken/gate_comment_test.go:18`). It then prints the warning `hive paths approved by the Head Keeper <login> at <12 hex>`. Another listed approver's approval leaves those findings failing, with the warning `hive paths need an approving review or throcken-approve comment from the Head Keeper (the first entry of gate.approvers) at <12 hex>`. The project owner's approval also waives `no claim for <id>` for a ticket whose every bound commit changes only task files, that is paths under the exact-case `.throcken/hive/tasks/` that are regular files (`cmd/throcken/gate_commits.go:306-312, 321-326`; test `TestHeadKeeperWaivesMissingClaim`, cases W1 to W6, `cmd/throcken/gate_keeper_test.go:237`). A ticket with any commit that touches another path keeps the finding: `.throcken/hive/reviews/`, `media/`, `handoff/`, `DECISIONS.md`, a case variant such as `.throcken/hive/TASKS/`, a symlink, a submodule or any path outside `.throcken/hive/`. So a build PR for the same ticket still needs an admin merge. Another listed approver, an approval at an older head and the signed approval below waive nothing. An unbound commit, a ticket conflict, a malformed claim and a claim that does not name the PR branch still fail.

The rest of the gate still applies to changes under `.throcken/hive/`:

- each commit must bind a task whose claim names the PR branch (sections 2 and 3);
- a task file edit that changes only its stage line (section 5) needs no approval, but the binding and claim rules above still apply to its commit (`cmd/throcken/gate_stage.go:166-201`, `cmd/throcken/gate_commits.go:262-266`);
- a `light` claim still fails any path under `.throcken/hive/` other than a stage-only task file edit;
- the decisions check (section 8) runs on its own, and no approval clears it;
- a push after the approval moves the head, so the approval or comment no longer counts;
- the Tier 3 control paths of section 5 still fail.

**Records-only batch (T-163, D-431).** A PR whose every change, in every commit, adds a regular non-executable file (mode `100644`) under the exact-case `.throcken/hive/media/` or `.throcken/hive/reviews/` passes with no claim and no project owner line. Its ticket needs no claim, and a live claim's directories, gate level and branch list are not checked against those files. The output carries the warning `records-only batch: every change adds a file under .throcken/hive/media/ or .throcken/hive/reviews/, so no claim and no Head Keeper line are needed (T-163)`. An update from the base branch is read from its base side, as everywhere else. Each commit must still bind a ticket (section 3), and the decisions check still runs. Any other change in the PR makes it an ordinary PR, checked as above: a modified, deleted or renamed file under `.throcken/hive/` (a record too), a task file, a `DECISIONS.md` append, a symlink, an executable, a case variant of the folder, a folder listed in `gate.protected_paths`, or any file outside the two folders. The gate does not scan the files' contents. Keep the coordinator's `scan-hive.sh` privacy and dash scan, exit 0, before the PR opens (`cmd/throcken/gate_records.go`; tests `TestRecordsOnlyBatch`, `TestRecordAdd`).

With no `gate.approvers` there is no project owner, and every change under `.throcken/hive/` fails as before (test `TestHeadKeeperInertWithoutApprovers`). A PR cannot change who the project owner is, because the config is read from base.

An approval alone does not turn the check green. The review runs the gate, and that run passes, but the earlier failing `pull_request` run stays on the head and keeps blocking. Someone with Write then re-runs the failed run; a re-run reads reviews again and replaces its own result. This was shown with test workflows, not with the real gate. If reviews added other failed runs (a comment-only review also runs the gate), each should need its own re-run; that was not run. A later review run that fails blocks a mergeable PR with no re-run, shown with a comment-only review on a test workflow. A dismissal or a request for changes runs the gate again and should do the same; neither was read after a green check.

The approver check runs only under GitHub Actions on a `pull_request` or `pull_request_review` event, with `GITHUB_TOKEN` and `pull-requests: read`. Any failure leaves the change failing, with a warning under Actions and silently elsewhere (`cmd/throcken/gate_verify.go:130-132`, `cmd/throcken/gate_approve.go:39-92, 222-275`).

<a id="signed-head-keeper-approval"></a>

### Signed project owner approval

The project owner can pass a PR that changes Tier 3 paths by signing its head commit with an SSH key. This covers every Tier 3 path of section 5: repo-listed paths such as `gate/`, `.github/workflows/`, and the control paths `.throcken/` (except for `.throcken/hive/`, so `.throcken/control/` included), `.gitlab-ci.yml`, `.devcontainer/` and the Go dependency inputs `go.mod`, `go.sum`, `go.work`, `go.work.sum` and `vendor/`. On those paths, and only there, the gate drops `tier3` and `outside_lease` findings and warns `Tier 3 paths approved by the Head Keeper's signature on head commit <12 hex>` (`cmd/throcken/gate_commits.go:136-158, 269-273`, `cmd/throcken/gate_verify.go:246-262`; test `TestSignedApprovalPassesProtectedClasses`, `cmd/throcken/gate_sign_test.go:90`). A path under `.throcken/hive/` is not Tier 3; it still needs the project owner's review or comment above.

To sign, the project owner adds a commit on top of the reviewed head and pushes it:

```
git -c gpg.format=ssh -c user.signingkey=<path to the key>.pub \
  commit --allow-empty -S -m "T-<id>: Head Keeper approval"
```

The subject binds the task like any other commit (section 2); a `Head Keeper: ` subject fails the lease check. The push moves the head, so the gate runs again on its own, and no re-run is needed.

The signer file is `.throcken/control/allowed_signers`, in the `ssh-keygen` allowed_signers format, holding the project owner's key under the project owner's login as its principal:

```
<head keeper login> ssh-ed25519 AAAA...
```

The rules:

- **Exact head.** Only the signature on the PR head commit counts. A signature on an earlier commit does not, so a push after signing voids it unless the new head is signed too. The signature covers the whole commit object, its tree and its parents (`cmd/throcken/gate_sign.go:78-149`; test `TestSignedApprovalFailsClosed`, `cmd/throcken/gate_sign_test.go:153`).
- **Signer file from base.** The gate reads the file from the PR base commit with `git ls-tree` and `git cat-file`, writes it to a temp file and passes that path to `ssh-keygen`. It never reads the file from the head tree or the worktree, so a PR that adds or edits its own `allowed_signers` gains nothing. A missing file, or one that is not a regular file under 64 KiB, gives no pass (`cmd/throcken/gate_sign.go:151-184`).
- **Only the project owner's key.** The gate runs `ssh-keygen -Y verify -f <base allowed_signers> -I <Head Keeper> -n git -s <signature>` on the signed payload, where the project owner is the first entry of `gate.approvers` in the base config, matched case-sensitively against the file's principals. A key the file lists for any other principal, a key it does not list, a bad signature and an unsigned head give no pass (`cmd/throcken/gate_sign.go:36-76`). With no `gate.approvers` there is no project owner and no signature counts.
- **No Quorum input.** The gate does not fetch or read `refs/throcken/quorum/*` or the Quorum registry (test `TestSignedApprovalIgnoresQuorumRefs`, `cmd/throcken/gate_sign_test.go:260`). It adds no Go dependency; it shells out to `ssh-keygen` (D-372, Q-T054-1; test `TestSignedApprovalAddsNoDependency`).
- **Everything else still applies.** Every commit must bind a task whose claim names the PR branch; symlinks, submodules and case differences fail; the decisions check runs on its own; under a `light` claim a Tier 2 path fails (test `TestSignedApprovalKeepsOtherChecks`).

When the head is signed but the signature does not count, the gate warns `no Head Keeper signature counts for head commit <12 hex>: <reason>` and leaves the findings failing. An unsigned head adds no warning. The check needs no GitHub token or event, so it runs the same off Actions. It needs an `ssh-keygen` with `-Y verify` on the runner's `PATH`; without it no signature counts. A repository in SHA-256 object format uses the `gpgsig-sha256` header.

## 7. Trailers

The `Throcken-Ticket`, `Throcken-Risk-Tier` and `Throcken-Verdict` trailers in the last paragraph of the PR description are compared with the tasks the commits bind and the tier the changed paths need. A mismatch is a warning only and never changes the exit code (`cmd/throcken/gate_trailers.go:27-104`, `cmd/throcken/gate_approve.go:206-218`). The trailers reach `git log` only if your merge message includes the PR description.

Names from before the rename are no longer read on a pull request: a `Waggle-Ticket` commit trailer binds no task, the `Waggle-` trailers in a PR description are ignored, and a `waggle-approve <head>` line approves nothing (section 6). v0.2.0 is the last release whose gate reads them; every release after it does not. History already on the default branch keeps its meaning: scoring, release records and quorum still read the old commit trailer there (tests `TestScoreReadsLegacyTicketTrailer`, `TestBindingRunReadsLegacyTicketTrailer` and `TestQuorumMergedReadsLegacyTicketTrailer`). The gate's own side is `TestGateIgnoresLegacyNames`.

## 8. The decisions log

`.throcken/hive/DECISIONS.md` accepts only pure appends of well-formed entries, judged on the net change from the merge-base to head. Intermediate commits are not inspected (`cmd/throcken/gate.go:81-129, 147-158`). A log at the old path, `.waggle/hive/DECISIONS.md`, is not read: the check fails when the base or the head holds one, and its message names `throcken migrate` (`decisionsPaths` and `readLog` in `cmd/throcken/gate.go`; test `TestGateDecisionsRefuseTheOldPath`). A repository that has not moved yet moves it with v0.2.0 first.

## 9. Output and exit codes

Exit 0 pass, 1 check failed, 2 usage, 3 git or I/O error. No override flag exists; an override is an admin merge that bypasses the required check (`cmd/throcken/gate.go:22-28, 51-56`). Under GitHub Actions each finding is an `::error::` or `::warning::` annotation, otherwise a `<check>: FAIL: <message>` or `<check>: warning: <message>` line; a passing check prints `<check>: ok` (`cmd/throcken/gate_verify.go:65-94`). In every finding line, plain or annotation, a path, subject or reason has `%`, carriage return, newline, tab and backslash written as `%25`, `%0D`, `%0A`, `%09` and `%5C` (an annotation property also encodes `:` and `,`), so none of those bytes reaches the output raw (`cmd/throcken/gate_verify.go:32-33`; test `cmd/throcken/gate_encode_test.go`). `verify` runs leases, tiers and decisions and exits with the worst code (`cmd/throcken/gate_verify.go:172-181`).

`throcken gate verify --counts <path>` also writes a small JSON file at `path`: `{"failed":{"binding":0,"decisions":N,"leases":N,"tiers":N},"schema":1,"would_fail":{...}}`, keys sorted. The numbers count non-warning findings per check (`decisions` is 0 or 1; `binding` is always 0, as binding failures are counted under `leases`). Under `gate.mode: open` the counts are in `would_fail` and `failed` is all zero; under `guard` and `hold` it is the reverse. The file holds no path, message, SHA, login, branch or ticket name. Without the flag nothing is written, and the exit code and printed lines do not change. On a gate error (exit 3) no file is written, so the counts are omitted, never guessed. A write failure prints one `gate: warning: cannot write counts file: <reason>` line to stderr and leaves the exit code unchanged. The Action passes `--counts` in `verify` mode, and the template uploads the file as the `throcken-gate-counts` artifact, kept 7 days (`cmd/throcken/gate_counts.go`).

## 10. Limits and known bypasses

- **L1, who can use a claim.** A commit's task is whatever its subject, trailer or branch names, and the claim's branch list is the only tie to the PR. So anyone who can push to a branch a claim names can add commits under that claim (same-repo branches are writable by every repo writer unless protected). A claim with no list fails every bound commit with `<id>: claim names no branch; renew it with throcken claim --branch` until it is renewed and the check re-run (`cmd/throcken/gate_commits.go:404-407`). Only printable ASCII branch names can be listed (`internal/comb/backend.go:524-544`), so a PR head with a non-ASCII name never matches and always fails. A re-claim after expiry resets the list (`internal/dispatch/claim.go:58-60`). The PR-body `Throcken-Ticket` trailer only warns on a mismatch. Mitigation: protect claimed branches or keep one writer per branch, and have reviewers check that the named task is the one assigned.
- **L2, required check.** The gate binds only on PRs that must pass `verify-leases-and-tiers` on a branch that requires PRs. A merge that skips PRs skips the gate. GitHub documents rulesets for GitHub Team and GitHub Enterprise plans; check your plan's page for your repository ([about rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets)). The rules are "Require a pull request before merging" and "Require status checks to pass before merging" ([available rules](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets)).
- **L3, who writes leases.** Anyone who can push `refs/throcken/claims/*` can write a lease and its branch list, an agent running with your git credentials included; an agent that can run `throcken claim` can name its own branch. The gate does not check who wrote a claim or when (`cmd/throcken/gate_commits.go:364-387`). So a person or the orchestrator writes the claim, with its branch list, before the work starts and never from the agent's credentials. Contributors without push access to the base repository, fork PRs included, cannot write claims; a maintainer writes the claim for them with an `<owner>/<repo>:<branch>` entry, and the gate reads the base repository's claim refs for every PR (`internal/scaffold/templates/throcken-gate.yml.tmpl:29-30`, `gate/action.yml:37-41`).
- **L4, expired claims pass** with a warning (`cmd/throcken/gate_commits.go:379-382`) and keep their branch list until renewed or released, since the branch check still runs on them (`:383`). An expired claim with no list fails closed on a known head with the renew hint (`:404-407`).
- **L5, workflow self-edit.** A PR that edits the gate workflow runs its own copy under `pull_request`. Mitigation, not a fix: code-owner review on `.github/workflows/**`, which binds only with the ruleset's "Require review from Code Owners" on, or an organization ruleset that requires the workflow. The PR's copy runs either way, and it can forge the check (L11). Code-owner review makes a code owner review the change before that PR merges. It does not cover a workflow on another branch (L11). Since 8 December 2025, `pull_request_target` always runs the default branch's workflow file, so a PR cannot change the copy that runs under that event. The workflow does not use it, because the gate would then also need a separate path for reviews, and moving would not close L11. Under `pull_request_target` the gate fails every bound commit (`cmd/throcken/gate_approve.go:39-42`, `cmd/throcken/gate_verify.go:148-155`, `cmd/throcken/gate_commits.go:392-418`), and the workflow's job condition does not run it there at all (`internal/scaffold/templates/throcken-gate.yml.tmpl:16`).
- **L6, admin bypass** merges skip the gate: the gate has no override flag, and an override is an admin merge that bypasses the required check (`cmd/throcken/gate.go:51-56`).
- **L7, trailers** are author text and prove nothing; the gate only warns on them (`cmd/throcken/gate_trailers.go:23-27`).
- **L8, approvers.** An agent holding a listed approver's token can approve. One holding the project owner's token can also pass changes under `.throcken/hive/`, which steer every later agent. A renamed and re-registered login counts. Anyone holding the project owner's SSH signing key can sign a head and pass Tier 3 paths, CI and the gate itself included; keep that key off agent machines, and change `.throcken/control/allowed_signers` at base to revoke it. Off Actions the approver check never runs (`cmd/throcken/gate_verify.go:130-132`, `cmd/throcken/gate_approve.go:236-238`).
- **L9, decisions log** is judged on net change only (`cmd/throcken/gate.go:147-158`). No claim can lease `.throcken/` (`internal/comb/backend.go:458-462`), so an append merges only with the project owner's approval at the head commit and a re-run (section 6), with an admin merge, or with a forged check (L11). The approval never passes a change that is not a pure append.
- **L10, version skew.** A hand-written workflow pinned to an older Action that meets a newer key inside the `forge`, `leases` or `gate` section of the base config exits 3, because the parser rejects an unknown key in those sections with `unknown key` and the gate reports any config error as exit 3 (`internal/config/config.go:164, 185, 218`, `cmd/throcken/gate_verify.go:240-242, 160-169`). A newer value in a known key exits 3 the same way, through `validate` (`internal/config/config.go:386-443`, for example a future `forge.merge_strategy` value). An unknown top-level section is ignored, so a newer section does not break an older Action (`internal/config/config.go:138-224`, `internal/config/config_test.go:255-260`). A newer CLI writes claims with a branch list that an older Action ignores (an optional field of the claim, `internal/comb/backend.go:88, 121-123`). An older CLI that renews such a claim drops the list, as does any tool that writes a claim ref without `branches`, so every bound commit then fails with `<id>: claim names no branch; renew it with throcken claim --branch` until a newer build renews it and the check is re-run (`cmd/throcken/gate_commits.go:404-407`). A gate built before the project owner rule (section 6) fails every change under `.throcken/hive/` whoever approved, so a repo on the pinned Action gets the rule only after its pin moves past it. A gate built before v0.1.3 counts a plain approving review at the head. From v0.1.3 a review counts only with its `throcken-approve <head>` line, so a repo gets that stricter rule when its pin moves to v0.1.3 or later, and a plain Approve then stops counting (it fails closed with a warning). Run `init` and `upgrade` from a pushed or released build: an unpushed commit renders an Action ref that fails at job setup, and a module build pins by tag and warns (`internal/scaffold/init.go:159, 426-440`).
- **L11, the required check can be forged.** A workflow on any branch can declare `actions: write` and `checks: write`, delete the gate's failing run and post a passing check of the same name. Deleting removes the failing check run from the commit; a post alone does not clear a failure, and a workflow token cannot edit one. The PR then merges with no admin rights. That covers changes under `.throcken/hive/` too: where the project owner's approval and a re-run would pass one, a forged check passes it with neither. It covers Tier 3 paths the same way: a forged check merges a change to `gate/`, `.github/workflows/` or `.throcken/control/` with no project owner signature. The signed approval (section 6) removes the need for an admin bypass on those paths when the gate's own check runs; it does not stop a forged check, and the rules below still apply. A repo gets the signed approval only after its pinned Action moves past the build that added it, and only once `.throcken/control/allowed_signers` is on the base branch. The PR's own job, another open PR's workflow and a workflow on a plain branch each reached a mergeable state against a test workflow using `pull_request_target`, and one such PR was merged. Against a test workflow with today's `pull_request` job, the plain-branch form ran and GitHub reported the PR mergeable; with several failing runs each would need deleting, which was not run. A token that could both delete Actions runs and write commit statuses, using no workflow file, deleted the run and posted a commit status of the required name, and the PR was mergeable on a rule not bound to an app. This was shown with test workflows, not with the real gate.

  Three things help, and none is complete alone. **Bind the check to GitHub Actions.** On a test rule this kept the status route blocked. It did not stop a workflow, whose check comes from GitHub Actions too. **Limit agent credentials** to Contents and Pull requests, with no Workflows, Actions or Commit statuses permission; a classic token with `repo` already reaches Actions and commit statuses. A token with Contents write alone was refused a new workflow file, but it pushed a copy of one already on another branch, and the copy ran with its own write token, so this holds only while no attack workflow exists on any branch. No test ran a token with Pull requests write added. **Require a review.** With one approval required, a forged pass left the PR blocked and a merge with no admin rights was refused. That keeps a person in the merge; it does not protect the check. An approver may see a forged green check, and a check can be forged after the approval, with no new push, so stale dismissal does not fire and an approval must not rely on the check still failing. That order was not run. Keep "Allow GitHub Actions to create and approve pull requests" off: GitHub documents that setting for this, and no test ran it on.

  `throcken doctor` does not check that the check is bound to an app: its required-check probe matches the check by name only (`internal/forge/probe_github.go:101-128, 148-157`).
- **L12, merge queues.** The workflow has no `merge_group` trigger (`internal/scaffold/templates/throcken-gate.yml.tmpl:5-9, 16`), and a gate run outside a PR event fails every bound commit (`cmd/throcken/gate_verify.go:130-155`, `cmd/throcken/gate_commits.go:392-418`). A repo that merges through GitHub's merge queue is unsupported and untested. `throcken doctor` does not detect a merge queue.

## 11. Config reference

`.throcken/control/config.yaml`, as `throcken init --gate-only` seeds it (`internal/scaffold/templates/gate-config.yaml.tmpl:9-19`):

- `throcken.pin`: the Throcken build the repo runs, a release tag or a 40-hex commit. Change it only through `throcken upgrade`. The commit of `throcken upgrade --pr` is a `Head Keeper: ` maintainer commit (section 2) that merges with an admin bypass, and its decision entry is a separate `throcken decide` step after the merge.
- `forge.provider`: `github`. `forge.remote`: `origin`; claims are pushed to this remote and the gate fetches them from it.
- `gate.mode`: `guard`, `open` or `hold`, as `throcken init` seeds it (section 12). `guard` and `hold` fail the check on a lease, tier or decision finding; `open` reports those findings as warnings and passes, for a solo repo (T-076). A broken base config, a git error or a range too large to check fails in every mode (D-382). Raising the mode later is a Tier 3 config change.
- `gate.protected_paths`: comma separated repo-relative paths whose change fails the check unless a listed approver's approval and a re-run pass it, or the project owner's signature on the head commit does (section 6), or an admin bypasses (L11).
- `.throcken/control/allowed_signers` (a separate file, not a config key): the project owner's SSH key in `ssh-keygen` allowed_signers format, read from the base commit (section 6).
- `gate.approvers`: comma separated GitHub logins, without `@`.

The gate reads `gate.protected_paths` and `gate.approvers` from the config at the PR base, never from the head tree (`cmd/throcken/gate_verify.go:265-303`). A key the running build does not know inside the `forge`, `leases` or `gate` section makes the parse fail, and the gate exits 3 (`internal/config/config.go:164, 185, 218`; L10). Tests cover an unknown key under `leases` and under `forge` (`internal/config/config_test.go:180-181`); no test covers an unknown key under `gate`. A top-level section the build does not know is ignored (`internal/config/config_test.go:255-260`). `forge.merge_strategy` also exists (`up_to_date` by default); the value `native_queue` only makes `throcken doctor` skip the up-to-date check and print an informational `merge-queue` finding marked unknown (`internal/forge/probe_github.go:66-73`, `internal/config/config.go:31, 127`). It does not make the gate run in a merge queue (L12).

## 12. Install and `throcken doctor`

`throcken init --gate-only` writes `.github/workflows/throcken-gate.yml`, `.throcken/control/config.yaml` and `.throcken/hive/DECISIONS.md` (`internal/scaffold/init.go:414-418`). It refuses any forge but `github` (`:423-425`) and a build that has neither a clean commit stamp (a `vcs.revision` with `vcs.modified` false) nor a release tag, with `this build has no commit or release tag to pin the gate Action to` (`:106-159, 164-165, 448-451`); it does not check that the commit was pushed (L10). It prints `Gate initialized. Next: commit .github/workflows/throcken-gate.yml, .throcken/control/config.yaml and .throcken/hive/DECISIONS.md, then require the check verify-leases-and-tiers on your default branch.` (`cmd/throcken/main.go:58-65`).

`throcken init` (full or `--gate-only`) seeds `gate.mode` (T-080). `--mode guard|open|hold` sets it. Without `--mode`, when stdin is a terminal, init asks `Is this a solo repo, where you are the only one who merges?` with `[y/N]`: only `y` or `yes` (any case) writes `open`, and anything else, an empty line or end of input writes `guard`. With no terminal (a pipe, a file, the null device, CI) it asks nothing and writes `guard`, so every install that did not opt in starts in `guard` (D-382). An unknown `--mode` is a usage error (exit 2) before anything is written. When `.throcken/control/config.yaml` already exists, init does not ask, never changes its `gate.mode`, and with `--mode` prints `[note]   .throcken/control/config.yaml exists; --mode does not change its gate.mode` (`cmd/throcken/init.go`).

Build `throcken` from a clean clone of a pushed commit, checked out at `<commit-sha>`, with `go build -o <path outside the clone>/throcken ./cmd/throcken`. Do not build into the clone root: the untracked binary makes the next build stamp a modified tree, and `init --gate-only` then refuses (`internal/scaffold/init.go:448-451`).

The install PR changes `.github/workflows/` and `.throcken/`, so it fails its own gate. If a rule already requires the check, it needs an admin merge (section 5).

`throcken doctor [--repo <dir>] [--no-write]` (`cmd/throcken/doctor.go:29-33`) reports three required findings: `claim-refs` (can this clone push claim refs; it pushes two temporary refs under `refs/throcken/probe/` in one atomic push and deletes them, unless `--no-write`; `internal/forge/probe.go:38-42`), `required-gate` (a rule on the default branch requires `verify-leases-and-tiers`; `internal/forge/probe_github.go:168-185`) and `up-to-date` (branches must be up to date; `:187-204`). Exit 0 when every required finding is ok or skipped, 1 when one is missing or unknown, 2 usage, 3 when the config, forge or default branch is unreadable (`cmd/throcken/doctor.go:29-32, 89-97`). With no `forge.remote` it prints one line and exits 0 (`:84-88`). With no finding missing it closes with `No required setting above was found missing.` and a line that the required check can still be forged (L11). Three more lines are informational and never change the exit code (`internal/forge/probe_capability.go`, `cmd/throcken/doctor_hold.go`). `capability` says whether GitHub lets a rule require a check on the default branch: `required_check`, `none` (the rules read answered 403 with an upgrade message on a private repo) or `unknown`. It probes what the forge can do, never the plan name. `write-holders` counts the people with push access, at most 500 and never a login. `mode-fit` says which `gate.mode` fits the capability: `guard` where a check can be required, `hold` where none can, and a note when a project in `hold` mode could use `guard`. `throcken doctor` never changes the mode. On a project in `hold` mode whose repo cannot require a check, `required-gate` and `up-to-date` print `skipped`, and the `Enforcement:` line reads `advisory (hold parts not checked)`. `Enforcement: enforced` means only that `required-gate` and the merge strategy's rule (`up-to-date` by default) are ok. It does not read `claim-refs`. The command does not check that PRs are required, required reviews, code-owner review, or which app may post the check (L11).

## 13. The calling workflow

This example uses the current Action repository and placeholders for the two pins. `<commit-sha>` is the full commit of the Throcken build you installed from (for a release tag, `git rev-parse vX.Y.Z^{commit}`, since release tags are annotated; or `git ls-remote <repo> 'refs/tags/vX.Y.Z^{}'`). Prefer `throcken init --gate-only`, which generates the workflow. Older installers may still write the previous Action repository name. Source: `internal/scaffold/templates/throcken-gate.yml.tmpl`.

```yaml
# SPDX-License-Identifier: MIT-0
# throcken:managed: installed by throcken init; removed by throcken uninstall. Do not edit by hand.
name: Throcken Gatekeeper

on:
  pull_request:
    types: [opened, synchronize, reopened, labeled, edited]
  pull_request_review:
    types: [submitted, dismissed]
  push:
    branches: [main]

permissions:
  contents: read

jobs:
  verify-leases-and-tiers:
    if: github.event_name == 'pull_request' || github.event_name == 'pull_request_review'
    runs-on: ubuntu-latest
    permissions:
      contents: read
      pull-requests: read
    concurrency:
      group: throcken-gate-${{ github.event.pull_request.number }}-${{ github.event.pull_request.head.sha }}
      cancel-in-progress: false
    steps:
      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262 # v4.4.0
        with:
          fetch-depth: 0

      - name: Fetch claim refs
        run: git fetch origin 'refs/throcken/claims/*:refs/throcken/claims/*'

      - name: Find gate source on base
        id: src
        env:
          BASE_SHA: ${{ github.event.pull_request.base.sha }}
        run: |
          if ! git cat-file -e "$BASE_SHA^{commit}" 2>/dev/null; then
            echo "::error::base $BASE_SHA is not in the clone"
            exit 1
          fi
          if git cat-file -e "$BASE_SHA:cmd/throcken/gate.go" 2>/dev/null; then
            echo "present=true" >> "$GITHUB_OUTPUT"
          else
            echo "present=false" >> "$GITHUB_OUTPUT"
            echo "::notice::throcken gate source not on base; running the pinned gate Action"
          fi

      - uses: actions/setup-go@40f1582b2485089dde7abd97c1529aa768e1baff # v5.6.0
        if: steps.src.outputs.present == 'true'
        with:
          go-version-file: go.mod

      - name: Throcken gate
        if: steps.src.outputs.present == 'true'
        env:
          BASE_SHA: ${{ github.event.pull_request.base.sha }}
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
          GITHUB_TOKEN: ${{ github.token }}
        run: |
          # The checker is built from the base revision, never from the PR head.
          # Repos without the gate source on base run the pinned gate Action instead.
          git worktree add --detach "$RUNNER_TEMP/gate-src" "$BASE_SHA"
          (cd "$RUNNER_TEMP/gate-src" && go build -o "$RUNNER_TEMP/throcken" ./cmd/throcken)
          # A base older than T-107 has no --counts flag and would exit 2 on it.
          counts=()
          help=$("$RUNNER_TEMP/throcken" gate verify --help 2>&1 || true)
          case "$help" in
            *-counts*) counts=(--counts "$RUNNER_TEMP/throcken-gate-counts.json") ;;
          esac
          "$RUNNER_TEMP/throcken" gate verify --base "$BASE_SHA" --head "$HEAD_SHA" "${counts[@]}"

      - name: Throcken gate (Action)
        if: steps.src.outputs.present == 'false'
        uses: throcken-sh/throcken/gate@<commit-sha> # throcken.pin <commit-sha>
        with:
          base-sha: ${{ github.event.pull_request.base.sha }}
          head-sha: ${{ github.event.pull_request.head.sha }}
          token: ${{ github.token }}

      - name: Upload gate counts
        if: always()
        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2
        with:
          name: throcken-gate-counts
          path: ${{ runner.temp }}/throcken-gate-counts.json
          if-no-files-found: ignore
          retention-days: 7
          overwrite: true

  # Optional. Writes a gate-run release record for each task that lands on the
  # default branch with a live claim and no record. It needs push rights to
  # refs/throcken/receipts/*. Delete this job and the push trigger to skip it;
  # the verify-leases-and-tiers check does not depend on it.
  gate-receipt:
    if: github.event_name == 'push' && github.ref == format('refs/heads/{0}', github.event.repository.default_branch)
    runs-on: ubuntu-latest
    permissions:
      contents: write
      pull-requests: read
    concurrency:
      group: throcken-gate-receipt
      cancel-in-progress: false
    steps:
      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262 # v4.4.0
        with:
          ref: ${{ github.sha }}
          fetch-depth: 0

      - name: Throcken gate receipt
        uses: throcken-sh/throcken/gate@<commit-sha> # throcken.pin <commit-sha>
        with:
          mode: gate-receipt
          before: ${{ github.event.before }}
          after: ${{ github.event.after }}
          token: ${{ github.token }}
```

The Action takes the inputs `mode`, `base-sha`, `head-sha`, `before`, `after` and `token`. `mode` is `verify` by default. The SHA inputs default to the event's values and `token` to `github.token`. It builds the gate from its own pinned tree with the module proxy off and fetches claim refs. In `verify` mode it runs `gate verify --base --head --counts` with no `--branch`, and its inputs and exit codes are the same as before. In `gate-receipt` mode it runs `nectar gate-receipt --before --after --actor` (section 14). Any other `mode` exits 2 (`gate/action.yml`).

## 14. Release records written by the gate run

A release record (a receipt) says that a task landed on the default branch, who owned the claim and who approved the PR. The gate itself never reads one: `verify-leases-and-tiers` does not fetch or depend on them.

- **Writers.** `throcken release` writes a record when the owner releases a claim. The `gate-receipt` job in the calling workflow (section 13) writes one for a task whose owner never released, which is the common case for fork contributors and for a claim that expired.
- **Trigger.** A push to the default branch. The job passes the push event's `before` and `after` commits and the pusher's login (`github.actor`) to `throcken nectar gate-receipt`. For each first-parent commit in that range that binds to a task (section 2), has a live claim and has no record yet, it appends one record with `source: gate_run`. It does not release or change the claim. A commit with no live claim gets no record.
- **Token.** The job runs with job-level `contents: write` and `pull-requests: read` on `github.token`. The write permission is for the record ref only. The job checks out the pushed commit, never PR code, and builds the pinned Action's own tree.
- **Who needs which right.** The token must be allowed to push `refs/throcken/receipts/*`. A ruleset or push restriction that blocks that ref makes the job fail and the records are not written. The required check is unaffected.
- **Opting out.** Delete the `gate-receipt` job and the `push` trigger. A repo whose default branch is not `main` changes `branches: [main]` to its branch name.
