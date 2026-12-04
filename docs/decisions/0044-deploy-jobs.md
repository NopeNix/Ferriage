---
status: accepted
date: 2026-12-03
---

# 0044 — Async deploy jobs with live pull progress + cancel

## Context

`POST /stacks/{name}/deploy` (incl. the ADR 0043 scoped form)
is a single synchronous request: `docker compose pull` runs
with stderr captured and discarded, `up` is invisible, and the
health gate blocks the HTTP request until it settles or times
out. The UI could only show "deploying…" and then a static
healthy/unhealthy + per-service list. There was no download
or extraction progress and no way to cancel — closing the
browser did nothing to the running compose subprocess.

## Decision

Add an async job layer next to, never replacing, the sync
endpoint (operator decision, session 127):

- `POST /stacks/{name}/deploy-jobs {"services":[...]}`
  → `202 {id}`. Same validation as sync deploy (unknown /
  empty services → 400, adopted-unreachable → 409, ghost →
  404). Absent body = full-stack deploy. The request context
  is deliberately NOT passed to the worker (migrations
  precedent, ADR 0025): closing the browser cancels nothing.
- `GET /stacks/{name}/deploy-jobs/{id}` → job snapshot:
  phase (`pulling` → `recreating` → `health-checking` →
  `done`), status (`running` / `done` / `failed` /
  `cancelled`), per-image pull progress, and the final
  `DeployResult` (`result`, present once settled).
- `POST /stacks/{name}/deploy-jobs/{id}/cancel` → cancels
  the job's context. Because every stage hangs off that
  context (compose subprocess, Docker `ImagePull` stream,
  health gate), cancel works at any stage. Cancelling a
  settled job is a no-op 200.
- Jobs are in-memory only (peer-local, never synced):
  a peer restart drops them, exactly like SSE revs
  (ADR 0013). One active deploy job per stack; starting a
  second while one runs is a 409.
- Pull runs through the Docker Engine `ImagePull` stream
  (not `docker compose pull`) so each layer reports
  `progressDetail {current, total}` — download and
  extraction progress per layer, per image. `docker compose
  up` then recreates from the pulled images; the gate is
  unchanged.

Wire note: additive only. Sync `POST /deploy`, CLI, MCP and
auto-update are untouched; jobs are a new family of routes
proxied through the ADR 0022 mesh stack proxy like any
other stack endpoint.

## Consequences

- The UI can show a live status bar: phase, determinate
  progress (current/total bytes, layer index), and a working
  Cancel at every stage.
- Success banners can auto-dismiss and errors can stick
  until dismissed — the client, not the peer, owns that.
- The peer does no job persistence; a restart during a
  deploy loses the job record (the containers may still be
  mid-recreate, same as today when the peer dies mid-sync-
  deploy).
