---
status: accepted
date: 2026-11-29
---

# 0040 — Adopted vs state stacks: capability matrix (I-091-06)

## Context

Stacks come in two origins (ADR 0030): **state stacks** (Compose
under the peer's state dir, Ferriage-managed) and **adopted
stacks** (label-adopted running containers, no state dir). The
function test (session 091) flagged an asymmetry: service
lifecycle (start/stop/restart, logs/exec/console) works on
adopted stacks, while file-backed actions (deploy, down-v,
remove, backup, update) 409. After I-091-01 the down-v gate
made the split sharper, but the contract was implicit.

## Decision

The asymmetry is **intentional and codified**:

- **Daemon-direct actions work on adopted stacks** — they go
  straight to the Docker daemon (ContainerStart/Stop/Restart,
  logs/exec/console attach). No compose file needed. These are
  `internal/services`, `internal/logs`, `internal/exec`,
  `internal/console`, `internal/stats`.
- **File-backed actions 409 on adopted stacks** — they need the
  compose definition. They answer the shared
  `state.ErrAdopted(name)` 409 ("import it first") instead of
  a misleading 404. These are deploy, down-v (services),
  remove, backup Run/Restore, update policy/run.
- **Migrate is the orchestrator exception** — move-full cleanup
  via the migrate path proceeds on adopted stacks (the
  `X-Ferriage-Migrate` header marks it; only the migrator sets
  it). Direct operator calls stay 409.

## Matrix

| Action | State stack | Adopted stack |
|---|---|---|
| Service start/stop/restart | ✅ | ✅ (daemon-direct) |
| Logs / exec / console | ✅ | ✅ (daemon-direct) |
| Stats / list / inspect | ✅ | ✅ |
| Deploy (compose) | ✅ | 409 (import first) |
| Stack down / down-v | ✅ | 409 (except migrator) |
| Remove | ✅ | 409 |
| Backup / restore | ✅ | 409 |
| Update policy / run | ✅ | 409 |

## Consequences

- New endpoints must classify themselves into one column and
  inherit the gate (`state.IsStateStack` / `state.ErrAdopted`).
- ROADMAP 5.2 #4/#5 (stack list/detail) renders the origin
  badge and disables file-backed actions per this matrix —
  the row already carries `origin` from `GET /stacks`.
