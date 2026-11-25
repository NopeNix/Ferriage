---
date: 2026-11-25
session: 070
slug: migrate-verify-preflight
topics: [migrate, verify, pull, preflight, adr-0031]
---

## Close-out (post-commit)

- **All four test peers upgraded** to the 070 binary
  in the same session (operator ask): `CGO_ENABLED=0`
  build → `.test-peers-bin/` → `docker restart`
  P1–P4. All answer `/healthz` ok + `verify_render`
  in `/openapi.json`; `GET /peer/mesh` shows all
  four `reachable=true`. (Peers report `commit:
  unknown` — pre-existing static-binary stamp, not
  staleness.)
- Terminal state verified at wrap: working tree
  clean at commit `d949997`, dev stack healthy
  (`wip-069` on :18080/:8435), P1–P4 healthy,
  nothing pushed/tagged/released.
- Nothing else open from this session.

## Decision (built, operator-signed 069 spec)

Option B verification preflight shipped (ADR 0031):
after import, before any start — `verify-render`
(`docker compose config --format json`) then
`verify-pull` (`docker compose pull`), both modal
switches **default ON**. Failure fails the stack and
blocks cleanup via the existing
`remove_source_only_if_healthy` gate. Nothing is
created or started. `Settings.PullImages` is no longer
dead.

## What changed

- `deploy.Render` new (mirror of `update/renderCompose`
  shape, stdout discarded); `POST /stacks/{name}/render`
  + `/pull` discrete routes (409 adopted / 404 ghost
  via shared `stackCompose`, 200 ok, 502 compose
  failure with stderr text); mesh-proxy twins in
  `RegisterStackProxy`; `PeerClient.Render/Pull`
  (LongTimeout).
- Settings: new `VerifyRender` bool (default true),
  `PullImages` default `false` → `true`. Wire:
  `migrate.Settings` ↔ `api.MigrationSettings` ↔
  openapi schema (also two new paths) ↔ regen
  `web/src/api/types.ts` (`verify_render?: boolean`
  — optional, matching `overwrite_volumes` precedent;
  drift test checks property sets, not `required`).
  `toAPISettings` copies both ways; `DefaultSettings()`
  == MigrateDialog `DEFAULTS` (ON/ON).
- Orchestrator: verify steps run after import, before
  start-target — **including on stopped stacks**
  (preserve/never): that's the question being
  answered. Off = skipped step, endpoint never
  called; render-fail short-circuits pull.
- UI: MigrateDialog "Target" section now has both
  checkboxes (`migrate-verify-render`,
  `migrate-pull-images`, spec hints verbatim);
  Migrations detail settings list gains "Verify
  render"; steps render generically (no new UI code
  needed there).
- Docs: ADR 0031 + ADR 0025 settings table amended;
  ADR index row.

## Tests

- Go: fake-peer matrix `TestVerifyPreflightMatrix`
  (4 start-modes × 2 source actions × ok, exact
  step sequence + deploy/no-deploy + down-v on
  success), `TestVerifyPreflightOff`,
  `TestVerifyPreflightOneOn`,
  `TestVerifyPreflightFailuresBlockCleanup`
  (render/pull fail × move-stop/move-full: stack
  failed, no deploy, no cleanup step, pull
  short-circuited), `TestDefaultSettingsVerifyOn`,
  `TestToAPISettingsCarriesVerify`. Handler:
  `TestRenderPullRouting` (200/409/404),
  `TestRenderPullSurfaceComposeErrors` (502 +
  stderr), `TestRenderPullUnit` (fake CLI argv).
  Mesh proxy guard + rewrite cases.
- Web: new `MigrateDialog.test.tsx` (defaults ON/ON
  in the payload, each toggle flips the payload),
  Migrations detail (verify steps + failure detail).
  166/166, tsc clean, gen:check green vs live peer.
- Layer 1: **6/0** twice (pre-live and pre-wrap).

## Live DinD proof (test peers, PROD untouched)

P1+P2 to new binary (`CGO_ENABLED=0` build to
`.test-peers-bin/` + `docker restart` — inode trap).
Dev stack rebuilt to `wip-069` first (the orchestrator
is the reporting peer; upgrading DinD alone isn't
enough — first attempt ran on stale :18080 and
produced no verify steps).

- `imgbad` (`alpine:does-not-exist-zzz`), P1→P2,
  defaults ON: verify-render OK → **verify-pull
  FAIL** (`failed to resolve reference
  docker.io/library/alpine:does-not-exist-zzz:
  not found`), stack failed, no start-target, no
  cleanup, **source dir kept**, imported dir on P2
  with zero containers. Retry with `alpine:3.20`
  after deleting the P2 leftover (name conflict →
  skipped) → done: render ✓ pull ✓ import-only
  (stopped preserved) cleanup ✓.
- `yamlbad` (unclosed `[` in compose): **verify-render
  FAIL** (`did not find expected ']' or '}'`),
  no verify-pull step at all, source kept, zero
  containers on P2.
- Screenshots: `tests/proof-069/`
  (detail sheets for both) — CDP via
  `cdp-interact.mjs` clicks the sheet + Steps tab.
- Dev stack live: peer+UI healthz ok at
  `:18080`/`:8435` (`wip-069`);
  `ferriage-nbg.sec.nopenix.de` fronts it
  (NetBird 302 expected).

## Notes / gotchas for next session

- `docker` CLI is absent inside DinD containers —
  use `wget` for peer probes.
- The old dev peer orchestrated a full migration
  with NO verify steps and reported done: binary
  skew across the mesh is a real hazard; the
  version preflight only covers import-merge.
  Consider a `verify_render` capability probe for
  future wire additions (out of scope, noted).
- Test leftovers cleaned (`imgbad`/`yamlbad` gone
  from P1+P2 state dirs; job records remain in
  `.ferriage/migrations.jsonl` — that's the journal,
  keep it).
- Nothing pushed. Baselines from 060 still pending
  sign-off; no new baselines captured (dialog
  changed — capture when operator signs off).
