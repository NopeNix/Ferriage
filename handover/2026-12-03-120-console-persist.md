---
date: 2026-12-03
session: 120
slug: console-persist
topics: [ui, console, bff, pins, keep-alive, stackdetail]
---

# Session 120 — Console sessions survive resize, service switch, and (pinned) tabs

## What changed

- `web/src/components/StackDetail.tsx` — one mounted tree across the
  wide/narrow breakpoint; panes move by `display:none`, never remount.
- `web/src/components/ServicesTable.tsx` — keep-alive `mountedSvcs`
  set: one hidden `ServiceTools` per opened service, one visible
  drawer at a time; `hidden` prop freezes list/stats polling.
  Teardown = `StackDetail` unmount (back to overview).
- `web/src/hooks/useContainerStats.ts` — `hidden` → `frozen` poll guard.
- `web/bff/pins.mjs` (new) + `pins.test.mjs` — BFF pin registry:
  create/join/detach/kill, 64 KiB output ring, subprotocol parsing.
- `web/bff/index.mjs` — upgrade handler consumes the pin subprotocol
  (strips it from the forwarded head); join path reuses the live pin,
  else opens a new upstream and registers it.
- `web/src/api/client.ts` — `pinProtocol(id)`, `newPinId()`.
- `web/src/components/ServiceTools.tsx` — pin button next to X,
  Console tab only; `pinId`/`onPinChange` props; pinned consoles dial
  with the subprotocol and skip the `{"type":"close"}` control frame
  on cleanup (the BFF pin holds the upstream).

## Tests

- Layer 1 (`scripts/test.sh --fast`): 6/0.
- Web: 232 → +new (StackDetail/ServiceTools/ServicesTable/useContainerStats
  suites pass, 33 checks across the 4 touched suites).
- BFF: `node --test` 12/12 (incl. 4 new pins tests).
- Real Chrome proof (`scripts/proof-120-console.mjs`, dev UI :8435):
  - console visible at 1920, `/ #` prompt live;
  - resize to 1400 → split becomes tabs, console still mounted;
  - resize back to 1920 → still mounted;
  - pin toggle present in the Console tab bar;
  - back to overview → console gone.
- Baselines: `tests/baselines/stack-detail-120-console-1920.png`,
  `tests/baselines/stack-detail-120-console-1400.png`.

## Notes / limits

- Pinned sessions live in the BFF container, not on the host and not
  per-origin. A second UI container pointing at the same peer does
  not share the registry. BFF restart drops all pins; container
  restart kills the exec too.
- Unpinned sessions behave exactly as before (one exec per WS).
- The `proof-120-console.mjs` script is a dev aid; it is not wired
  into `test.sh` layers (the layer-3 app-shell baselines are
  unaffected — no layout change on the overview page).

## Next session

Continue ROADMAP #6/#6b/#4/#5 as queued in HANDOVER.md.
