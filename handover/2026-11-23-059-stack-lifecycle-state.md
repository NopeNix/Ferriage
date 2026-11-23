---
date: 2026-11-23
session: 059
slug: stack-lifecycle-state
topics: [stackdetail, lifecycle, stopped-state, full-height, ui]
---

## Operator asks

From the dead session-they-carried-over, the asks were:

1. "make the box on the stack page full height"
2. Container actions start/stop/restart/update/console/logs → icon buttons
3. Stack actions start/stop; "stacks stopped by ferriage — again on the
   peer itself, in the db"

## Diagnosis

**059 was uncommitted in the tree.** HEAD was `7abf9e1` (058); the 059
work — ADR 0024, backend start/stop, `.ferriage/stacks.json`, icon
buttons — sat in the working tree, uncommitted, when the prior session
errored. The live dev peer (redeployed 18:43) and UI (19:31) already
ran the 059 code, so the browser showed the new buttons while git
didn't know the source.

**Verification (per AGENTS.md §2, visual-first):** baseline PNG
(`before-tools-detail.png`) from the live instance, then DOM-rect +
pixel-scan of the after state. `scripts/cdp-shot.mjs` (the project's
sanctioned CDP path) + headless `/opt/google/chrome/chrome
--no-sandbox` — the Playwright MCP browser is sandbox-dead on this box.

## What shipped (committed this session, wrap)

- `9fc4a87` — ADR 0024 + backend (POST /stacks/{name}/start|stop,
  `internal/state/stopped.go` + tests, `stopped_by` wire on Stack,
  mesh proxy routes) + UI (icon buttons with aria-labels, per-row
  logs/exec/console, stack Start/Stop, stopped marker in detail header).
- `359bdb6` — full-height fix: dropped `h-full` (conflicts with
  `flex-1`), TabsContent got `min-h-0` + `shrink-0` TabsList, Monaco
  takes tab height via `ComposeEditor fill` prop. Card bottom now
  reaches **733/757px** viewport (only `pb-6` below).

## Verified

- Layer 1 **6/0** (`scripts/test.sh --fast`).
- PNG diff before vs after: **2.20%** (threshold 2%) — the delta *is*
  the fix (full-height card + scroll region).
- API round-trips live on :18080: stop → 200 + `stopped_by` marker +
  `.ferriage/stacks.json` written; peer restart → marker survives;
  start → 200 healthy + marker cleared. Mesh proxy stop on
  `test-p4` `tools` → 200 + marker on the DinD peer.
- Icon buttons: 7 per row, each with `aria-label` + SVG (DOM-probed).
- Dev stack rebuilt + redeployed at `9fc4a87`; DinD test peers
  refreshed to the new binary (stop-before-cp, per 058).

## Open / notes for next session

- `tools/compose.yaml` on the dev peer has no `command:` — the
  container exits by design (cosmetic fixture issue, not 059).
- Dev compose has no marker on the mesh rows until the 5s live
  interval refetches — `stopped_by` shows in detail header once the
  list refreshes.
- ROADMAP #5 remainder: logs follow/tail toggle + stream filter.
- Baselines for the stacks pages were not regenerated (sign-off
  pending, as usual).
