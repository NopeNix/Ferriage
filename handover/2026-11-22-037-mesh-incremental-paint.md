---
date: 2026-11-22
session: 037
slug: mesh-incremental-paint
topics: [phase5, mesh-status, adr-0017]
---

# Session 037 — Incremental paint: direct connections first, transitive flying in

## Why

Operator: entering Mesh Status still showed "Loading
mesh…" with nothing — expected: own connections paint
immediately, then the rest fly in. Two causes: (1) the
page hard-gated the whole diagram on `mesh === null`
until the *entire* transitive aggregation finished,
(2) the backend only answered atomically — one JSON
after the whole BFS completed, so no count could show
mid-flight either.

## Done

- **`GET /peer/mesh?depth=N`** (additive, documented in
  the OpenAPI contract): `depth=0` bounds the walk to
  direct peers only. Out-of-range input degrades to 0
  (fast direct-only paint), never an error.
- **Two-phase UI load:** `MeshStatus.load()` now fires
  `peerMesh(0)` (direct) and `peerMesh()` (full)
  concurrently. Phase 1 lands first and paints the
  reporting peer's own connections; phase 2 expands the
  graph with cross-connections as they deliver.
- **No more gate-blocking:** before first paint, the
  page header + legend are already up with a small
  "Loading mesh…" line (instead of a full-page spinner).
- **Honest error surfacing:** the first real error from
  either phase is thrown when both fail (the mock's
  message, not a generic fallback).

Follow-ups fixed along the way:
- The previous session's banner reset its tally to
  "0 of 0" on every refetch start (flashing a lie
  mid-`stacks`-topic tick). Tallies now persist until
  phase 1 lands — the graph and the count stay honest.

## Verification

Go: `go test ./internal/meshread/` (depth parsing +
depth=0 fast path + bad-depth degrade covered by
existing suite + manual probe). Layer 1 **6/0**, web
**76** (MeshStatus 6), `tsc -b` clean.
Live: dev stack rebuilt (peer `a7ba2fa`); `depth=0`
returns direct peers instantly, full depth returns the
transitive mesh; CDP screenshot on `:8435` confirms
"4 of 4 peers delivered · complete" with the graph
intact during refetch ticks.

## Operator asks / notes

- The load tally is still a snapshot at delivery time,
  not a live per-peer counter — a true live "N/N
  flying in" counter would need SSE streaming from the
  peer (out of scope for this session; the two-phase
  depth paint is the practical version of the ask).
- `depth=0` with unreachable direct peers still shows
  them offline (never a page error).

## Next

- **Session 038: WP 5.2 #3 Peer Performance page** —
  `GET /peer/stats` snapshot + sparkline history, peer
  picker (transitive `/peer/mesh` rows feed it), live
  `peerstats` topic.
