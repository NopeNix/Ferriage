---
date: 2026-11-22
session: 035
slug: transitive-mesh-discovery
topics: [phase5, mesh-discovery, adr-0017]
---

# Session 035 — Transitive mesh discovery (ADR 0017)

- Mesh Status star fixed by making the wire honest:
  additive `sync_peers` on `/peer` + `GET /peer/mesh`
  rows; backend BFS-merges every peer's pull list
  (depth 3, cap 64, per-hop 3s, never 500); frontend
  merges directed/mutual canonical lines.
- gen-types: regenerate from a *freshly built* peer
  (run the new binary on an ephemeral port and point
  gen-types at it) — the dev peer may run an old
  image and gen:check would pass against stale types.
- Graph legibility: React Flow `animated` edges march
  dashes that read as "mutual" — dropped animation
  in favor of solid/directed+arrow vs dashed/mutual.
  Directed needs an explicit arrowhead or it reads
  undirected.
- **404-delivered lab:** test-peer rewiring via
  `PUT /peer/config` on each test peer port (18090-93)
  proves mesh edits live without container recreates.
