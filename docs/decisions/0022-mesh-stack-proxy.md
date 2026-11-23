---
status: accepted
date: 2026-11-23
---

# 0022 — Mesh stack proxy: remote control of any stack in the mesh + adopted compose read

## Context

Session 056 (DinD test peers) exposed that `StacksTable`
(ADR 0021) lists every mesh peer's stacks, but `StackDetail`
(predates the mesh table) only talks to the *local* peer:

- Remote-peer stacks 404 on compose/logs/stats/exec/console.
- Local adopted stacks 409 on compose (no state dir) even
  though the peer knows the real compose file path via the
  `com.docker.compose.project.config_files` Docker label —
  the detail page never shows a compose file anywhere.
- Import on a remote row silently targets the local peer.

The operator chose **remote control (option B)**: clicking
any mesh row opens a working workbench for that stack,
including deploy/export/import on the owning peer. The UI
never calls a remote peer directly (ADR 0015/0020: the UI
reads through the reporting peer; `peer=<url>` proxies are
the established shape).

## Decision

### 1. `GET /peer/mesh/stack-proxy` (write-through mesh proxy)

One proxied surface on the reporting peer for the stack
endpoint family, keyed on `?peer=<configured-url>` —
mirrors the ADR 0020 range proxy exactly:

- Paths (all with `?peer=...`):
  - `GET /stacks/{name}/compose`
  - `PUT /stacks/{name}/compose`
  - `POST /stacks/{name}/deploy`
  - `POST /stacks/{name}/export`
  - `POST /stacks/{name}/import`
  - `GET /stacks/{name}/stats`
  - `GET /stacks/{name}/services/{svc}/logs`
  - `POST /stacks/{name}/services/{svc}/exec`
  - console WS upgrade: `GET /stacks/{name}/services/{svc}/console`
- `peer` must be a configured mesh peer URL (or server-side
  self = the existing direct route, no recursion). Anything
  else is 404 — the proxy can never be aimed at an arbitrary
  host (SSRF guard, ADR 0020). Bodies stream; the proxied
  status code and body pass through verbatim (409/404 from
  the owning peer stay honest). Dead peer → 502 with the
  ADR 0018 `error_kind` vocabulary, never 500.
- Audit: the proxy forwards `X-Ferriage-Actor` (BFF-set);
  the owning peer's audit middleware records the mutate
  under its own action names — one entry per real action,
  recorded where it happened.
- `GET /peer/mesh/stacks` is unchanged.

### 2. Adopted compose read fallback (additive wire)

`GET /stacks/{name}/compose` for an adopted stack (no state
dir) falls back to reading the labelled compose file
(`com.docker.compose.project.config_files`, first entry) —
read-only. Additive `source` field on `ComposeResponse`:
`"state"` (default, old field absent on old peers) or
`"adopted"`. The existing 409 message stays for PUT/deploy/
export: writing into an operator checkout outside the state
dir is out of scope for v0.1.0 (import first). Adopted read
is bounded (existence + 4MB cap enforced by the same max).

## Consequences

- Every mesh row opens the same workbench: services (tabs),
  compose (view for adopted, edit for state), logs/stats/
  exec/console, deploy/export/import — on the owning peer.
- No new stored state; the proxy is stateless forwarding.
- Zone 2 unchanged: authenticated operators are trusted;
  the proxy widens reach, not privilege — same handlers,
  same validation, same audit, on the owning peer.
