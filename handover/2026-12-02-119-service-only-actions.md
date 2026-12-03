---
date: 2026-12-02
session: 119
slug: service-only-actions
topics: [ui, services-table, service-actions, remove, update, editor-emphasis]
---

# Session 119 — Service-only selection bar + Save & Deploy emphasis (DONE)

Operator additions to 118, all shipped and verified
live at 1920 (split).

## What shipped

### 1. The bar is service-only (no full-stack actions)
- Removed the stack-level buttons from the unified bar
  (`services-bulk-*-stack` + the onStackAction prop and
  the StackDetail run() calls they triggered). There are
  **no stack-level lifecycle buttons in the services
  list at all** — by operator order.
- The bar now shows only options for **selected
  containers**: Start (only when a stopped one is
  selected), Stop (only when a running one is selected),
  Restart (any selection), Remove, Update — same
  state-gating philosophy as start/stop, extended to
  every option.
- **Remove**: new `api.removeService` client hitting
  `POST /stacks/{name}/services/{svc}/down-v` (stop +
  container remove + volumes). Behind a confirm banner
  (destructive — same confirm-first pattern as RemoveDialog
  on Stacks), per-service sequential with per-failure
  error surfacing, then reload + selection cleared. Note:
  down-v on adopted stacks returns 409 to direct
  operator calls (the backend aims that guard at the
  migrate orchestrator) — on an external stack the user
  will see the error; on a managed stack it removes.
- **Update**: the row's stack-deploy for the selection
  (`onUpdate` → StackDetail's `run("deploy", …)`),
  gated on any selection.

Bulk actions clear the selection after running
(StacksTable-parity: acted-on rows drop out).

### 2. Save & Deploy is the highlighted button
`ComposeEditor`: Save is now `variant="outline"` and
Save & Deploy is `default` (white bg) — order
unchanged (Save | Save & Deploy | Deploy). The emphasis
must read at a glance in the dark sidebar region before
the editor.

## Tests

- `ServicesTable.test.tsx` (+2): bulk Remove — click
  shows confirm without calling `/down-v`, Cancel hides
  it still without a call, Confirm calls `down-v` per
  selected service; service-only bar test asserts the
  stack testids are absent.
- `StackDetail.test.tsx`: drives the service-only bar
  (running service → Stop/Restart/Remove/Update shown,
  Start suppressed, zero stack-level buttons).
- `ComposeEditor.test.tsx` (+1): the emphasis swap
  (Save is `border-input`/outline, Save & Deploy is
  `text-primary-foreground`).
- **Web: 232/232 (34 files)**. Layer 1 **6/0**.

## Verification (visual-first)

Baselines: `tests/baselines/stack-detail-118-after-
1920.png` (before), `-118-after-1920.png` is 118's,
`-119-after-1920.png` (this session).

Live at 1920 split, `scripts` (18 rows, all exited):
`[1 selected] [✕]  Start | Restart | Remove (red,
destructive) | Update` — one bar, no stack actions,
Stop correctly absent (nothing running selected), no
page overflow. The editor is external/read-only here,
so Save & Deploy emphasis isn't visible there — proven
by the unit test and visible on any managed stack.

## Next session

#6 Defaults (needs operator decisions) → #6b
Notifications → #4 gap-check → #5. Direction 2 stays
scoped. Carry-overs: dev-peer recreate env trap
(`FERRIAGE_IROH_ADDR` explicit), svc7/8 restart after
peer recreates, restic pw / Hub rate limit,
`scripts/dev refresh` build-lock hang, the 1280
tabs-view pager/drawer visual overlap from 116.
