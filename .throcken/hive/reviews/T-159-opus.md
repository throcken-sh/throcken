Guard (local Opus subagent) review at b85df33. `waggle dispatch` refused to run this guard (exit 3) because the brief is not on main yet; it is in #439.

Risk-Tier: 2. Verdict: pass. Must-fix: none.

1. `waggle claim` output is byte-identical. Both failClaims channels read ce.Error(), which is now heldClaimError.Error() = heldMessage(c), the same text as before. The code (already_claimed) and the exit (4) are unchanged. asClaimError matches *claimError first, so the longer error chain cannot reach the HeldError or ErrExists branches. retryCodes still uses ce.code. Takeover and release are unaffected.
2. A holder is set only for already_claimed with a non-nil Held. A Rule-only HeldError maps to bad_ref, with no holder.
3. No injection: Validate enforces holderPat (at most 44 bytes of [A-Za-z0-9-], plus an optional [bot]), and the holder also goes through clean in text and json.Marshal in JSON.
4. go build, go vet ./cmd/waggle and gofmt are clean. `go test ./cmd/waggle -run 'TestNext|TestClaim|TestRelease|TestScope'` passes, and the race run of TestNextRace and TestNextTriedHolder passes. G6 checks holder bob end to end through the real store.
5. No em or en dashes. Only four files change.

Nits:
- The docs Output paragraph still says `tried` is {key, code}.
- heldClaimError.Unwrap allocates a new HeldError on each call; harmless.

Queen's note: so that this PR needs no Head Keeper step, the docs/claims.md sentence moves to the records PR #439, which already needs his comment. The Output-paragraph nit is fixed there too. The next commit here only removes the docs line; the code is unchanged from the reviewed head.

