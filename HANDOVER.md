# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-08, session 158 (**WP-6 Slice 5i-A:
harness-green, NEEDS-WINDOW — slice NOT closed**): ADR 0050
accepted 2026-12-08 (ledger `BlobHash` + tombstone-arm
compare + `PublishOnce` doc-Delete emission, no wire change).
Coder session 156 implemented inside ADR fence (sync.go
+1 field, pull.go BlobHash arm + SHA fallback + 4-site
propagation, publish.go Delete emission, handler.go +1 line;
M3 untouched). Tester session 157 VERDICT NEEDS-WINDOW:
repro 2/2 PASS unskipped, full `internal/sync` ok, Layer 1
6/0, cargo 8/8, `TestLedgerWithoutBlobHashParses` green,
zero fleet commands, tripwire intact (snake a2/b2/c2/d1,
test `[]`). PM re-verified: repros ok 0.022s, sync ok
0.459s, diff inside fence, pins unchanged. **s5b-near:
LEAVE on p1-p5** (convergence control; removal = mesh
delete via unproven path). **Live re-proof still required**
(harness closes code ordering only — fake backend, single
peer, fix not deployed, pre-existing tombstones on old SHA
path). Committed locally, not pushed.
Detail: `handover/2026-12-08-158-5ia-harness-green.md`.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume (operator → tester → scribe, session 159):**
operator confirms the NEEDS-WINDOW window (PM asking
separately) → tester runs live re-proof on p1-p5 only,
snake frozen: fresh pre-cut baseline, cut via
`scripts/test-partition.sh`, `DELETE /stacks/` on origin,
9-min idempotency, s5b-far-equivalent absent on all 5 +
s5b-near present on all 5, Tier 1 `refresh-go` before/after
+ `scripts/dev check` hash table → scribe closes Slice 5.
Then 5i-B (Mesh Map verify).

**Previous:** session 152 (**WP-6 Slice 5: 5a PASS, 5b
needs_operator — slice NOT closed**): tester session 151
VERDICT PASS-5A (`3565d9f9`); FENCE BREACH on record
(coder cut+heal once on live fleet, net-zero verified).
Detail: `handover/2026-12-07-152-slice5-5a-pass.md`.
