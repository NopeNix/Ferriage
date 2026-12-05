---
date: 2026-12-05
session: 134
slug: snake-expands
topics: [mesh, snake, expand-cap, fetchtimeout, multi-hop]
---

# Session 134 — snake finally expands (dev→A→B→C→D) + 180s fetchTimeout floor

## What shipped (committed locally, NOT pushed)

- **Decode cap**: `MeshExpandDecodeLimit` 2MB → 16MB on all four mesh
  decoders (HTTP + carrier, GetMesh + GetStats). Nested expands with
  60-sample histories overflowed 2MB.
- **History trim**: merged (via) rows trimmed to 12 samples
  (`nestedHistoryCap`) on merge — re-encoded per hop, 60 samples
  multiplies into O(N^depth) payload.
- **BFS frontier fix**: `nextFrontier` was declared but never populated
  — only B's peers (not C/D) ever merged. Merged peers now pushed as
  next frontier so BFS walks the whole chain.
- **DialBudget / RoundTripBudget**: carrier `roundTripEx` takes an
  explicit `explicit` bool; the old `budget == c.timeout()` comparison
  misclassified a deliberate 30s expand budget as implicit and crushed
  it to 2s — every dev→A expand hit i/o timeout.
- **fetchTimeout 30s → 180s**: the nested walk is O(levels × subtree).
  Measured: A depth-3 = 31s, A depth-4 = 38s, depth-14 = 63s, dev
  depth-16 times out at 90s, completes at 180s (153s actual). The 30s
  floor starved hops past depth 2.
- **New tests**: `TestMergedRowsTrimHistoryWindow`,
  `TestGetMeshDecodeCapAdmitsLargeExpand`. Layer 1 6/0.

## Live verification (host, 2026-12-05)

`curl :18080/peer/mesh?depth=16` returns 9 peers:
fleet p1–p5 (direct) + `snake-a` (direct) + `snake-b` via A +
`snake-c` via B + `snake-d` via C — all reachable. ~153s walk.

## S3/S4 status

- **S3 (D→dev file)**: D publishes `api/compose.yaml` on ns
  `1c6e3436…` but dev is on the fleet ns `60697fd5…` — different mesh
  docs, no file sync. Dev never fetches from the snake doc.
- **S2 (proxy to D)**: `GET /peer/mesh/stacks?peer=D` returns fleet
  rows only; D is not in the routing table (stack proxy uses direct
  list only).

## Costly lessons

- Two bring-up scripts (`test-peers.sh` + `snake-peers.sh`) fight over
  the dev bootstrap map: a fleet-only rebuild drops the A hint, and a
  snake-only bake drops fleet hints. The fixed bring-up must write a
  union map (first-IP only — `{{range}}` concatenates two IPs into an
  invalid socket addr) and reconnect the `snake_snake-ui` attach after
  every dev recreate.
- `docker inspect {{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}`
  concatenates IPs without separator — `172.21.0.4` + `172.31.20.30`
  became `172.21.0.4172.31.20.30` (sidecar rejects, dial gets `addrs=[]`).
- The stale-binary trap strikes again: `test-peers.sh` recreates the
  dev peer from the skeleton image, silently discarding the
  `.test-peers-bin/ferriage-peer` bind. Always keep the fast overlay
  to hold the host-built binary.
- Host load 40+ with every DinD peer self-monitoring Docker burns CPU
  and inflates every probe — nested expand timings are load-sensitive.
