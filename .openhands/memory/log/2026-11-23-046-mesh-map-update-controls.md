---
date: 2026-11-23
session: 046
slug: mesh-map-update-controls
topics: [ui, mesh-map, live-layer]
---

Session 046 — operator: Mesh Map update control + compact
one-line header.

**useLiveTopic** (`web/src/hooks/useLiveTopic.ts`): options
are now `{ enabled?: boolean, safetyNetMs?: number|false }`
(replaced `safetyNet` boolean; 3 callers migrated:
BackupStatus, AuditLog, UpdateStatus). `enabled: false`
= hook fully inert (no mount refetch, no SSE sub, no
timer); re-enable re-runs mount refetch. `safetyNetMs`
configures the poll interval (default 60s).

**MeshMap update prefs**: `ferriage:mesh:refresh:v1`
localStorage `{auto, intervalSec}` — session-only
presentation pref like theme. Controls use shadcn
`DropdownMenuRadioGroup` (ThemeSwitcher pattern) — no new
deps. Paused = SSE + timer off; Refresh now always works.

**One-line header lesson**: at 1280px, title + long-label
legend + 3 control buttons wrap — shorten legend labels
and hide legend below `xl` to keep one line. Status
line items must be short (`N/M delivered` not "N of M
peers delivered") or tallies wrap to a second row;
`whitespace-nowrap` on a flex container doesn't stop
wrapping of the flex items themselves — keep total width
under the container.

**Baselines**: mesh-map png-diff 7.26% vs 2% threshold —
old baselines predate the Mesh Map rename + perspective
removal; new shots are for operator sign-off.

Pre-existing uncommitted Go diff (keep-alive client/
SelfURL in cmd/peer, meshread, sync) still in tree,
untouched since session 042.
