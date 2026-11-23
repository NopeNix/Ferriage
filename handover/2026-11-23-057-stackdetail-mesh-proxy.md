---
date: 2026-11-23
session: 057
slug: stackdetail-mesh-proxy
topics: [stackdetail, mesh-proxy, compose, console, ui]
---

## Operator ask

StackDetail deep-dive (ROADMAP #5): "when I click on a
stack I expect to see the services and also to be able to
edit the compose file and see infos about it but rn its
not showing a single compose file". Then: full remote
control for remote rows (option B).

## Diagnosis

Two stacked causes, both verified live:

1. **Every clickable stack was `adopted`** (label-only,
   no state dir) → peer answered `GET compose` with 409
   and the UI hid the editor. Compose never rendered
   anywhere.
2. **StackDetail was local-only**: `StacksTable`
   aggregated the mesh (ADR 0021) but `onOpen(row.stack)`
   threw away the peer; every action hit the local peer
   → remote rows 404'd on logs/stats/exec/console.

Also found: the label path lives on the *daemon host* —
a peer container can't see `/home/...` in its rootfs, and
DinD test stacks existed only as `docker run` rows with
**no compose label at all** (no file ever created).

## What shipped (committed this session, wrap)

- **ADR 0022** (`docs/decisions/0022-mesh-stack-proxy.md`):
  mesh stack proxy + adopted compose read.
- **Backend**:
  - `GET /stacks/{name}/compose` adopted fallback: same-
    fs read → `/host-root` mount read (deploy compose now
    bind-mounts `${FERRIAGE_HOST_ROOT:-/home/user}` at
    `/host-root`, ro) → daemon `CopyFromContainer` per
    service container. Additive `source` field
    (`state`/`adopted`); PUT stays 409. OpenAPI +
    `web/src/api/types.ts` regenerated (`gen:check` green
    vs the live peer).
  - `GET/PUT/POST /peer/mesh/stacks/{name}/...` proxy
    (meshread `StackProxyHandler`, ADR 0020 pattern):
    compose/deploy/export/import/stats/logs/exec proxied
    with `?peer=<configured-url>`; configured-peers-only
    (SSRF guard), dead peer = 502 + `error_kind`, owning
    peer's status/body verbatim, audit actor forwarded.
    Console WS: second raw pipe (`serveWS`) — hijack and
    pipe bytes both ways; BFF pipe was already generic.
  - `cmd/peer/main.go`: `RegisterStackProxy` wired.
- **UI**:
  - `api/client.ts`: every stack call takes optional
    `peer`; `consoleUrl` builds the proxied WS URL.
  - `StackDetail`: peer-aware (`host` + `peerUrl`),
    service **tabs** (one service's tools at a time,
    ROADMAP #5), host line, remote via proxy note;
    `ComposeEditor` read-only lock + badge for adopted;
    Monaco model path now embeds the peer.
  - `StacksTable.onOpen` now passes the whole
    `MeshStackRow` (incl. `peerUrl`); App refresh keeps
    local rows fresh by name, remote rows stay pinned
    (their peer owns the truth).
  - `ServiceTools` defensive `lines` guard (unhandled
    error in vitest).
- **Test fixtures**: `scripts/test-peers.sh` now seeds
  real `/stacks/<project>/compose.yaml` on each DinD
  peer and labels stacks with config_files/working_dir;
  existing containers are labelled in place (no wipe
  needed). Note: compose under the peer's state dir
  makes test rows `state` origin — that exercises the
  editable path; the adopted path is covered by local
  `deploy`/`scripts`/`owui-tooling` (read-only badge).

## Verified

- Layer 1 **6/0**; web **131 tests** + gen:check green.
- Live on `:18080`/`:8435` against DinD peers:
  - Local `deploy`/`scripts`/`owui-tooling` compose
    serves with `source: "adopted"`; UI shows the
    editor + read-only badge. `demo` stays honest 409
    (label points at a dead /tmp path).
  - Remote `web` on test-p1: compose + stats + logs +
    exec proxied; console WS echo round-trip through
    BFF → reporting peer → test-p1; screenshots show
    host header, service tabs, routed stats, compose.
  - Proxy guards: missing peer → 400, unconfigured
    peer → 404, dead peer → 502 with `error_kind`.
  - Dev stack rebuilt + redeployed (peer + UI healthy);
    test peers refreshed to the new binary.

## Open / notes for next session

- `GET /stacks/{name}` single-stack detail endpoint
  doesn't exist — `StackDetail` re-renders from the
  row's embedded `services[]` (adopt labels). Fine for
  now; a live refresh of service state on the detail
  page would need that endpoint or a refetch of the
  mesh rows while open.
- ROADMAP #5 remainder: service lifecycle actions
  (restart/stop/start) still need the backend endpoint;
  logs follow/tail toggle + stream filter; deploy
  result section "clears/replaces honestly" is the
  current `result` state (unchanged semantics).
- Baselines for the stacks pages were not regenerated
  (sign-off); `gen:check` is green.
- DinD peer binary refresh: stop peers first, then
  `cp` the new binary over `.test-peers-bin/` (running
  containers hold it busy — "Text file busy").
