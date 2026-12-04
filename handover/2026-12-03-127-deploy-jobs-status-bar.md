---
date: 2026-12-03
session: 127
slug: deploy-jobs-status-bar
topics: [ui, deploy, jobs, ADR-0044]
---

# 127 — Async deploy jobs + status bar (ADR 0044)

## Ask

Stack detail: during a scoped Update the bottom
`healthy / app1 running / app2 running` block was
unwanted. Operator asked: merge CPU/Memory/IO/Network
cells into one status bar for pull+redeploy, with real
download/extraction progress; success stays 5s, errors
stick until ✕; cancel works at any stage. Scope
confirmed: both scoped Update and full Deploy; stats
fully disappear during an update and return after; sync
`POST /deploy` stays as-is (CLI/MCP/auto-update).

## What shipped

**Backend** (`internal/deploy/`):
- `jobs.go` — in-memory `JobStore` (one running job per
  stack, settled pruned after 20min), `parsePullStream`
  folding Engine `ImagePull` JSON into per-layer
  aggregates (current/total, layers done/total, MB,
  MB/s, elapsed, ETA), `pullImageWithProgress`.
- `handler.go` — `POST /stacks/{name}/deploy-jobs`
  (202 `{id}`, same validation as sync deploy),
  `GET …/{id}`, `POST …/{id}/cancel`; `runDeployJob`
  worker detached from request ctx (migrations
  precedent): pull (Engine, per-layer) → recreate
  (`CommandContext` compose up, so cancel kills it) →
  health gate on the same ctx. Daemon-direct adopted
  fallback answers an immediately-settled job (no pull
  progress there).
- `deploy.go` — `composeCmdProjectContext` twin.
- `internal/api/types.go` + `openapi.go` — DeployJob*
  schemas; drift test pinned.
- `internal/meshread/meshread.go` — three proxy routes
  (`rewritePath` was already generic).
- `internal/audit/middleware.go` — deploy-jobs start +
  cancel audited as `deploy`; poll (GET) exempt.

**Frontend**:
- `api/client.ts` — `startDeployJob` / `deployJob` /
  `cancelDeployJob` (BFF is a passthrough, no route
  list to update).
- `components/deployJob.ts` — `useDeployJob` hook
  (start → 1s poll → settle; cancel; dismiss).
- `components/DeployStatusBar.tsx` — phase label,
  determinate bar in pull (aggregate current/total),
  per-image layer detail (layer i/n, bytes, speed,
  ETA, layer id), Cancel while running, ✓ success
  auto-dismiss 5s, ✕ sticky errors/cancel.
- `StackDetail.tsx` — status bar above the split/tabs;
  old bottom deploy-result/error block removed; jobs
  own Update (scoped) and ComposeEditor Deploy/Save &
  Deploy (full).
- `ServicesTable.tsx` — `statsHidden` drops the 4 stat
  columns + cells while a job runs; returns on settle.
- `ComposeEditor.tsx` — optional `onDeploy`/`deploying`.

**Tests**: Go — `TestParsePullStream` (+error/cancel),
`TestComposeServiceImages`, `TestDeployJobStartPollCancel`
(400/404/202/poll/cancel/404s), `TestDeployJobOnePerStack`
(409). Web — `DeployStatusBar.test.tsx` (5),
`deployJob.test.ts` (3); StackDetail suite updated to
the job flow. Layer 1: **6/6** (web 251 — two latent
1s-`waitFor` flakes in App/PeerList.name hardened with
explicit timeouts + `testTimeout: 30000` in vite
config; note for future suites).

**Live proof** (dev host `t1` :8435, real Chrome CDP,
1920px): baseline stack detail with stats visible;
Update app1 → status bar "Pulling images / running /
working…" with Cancel, stats gone; settled → "Done /
done / nginx:alpine complete · layer 1/1 / healthy /
app1: running", stats back; Update app2 → Cancel →
"Done / cancelled / context canceled", stats back.
Baselines: `tests/baselines/stack-detail-127-*.png`.
API proof: 202 → poll → done with `result.healthy`.

## Carry-overs

- Real layer-byte download proof needs a cache-miss
  pull (nginx:alpine is cached on t1; `dbmem-mariadb`
  pins mariadb:11, so don't rmi it).
- Headless-Chrome CDP on this box: keep the browser
  fresh per run (stale tabs wedge the wait loops);
  `cdp-interact` waits on the list page (`5 stacks` +
  rows) — go straight to detail via fresh targets.
