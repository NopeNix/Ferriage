---
status: accepted
date: 2026-11-22
---

# 0017 — Transitive mesh discovery: full topology in GET /peer/mesh + /peer

## Context

Mesh Map (formerly Mesh Status; 5.2.1, session 032) rendered a star: every
edge was `self → configured peer`. The operator pointed
out that a mesh is not a star. The cause was the wire:
`GET /peer/mesh` (ADR 0015) reported only the reporting
peer's own `sync_peers` list, and each peer row carried no
topology of the *remote* peer's links. The UI therefore
could not see a peer-to-peer relationship that existed in
the mesh but was not on the reporting peer's list — it
had no data to draw it.

`GET /peer` returned identity only (`peer_id/version/
commit`), so there was no cheap way for a peer to ask
another peer "who do you pull from?" either.

## Decision

- **Additive wire change (backward-compatible):**
  - `GET /peer` gains `sync_peers` (omitted when empty
    via `omitempty` for old readers; the live provider
    always emits `[]` when configured, `null` never).
    `cmd/peer` wires `NewHandlerWithPeers(...,
    peerCfg.Get)` so the list is live (ADR 0016).
  - `GET /peer/mesh` peer rows gain `sync_peers` from
    the remote's `/peer` response. Dead rows omit it.
- **Transitive aggregation in `GET /peer/mesh`:**
  after probing direct peers, the aggregator BFS-expands
  through reachable peers' `/peer/mesh` views, merging
  every node's `sync_peers` into one peer set. Bounds:
  `MaxDepth = 3` hops, `MaxPeers = 64` total (incl. self).
  Per-peer timeout (3s) still applies to every hop;
  a failed transitive query keeps the direct row —
  never a 500 (ADR 0012 tolerance).
- **Frontend merge:** `buildMeshGraph` resolves each
  `sync_peers` URL (plus `peer_id` alias) to a node and
  merges directed pull relationships into canonical
  undirected lines (`directed` when only one side lists
  the other, `count=2` mutual when both do). Unresolved
  URLs stay unresolved — no phantom edges. Edge
  freshness is reachability-based (offline if either
  endpoint is offline, else fresh); manifest staleness
  remains a row-level signal via `freshnessOf`.
- **UI peers:** in v0.1.0 the UI is a BFF proxying one
  peer, so `is_ui` stays false and no UI node exists to
  draw (ADR 0015 note). When a UI-participant binary
  lands, its `is_ui` row and `sync_peers` flow through
  this same transitive path unchanged.

## Consequences

- `GET /peer/mesh` on a connected mesh returns the full
  picture (all peers + merged edges), not just the
  reporting peer's star. Cost: one extra `/peer/mesh`
  round-trip per BFS frontier node per request — fine
  at <10 peers; cache the aggregation with a short TTL
  in v0.2.0 if needed.
- Old peers without the new fields are treated as having
  no further topology; their rows still render.
- The topology is configuration truth, not a discovery
  protocol: peers that list no one are leaves; edges are
  exactly the `sync_peers` lists, merged.
