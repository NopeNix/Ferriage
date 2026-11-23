---
date: 2026-11-23
session: 058
slug: stackdetail-services-tabs
topics: [stackdetail, services, lifecycle, console, ui, bugs]
---

## Operator ask

1. "I was able to generate some errors find and fix em" —
   hunting/bug-fix pass over the StackDetail page.
2. Services list with meaningful Docker columns, two tabs:
   **Services** (columns + start/stop/restart, update,
   logs, console) and **Compose** editor.

## Errors found and fixed

- **Peer panic: `close of closed channel`** (twice in peer
  logs) — `serveWS` (session 057) closed `done` from both
  pipe goroutines. Fixed with `sync.Once`. Verified: peer
  now survives console disconnect.
- **BFF crash: `ERR_HTTP_HEADERS_SENT`** — `proxyApi`'s
  fetch catch called `send(res, 502)` after `proxyApi`
  already answered (the `.catch` in the server callback
  fired a second write). `send()` now guards on
  `headersSent || writableEnded`, and all three `.catch`
  chains in the server callback do too.
- **`ServiceTools` defensive lines guard** (vitest
  unhandled error) — `setLines(Array.isArray ? ... : [])`
  plus a render-side `Array.isArray` guard so a malformed
  payload can't crash the page — already in tree, kept.
- **Lifecycle timeout**: stop via the proxy hit the 3s
  aggregate timeout (daemon stop grace is 10s by
  default). Mesh proxy now gives POSTs a 65s budget, and
  the peer's stop carries a 5s grace. Verified: stop
  round-trip in 5.3s, container exited.
- **`/auth/me` 404** in console harvests — by design in
  dev (auth-off, client treats 404 as the dev session).
  Not a bug.
- **Monaco worker errors** (`Missing requestHandler:
  doValidation/findLinks/getCodeAction/getFoldingRanges`)
  — offline vendored Monaco's language worker isn't
  reachable from the BFF-served build; editor still
  renders and validates. Logged as a known Monaco
  worker limitation; not blocking (compose renders +
  saves).

## What shipped (committed this session, wrap)

- **ADR 0023** — service lifecycle endpoints.
- **Backend** (`internal/services`): `GET
  /stacks/{name}/services` (all services with Docker
  facts), `GET …/services/{svc}/inspect`,
  `POST …/services/{svc}/start|stop|restart` (daemon
  direct, 5s stop grace, 404/502 honest, audit per
  service, bus publish). Wired in `cmd/peer/main.go`;
  routes added to the ADR 0022 mesh proxy verbatim.
- **UI**: `ServicesTable` — State/Service/Container/
  Image/Image ID/Health/Uptime/Restart/Ports/Network +
  per-row Start/Stop/Restart; selected service's
  Logs/Exec/Console below (ServiceTools gained action
  buttons too). Two tabs: **Services** (table + stats)
  and **Compose** (Monaco). "Deploy / update" label
  kept (deploy = pull+recreate+health-gate).
- `gen:check` regenerated the TS types from the live
  peer (63 interfaces).

## Verified

- Layer 1 **6/0**; web **134 tests**; `gen:check` green.
- Live: services list + inspect through the mesh proxy
  (test-p1), stop/start/restart round-trips via proxy
  (5s grace), console echo + peer survives disconnect,
  screenshots (remote web detail services tab: table,
  tools, stats; local detail: tabs + loading states).
- Dev stack + DinD peers rebuilt/refreshed to the new
  binary.

## Open / notes for next session

- No single-stack `GET /stacks/{name}` endpoint — detail
  still renders services from the row + the services
  list endpoint (live every 5s).
- ROADMAP #5 remainder now only: logs follow/tail toggle
  + stream filter; baseline sign-off for the stacks
  pages (not regenerated).
