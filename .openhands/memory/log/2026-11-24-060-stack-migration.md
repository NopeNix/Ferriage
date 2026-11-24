---
date: 2026-11-24
session: 060
slug: stack-migration
topics: [migrate, mesh, snapshot, sync]
---

## What shipped (ADR 0025)

- **Async migration jobs on the reporting peer**: `POST /peer/mesh/migrate` (202) + `GET /peer/mesh/migrations[/{id}]`. Orchestrator streams export(source) → import(target) peer-to-peer in Go — browser-independent by design, per operator.
- **Job store**: `.ferriage/migrations.jsonl` (peer-local, never synced). Running jobs at startup → `interrupted`, never auto-resumed. New SSE topic `migrations`.
- **Settings** (one modal, captured per job): include_volumes, stop_before_snapshot, source_action (`copy`/`move-stop` default/`move-full` with extra confirm for `-v`), remove_source_only_if_healthy, start_mode (`preserve` default/`always`/`never`), pull_images, backup_source_first, notify. Conflict = skip that stack, continue. Adopted = labelled compose + volumes.
- **UI**: checkbox column + select-all-visible + selection bar on `StacksTable`; `MigrateDialog` (target list excludes self only when no remote target exists); new menu leaf **Stacks → Migrations** with list table + Sheet detail (Overview/Stacks/Steps tabs, Peers → Performance pattern), live via `migrations` topic.
- **Backend extras**: `POST /stacks/{name}/down-v` + `POST /stacks/{name}/services/{svc}/down-v` (adopted move-full), mesh proxy routes for both, audit `ActionMigrate`, notify `migrate.ok/failed`.

## Expensive learnings

- **Files are synced, volumes/containers aren't.** `stacks/<name>/compose.yaml` replicates to every peer, so a *synced copy* of the target stack already exists on the destination. That broke migration: `snapshot.Restore` refused any existing dir ("stack already exists"). Fix (in `snapshot.Restore`): keep an existing state dir and **merge** — identical files skipped (mtime preserved, no sync churn), differing files written; **volumes still refuse on existing** (they're data). Preflight in migrate only refuses when the target is actually *running* that stack (Docker-label check via `FindStack`).
- **Test-peer binary refresh**: `.test-peers-bin/ferriage-peer` is bind-mounted; a plain `go build` produces a *dynamic* binary that dies in DinD (`exec: /opt/ferriage/ferriage-peer: not found`, exit 127). Must use `CGO_ENABLED=0`. Dev peer image rebuild is `docker compose -f deploy/docker-compose.yml build peer` with `FERRIAGE_TAG=latest FERRIAGE_PORT=18080` (the `skeleton` tag is stale; the running dev compose uses `:latest` + port env).
- **Sync clock**: LWW is `(updated_at=file mtime, peer_id, sha)` — each peer's **local wall clock**. Skewed host silently wins conflicts. Mitigations in code: peer_id+sha tie-breaks, origin-gated deletes. No skew detection — accepted for now (homelab NTP), worth an ADR if the mesh grows.
- **Live proof** (DinD, 2026-11-24): P1 `web` (state, running) → P2, move-stop + preserve: all 6 steps OK, ~13s, target running, source stopped. Second run of the same migration → `skipped` (running-stack conflict) with job status `done`. First attempt (before the merge fix) failed safely at import with the source stopped — nothing half-moved.
- **Deploy-timeout masking** (operator's P2→P1 `data` move failed, 2026-11-24): the orchestrator shared the mesh HTTP client (30s total `Timeout`) with the deploy call, whose remote health gate needs 120s. The client killed the request at 30s and **discarded the 502 carrying `health gate timed out: worker(exited)`** — the step showed only `context deadline exceeded`. Fix (`internal/migrate/peer.go`): `PeerClient.do`/`Export` clone the client with `Timeout = max(caller, per-call budget)`, so the remote gate's verdict always arrives. Regression `TestDeployUnhealthySurfacesGateDetail` (fake slow-502 peer) fails on old code, passes on new.
- **Fixture fidelity lesson**: the `data` stack's seeded compose lacked `command:` for its alpine worker (seeded container had a real command, compose didn't) — `alpine:3.20`'s `/bin/sh` exits instantly, so the target deploy gate *correctly* failed. Deploy-health failures must surface the unhealthy service; the test fixture must be deployable. Fixed `scripts/test-peers.sh` (data worker + tools runner commands). Live `data` compose files on P1/P2 patched in place too (sync propagates the fix).
