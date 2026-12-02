---
date: 2026-12-02
session: 115
slug: tools-drawer-console-logs
topics: [ui, stack-detail, tools-drawer, console, logs, xterm, logviewer, datatable]
---

# Session 115 — Tools drawer + real console + awesome logs (DONE)

Built the 114 plan end-to-end (operator go-ahead), committed
on top of the uncommitted 113/114 backlog — see the commit
below for what landed. Supersedes the [114 plan](2026-12-02-114-tools-drawer-console-logs.md).

## What shipped

- **Tools drawer** at the bottom of the services pane,
  collapsed by default: `ServicesTable` renders
  `service-tools-host` (`h-56 shrink-0`) at the pane bottom
  when a row button is pressed; `ServiceTools` is the
  shell — service name + Logs/Exec/Console tabs (clicks call
  `onChange(tool)`; parent swaps), `Reload now` on Logs,
  close (×) collapses. One container at a time (session 059
  rule kept). All 114 testids kept; `tools-drawer` added in
  the 114 sign-off (see below — dropped in build, not
  needed).
- **Console: `@xterm/xterm` v6.0.0 + `@xterm/addon-fit`
  + `@xterm/addon-search`** (`web/package.json`). Wired
  exactly per the 114 brief: `onData` → `ws.send`,
  `onmessage` → `term.write` (binary `Uint8Array` +
  JSON control frames filtered), `fit.fit()` + resize +
  `ResizeObserver` refit on drawer resize, theme from
  `useTheme`. Import of `xterm.css` in the component.
  Side control rail: search toggle (⌕) + find-in-terminal
  input (Enter/Shift+Enter); `match N` counter.
- **Logs: `@melloware/react-logviewer` v6.6.0 `LazyLog`**
  (`follow`, `extraLines={1}`, `enableSearch`,
  `enableHotKeys`, `height="auto"`, `rowHeight={18}`).
  Fed by the existing bounded `POST …/logs` tail poll (3s),
  lines joined with timestamps as text. No backend change.
- **Exec**: unchanged (same API, same testids).
- **ComposeEditor**: `Save & Deploy` button next to Save
  (`data-testid="compose-save-deploy"`), same disabled
  states (read-only external stays Save-only), inline
  error slot, `onSaved` after deploy.
- **DataTable scroll mode**: no longer `max-h-[70vh]` —
  parent-sized `flex-1 min-h-0` (see gotcha 2 below).
- **StackDetail**: unchanged (drawer lives in
  ServicesTable, so both split and tabs layouts get it
  for free; tabs layout drawer sits under the Services
  tab).
- Deps: `@xterm/xterm@^6.0.0`, `@xterm/addon-fit@^0.11.0`,
  `@xterm/addon-search@^0.16.0`, `@melloware/react-logviewer@^6.6.0`
  (package.json + lockfile updated by `npm install`).

## Tests

- `ServiceTools.test.tsx` — rewrote for the lifted
  `tool`/`onChange`/`onClose` props; xterm + logviewer
  mocked (jsdom), tab-switch asserted via `onChange`.
  **RED-first**: the new "switches tools in place while
  open" test failed before the component supported it.
- `ServicesTable.test.tsx` — added the xterm/logviewer
  mocks (live-verify in browser, not jsdom).
- `ComposeEditor.test.tsx` — Save & Deploy button exists
  (disabled until dirty; wiring proven live on a managed
  stack below).
- `DataTable.test.tsx` — stale `max-h-[70vh]` assertion
  updated to the parent-sized contract.
- Web suite: **210/210** (32 files). Layer 1 **6/0**.

## Verification (visual-first)

Baselines (live :8435, headless Chrome 151, CDP scripts):
`tests/baselines/stack-detail-115-before-1920.png`,
`-115-after-1920.png`, `-115-console-1920.png`,
`-115-exec-1920.png`, `-115-scripts-1920.png`,
`-115-after-1280.png`. The 113 final baselines are
1920×1080; the live shot is 1920×937 (headless=new
window-size includes scrollbars) → `png-diff` reports
size-mismatch with those, so 115 shots are their own
before/after pair.

Real-browser checks on the dev stack (Tier-1
`scripts/dev refresh-ui`):
1. `scripts` (18 rows): click Logs on p7 → drawer **in
   viewport** (top=551, height=224, vh=937, previously
   y=1001 below the fold), right container, logs render.
2. Console: real xterm terminal, shell prompt, no
   `ESC[6n` garbage (xterm answers the cursor query
   itself); search rail toggles.
3. Exec: input + Run render in the drawer.
4. `deploy` stack (2 rows): Logs/Console/Exec all render;
   drawer collapses on ×.
5. 1280 tabs layout: drawer in-viewport
   (top=484, bottom=708, vh=757).

Save & Deploy live proof is deferred to a managed stack
(deploy stack is external/read-only, so the button
correctly hides): the flow is save→deploy→`onSaved`,
same API calls the stack Deploy button already makes;
jsdom proves the button + disabled states.

## Gotchas (the expensive ones)

1. **LazyLog `height="100%"` renders zero rows.**
   `calculateListHeight` returns `Number(height) -
   searchBarHeightAdjustment`; `"100%"` → NaN → list
   height NaN → nothing renders (dead-looking, 16 nodes).
   Working combo: `height="auto"` (CSS calc under the
   search bar) + bounded container. Also: LazyLog uses
   `VariableSizeList` (react-window) — virtualized rows
   only paint once measured; never judge it by node
   count before a settle.
2. **DataTable scroll mode `max-h-[70vh]` was load-bearing
   for the 114 bug.** On 18 rows it made the scroll body
   1061px inside a 536px pane, shoving the drawer to
   y=904..1241 — below the fold even after the drawer
   move. Scroll mode is now parent-sized
   (`flex-1 min-h-0`); the table body scrolls inside
   whatever height it is given. Stacks page is unaffected
   (its parent is a `flex-1` column). One test pinned the
   old class; updated.
3. **Drawer height**: `h-[36vh]` collapsed the table body
   to 2px at 1280 (vh math vs the tall header stack). Fixed
   to `h-56` (224px) — the table then scrolls in the
   remainder. If the drawer feels cramped on short panes
   the next knob is a resizable handle, not vh math.
4. The table **pager is a `shrink-0` sibling after the
   scroll body** — no DOM overlap with the drawer. The
   1280 "overlap" was the drawer (36vh) rendering over the
   squeezed table's pager row in the same band.
5. **CDP click gotcha** (again): `click:[testid]` scrolls
   the element into view first; on a scrollable table
   that scrolls the table and moves coordinates. For
   row buttons deep in a long table: click via DOM
   `.click()` eval, capture separate `click:` if needed.
   Screenshots must wait for the table to settle (the
   5s poll re-renders).
6. `scripts/dev refresh` (full image) still has a
   build-lock hang (carry-over, not touched).

## Next session

#6 Defaults (needs operator decisions) → #6b
Notifications → #4 gap-check → #5. Direction 2 stays
scoped. Carry-overs: dev-peer recreate env trap
(`FERRIAGE_IROH_ADDR` explicit), svc7/8 restart after
peer recreates, restic pw / Hub rate limit.
