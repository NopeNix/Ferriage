---
date: 2026-11-23
session: 043
slug: mesh-map-perspective
topics: [mesh-map, ui]
---

# Session 043 — Mesh Map rename + height fix

- **Rename everywhere**: `MeshStatus.tsx`/`test` → `MeshMap`, testid
  `mesh-map`, nav leaf `mesh-status` → `mesh-map` + label "Mesh Map".
  `persistence.ts` `LEAF_ALIASES` migrates stored leaf + `#/mesh-status`
  hash to `mesh-map` (rename must not drop returning operators to the
  default page). ROADMAP §5.2.1 + ADRs 0015/17/18 renamed with a
  "(formerly Mesh Status)" first-mention; CONCEPT never named the page.
- **Height fix**: `min-h-[540px] h-[calc(100vh-240px)]` overfilled
  (measured 797 vs 757 viewport, doc 895px at 1280×900). Now sized to
  remaining viewport below the map's own top edge
  (`innerHeight − top − 40`, clamp ≥320) — measured, not guessed.
- Tests: web 110, layer 1 6/0, tsc clean. Dev stack at 977e71d.
  Baselines not regenerated (sign-off). Pre-existing uncommitted Go
  diff (keep-alive client/SelfURL/GetMesh depth) untouched again.
- **Session 044 follow-up**: the 043 "Show in perspective of"
  feature (dropdown + details button + violet ring + BFS hop-depth)
  was removed at the operator's call. All of it gone; the stored
  localStorage key `ferriage:mesh:perspective:v1` is inert leftover
  (never read; a re-add needs a peer-side `?from=` wire + ADR).
