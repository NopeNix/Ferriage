---
date: 2026-11-22
session: 042
slug: mesh-position-persistence
topics: [mesh, mesh-status, ui, persistence]
---

# Session 042 — Mesh Status node positions survive refresh

Operator: peer `d565d65c…` (a transitive-only peer in the
live dev mesh) "gets redrawn for whatever reason every
refresh and loses its position". Two compounding UI bugs:

1. **Positional node IDs** — `meshGraph.ts` addressed nodes
   as `peer-${i}` (array index). Saved localStorage layout
   is keyed on node ID, so any discovery-order change moved
   saved positions onto the wrong peers.
2. **Persist replaced, not merged** — `persistPositions`
   overwrote the whole map from the nodes on screen, and
   the change handler persisted on *every* node change
   (not only drag-end). The Mesh Status paints
   incrementally (depth=0 direct peers first, then full
   transitive), so the direct-phase paint rewrote the map
   minus transitive-only peers — erasing their entries
   before the full phase landed.

**Fix (UI-only, no wire change, no ADR)**

- Node IDs from peer identity: `peer_id` when reachable,
  URL when offline (`web/src/nav/meshGraph.ts`).
- `persistPositions` merges `{...saved, ...current}` —
  a subset paint can no longer erase not-yet-loaded peers.
- `onNodeDragStop` persists once per drag;
  `onNodesChange` never persists (was: every batch).

**Operator follow-up (same session):** the first cut
made it worse — "before all except one kept its
position, now none". Two regressions, both now fixed:

1. **Orphaned legacy maps.** Positions saved pre-fix
   were keyed `peer-0…peer-4`; the stable-ID change made
   them match nothing, so *every* peer fell back to the
   force layout. `savedPosition()` now falls back to the
   legacy `peer-i` entry for the peer's slot, so the old
   arranged layout migrates instead of being abandoned.
   Verified live: seeded legacy map 111…555px restored
   for all five peers.
2. **Drag-end never persisted.** Gating on
   `position && !dragging` never matches a real xyflow
   drag — the final position batch still carries
   `dragging=true` and mouse-up emits only a selection
   batch. The old code "worked" because it persisted on
   *every* batch (despite its comment claiming drag-end
   only). CDP mouse-drag proof: LS was `null` after a
   real drag before this fix; now the drag writes stable
   IDs and a reload restores the exact spot
   (`translate(157px,-55px)`). Lesson: **test the save
   path with a real drag, not just the restore path** —
   seeding localStorage and reloading only proves
   reading, never writing.
- Regression tests: `meshGraph.test.ts` stable-ID +
  order-invariance; `MeshStatus.test.tsx` transitive
  peer renders at saved coords, survives the direct→full
  paints, AND a legacy `peer-i` map migrates onto stable
  IDs. Web 102/102, layer 1 6/0.
- **Wrap:** operator confirmed the fix works on the live
  instance ("that works wrapitup"). Dev stack redeployed
  at `3cbd8ef` (built 21:39, healthy). Uncommitted Go
  diff (below) still untouched — operator did not say to
  commit it in this session, so it stays open as a next
  decision. Nothing pushed.

**Expensive-to-learn bits**

- `npm --prefix web exec vitest run <file>` does **not**
  pick up `vite.config.ts` env/setup (cwd=root) — bare
  `localStorage`/`window` is undefined. Run the real
  `npm --prefix web test` (which cds correctly).
- React Flow node transforms serialize without a space:
  `translate(777px,555px)` — assert on that exact string.
- `changes` is always an array per xyflow contract, but
  selection emits pass it unarrayed in jsdom tests;
  guard `Array.isArray` before `.some`.
- CDP live proof: navigate to `#/mesh-status` (not
  `#mesh-status`), seed `localStorage`, use `Page.reload`
  (a second `Page.navigate` to the same hash is a no-op
  in headless and looks like state didn't persist).
  Node transform `translate(600px,400px)` after reload =
  pass. Screenshot confirmed `d565…` at the saved spot.
- **Pre-existing uncommitted diff found at session start:**
  `cmd/peer/main.go`, `internal/meshread/*`,
  `internal/sync/pull.go` — keep-alive shared HTTP client
  (mesh fan-out TIME_WAIT/CPU fix), `SelfURL` self-skip,
  `GetMesh` depth-budget param. Not authored here; left
  untouched, flagged to operator. Session 041's
  `gen:check` caveat applies double here.

**Worktree state at close**

- Dev stack rebuilt + redeployed to `:18080/:8435` at
  `1b5e42f` (skeleton, healthz ok on both).
- Live mesh: self `d565…` + 4 test peers (`ferriage-test-
  p{1..4}`) + transitive self-loop row; 5 online.
