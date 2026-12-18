# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-18, session 256 (**F1 PASS-F1-RETRY5**,
tester 255 PASS; ADR-0054 accepted+D3; retry-5 fetcher+join-repair).
Scribe close. Detail: `.openhands/memory/log/2026-12-18-256-f1-close.md` (prev 230: `.openhands/memory/log/2026-12-15-230-f14-close.md`).

F1 (tombstone delete/revive propagation): delete direct-class max
snake-a 64.6s (<=90 ratified bound), fleet max 105.7s, exactly-1
round-deleted/peer, no re-offer; revive 10/10 <=44.3s different-bytes,
ZERO post-PUT second-deletes, per-peer totals deploy0/others1; storm:
head-change fires 0 fleet-wide, join-repair <=2/peer/130s, roster
<=2/peer reported (p1:2 p3:2 p4:1), RSS/fd flat delta0; Layer1 6/0.
Evidence `/tmp/wp7-evidence/F1-retry5/` (+ F1-ADR0054, F1-retry1,
F1-retry2, F1-d7 prior rounds).

Mechanisms: ADR0054 Deleted projection + D3 lineage predicate (D1),
D2.2-retry2 lineage/blob gate, arm-a StartSync-on-marker (232), D4
emission dedup, D5 join/publish budget split, D6 pending-pull emission
suppression, D7 sig term REVERTED + join-tick repair fire,
CarrierFetcher per-peer remote-head read (`GET /peer/doc/entries`,
local fallback).

**WP-7 tail:** F5/F11/F12/F13 remain; planner order per STATUS. F1 closed.

OPEN: roster-flap residual p1-p4 (<=2/129s, hysteresis follow-up
optional); same-bytes revive refusal pull.go:139-141 (ADR0050
pre-existing); `scripts/dev check` snake B/C/D staleness hole;
meshread.go local-head same-shape (out of fence).

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Fleet: peer 680a00927722ef4f534ae4c5ec8b8674 / iroh
d47a05341e8ee0d3f9ad00b53e186ee9, 0 stale, 9/9. No tag/release/push; `main` untouched.

**Next free session: 257** (F5 planner per STATUS order).
