---
status: accepted
date: 2026-12-03
---

# 0043 — Scoped deploy (the Update buttons upgrade containers, not the stack)

## Context

The stack-detail Services table had two Update buttons — the
row icon per container and the selection-bar Update for the
selection — and both ran a full-stack `POST /stacks/{name}/deploy`.
There was no per-service upgrade path: operators had to redeploy
the whole stack to refresh one container.

## Decision

`POST /stacks/{name}/deploy` accepts an optional
`{"services": [...]}` body (ADR 0033 — payload in the body,
never a query string). Absent body = full deploy, unchanged.
Present = scoped: `docker compose pull <svc...>` then
`docker compose up -d --no-deps <svc...>`, so a per-container
Update recreates only the named containers from the compose
model at latest images. The health gate covers only the named
services. An explicit empty list is a 400 (never a silent
no-op); unknown service names are a 400 (validated against
the rendered compose model's service names, with daemon
labels as the fallback truth). The daemon-direct adopted
fallback filters its recreate loop the same way.

## Consequences

- The Update buttons (row + selection bar) are scoped and
  labelled "Update <name>" with no stack-deploy call.
- ComposeEditor's Deploy / Save & Deploy stay full-stack by
  design (editor changes need the whole model).
- Wire addition is backward-compatible: CLI, MCP
  `deploy_stack`, and the auto-update loop send no body and
  are unaffected.
