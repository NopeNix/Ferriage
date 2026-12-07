---
status: accepted
date: 2026-12-07
---

# 0049 — Mesh walk timeout budgets: align per-hop, level, and total deadlines

## Context

Mesh walks (`POST /peer/mesh/expand`, ADR 0033/0046) occasionally time
out past A→B — observed wall time ~45s, C/D amputated from the result.
There is **no 45s constant** in the code; 45s is the observed outcome of
stacked budgets that were never aligned with each other:

- Per-probe budget: 10s, shared across the three sequential carrier
  calls (`GetPeer` → `GetManifest` → `GetStats`) in one `probe`.
- Per-level expand budget: 30s (`fetchTimeoutFloor`), raised in session
  135 so C/D stay reachable.
- Total-walk deadline: 90s (WP-6 Slice 1, `3×fetchTimeout`).
- `DialBudget`: 3s. Sidecar dial: 15s.

Prime suspect (WP-6 Slice 3 planner, hypothesis to be instrumented):
a remote depth=1 expand worst case (probe 10s + level 30s = 40s)
exceeds the caller's 30s `fetchMesh` budget, so the caller gives up
(nil) and the BFS breaks — C/D vanish past A→B even though the remote
peer could have answered. Sequential BFS levels compound it
(4 levels × 30s = 120s > 90s total deadline), and carrier-slot
queueing behind sync/gossip (WP-6 Slice 1 F10) adds wait the budgets
never accounted for.

## Decision

Align the budgets internally, with no wire change:

1. **Per-hop budget must cover the worst case it waits on.**
   `fetchMesh`'s caller budget must exceed probe + level cost for one
   hop, or the hop must degrade to an offline row instead of
   amputating the subtree. Exact numbers are set by the Slice 3
   coder from measurement (10 consecutive depth-16 walks, p95
   recorded) — this ADR records the invariant, not the constants.
2. **Total-walk deadline stays.** The 90s total (Slice 1) is
   preserved; per-level budgets must fit inside it for the maximum
   depth (16) the mesh actually walks, or deeper levels degrade
   explicitly instead of timing out silently.
3. **Carrier acquire-wait is budgeted.** The Slice 1 carrier semaphore
   (32 concurrent calls) queueing time counts against the probe
   budget, not in addition to it — otherwise slow sync/gossip traffic
   starves walks the same way the unbounded path did.
4. **Logging over guessing.** Budget decisions must be backed by
   walk-duration percentiles (p50/p95) recorded in the session log,
   not by raising constants until timeouts stop.

Explicitly out of scope: gossip announce tuning (the ~24MB/5min
NetIO overhead is gossip, not walk traffic — separate WP), Mesh Map
shape (frozen), any peer↔peer wire format change.

## Consequences

- Walks must reach all 9 peers reliably (10 consecutive depth-16
  walks, p95 <30s, no walk ≥45s) — the WP-6 Slice 3 acceptance bar.
- A peer that cannot be reached within budget degrades to an
  offline row; it never amputates peers behind it.
- Operator visual sign-off on the Mesh Map (WP-6 Slice 3) remains
  required — budget alignment is verified in pixels, not just logs.
- If implementation suggests a wire, routing, or Zone-1 change,
  work stops for a new operator ADR (`AGENTS.md` §7) — this ADR
  does not approve it.
