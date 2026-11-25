---
date: 2026-11-25
session: 069
slug: migrate-verify-next
topics: [migrate, verify, pull, preflight]
---

## Decision (operator-signed, next session build)

Build **option B verification preflight** as a switchable
migration step, **default on**, with two modal switches.
Goal: know at migrate time that the stack **can start on
the target** (pullable images + renderable compose) without
starting/containers.

## Why

`Settings.PullImages` already exists (migrate.go:72, modal
"Pull images before start", DefaultSettings false) but
**nothing calls it** — no orchestrator branch, no
`POST /stacks/{name}/pull` (`deploy.Pull` exists unused).
Failure only surfaces when the operator presses Start later.
`deploy.Pull` = `docker compose pull` exists;
`internal/update/renderCompose` already does
`docker compose config --format json` (render in update/compose.go).

## Build spec (next session)

### Settings (two switches, both default ON)

- NEW `verify_render` bool, default **true**:
  "Check the compose file renders on the target — renders
  only; catches bad YAML / env / extends. Starts nothing."
- `pull_images` flipped default **false → true**:
  "Pull images on the target — downloads every image;
  catches missing/private images. Starts nothing."
- Wire map: `migrate.Settings` ↔ `api.MigrationSettings`
  (+ openapi.go schema + `web/src/api/types.ts` regen).
  `toAPISettings` in migrate/handler.go must copy
  VerifyRender both ways.

### Backend

- `deploy` package: `Render(ctx, stackDir, cfg) error`
  (config --format json, mirror update/renderCompose shape).
- Endpoint `POST /stacks/{name}/pull` (and maybe
  `POST /stacks/{name}/render`? only if needed — orchestrator
  needs both over HTTP to a **remote** target): pick
  discrete routes `POST …/pull`, `POST …/render`.
- Mesh proxy routes (meshread RegisterStackProxy table):
  add both verbatim (ADR 0022 precedent).
- PeerClient: `Pull(ctx,name)`, `Render(ctx,name)` in
  migrate/peer.go, LongTimeout.
- Orchestrator step order after import, before cleanup:
  1. `verify-render` (if VerifyRender) → step, fail +
     **block cleanup** on failure (like unhealthy deploy).
  2. `verify-pull` (if PullImages) → same.
  3. `start-target` per start_mode (060 preserve: stopped →
     import-only — i.e. verify still runs on stopped stacks,
     which is the point).
  - `remote` targets: call over HTTP. `self` target: HTTP
    to own endpoint (same as Deploy, no special-case disk).
  - Failure = stack failed; `remove_source_only_if_healthy`
    already gates cleanup — reuse, don't invent a new gate.
  - Job stores settings snapshot (already happens) so
    Migrations detail shows the switches.

### UI (MigrateDialog.tsx)

- Target section, two checkboxes (shadcn Checkbox pattern):
  - `migrate-verify-render` "Check the compose file renders
    on the target" + hint above.
  - `migrate-pull-images` "Pull images on the target" +
    hint above (keep testid for existing test? check
    Migrations.test.tsx expectations).
- DEFAULTS: `verify_render: true, pull_images: true`.
- DEFAULTS in MigrateDialog.tsx must match
  `migrate.DefaultSettings()`.

### Tests — "test the shit out of everything" (operator)

- Go fake-peer matrix: render×pull on/off ×
  start_mode preserve-stopped / preserve-running / always /
  never × success + render-fail + pull-fail.
  Assert: verify steps recorded; failed verify → stack
  failed + source NOT cleaned (SourceMoveFull/Stop),
  and no deploy on verify fail.
- deploy Render/Pull unit (fake compose binary? check
  existing deploy tests for exec mocking — if none, test
  handler routing: 409 adopted, 404 ghost, 200 state).
- handler validation: bad verify values can't exist (bool).
- gen:check: regenerate openapi + web types, assert green.
- Web: MigrateDialog defaults + toggle flips send correct
  settings; Migrations detail renders verify steps.
- Layer 1: `scripts/test.sh --fast` 6/0 + web tests.
- Live DinD: seed a stack with a **bad image tag** on P1,
  migrate P1→P2 with defaults on → expect verify-pull
  failed step, source kept; retry with a real image →
  done. Also a bad-YAML case for render-fail. Browser:
  open Migrations detail, screens both steps.

### Docs

- ADR 0031 (new): target verification preflight —
  render+pull, no containers; failure blocks cleanup;
  settings defaults; why not create --pull (side effects)
  and why not deploy-then-stop (side effects, cost).
- Amend ADR 0025 settings table if it documents
  pull_images as false default.
- Self-document: `OPERATOR` flagged: defaults ON means
  every migration now pulls images (bandwidth/registry ops
  = intentional per operator; switches exist).

## Guardrails (from prior sessions)

- DinD: `CGO_ENABLED=0 go build` to `.test-peers-bin/` +
  `docker restart` (inode trap — file replace alone does
  nothing).
- Dev stack: rebuild `--build peer ui` with
  `FERRIAGE_TAG=skeleton FERRIAGE_PORT=18080
  FERRIAGE_UI_PORT=8435 FERRIAGE_VERSION=dev
  FERRIAGE_COMMIT=wip-069`; verify on :8435.
- No push/release/tag without operator sign-off.
- Pre-existing throttle flake: TestProgressTicksThrottled
  can show 31 vs <=30 under load; passes solo — not this work.
