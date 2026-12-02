---
date: 2026-12-02
session: 117
slug: selection-linear-drag
topics: [ui, stack-detail, selection-bar, split-drag, linear-drag, select-column]
---

# Session 117 — Selection-only action bar + linear split drag (DONE)

Operator additions to 116, all shipped and verified
live at 1920 (split).

## What shipped

### 1. Selection-only stack action bar (like Stacks)
- The always-visible Start/Stop/Restart/Deploy/Export/
  Import/Import-into-Ferriage bar is **removed**.
- `StackDetail` now renders `stack-action-bar` **only
  when** the ServicesTable has a selection (lifted via
  new `onSelectionChange` callback on ServicesTable).
- The bar shows **ALL** stack actions except "Import
  into Ferriage": `N selected` badge + Start / Stop /
  Restart / Deploy-update + remote-proxy hint +
  in-flight status.
- Export snapshot, Import snapshot, and Import into
  Ferriage buttons + `api.exportStack`/`importStack`
  call sites are **removed from the UI** (operator:
  pick up snapshots again later). AdoptDialog is no
  longer referenced from StackDetail; `run()` no longer
  handles the export blob path.

### 2. Linear split drag (the "super strange" bug)
Root cause: the 116 split handle passed its `value`
in **fr×100** (0–100) but the drag delta is **raw px**.
The parent divided by 100 against a ~1600px host, so
1px of cursor → fr +0.01 → ~16px of pane motion (×16
amplification). Fixed: the parent converts px → fr
using the **current host width** (`px / hostWidth`),
the handle reports ordinary px like the drawer/sidebar
handles. The divider now tracks the cursor 1:1 — there
is no feedback loop because the `value` sent back to
the handle is no longer read during the drag (it only
renders aria-valuenow). Live: `scripts` at 1920, drag
+80px → the divider moves +80px and the editor pane
widens proportionally (baseline `stack-detail-117-
drag-split-1920.png`).

Note: the drawer handle needed no change — it always
reported raw px.

### 3. Stacks select column shrunk
The Stacks list's select column had no width pin, so
`table-fixed` gave it the leftover space (visually
wide). Now `className: "w-[36px]"` + `px-1.5!` on the
row cell — just a box.

### 4. Back arrow inline with the stack name
The standalone "← All stacks" button + its own line is
removed. The back button lives inline in the title row
(icon, `aria-label="Back to all stacks"`, title tooltip).
One row less.

### 5. Editor whitespace reclaimed
CardHeader `gap-1 pb-3` → `gap-1 px-4 pt-4 pb-2`;
CardContent `gap-4` → `gap-2 px-4 pt-0 pb-4`.
Measured live: meta→editor gap **115px → 59px** (the
remaining band is the stack-action bar slot + the
Services table's own header rows, which is the
content, not padding).

### 6. Export/Import gone
See (1). The `Download`/`Upload` icon imports and the
`file` state are removed; `api.exportStack`/
`importStack` clients stay in `api/client.ts` for the
later pickup.

## Tests

- `StackDetail.test.tsx`: deploy/error tests drive the
  selection bar (no bar before selection); export test
  **deleted** (feature removed); labelonly behavior
  kept (no export/adopt); stopped-by flows through
  selection; new inline-back test.
- `App.test.tsx`: the card-click test asserts none of
  the removed buttons render and the inline back stays.
- **Web: 228/228 (34 files)**. Layer 1 **6/0**.

## Verification (visual-first)

Baselines: `tests/baselines/stack-detail-117-before-
1920.png`, `-117-after-1920.png`, `-117-drag-split-
1920.png`.

- 1920 split: compact header with inline back arrow,
  no action bar, `scripts` 18-row table with select
  column, select-all → stack action bar appears (live:
  "1 selected"); split drag +80px → divider+editor
  track 1:1 (screenshot).
- Stacks list: select column is just a box now.
- Meta→editor gap 59px (was 115px).

CDP gotcha (2nd time): the `stackRowExpr` click and
the console-button click must be separate phases with
polls — React mounts the detail async, so a single
tick can't click both. `cdp-drag.mjs` grew a
`CDP_SKIP_CONSOLE=1` env for split/sidebar drags,
which skips the console phase and polls `detail-name`
instead. Orphaned page targets from killed runs wedge
`Target.getTargets` — kill the whole Chrome between
runs (shared `/tmp/chrome117` profile).

## Next session

#6 Defaults (needs operator decisions) → #6b
Notifications → #4 gap-check → #5. Direction 2 stays
scoped. Carry-overs: dev-peer recreate env trap
(`FERRIAGE_IROH_ADDR` explicit), svc7/8 restart after
peer recreates, restic pw / Hub rate limit,
`scripts/dev refresh` build-lock hang, the 1280
tabs-view pager/drawer visual overlap from 116.
