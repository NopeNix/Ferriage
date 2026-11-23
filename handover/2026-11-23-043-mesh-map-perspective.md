---
date: 2026-11-23
session: 043
slug: mesh-map-perspective
topics: [mesh-map, ui, perspective, navigation]
---

# Session 043 — Mesh Map rename + perspective + height fix

Three operator asks on the mesh page (formerly "Mesh Status"):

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

## 2. "Show in perspective of"

- **Two entry points, as asked:** (a) a shadcn `DropdownMenu` radio
  control in the page header row ("Show in perspective of <label>"),
  mirroring `ThemeSwitcher`'s pattern; (b) a button in the node
  details panel ("Show in perspective of <label>", disabled when the
  clicked peer already is the viewpoint).
- **Semantics (honest):** the BFF proxies exactly one peer server-side,
  and there is no peer-side `?from=` wire — so the perspective does
  **not** re-root the data. It marks the viewpoint node (violet ring +
  `data-perspective`) and annotates hop-distance from it: BFS depths
  (`hopDepthsFrom`, pure + unit-tested) over the merged pull edges are
  shown in the details panel ("from viewpoint: N hops / this is the
  viewpoint") plus a viewpoint note above the map.
- Default viewpoint = self; stored in localStorage
  (`ferriage:mesh:perspective:v1`, presentation-only like node
  positions); a stored id for a peer no longer in the mesh falls back
  to self.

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
