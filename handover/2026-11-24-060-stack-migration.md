---
date: 2026-11-24
session: 060
slug: stack-migration
topics: [migrate, mesh, snapshot, ui]
---

## Done

- **ADR 0025** (`docs/decisions/0025-stack-migration.md`): async peer-side migration jobs, settings modal, Stacks → Migrations page.
- **Backend** (`internal/migrate`): `POST /peer/mesh/migrate` (202) + `GET /peer/mesh/migrations[/{id}]`; orchestrator streams export → import peer-to-peer (browser-independent); jobs in `.ferriage/migrations.jsonl` (reporting peer only), running-at-restart → `interrupted`; SSE topic `migrations`; audit `migrate`; notify `migrate.ok/failed`.
- **Snapshot fix**: `Restore` merges into an existing state dir (synced copy) — identical files keep mtime, volumes still refuse. This was the live blocker for any synced-peer migration.
- **Cleanup endpoints**: `POST /stacks/{name}/down-v` + per-service `down-v`, proxied through the mesh proxy; move-full deletes the state dir + tombstones the delete (ADR 0012).
- **UI**: checkbox column + select-all + selection bar on Stacks; `MigrateDialog` with all ADR 0025 settings (move-stop default, move-full double-confirm for `-v`); **Stacks → Migrations** leaf with list + Sheet detail (Overview/Stacks/Steps), live over the `migrations` topic.
- **Tests**: layer 1 **6/0**, web **144** (new: StacksTable selection + dialog, Migrations list/detail). Baselines saved: `ui-2026-11-24-stacks-select.png`, `ui-2026-11-24-migrations.png` (pending sign-off).

## Live proof (DinD test peers, dev peer :18080)

- Job `d16488…`: P1 `web` (state, running) → P2, move-stop + preserve. All steps OK (~13s): resolve → preflight → stop → snapshot-transfer → start-target (healthy) → cleanup (move-stop). Target now runs `web`; source `web` stopped (`stop` semantics, containers kept).
- Job `27a4c2…`: same move again → `skipped` (target already running it), job status `done` — conflict-skip works.
- First attempt (before the Restore merge fix): failed safely at `snapshot-transfer: 400 stack already exists`, source stopped, nothing half-moved.

## Operator asks / next

- Baselines pending operator sign-off (stacks-select, migrations).
- Dev stack rebuilt + redeployed (`:18080` peer, `:8435` UI, images tagged `latest`/`skeleton` per dev compose) — `ferriage-nbg.sec.nopenix.de` shows the work.
- Not done: CLI twin for migrate, MCP tool, pull_images wiring (setting is persisted but deploy still uses `up -d` without a pull step — see ADR for the follow-up), remote adopted volume capture (remote adopted stacks migrate compose-only; local adopted captures volumes).
