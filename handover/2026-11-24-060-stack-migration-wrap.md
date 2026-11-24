---
date: 2026-11-24
session: 060
slug: stack-migration-wrap
topics: [migrate, mesh, ui, bugs]
---

## State at wrap

- Dev stack live: peer :18080 (binary from commit `58bf4a0`+badge work uncommitted on main — **uncommitted changes exist**, see below), UI :8435 rebuilt with the migrating badge. DinD peers p1–p4 all restarted on the current binary (bind-mount refresh requires restart).
- Commits on main this session: `63613c8` (ADR 0025 migration feature), `8e03674` (deploy-timeout masking + fixture commands), `58bf4a0` (binary-skew preflight). **Uncommitted**: the migrating-badge UI (StacksTable badge + App deep-link + Migrations `initialSelected`/`initialTab`) and two **known open bugs** below. Tests: layer 1 6/0, web 18/18 on the touched suites (full suite was 144 before badge work).

## What shipped (session 060)

1. **ADR 0025 stack migration** (`docs/decisions/0025-stack-migration.md`): async jobs on the reporting peer (`POST /peer/mesh/migrate` 202, `GET /peer/mesh/migrations[/{id}]`), `.ferriage/migrations.jsonl` (reporting peer only), SSE topic `migrations`, per-batch settings modal (move-stop default, move-full double-confirms `-v`, preserve state), Stacks → Migrations page (list + Sheet detail Overview/Stacks/Steps). Snapshot `Restore` merges into an existing synced state dir (identical files keep mtime; volumes still refuse). Live-proved P1→P2 and P2→P4.
2. **Deploy-timeout masking fix** (`internal/migrate/peer.go`): `PeerClient` cloned per call with `Timeout = max(caller, budget)` so a remote peer's 120s health gate isn't killed by the mesh client's 30s — the real `502 detail` (e.g. `health gate timed out: worker(exited)`) now reaches the step log. Regression `TestDeployUnhealthySurfacesGateDetail`.
3. **Fixture fix** (`scripts/test-peers.sh`): `data` worker + `tools` runner got `command:` in their seeded compose (alpine's `/bin/sh` exits instantly otherwise, so the gate *correctly* failed). Live DinD compose files patched in place.
4. **Binary-skew preflight**: `x-merge-synced-dirs` marker on the import operation; orchestrator checks the target's `/openapi.json` and fails early with *"target peer … runs an old binary … — upgrade it first"* (`TestMergePreflightOldPeer`).
5. **Migrating badge (uncommitted, needs commit)**: `StacksTable` fetches `GET /peer/mesh/migrations` live (`useLiveTopic("migrations")`), badges rows in a running/queued job with a pulsing "migrating…" badge keyed `peerUrl|stack` (`migratingIndex`, settled jobs excluded); clicking stops propagation and deep-links via `App.onOpenMigration` → `Migrations initialSelected + initialTab="steps"` (remount via `key`). Vitest covers the badge render/click/no-badge-on-settled. Real-browser E2E was attempted but the test stacks move in <1s (see bug 1), so the badge was only verified by tests + one transient screenshot session (badge appeared, click opened the Sheet on Steps, but the job had finished by then).

## Open bugs (found this session, NOT fixed — next session)

1. **Unlabeled volumes are silently skipped by export** (`internal/snapshot/snapshot.go:resolveVolumes`): a volume is captured only if it has `com.docker.compose.project=<stack>` label or `<stack>_` name prefix. A bare `docker volume create bigdata` mounted into a stack is **dropped from the snapshot without any record** — the operator's 3 GB "move" was a compose-only archive and took <1s. The target's empty `big_data` came from `compose up`, not the snapshot. Fixes: (a) label fixture volumes at creation; (b) better: make export **record skipped volumes** in the manifest (and Surface them in the migrate step detail) instead of dropping them silently. This also explains bug 2.
2. **`stripVolumes` buffers the whole archive** (`internal/migrate/orchestrate.go`): the `include_volumes=false` path does `io.ReadAll` on the full snapshot (3 GB) before filtering, so a compose-only copy still downloads/buffers everything and can hit the 150s `LongTimeout` (`snapshot-transfer: … context deadline exceeded`, observed live on the `big` stack). Fix: stream-filter the tar in flight (copy entries, skip `volumes/`, rewrite the manifest) instead of buffering.

## Live mesh state at wrap (DinD)

- p1: `data` (stopped), `web` (2/2 running). p2: `data` (2/2), `web` (stopped). p3: `big` (1/1 running — **3 GB volume `bigdata`, labeled, on p3; a `big_data` empty volume also exists on p4** from the failed transfers), `cache` (2/2, replica re-seeded with `--restart unless-stopped sleep 3600`). p4: `data` (2/2 — from P2→P4 move-full), `tools` (1/1), `web` (2/2).
- The `big` stack was migrated P3→P4 several times; final state: source p3 stopped by move-stop, target p4 has the stack dir + empty volume but the 3 GB never transferred (bug 1) — **clean it up or leave it; the source still has the data**.
- Dev peer job history includes the failed `big` moves (`snapshot-transfer: context deadline exceeded` etc.) — see `GET /peer/mesh/migrations` for the full trail.

## Next session

1. Fix bugs 1+2 above (export skip-visibility + streaming stripVolumes), with tests.
2. Re-run the 3 GB `big` move live — this time it should take real time, and the **migrating badge can be screenshotted mid-transfer** (that's how to finish the badge E2E).
3. Commit the badge UI + bug fixes; baseline the badge PNG (`tests/baselines/ui-2026-11-24-*.png` from session 060 are pending operator sign-off).
4. Follow-ups from ADR 0025: CLI/MCP twins for migrate, `pull_images` wiring (setting persisted, deploy still `up -d` without pull), remote adopted-stack volume capture (compose-only today).
