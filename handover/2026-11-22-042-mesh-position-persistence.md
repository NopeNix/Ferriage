---
date: 2026-11-22
session: 042
slug: mesh-position-persistence
topics: [mesh, mesh-status, ui, persistence]
---

# Session 042 — Mesh Status node positions survive refresh

Operator report: peer `d565d65c…` lost its arranged
position on every refresh while other peers kept theirs.

**Root cause:** two compounding UI bugs —
positional node IDs (`peer-${i}` keyed on array index)
and replace-not-merge position persistence that fired on
every node change, so the depth=0 direct paint erased
transitive-only peers before the full phase landed.

**Fix (UI-only, no wire change, no ADR):**

- `web/src/nav/meshGraph.ts` — node IDs from peer
  identity (`peer_id` reachable / URL offline).
- `web/src/nav/MeshStatus.tsx` — position persist merges
  instead of replacing; only drag-end commits.
- Tests: stable-ID/order-invariance in `meshGraph.test.ts`,
  transitive-peer restore + survive-incremental-paint in
  `MeshStatus.test.tsx`. Web 101/101, layer 1 6/0.

**Live proof:** dev stack rebuilt + redeployed (`:8435`,
healthz ok); CDP drove `#/mesh-status`, seeded a saved
position for `d565…`, full page reload → the node
restored to the saved coordinates (screenshot in chat).
Screenshot wins over DOM checks per contract.

**Operator flag — pre-existing uncommitted diff:** at
session start, `cmd/peer/main.go`, `internal/meshread/`,
`internal/sync/pull.go` had uncommitted changes (shared
keep-alive HTTP client for mesh fan-out, `SelfURL`
self-skip, `GetMesh` depth param). Not authored in this
session; left untouched. Please confirm whether to
commit them as-is or if they were scratch.

**Dev host:** home box. **Live instance:**
`ferriage-nbg.sec.nopenix.de` (:8435 via NetBird).
