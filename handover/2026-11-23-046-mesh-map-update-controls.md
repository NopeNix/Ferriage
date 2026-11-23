---
date: 2026-11-23
session: 046
slug: mesh-map-update-controls
topics: [ui, mesh-map, live-layer]
---

Operator asks (two): (1) control over Mesh Map updates —
minimum on/off + changeable interval; (2) compact the header
text above the map to one line with settings, buttons if the
framework has something on hand.

## What changed

**Update control** (`web/src/nav/MeshMap.tsx`, new
`UpdateControls` component; `useLiveTopic` gained
`{ enabled, safetyNetMs }` opts, backward-compatible, 3
existing `safetyNet: false` callers migrated):

- Header row 1 now: title + legend + **Auto/Pause toggle**
  (aria-pressed, Play/Pause icon), **interval dropdown**
  (shadcn `DropdownMenuRadioGroup` — the ThemeSwitcher
  pattern, no new dependency; 15s/30s/60s/2min/5min), and
  **Refresh now** (ghost button, always available as the
  manual path, spins while loading).
- Pausing makes the live layer inert (no SSE-driven
  refetch, no timer); Refresh now still works. Interval
  picker disables while paused. Re-enabling re-runs the
  mount refetch.
- Preference `{auto, intervalSec}` persisted in
  localStorage (`ferriage:mesh:refresh:v1`), presentation
  preference like theme/layout — not mesh state. Default
  auto-on 60s (identical to prior behavior).
- Status line shows `· paused` when auto is off.

**Compact header**: 4 stacked rows (title+legend /
description / summary / load-status+refresh) → 2 rows.
Row 1 = title + legend + controls; row 2 = load progress
(`N/M delivered · complete`) + summary tallies, one line.
The prose description is deleted (the "How the mesh works"
explainer below covers it). Legend labels shortened
("directed pull", "offline") and hidden below `xl` — at
1280px the old labels forced the controls onto a second
line. Load text shortened ("Direct… (n/m)") so the status
line fits one line at 1280px.

## Verification

- Web suite 109 tests (22 files), incl. 3 new hook tests
  (inert-when-disabled, re-enable refetch, configured
  interval polling) + 3 new MeshMap tests (pause stops
  SSE refetch, Refresh still works, interval picker
  persists, paused pref restored → nothing fetched).
- Layer 1: **6/0** (`scripts/test.sh --fast`), tsc clean.
- Live: baseline CDP shot before vs after on
  `:8435/#/mesh-map` — header now one line (screenshot
  "after5"); png-diff 7.26% vs stored baselines' 2%
  threshold — intended rework (those baselines predate
  this and the earlier Mesh Map rename).
- Dev stack rebuilt + redeployed (peer+ui at `c75c194`,
  healthz ok, `/api/peer/mesh` live).

## Not pushed

Branch state: uncommitted on top of `c75c194`. Pre-existing
uncommitted Go diff (`cmd/peer`, `internal/meshread`,
`internal/sync` — from earlier sessions) still untouched,
flagged again now.

Baselines still pending operator sign-off (unchanged from
043–045).
