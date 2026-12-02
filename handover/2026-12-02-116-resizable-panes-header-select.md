---
date: 2026-12-02
session: 116
slug: resizable-panes-header-select
topics: [ui, resizable, sidebar-width, drawer-height, split-ratio, services-select, stack-header]
---

# Session 116 — Resizable panes + compact header + services select (DONE)

Operator additions to 115, all shipped and verified
live at 1920 (split) + 1280 (tabs).

## What shipped

### 1. Drag-resizable panes (persisted)
New primitive `web/src/components/ResizableHandle.tsx`:
`role="separator"`, `aria-orientation`, full keyboard
(arrows ±10, PageUp/Down ±200, Home/End), pointer
capture drag, hover rail. One implementation for all
three surfaces:

- **Sidebar width** — handle on the sidebar's right
  edge (expanded only). Size via `--sidebar-width` on
  `SidebarProvider` (existing CSS var hook point;
  16rem default = 256px). Bounds 200–512px.
- **Drawer/console height** — handle on the drawer's
  top edge inside `service-tools-host`. Bounds 120–640px.
- **Split-pane editor width** — handle between the
  services and compose panes in the 1600px split.
  Ratio = left pane share (`flex: fr 1 0`), bounds
  0.3–0.85, default 0.6 (3/5 like the old `grid-cols-
  [3fr_2fr]`). The grid became flex with the same
  weights.

Persistence: `web/src/lib/sizes.ts` (`ferriage:size:*`
in localStorage, presentation-only; corrupt/empty/
out-of-range values clamp or fall back to defaults).
Restored per surface via `useState(() => get…())`.

### 2. Compact stack header
Was: name, running badge, `host: this peer · this peer`,
compose path line, `working dir: …` line, and a 3-line
adopted note — ~460px of header at 1920. Now: name with
host inline (`scripts · this peer`), running badge
right, and one meta line:
`workdir: <path> · compose: <path> · [external] ·
short note` (external = "External stack — runs under
Docker labels, no Ferriage state dir. Lifecycle runs
in its checkout; import to edit/export."; managed =
"Managed stack — state is Ferriage's compose files.")
All previous testids kept (`detail-name`,
`detail-host`, `stopped-by`, `adopted-note`) plus the
new `adopted-badge`.

### 3. Services select column (mirrors Stacks)
First column: `Checkbox` + header select-all over the
**filtered** rows (`services-select-all`), row
checkboxes stop propagation (`service-select-<name>`).
Bulk bar (`services-selection-bar`): `N selected`
badge + Start (only stopped-selected) / Stop (only
running-selected) / Restart (any selected) + clear. Bulk
actions run `api.serviceAction` per service then reload
+ `onChanged` — same API as the row buttons.

### 4. Fill Height + console drawer
The "scrollbar" was the DataTable variable page-size:
console opens → parent (drawer zone) shrinks → RO
refits 18→8 rows (correct, verified by rects) so the
drawer gets exactly its height and the pager sits
below — no page scrollbar. The drawer chrome itself
(`border-t` + `h-56` + handle) is unchanged in spirit;
the `h-[36vh]`→`h-56` fixed-height business from 115
replaced by the persisted drag height.

### 5. Tighter spacing
`ServicesTable` root `gap-4` → `gap-2`: table→drawer
gap halves (16→8px).

## Tests

- `ResizableHandle.test.tsx` (new, 7 tests): a11y
  attributes, keyboard matrix (axis-correct arrows,
  clamping, Home/End), pointer drag via dispatched
  `MouseEvent`s (jsdom drops clientY on PointerEvents).
- `sizes.test.ts` (new, 7 tests): clamp, defaults,
  valid stored, out-of-range clamp, corrupt fallback,
  private-mode tolerance.
- `ServicesTable.test.tsx` (+4): select-all, bulk bar
  gating, row-select doesn't open tools, bulk stop hits
  the API + reloads, drawer handle mounts.
- `StackDetail.test.tsx`: `adopted-badge` appears.
- `DataTable.test.tsx` (+1): variable rows survive a
  parent shrink.
- **Web: 228/228 (34 files)** — that included fixing
  two pre-existing failures from the 113/114 backlog
  (StackDetail + ms). Layer 1 **6/0**.

## Verification (visual-first)

Baselines: `tests/baselines/stack-detail-116-before-
1920.png`, `-116-after-1920.png`, `-116-drag-drawer-
1920.png` (mid-session before/after pairs; the 115
series remains the drag reference).

Live checks (headless Chrome via `scripts/cdp-drag.mjs`
+ `cdp-interact.mjs` against :8435):
- 1920 split: compact header, select column, console
  drawer tight to the table, pager (Fill Height) below,
  no page scrollbar; drawer drag down grows it over
  the table (mid-drag shots).
- Handles render as thin rails; `--sidebar-width`
  changes main width (measured, `64.9%` → wider after
  drag — the CDP run's rect math is noisy; the visual
  shot is authoritative).
- 1280 tabs: drawer + handle in-viewport.

**Script gotcha (cdp-drag.mjs)**: the setup click and
console-button click must be separate phases with
polls — React mounts the detail async, so a single
tick can't click both in one expr. `--sidebar-width`
measurements via CDP are noisy (scroll compensation);
trust the pixels.

## Next session

#6 Defaults (needs operator decisions) → #6b
Notifications → #4 gap-check → #5. Direction 2 stays
scoped. Carry-overs: dev-peer recreate env trap
(`FERRIAGE_IROH_ADDR` explicit), svc7/8 restart after
peer recreates, restic pw / Hub rate limit,
`scripts/dev refresh` build-lock hang.
