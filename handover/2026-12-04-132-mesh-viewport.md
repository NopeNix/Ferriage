---
date: 2026-12-04
session: 132
slug: mesh-viewport
topics: [ui, mesh-map, viewport]
---

# Session 132 — Mesh map viewport persists

## What changed

Node positions already persisted (`ferriage:mesh:layout:v1`).
Pan + zoom now persist too (`ferriage:mesh:viewport:v1`):

- `loadViewport`/`saveViewport` in `web/src/nav/MeshMap.tsx`;
  validation = finite numbers + zoom in [0.5, 2] (React Flow's
  defaults).
- `onMoveEnd` writes on every pan/zoom/fit end.
- Restore via `defaultViewport` + `onInit` `setViewport(saved)`
  — both, because `fitView` ignores `defaultViewport` on
  first paint.
- First visit: `onInit` seeds `getViewport()` so the fitted
  view is stored even before any user gesture.

## Tests

- Layer 1: `scripts/test.sh --fast` 6/0.
- `MeshMap.test.tsx` 20/20: 12 legacy + 8 new viewport cases
  (restore, first-visit seed, move-end persist, 5 corrupt
  shapes). The test mocks `<ReactFlow>` to observe the props
  it wires — jsdom can't pan/zoom for real.
- Live :8435 (real Chrome): first-visit seed zoom 0.74 →
  Zoom In 0.89 → drag +80/+40 → reload restored → Fit View
  0.65 → corrupt `zoom:5` ignored + rescaled.

## Baseline

`tests/baselines/ui-2026-12-04-mesh-map-viewport-panned.png`
(panned view; peers offline during the session — fleet under
repair, map shows the panned transform on the 6-node graph).
