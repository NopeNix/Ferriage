---
date: 2026-11-22
session: 036
slug: mesh-status-refinements
topics: [phase5, mesh-status, adr-0017]
---

# Session 036 — Mesh Status refinements

- Mesh Status: incremental load-status banner
  (delivered/pending from load_status hints, spinner
  only on first load), node positions persisted in
  localStorage (`ferriage:mesh:layout:v1`) so refresh
  no longer redraws the diagram, green online rings +
  dot, "How the mesh works" explainer replaces
  Peers-at-a-glance, richer details panel (status
  badge, role stamp, depth/quarantine, staleness
  warning). Layer 1 6/0, web 76.
- Wire: additive `PeerLoadStatus` on mesh peer rows;
  regen types from a *freshly built* peer (openapi
  drift only shows up against the new binary — gen:check
  against :18080 will silently pass against a stale
  peer image).
