---
date: 2026-12-03
session: 126
slug: scoped-update
topics: [update, deploy, adr-0043, compose]
---

# Scoped Update (ADR 0043)

- `POST /stacks/{name}/deploy` + optional `{"services":[...]}`
  body = per-container upgrade: `pull <svc>` + `up -d
  --no-deps <svc>` + gate on those only. No body = full deploy
  (CLI/MCP/auto-update untouched).
- Explicit empty list / unknown service / bad JSON → 400.
  Unknown-service validation = rendered compose model
  (`config --format json`, update/compose.go shape) ∪ daemon
  labels; text fallback when render fails.
- Update buttons (row + bulk) scoped; ComposeEditor Deploy
  stays full-stack. Same-image scoped update no-ops in
  compose (no started_at change) — proof needs a changed
  image (t1: alpine → latest on app3 only).
