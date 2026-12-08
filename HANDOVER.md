# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-08, session 161 (**WP-6 Slice 5 CLOSED:
5a+5b+5i-A PASS-LIVE+5i-B expected-view**): 5i-A live tester 159
PASS-LIVE (refresh-go 83c45d72→23589859 at 640deef, DELETE held
3m15s, 9m31s idempotency delta 0, snake byte-identical); 5i-B
tester 160 PASS-5IB-EXPECTED-VIEW (9/9 settled, depth0 6/6,
PNG 57160004…, baseline 3877de20… untouched). Delete-stick
root-caused M1+M2 fixed under ADR 0050; Mesh Map 6/9 expected-view.
Fence breach 150 stays on record. Slice 5 code at 640deef.
Detail: `handover/2026-12-08-161-slice5-close.md`.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume:** P6 fan-out is the next slice (per WP-6 scope fence,
its own spec/proof/rollback). Planner for P6 slice; next free
session 162. Fleet state: peer 23589859 / iroh d47a0534, 0 stale,
pins: test [], snake a2/b2/c2/d1, deploy 6. Push still
operator-gated; nothing pushed.

**Previous:** session 158 (**WP-6 Slice 5i-A: harness-green,
NEEDS-WINDOW — slice NOT closed**): ADR 0050 accepted + implemented
(coder 156), tester 157 NEEDS-WINDOW, live re-proof then pending.
Detail: `handover/2026-12-08-158-5ia-harness-green.md`.
