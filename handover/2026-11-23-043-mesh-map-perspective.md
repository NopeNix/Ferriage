---
date: 2026-11-23
session: 043
slug: mesh-map-perspective
topics: [mesh-map, ui, navigation]
---

# Session 043 — Mesh Map rename + height fix

> Session 044 follow-up: the perspective feature (§2, shipped
> briefly in 043) was removed at the operator's call — the
> remaining §1 rename and §3 height fix are the surviving
> changes. This file keeps §2 as history; §3 below is the
> final state.

Two operator asks on the mesh page (formerly "Mesh Status"):

## 1. Rename: Mesh Status → Mesh Map (everywhere)

- `web/src/nav/MeshStatus.tsx` → **`MeshMap.tsx`** (`git mv`, renamed
  `MeshStatus` → `MeshMap`, `data-testid="mesh-status"` → `mesh-map`;
  `MeshMap.test.tsx` likewise). Nav leaf id `mesh-status` → **`mesh-map`**,
  label "Mesh Map" (`model.ts`).
- **Nav migration:** `persistence.ts` gains `LEAF_ALIASES` (`mesh-status` →
  `mesh-map`) so a stored leaf or `#/mesh-status` hash deep-link still
  lands on Mesh Map instead of dropping to the default page. Test added.
- Docs: `ROADMAP.md` §5.2.1 → "Mesh → Mesh Map"; ADR 0015/0017/0018 now
  say "Mesh Map (formerly Mesh Status …)" on first mention. CONCEPT.md
  never named the page (mesh as a concept is unchanged).
- Historical sessions (handover/ + memory logs) kept as-is — they record
  the name at the time.

## 2. "Show in perspective of" — REMOVED (session 044)

Shipped in 043 as a frontend-only annotation (header dropdown +
details-panel button; violet-ring viewpoint + BFS hop-distance,
`hopDepthsFrom`, localStorage `ferriage:mesh:perspective:v1`).
Removed the same day at the operator's call ("that perspective
thing was bullshit"). All of it is gone: dropdown, details
button, violet ring, BFS, persistence, tests. The stored
localStorage key is inert leftover (never read again; browsers
keep it — harmless, and a future re-add can reuse it). If a
real re-root ("show the mesh from peer X's own /peer/mesh") is
ever wanted, it needs a peer-side `?from=` wire + ADR.

## 3. Map height: no more overfill

- Before: `min-h-[540px] h-[calc(100vh-240px)]` ignored the app chrome
  above (ShellHeader + sidebar strip + page header/summary/load-status)
  and the explainer below. Measured live at 1280×900 before: map ran
  to y=797 vs viewport 757 (document 895px), cutting off the explainer.
- After: the container is sized to the **remaining viewport below its
  own top edge** (`innerHeight − top − 40`, clamped ≥320px), re-measured
  on resize. After: map bottom 717 ≤ 757, full page 815px.

## Verification

- Web **110/110** (MeshMap 16 incl. 6 new perspective tests, persistence
  alias test, model order fix), `tsc -b` clean, **layer 1 6/0**.
- Dev stack rebuilt + redeployed at `977e71d` (peer + UI healthz ok,
  `/api/peer/mesh` live). CDP on `:8435`: renamed nav + "Mesh Map"
  header + violet-ring viewpoint + dropdown lists all 6 nodes; picking
  `07ca…` re-marks the viewpoint and persists; details panel shows
  hop-distance; after-screenshot `/tmp/meshmap/after-final.png`.
- Baselines under `tests/baselines/` (mesh-status PNGs) not regenerated
  (sign-off gate) — they now show an old name; regen after sign-off.

## Notes / not done

- Nothing committed/pushed (operator gates per AGENTS §6/§10). Working
  tree also carries the **pre-existing uncommitted Go diff** flagged in
  session 042 (keep-alive client / SelfURL / GetMesh depth param) —
  untouched again, still needs an owner decision.
- True re-rooting ("show the mesh from peer X's own /peer/mesh") would
  need a peer-side `?from=` wire + ADR — not built; the BFS viewpoint
  annotation is the honest frontend-only reading of the ask.
