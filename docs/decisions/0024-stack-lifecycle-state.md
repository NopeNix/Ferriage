---
status: accepted
date: 2026-11-23
---

# 0024 — Stack lifecycle: start/stop with stopped-by-Ferriage in the peer db

## Context

Session 058 shipped per-service lifecycle (ADR 0023).
The operator (session 059) asked for **stack-level**
start/stop, and named the missing piece explicitly:
"stacks stopped by ferriage — again on the peer itself,
in the db". The mesh-read layer (ADR 0015) and the
aggregate stack list (ADR 0021) don't know why a stack
is stopped; the operator wants that state to persist on
the peer and be visible.

## Decision

- **Endpoints**: `POST /stacks/{name}/start` and
  `POST /stacks/{name}/stop` next to the existing deploy.
  `start` → `docker compose up -d` (pull-first like
  deploy, health-gated); `stop` → `docker compose stop`.
  Compose runs in the stack's state dir (same shape as
  deploy's `docker compose up -d`).
- **Adopted stacks**: 409 as before — start/stop need a
  compose file the peer can run; adopted rows can be
  lifecycle-controlled per service (ADR 0023), not as a
  stack.
- **Stopped-by state**: `.ferriage/stacks.json` on the
  peer (sibling of the existing `update.json` file,
  ADR 0009). A stopped-by-Ferriage flag per stack: set
  on stop, cleared on start/deploy. A peer restart
  reads the file, so the state survives restarts.
- **Wire (additive)**: `Stack` gains `stopped_by?: string`
  (the operator-visible marker + timestamp). All list
  surfaces (`GET /stacks`, `GET /peer/mesh/stacks`)
  answer from the same file-backed map — never synced
  (it's peer-local lifecycle state, like the update
  policies).
- **Mesh proxy**: the two new POSTs join the ADR 0022
  proxy table verbatim, so remote rows get stack start/
  stop too. The peer that executes records its own
  stopped-by entry; nothing crosses the wire back.

### Wire (additive, backward-compatible)

- `POST /stacks/{name}/start|stop` →
  `ServiceAction{service: <stack>, action, ok, detail?}`.
- `Stack.stopped_by?: "ferriage" T+TIMESTAMP` (new
  optional field; absent for stacks that were never
  stopped by Ferriage).

## Consequences

- The Stacks table can badge a stack "stopped by
  Ferriage" even after every peer restarts — the
  memory is on disk, peer-local, never synced.
- Start/stop inherit deploy's health gate handling:
  start is health-gated (timeout surfaces as the
  existing 502 + result pattern), stop is a plain
  daemon call.
