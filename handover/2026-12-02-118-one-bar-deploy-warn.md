---
date: 2026-12-02
session: 118
slug: one-bar-deploy-warn
topics: [ui, unified-bar, compose-editor, deploy-confirm, dirty-warning]
---

# Session 118 — One selection bar + Deploy dirty-warning (DONE)

Operator additions to 117, all shipped and verified
live at 1920 (split).

## What shipped

### 1. The double bar is now ONE bar
The screenshot showed two rows: StackDetail's stack bar
("1 selected + Start/Stop/Restart/Deploy-update") and
ServicesTable's own ("1 selected + ✕ + Start/Restart").
Now exactly one bar lives in ServicesTable directly
above the table:

```
[N selected] [✕] | Start stack Stop stack Restart stack Deploy/update | Start Restart
```

- Stack-level actions first (host `onStackAction`
  callback → StackDetail's `run()` → `api.stackAction`/
  `api.deploy`), then a `<hr>` divider, then the
  state-gated service bulk actions (Start only stopped-
  selected, Stop only running-selected, Restart any).
- `StackDetail`'s own selection bar + its
  `selectedSvcs` state are **removed entirely** (with
  `onSelectionChange` from ServicesTable). The
  adopt-dialog state/`setAdoptOpen` and the export/
  import input are gone with it (the dialog itself was
  already unused since 117's snapshot removal; only
  its state + render block lived on).
- One `services-selected-count` badge + one clear (✕).
  New testids: `services-bulk-start-stack`,
  `services-bulk-stop-stack`,
  `services-bulk-restart-stack`,
  `services-bulk-deploy-stack` for the stack level.

### 6. Deploy button + dirty warning
The hazard: click Save (correctly), then click the
stack-level Deploy — we deploy the old file from the
moment of clicking Save, while the editor content in
front of you might be newer. "Save then deploy" is
already saved by Save & Deploy; plain Deploy needed
the warning.

- `ComposeEditor` now has a **Deploy** button
  (`compose-deploy`, Rocket icon) — always enabled
  (not gated on dirty; the point is deploys happen
  without an edit too).
- Clicking Deploy **while clean** runs immediately.
- Clicking Deploy **while dirty** shows an inline
  amber confirm banner (`compose-deploy-confirm`):
  "unsaved changes — Deploy runs the **last saved**
  compose, not the editor content." with
  [Deploy saved anyway] / [Cancel]. Deploy does NOT
  run until the operator confirms.
- Save & Deploy keeps its exact behavior (save → deploy
  → onSaved) and gains the Deploy column-mate.

## Tests

- `ComposeEditor.test.tsx`: Monaco stubbed (`@monaco-
  editor/react` + the module-scope wasm-loader in
  `lib/composeMonaco` — the stub loads in jsdom);
  new cases prove (a) clean Deploy runs immediately,
  (b) dirty Deploy warns and does NOT call `/deploy`,
  (c) Cancel dismisses, (d) confirm then deploys.
- `StackDetail.test.tsx`: drives the **unified** bar
  (`services-bulk-*-stack` testids), asserts the old
  `stack-action-bar`/`deploy-btn`/`stack-start-btn`
  testids are gone.
- `ServicesTable.test.tsx` untouched (bulk bar tests
  still pass against the unified bar).
- **Web: 230/230 (34 files)**. Layer 1 **6/0**.

## Verification (visual-first)

Baselines: `tests/baselines/stack-detail-118-before-
1920.png` (double bar, for the record), `-118-after-
1920.png` (one bar: "Start stack · Stop stack ·
Restart stack · Deploy / update | Start · Restart"
in a single row — exactly one badge, one ✕).

The Deploy + warning flow is **not** live-shot yet:
no managed (writable) stack is open in the CDP run —
`scripts`/`deploy` are external/read-only (Save
correctly disabled). The dirty-confirm path is proved
by unit test (clean → direct, dirty → warn → confirm
→ deploy). To see it live, open a managed stack,
type, and click Deploy.

## Next session

#6 Defaults (needs operator decisions) → #6b
Notifications → #4 gap-check → #5. Direction 2 stays
scoped. Carry-overs: dev-peer recreate env trap
(`FERRIAGE_IROH_ADDR` explicit), svc7/8 restart after
peer recreates, restic pw / Hub rate limit,
`scripts/dev refresh` build-lock hang, the 1280
tabs-view pager/drawer visual overlap from 116.
