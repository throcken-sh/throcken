<!-- waggle-review v1 verdict=pass head=95cad1bd56183f5ec1304d498a756e14f48cc49a -->

Risk-Tier: 3

**Intent Summary:** the G12 acceptance race of T-145 section 6 (Q-T145-6), the Head Keeper's run before T-130 is dispatched, recorded here for T-138. The Head Keeper chose who runs it on 2026-11-29 (Orca item 11, event e3448): "Who runs the G12 race test against GitHub before T-130 builds? → An agent, with my gh login (recommended)".

**Run:**
- Date: 2026-11-29, about 8:02 AM Pacific Time, on the laptop, by the queen.
- Code: origin/main at 95cad1b (phases t-145 and t-145b merged).
- Remote: a private throwaway repository created for the run, `waggle-g12-race-20261129`, and deleted right after it.
- Command: `go test -race -count=1 -run 'TestRaceAgainstRemote$' -v ./internal/claims/store/` with `WAGGLE_CLAIMS_RACE_REMOTE` set to that repository's https URL. The test isolates HOME and global git config, so credentials reached git only through `GIT_ASKPASS`, from a 0600 file removed after the run. No credential was printed.

**Result: pass (12.26s).** Exactly one of 50 stores won `Create` on the same key (`user-13`, claim oid 4d6fd536d090). Each of the other 49 returned `*HeldError` naming that winner's oid and holder (the shared `raceOnce` assertion, the same as local G3). The test then released the claim. Only `refs/waggle/claim-log` was left on the remote before the repository was deleted.

**Not measured:** fetch by oid on GitHub and porcelain wording on GitHub (T-145 section 10). The race measures only the empty-lease atomic create.
