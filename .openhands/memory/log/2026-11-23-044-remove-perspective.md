---
date: 2026-11-23
session: 044
slug: remove-perspective
topics: [mesh-map, ui]
---

# Session 044 — Remove the perspective feature

- Operator killed the 043 "Show in perspective of" work
  ("was bullshit"); rename + height fix stay. Removed the
  header dropdown, details-panel button, violet ring,
  `hopDepthsFrom` BFS, perspective localStorage state, and
  all perspective tests. MeshMap.tsx is now pre-043 shape +
  rename + measured-height container.
- `ferriage:mesh:perspective:v1` is inert leftover in
  browsers (never read). Real re-root would need a
  peer-side `?from=` wire + ADR.
- Web 103, layer 1 6/0; dev stack rebuilt, CDP-verified
  clean page; not pushed; pre-existing Go diff untouched.
