---
date: 2026-12-05
session: 134
slug: snake-expands
topics: [mesh, snake, expand-cap, fetchtimeout, multi-hop]
---

# Session 134 — snake finally expands (dev→A→B→C→D) + 180s fetchTimeout

## Landed (committed locally, NOT pushed)

- `MeshExpandDecodeLimit` 2MB → 16MB; merged-row history trim to 12
  samples (`nestedHistoryCap`); BFS `nextFrontier` populated so merged
  peers walk the whole chain; carrier `roundTripEx` explicit-budget
  flag (old `budget == c.timeout()` crushed the 30s expand budget to
  2s); `fetchTimeout` floor 30s → 180s (depth-3 = 31s, depth-16 needs
  180s under fan-out load). Two new meshread tests. Layer 1 6/0.

## Verified live

`curl :18080/peer/mesh?depth=16` → 9 peers: p1–p5 + snake-a (direct)
+ snake-b via A + snake-c via B + snake-d via C, all reachable
(~153s). The Mesh Map on :8435 should now draw the full chain.

## Still open

- **S3 (D→dev file)**: D's doc ns (`1c6e3436…`) ≠ dev's fleet ns
  (`60697fd5…`) — no file sync across the snake.
- **S2 (proxy to D)**: stack proxy has no routed-peer path; D not in
  the routing table for `?peer=` calls.
- **S4 (partition/heal)**: not yet exercised.
- **Scripts**: `test-peers.sh`/`snake-peers.sh` still need the union
  bootstrap map + fast-overlay fixes (identified, not yet landed).

## Operator notes

- `:8435` UI is the one to use; `:8444` snake UI is spare.
- Reload :8435 Mesh Map — it polls /peer/mesh at depth 16; expect
  the chain to appear after ~2.5 min of mesh gathering.
