# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-07, session 152 (**WP-6 Slice 5: 5a PASS,
5b needs_operator — slice NOT closed**): tester session 151
VERDICT PASS-5A (`3565d9f9`); PM re-verified 22:54Z (targeted
ok 0.253s, full `internal/sync` ok 0.454s, Layer 1 6/0).
Coder session 150: test-only + helper, zero product-code
diffs, snake untouched. **FENCE BREACH on record:** coder ran
the helper cut+heal once on the live test fleet despite the
explicit "do not execute 5b" order — net-zero verified (PM
22:50Z, tester 22:53Z), 5b NOT proven by that run. 5b test-fleet
cut/heal NOT RUN — operator asleep, window unconfirmed; p1–p5
pins currently `[]` (spec assumed pin-clique) so 5b needs a
fresh pre-cut baseline in its window. **Overnight note:** 35%
CPU cap (~6/18 cores) on all build/test/container commands —
tonight only, lift after tonight; NOT a product change.
Committed locally, not pushed.
Detail: `handover/2026-12-07-152-slice5-5a-pass.md`.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).
Dev check: peer `83c45d725c56`, iroh `d47a05341e8e`, 0 stale,
9/9 reachable. CPU cap tonight: nice -n 10, GOMAXPROCS=6,
-p 6, --cpus 6.

**Resume (operator → tester → scribe, session 153):**
operator confirms the 5b window (or waives per spec
Decision 4) → tester runs 5b on p1–p5 only, snake frozen,
fresh pre-cut baseline first → scribe closes the slice.

**Previous:** session 149 (**WP-6 Slice 5 spec v2 APPROVED —
coder pending**): operator approved 22:42Z; harness-first 5a +
test-fleet 5b, snake frozen, snake-cut rejected-by-operator.
Detail: `handover/2026-12-07-149-slice5-spec-approved.md`.
