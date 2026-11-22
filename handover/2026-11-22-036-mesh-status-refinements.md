---
date: 2026-11-22
session: 036
slug: mesh-status-refinements
topics: [phase5, mesh-status, adr-0017]
---

# Session 036 — Mesh Status refinements (5 operator asks)

## Done

1. **Incremental load status (banner):** Mesh Status no
   longer blocks on a spinner for the whole transitive
   round-trip. `load_status` hints (depth, delivered,
   pending) on each `/peer/mesh` row (`PeerLoadStatus`
   schema, ADR 0017 wire addition) feed a persistent
   banner: "Loading mesh… N delivered · M pending"
   on first load, then "N of M peers delivered ·
   complete" (or "· K still pending"). Refresh-now
   button remains. Banner only shows the spinner
   before the first delivery (subsequent ticks keep
   the last good tally instead of flashing loading).
2. **Layout persistence:** node positions the user drags
   are stored per-node in `localStorage`
   (`ferriage:mesh:layout:v1`) and restored on refresh —
   the diagram no longer redraws from the force layout
   every time. New peers seed from the settled layout.
3. **Green online rings:** online peers get a green
   ring + emerald dot (self stays blue primary; offline
   greyed). Legend updated.
4. **"Peers at a glance" replaced** with "How the mesh
   works": peers-not-clients, state-is-files, what
   lines/nodes mean, UI-peer note. Kept in step with
   ADRs 0001/0012/0017.
5. **Richer details panel:** status badge (online /
   stale / offline / this peer), `role` stamp (stack
   peer vs ui peer reserved), `depth` + `quarantined`
   rows from `load_status`, amber staleness warning
   when the manifest is older than the 5-min window.

**Wire:** additive only (`PeerLoadStatus` schema +
`load_status` on peer rows). `gen:check` green after
regenerating from the new binary. API drift test
updated via the same regen.

**Tests:** web 76 (MeshStatus 6, +2: explainer + load
status; graph unaffected), layer 1 **6/0**.

**Live proof:** dev stack rebuilt + redeployed
(peer reports `3a548fd`; `/peer/mesh` carries rows
with `load_status`). Screenshots verified on `:8435`,
light: "4 of 4 peers delivered · complete", green
online rings, explainer below the diagram, details
panel with self badge + pulls-from.

## Operator asks / notes

- The load tally is a snapshot at delivery time, not a
  live counter — the mesh latency (<1s for a handful
  of peers) makes a streaming counter overkill. If a
  mesh grows large, the header copy is the lever.
- Positions are per-browser (localStorage), not synced
  mesh state — multiple UI copies will tidy to their own
  layouts. That's per-node config, fine per ADR posture.

## Next

- **Session 037: WP 5.2 #3 Peer Performance page** —
  `GET /peer/stats` snapshot + sparkline history, peer
  picker (transitive `/peer/mesh` rows feed it), live
  `peerstats` topic.
