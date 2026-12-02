---
date: 2026-12-02
session: 114
slug: tools-drawer-console-logs
topics: [ui, stack-detail, console, logs, xterm, logviewer]
---

# Session 114 — Tools drawer + real console + awesome logs (PLAN — operator decided 113)

> **Not started.** Operator brief (end of 113): (1) a
> collapsed-by-default tools area at the **bottom of the
> left pane** with tabs for Logs/Exec/Console that pops
> open when a row button is pressed, pointed at the right
> container; (2) a real console — operator picked
> **`@xterm/xterm`** after research (see below); (3) logs
> must work for big stacks (scripts: 18 services, "click
> console/log all day, nothing happens"); (4) logs get
> "the most awesome experience there is" — operator picked
> **`@melloware/react-logviewer`**; (5) editor gains
> **Save & Deploy** next to Save.

## Root cause (verified live in 113 — do not re-investigate)

Clicking Logs/Console on `scripts` **does** work: the panel
mounts, logs load, the console WS opens (peer `state: open`,
shell prompt arrives). The bug is the **fold**: on an
18-row stack the header + table push `service-tools` to
`y=1001px` in a `493px` viewport — it renders **below the
fold, no auto-scroll**, so it looks dead. The current
console `<pre>` also prints the shell's `ESC[6n` cursor
report literally (`/ # \x1B[6n`). Logs/Exec/WS/BFF-pipe
are all healthy; this is layout + rendering only.

## Decisions made (operator-approved in 113)

### Console: `@xterm/xterm` v6.0.0 (+ addons)

- De-facto standard (VS Code, Docker Desktop, Portainer,
  Rancher, Selenoid UI). MIT.
- Deps to add in `web/package.json`:
  `@xterm/xterm@^6.0.0`, `@xterm/addon-fit@^0.11.0`,
  `@xterm/addon-search@^0.16.0`.
- Wire: `term.onData(d => ws.send(d))`,
  `ws.onmessage → term.write(...)`, fit-addon →
  `{"type":"resize","width":N,"height":N}` JSON frame
  (peer already understands it — `internal/console`).
- Import `@xterm/xterm/css/xterm.css` (Vite fine).
- jsdom: xterm needs canvas/DOM — mock the module in
  vitest (same pattern as existing Monaco/jsdom stubs).
  Live-verify in the real browser, not jsdom.
- Rejected: `react-xtermjs` (Qovery wrapper — abstraction
  for no gain), hand-rolled (current `<pre>`).

### Logs: `@melloware/react-logviewer` v6.6.0

- Virtualized `LazyLog` (only visible lines), ANSI
  parse/colorize, `ScrollFollow` follow-mode. ~44k/wk,
  fork of Mozilla's `react-lazylog` (original unmaintained).
- Feed it the **existing** `POST /stacks/{name}/services/{svc}/logs`
  tail (bounded tail, `tail` ≤ 10000 — no backend change),
  poll as today (3s). Pass lines as text to `LazyLog`.
- Rejected: LogPrism (Electron app), hand-rolled
  TanStack-Virtual list.

### Tools drawer (bottom of left pane)

- Replaces the below-the-fold `service-tools-host` div in
  `ServicesTable.tsx`. Row buttons call
  `setPanel({service, tool})` → drawer expands to ~40% of
  the pane height, anchored to the pane bottom (this is
  what fixes the big-stack bug — never below the fold).
- Tabs inside: Logs | Exec | Console, switchable in place
  (today only the clicked tool shows; keep one panel per
  container at a time — session 059 rule).
- Header: service name + tool + close (collapses back to
  the collapsed-by-default bar). One container at a time,
  keyed `panelSvc-panelTool` as today.
- Suggested home: `web/src/components/ServiceTools.tsx`
  (reuse the file; it already owns logs/exec/console
  state + WS lifecycle). Keep testids:
  `service-tools`, `logs-view`, `logs-error`, `exec-panel`,
  `exec-input`, `exec-run`, `exec-output`, `console-panel`,
  `console-view`, `console-input`, `console-error`,
  `tool-logs-btn` etc. Add `tools-drawer` for the shell.

### Editor: Save & Deploy

- `web/src/components/ComposeEditor.tsx`: add a second
  button next to Save — save (existing `save()`) then
  `api.deploy(stack, peer)`. Same disabled states
  (`saving || content === null || !dirty`, read-only
  external stacks stay disabled). New testid
  `compose-save-deploy`. Keep `compose-save` for tests.

## File targets (exact)

- `web/src/components/ServiceTools.tsx` — drawer shell +
  xterm console + LazyLog logs + exec (rewrite).
- `web/src/components/ServicesTable.tsx` — row buttons
  set drawer state instead of rendering below the table;
  the `{panelSvc && <div data-testid="service-tools-host">}`
  block moves into the pane-bottom drawer slot.
- `web/src/components/StackDetail.tsx` — left pane becomes
  `flex flex-col` with `ServicesTable` (`flex-1 min-h-0`)
  + drawer at the bottom; drawer exists in both split and
  tabs layouts (tabs: drawer under the Services tab).
- `web/src/components/ComposeEditor.tsx` — Save & Deploy.
- `web/package.json` — 3 new deps (above).
- Tests: `ServicesTable.test.tsx`, `StackDetail.test.tsx`
  (row button → drawer open at right container; tabs
  switch; close collapses), new `ServiceTools.test.tsx`
  (xterm/logviewer mocked), `ComposeEditor` save-deploy
  case. Backend needs **no** changes.

## Verification plan (visual-first contract)

- Baseline PNG before (browser is open on :8435):
  `tests/baselines/stack-detail-final-1920.png`.
- After: Tier-1 `scripts/dev refresh-ui` (+ `refresh-go`
  only if Go changes — none planned), then real-browser
  checks at **1920 (split)** and **1280 (tabs)**:
  1. `scripts` stack (18 rows): click Logs → drawer
     visible *in viewport*, right container, logs render.
  2. Click Console → real terminal, `ls -la /` works,
     Ctrl+F search works.
  3. Exec tab still works.
  4. Editor: type in Monaco → Save & Deploy → deploy
     result / error surfaces.
- Layer 1 must be 6/0; targeted web tests green.

## Gotchas

- xterm needs `ResizeObserver` + fit loop; in the drawer
  it must refit on open/resize (drawer height changes).
- The console WS is binary frames both ways + JSON text
  control frames — `term.write()` handles binary fine;
  onData strings go raw (peer `child.Write(payload)`).
- `LazyLog` needs a bounded container height inside the
  drawer (virtualization requires it) — set explicit
  `h-[...]` or `flex-1 min-h-0`.
- Recipe from 113 to land table width: `DataTable` is
  `table-fixed` + `<col>` widths from `ColumnDef.className`;
  services cells use `px-1.5!` (plain `px-1.5` loses to
  `TableCell`'s `p-2` in the cascade).
- Breakpoint: `WIDE_QUERY = "(min-width: 1600px)"` in
  `web/src/hooks/useMedia.ts` (1600, not 1280 — 1280 split
  would horizontal-scroll).
- Stats join: `normContainer` strips the daemon's leading
  `/` (`/deploy-peer-1` vs `deploy-peer-1`).
- Console console-errors on :8435 are pre-existing noise
  (Monaco worker `doValidation`/`findLinks`, `/auth/me`
  404 in dev-off) — ignore unless new.
- Carry-overs: dev-peer recreate env trap
  (`FERRIAGE_IROH_ADDR` explicit), svc7/8 restart after
  peer recreates, `scripts/dev refresh` build-lock hang,
  restic pw / Hub rate limit. Next after 114: #6 Defaults
  (needs operator decisions), #6b Notifications, #4, #5.
