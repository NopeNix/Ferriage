---
date: 2026-12-03
session: 126
slug: scoped-update
topics: [update, deploy, services, backend, ui]
---

# Scoped Update — Update buttons upgrade containers, not the stack

Operator ask: the two Update buttons on stack detail (row icon
+ selection-bar Update) both ran a full-stack deploy. Change:
neither triggers a full-stack upgrade; only the selected /
clicked container(s) upgrade.

## What shipped (ADR 0043)

Wire (backward-compatible, additive):
`POST /stacks/{name}/deploy` accepts an optional
`{"services": [...]}` body (ADR 0033). Absent body = full
deploy — CLI, MCP `deploy_stack`, and the auto-update loop
send no body and are untouched. Present = scoped:
`docker compose pull <svc...>` + `up -d --no-deps <svc...>`,
health gate covers only those services. Explicit empty list
→ 400, invalid JSON → 400, unknown service name → 400
(command: `unknown service(s) X in stack "Y"`, validated
against the rendered compose model's services via
`config --format json`, daemon labels as fallback truth).
Daemon-direct adopted fallback filters its recreate loop
the same way. Mesh proxy already streams the body verbatim
(no change); audit already classifies `deploy` (no change);
OpenAPI gained `DeployRequest`.

Frontend: `api.deployServices` posts the scoped body;
`ServicesTable` row passes `[svc]`, the selection bar passes
`[...selected]`; labels changed from "Update app (stack
deploy)" to "Update app"; `StackDetail` keeps its deploy
result card/error display. ComposeEditor's Deploy / Save &
Deploy stay full-stack by design (editor changes need the
whole model).

## Tests

- Go: `TestDeployScoped` (fake-docker arg log: `pull app` +
  `up -d --no-deps app`, no `--remove-orphans`; ghost → 400
  naming it; empty → 400; invalid JSON → 400) + existing
  suite. Wire packages (api/audit/meshread/migrate) green.
- Vitest: ServicesTable row passes exactly `["app"]`, bulk
  passes exactly the selected set; StackDetail asserts the
  deploy body contains `services:app` and never a bare
  full deploy. 26/26 in the two suites.
- Layer 1: 6/0 (`scripts/test.sh --fast`).
- Visual: baselines `stack-detail-126-before-t1-1920.png`
  and `stack-detail-126-after-t1-1920.png` (t1 detail,
  1920px, real Chrome via CDP). Table renders unchanged;
  only the tooltip/aria label text changed.

## Live proof (:8435, `t1` — 5-service managed stack)

- `{"services":["ghost"]}` → 400 `unknown service(s) ghost…`
- Changed app3's image to `nginx:latest` + Save, then
  scoped `{"services":["app3"]}` → only app3 recreated:
  `20:56:56/nginx:alpine → 21:14:15/nginx:latest`,
  app1/2/4/5 `started_at` unchanged. Gate returned only
  app3.
- Composed restored to all-`nginx:alpine` and app3
  re-scoped back (same command), so `t1`'s model is
  byte-identical to pre-session.

## Notes / gotchas

- A scoped update against the *current* image shows no
  `started_at` change — compose correctly no-ops when
  config+image are identical. The changed-image run above
  is the proof.
- `composeServiceNames` uses `config --format json` (the
  repo's established shape, e.g. `internal/update/compose.go`)
  with a text fallback; no YAML dependency added.
- `PullServices` validates names inside compose too (an
  unknown name fails the pull before the up).
