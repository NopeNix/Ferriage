---
date: 2026-11-23
session: 044
slug: remove-perspective
topics: [mesh-map, ui]
---

# Session 044 — Remove the perspective feature

Operator verdict on the 043 "Show in perspective of" work:
"that perspective thing was bullshit" — the other two 043
changes (Mesh Map rename, map height) are good and stay.

## What was removed

- Header `DropdownMenu` radio control + viewpoint note.
- Details-panel "Show in perspective of" button + the
  "from viewpoint: N hops" row.
- Violet viewpoint ring on the node + `data-perspective`.
- `hopDepthsFrom` BFS helper, `PERSPECTIVE_KEY` /
  `loadPerspective` / viewpoint state, and all 6 perspective
  tests (incl. the `act` import they needed).
- `web/src/nav/MeshMap.tsx` is back to its pre-043 shape plus
  the rename and the measured-height container. Net: the
  043 diff shrinks to rename + height + nav alias only.

The stored localStorage key `ferriage:mesh:perspective:v1`
is left as inert leftover in operators' browsers (never read
again; harmless). If a real re-root is ever wanted, it needs
a peer-side `?from=` wire + ADR — not a frontend annotation.

## Verification

- Web **103/103** (was 110 with the 6 perspective tests +
  1 hop test), layer 1 6/0, `tsc -b` clean.
- Dev stack rebuilt + redeployed (peer + UI healthz ok,
  `/api/peer/mesh` live). CDP screenshot
  `/tmp/meshmap/after-remove.png`: no dropdown/note/ring;
  map fits the viewport as before.
- Nothing pushed. Pre-existing uncommitted Go diff from
  session 042 still untouched.
