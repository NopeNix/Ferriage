---
date: 2026-12-23
session: 462
slug: consolepins-close
topics: [bff, console-pins, wsframe, keep-alive]
---

# 462 — CONSOLE-PINS slice 1 CLOSED (PM ruling on step 4)

Scribe close (records + commit of already-tested 455+459 diff + spec only; no product code by scribe).
Derived from PM session map + STATUS 454-462 chain + evidence dirs quoted there.

- 454 planner: spec WP-7-console-pins-bff-spec.md 809l frozen; BFF GET /api/console-pins + POST kill; NO ADR; resurrection race found.
- 455 coder: pins/index/pins.test 13/13 Layer1 7/0.
- 456 tester: Arm2 PASS; Arm1 step4 literal FAIL (attached stayed true).
- 458 finisher: P2 CLOSE_WAIT >=18s, P3 CLOSING 35s (filterClientFrames drops close).
- 459 retry1 (+wsframe): G close-frame drop hang, H FIN end-not-close CLOSE_WAIT; wsframe reports close+payload never forwarded; both paths detach+echo+end; pins.mjs untouched; 21/21 Layer1 7/0.
- 460 re-probe: R2/R3/R4/R5 PASS; R1 re-attributed: drawer-close=keep-alive hide (120/123, display:none, socket OPEN) attached:true CORRECT.
- 461 finisher2: B1 unpin ~1s PASS; B2 drawer-close control PASS; B3 GATE overview-unmount flips first poll.
- 462 close: DONE per spec 5-6 AS AMENDED BY PM RULING (step4 re-scoped to true detach: unpin/overview-unmount/kill/hard+graceful/join-replay). Hidden tabs correctly attached:true. Fleet EXIT0 bindir 66c1f76c estate 18 ahead14->15. Next 463 slice2 planner. OPEN slice2: keep-alive semantics + pins.ts migration; harness typing caveat 461; wsframe <=125B offset assumption.
