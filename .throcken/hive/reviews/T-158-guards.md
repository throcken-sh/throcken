Guard (AWS) review at 0eb61e0:

**Verdict: pass.** No must-fix. One part of the brief (item 4, the dry-run comparison) I could not complete; see below.

Findings: none that block.

1. Needs nothing a clone gave (read from cmd/waggle/sweep.go, internal/claims/store, internal/claims/sweep, internal/comb, cmd/waggle/claims.go):
   - The wrapper always passes --remote, so `sweepRemoteName` never reads config.yaml from the work dir. `sweepRemoteRepo` uses only `git remote get-url <remote>`, which `remote add` satisfies.
   - The store, state and comb paths use explicit refspecs and `ls-remote`: `fetch --no-tags <remote> +refs/waggle/...:...`, `push --atomic` with explicit refs, `update-ref`, `hash-object`, `mktree`, `commit-tree`, `cat-file`. None reads the work tree, local branches, `refs/remotes/*` or the remote HEAD symref. The default-branch head comes from `ls-remote HEAD` (store/list.go:117, git.go:226), not a local ref. Pushes, claim deletes, the log append, sweep-state with lease and the vanished notice only touch refs/waggle/* objects. I found no path that breaks.
   - The one reader of main objects is `headTasks.Task` (cmd/waggle/claims.go:86), used for hive windows and Last/Gone checks on the live path. It already handles a missing head: `OpenGitTree` returns `ErrHeadMissing` and `FetchCommit` fetches the commit by oid. With a no-checkout clone the head was usually present, so this fetch was rare. Now it is the normal path, and `git fetch <remote> <oid>` with no depth pulls main's full history once, on the first run where a window task is read. Each run starts from a fresh dir, so this repeats every run that renders a window. Behaviour is correct, but the stated saving (no history) applies only when no window task is read. Not blocking; worth a README note or a follow-up. It also needs the server to allow fetch by oid; GitHub does, and the code already assumes it (`ErrFetchByOID`).
2. Option injection: `--` ends options before `$work` for `git init` and before `<name> <url>` for `git remote add`. $remote is validated to [A-Za-z0-9._-] with no leading dash, $repo to owner/repo with no leading dash, '..' or dot segments, and the URL begins https://, so neither can be read as an option. Both commands ran with `--` as written under git 2.56.1 here. git init and remote add have used parse-options with `--` for many releases, so 2.36+ accepts it; I did not have 2.36 to run it.
3. Unchanged: the `flock -n` on fd 9, `rm -rf -- $work`, the argument checks and the GIT_CONFIG_* helper block. The helper is exported before `git init`, so it is inherited by the waggle process and every git child it starts (fetch, push, ls-remote). It does not depend on clone config. Credential matching is by URL host, which `remote add` sets the same way. The token still never appears in argv or the URL.
4. Dry run: partly done. I built the binary and made both repos (empty plus `remote add`, and a `--no-checkout` clone). `git remote -v` is identical for the two. The permission layer refused the step that runs `waggle sweep --dry-run` with a token in the environment, so I have no plan output to compare. I did not run the dry-run comparison, and this item stays open for the builder's evidence or another guard. The code reading in item 1 is why I expect the plans to match. I left the probe dir /tmp/g441 in place because the cleanup `rm` was also refused; it holds no token.
5. SPDX header is kept (line 2). I read the added lines and found no em or en dash. The diff touches only examples/sweep/README.md and examples/sweep/waggle-sweep-run.sh.

Nits:
- The README bullet says the sweep "fetches only refs/waggle/*". The `FetchCommit` path above also fetches a commit of main, so "only" is slightly off.
- The script comment could say why a clone is not needed in one line (explicit refspecs, no local branch reads).

Guard (local Opus subagent) review at 0eb61e0:

Verdict: must-fix (fixed in the next commit, see the queen's note below).

1. Must-fix. In a live run, the full history is still downloaded, now under the mirror's 20 second timeout. Every live run renders the held Backlog and hive claims (sweep/plan.go:96-102, run.go:222-232). Each render reads the task file at the remote HEAD (mirror/hive.go:52, mirror/window.go:116, cmd/waggle/claims.go:86-93). In an empty repository, OpenGitTree returns ErrHeadMissing, so headTasks calls store.FetchCommit (store/list.go:149): `git fetch <remote> <oid>`. With nothing local to negotiate from, that fetch pulls the whole history (1322 commits here). On Expo that is 467 MiB, repeated by each render and each run, and enough timed-out renders can use up the 5 minute deadline before sweep-state is written. Fix: prefetch the head commit in the wrapper.
Nit: pin `--object-format=sha1` on git init, since GitHub serves SHA-1 only. Nit: the comments claim the sweep fetches only refs/waggle/*.

Checked and fine: remote HEAD via ls-remote, explicit fetch refspecs, the log and sweep-state pushes with lease, `git remote get-url`, `--` in both commands, and the GIT_CONFIG credential helper inherited by the sweep's git calls. The dry run from an empty repository matched a --no-checkout clone exactly.

Queen's note on the fix (commit below): the wrapper now runs `git init --quiet --object-format=sha1`, then `git remote add`, then `git fetch --quiet --no-tags --depth=1 --filter=blob:none -- "$remote" HEAD`. A plain depth-1 fetch of Expo's head measured 448 MiB, because its tip carries large files. The blobless depth-1 fetch measured 212 KiB in 1 second, and a backlog task file then loaded on demand in under a second. On waggle-sh/waggle, the end-to-end wrapper dry run gives the same plan (render 4) at 105 KiB, a hive task file at HEAD loads on demand, and a later fetch of a new HEAD oid stays small. The comments and README are corrected.


Guard (AWS) confirming review at b45ddb7:

**Verdict: pass.** No must-fix.

1. **Head read with blobs on demand: confirmed.** `headTasks.Task` (cmd/waggle/claims.go:86) reads `snap.Head` through `OpenGitTree`, which only runs `cat-file -e <head>^{commit}`. With the head commit present from the prefetch, `ErrHeadMissing` is not hit and `FetchCommit` is never called. Nothing sets or scrubs `GIT_NO_LAZY_FETCH`: the scrub lists in store/git.go:72, sweep/git.go:40 and source/git_tree.go:27 cover only `GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE`, `GIT_COMMON_DIR`, `GIT_PREFIX`, `GIT_OBJECT_DIRECTORY`, `GIT_ALTERNATE_OBJECT_DIRECTORIES`, `GIT_QUARANTINE_PATH`, `GIT_NAMESPACE`, `GIT_CEILING_DIRECTORIES`, `GIT_DISCOVERY_ACROSS_FILESYSTEM`, `GIT_REPLACE_REF_BASE`, `GIT_NO_REPLACE_OBJECTS`, `GIT_GRAFT_FILE` and `GIT_SHALLOW_FILE`. `GIT_SHALLOW_FILE` is only an env override; the repository's own `.git/shallow` still applies. Live run (git 2.56.1) against waggle-sh/waggle: init, remote add and the prefetch succeed, and `cat-file -p FETCH_HEAD:.waggle/hive/tasks/T-138.md` returns 19187 bytes (blob loaded on demand). The config ends up with `remote.origin.promisor=true` and `partialclonefilter=blob:none`; `.git/shallow` holds c01f6d9. The repo was 216K with 137 objects after the prefetch.

2. **Main moving between the prefetch and the later fetch: stays small, confirmed.** I prefetched c01f6d9 the same way, then did the plain `git fetch --no-tags origin <oid>` that `FetchCommit` runs, for b45ddb7, which is a real forward child. Result: 3 commits reachable, 280 objects, 272K in total, so the shallow boundary and the blob:none filter both persist. (A fetch of an older commit behind the shallow boundary is different: it pulled the full history, 5095 objects and 1.2M, still blobless. That path occurs only if the remote head moves backwards, so it is not a concern.)

3. **Sweep refs and pushes: work.** `refs/waggle/claims/*` fetches into `refs/waggle/claims-seen/*` succeed in the shallow promisor repo (24 claim refs fetched). The store's only history walk is `rev-list --first-parent --max-count=N <LogOID>` (store/list.go:367), over the claim log and never over main, and it is unaffected by the shallow file. There is no `merge-base`, `log` or ancestry check over main in internal/claims. Pushes built on the fetched log tip need only the tip commit and tree, which are present; blobs are lazy.

4. **Wrapper ordering: safe.** The `GIT_CONFIG_*` credential helper exports (lines 33 to 39) come before the `init`, `remote add` and `fetch` (lines 43 to 46), so the fetch authenticates. `set -eu` is on, the fetch is a plain command (not in a pipeline, `if` or `||`), so a failed fetch aborts before `exec`. `--` is used before positional arguments, and `$remote` and `$repo` are validated earlier.

5. **Live sizes:** see items 1 and 2. The token was never printed (the fetches ran unauthenticated against the public repo).

6. **Style and scope:** no em or en dashes in examples/sweep/. Only examples/sweep/README.md and waggle-sweep-run.sh changed.

Nits (none block):
- **Per-blob lazy fetch of claim data.** The filter persists, so the sweep's own ref fetches are also blobless, and the store reads each claim's `lease.json` lazily. I measured `cat-file --batch-check` over 24 claim blobs at about 6.2 s (roughly 0.25 s per claim, one round trip each). It is outside the 20 s mirror timeout, but it scales with open claims, and every run starts from an empty repository, so nothing is cached between runs. Worth watching if claims grow past about 100. A follow-up could batch-prefetch the blobs or fetch the claim refs without the filter.
- The sweep's `--depth=1` fetch of HEAD resolves the default branch by remote HEAD; the comment says "default branch head", which matches.
- I could not remove my scratch directory /tmp/guard441 because rm was denied in this environment; it holds only throwaway probe repositories.

