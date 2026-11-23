---
status: accepted
date: 2026-11-23
---

# 0023 — Service lifecycle endpoints (start/stop/restart)

## Context

Session 057 shipped the peer-aware StackDetail workbench
(ADR 0022) with services, logs/stats/exec/console and the
compose editor. The operator (session 058) asked for a
services list with meaningful Docker columns plus
start/stop/restart per service and an "update the stack"
action — the ROADMAP #5 remainder.

## Decision

**Per-service lifecycle via the daemon directly**
(no compose dependency, works for adopted stacks):

- `GET /stacks/{name}/services/{svc}/inspect` →
  one service's Docker facts: image (resolved to digest),
  image id, state, health, started-at, exit code, restart
  policy, network mode, ports (container → host), labels
  count, mounts (type/source/destination).
- `GET /stacks/{name}/services` → the same for every
  service of the stack (one response, already used by
  the table; `GET /stacks` already carries the coarse
  fields — this adds the inspect-deep ones).
- `POST /stacks/{name}/services/{svc}/start|stop|restart`
  → daemon ContainerStart/Stop/Restart. Locked to
  existing containers only (no create/remove). Audited
  as a mutating action per service, same shape as exec.
- Compose `up` is untouched: deploy stays the compose
  path (`POST /stacks/{name}/deploy`).

**"Update the stack"** reuses the existing `deploy`
action — pull + recreate + health gate — because on
restart-less stacks "update" means "make the running
containers match the compose file", which is exactly
deploy. The UI labels the Deploy button "Deploy / update".

**Mesh proxy (ADR 0022)**: the new routes are added to
the `/peer/mesh/stacks/{name}/...` proxy table verbatim,
so every button below works on remote rows too. Audit
runs on the owning peer, like every other proxy call.

### Wire (additive, backward-compatible)

- `ServiceDetail{service, container, image, image_id,
  state, health?, has_healthcheck?, started_at?, exit_code?,
  restart_policy?, network_mode?, ports[]?, mounts[]?}`
  on `GET /stacks/{name}/services/{svc}/inspect`;
  `ServiceDetails{services[]}` on `GET /stacks/{name}/services`.
- Lifecycle POSTs return `ServiceActionResult{service,
  action, ok, detail?}`.

## Consequences

- The Services tab is a real Docker table: image,
  health, ports, uptime-ish started-at, restart policy,
  per-row start/stop/restart + logs/exec/console.
- Adopted stacks gain lifecycle control (they already
  had logs/stats/exec); file-backed actions stay gated.
- No new stored state; the daemon is the source of truth
  for container facts, as everywhere else.
