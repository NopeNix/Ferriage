---
date: 2026-11-23
session: 043
slug: mesh-map-perspective
topics: [mesh-map, ui, perspective]
---

# Session 043 — Mesh Map rename + perspective + height

- **Rename everywhere**: `MeshStatus.tsx`/`test` → `MeshMap`, testid
  `mesh-map`, nav leaf `mesh-status` → `mesh-map` + label "Mesh Map".
  `persistence.ts` `LEAF_ALIASES` migrates stored leaf + `#/mesh-status`
  hash to `mesh-map` (rename must not drop returning operators to the
  default page). ROADMAP §5.2.1 + ADRs 0015/17/18 renamed with a
  "(formerly Mesh Status)" first-mention; CONCEPT never named the page.
- **Show in perspective of**: shadcn DropdownMenu radio in the header
  row + a button in the details panel. BFF proxies ONE peer and there
  is no peer-side `?from=` wire, so no true re-rooting is possible —
  the viewpoint instead marks the node (violet ring, `data-perspective`)
  and the details panel shows BFS hop-distance from it
  (`hopDepthsFrom`, pure + tested). Default = self; persisted in
  `ferriage:mesh:perspective:v1`; stored id for a departed peer falls
  back to self.
- **Height fix**: `min-h-[540px] h-[calc(100vh-240px)]` overfilled
  (measured 797 vs 757 viewport, doc 895px at 1280×900). Now sized to
  remaining viewport below the map's own top edge
  (`innerHeight − top − 40`, clamp ≥320) — measured, not guessed.
- Tests: web 110, layer 1 6/0, tsc clean. Dev stack at 977e71d; CDP
  proved dropdown + details-button viewpoint changes + persistence.
  Baselines not regenerated (sign-off). Pre-existing uncommitted Go
  diff (keep-alive client/SelfURL/GetMesh depth) untouched again.
