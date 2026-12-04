---
date: 2026-12-04
session: 132
slug: mesh-viewport
topics: [ui, mesh-map, viewport, persistence]
---

# Session 132 — Mesh map viewport (pan + zoom) persists

## Ask

Node positions already persist (`ferriage:mesh:layout:v1`); the
operator wanted the map's own pan/zoom saved too, so the map
reopens exactly where it was left.

## Change

`web/src/nav/MeshMap.tsx` (presentation-only localStorage, same
contract as the layout + theme):

- New key `ferriage:mesh:viewport:v1` `{x, y, zoom}`, loaded once
  per mount into a ref (`loadViewport`), written by
  `saveViewport`. Validation: finite numbers, zoom in React Flow's
  own default range [0.5, 2] — anything else (corrupt, missing,
  out-of-range) is rejected and the map falls back to fitView.
- `onMoveEnd` persists (pan, pinch, wheel, double-click, Controls
  zoom ±, Fit View — all end in a move end).
- Restore: `defaultViewport={saved ?? undefined}` + `onInit`
  `setViewport(saved)`. Both needed because `fitView` ignores
  `defaultViewport` on first paint (xyflow docs + source read).
- First visit: `onInit` seeds `getViewport()` into storage,
  so the first fit is self-consistent even if the
  programmatic fit never fires `onMoveEnd`.

## Tests

`web/src/nav/MeshMap.test.tsx` 20/20 (12 legacy + 8 new). jsdom
has no layout/d3-zoom, so React Flow can never really pan there:
the new `@xyflow/react` mock replaces `<ReactFlow>` only and
records `defaultViewport`/`onInit`/`onMoveEnd` into a probe
(`data-testid="viewport-props"`), renders nodes with
`data-id` + `translate(x,y)` style (legacy translate assertions
hold), and fires a simulated move end via a `move-end` button.
Mock traps hit: `Background`/`Controls`/`Handle` need the real
provider context — mock them inert; React `style` must be an
object, not a string.

## Live proof (:8435, real Chrome)

- First visit seeded `x=110.79, y=224.16, zoom=0.74` (fitView).
- Zoom In → `zoom=0.89` persisted, transform matches.
- Drag +80/+40 from empty pane → `x=164.75, y=277.19` persisted.
- Reload → transform restored verbatim.
- Fit View button → `zoom=0.65` fit persisted.
- Corrupt `zoom=5` injected → next mount ignored it, showed
  fitView, and re-seeded a valid viewport.

Layer 1 6/0 (scripts/test.sh --fast). Tier-1 `refresh-ui` live
on :8435. Not pushed.

## Commits

Pending — same commit as this log + handover + baseline PNG.
