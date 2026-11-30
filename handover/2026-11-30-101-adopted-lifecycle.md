---
date: 2026-11-30
session: 101
slug: adopted-lifecycle
topics: [adopted, lifecycle, migrate, ui]
---

# Session 101 — adopted lifecycle from the checkout

## What was done

- **ADR 0041** (new): adopted stacks get stack-level
  lifecycle from the operator checkout — `start/stop/
  restart/deploy/render/pull` run `docker compose` in the
  label `working_dir` (via `/host-root` when containerised).
  No adopt-state, no state dir, no sync, no checkout
  writes. down-v/remove/backup/update/export/edit stay
  409 (adopt-state first). Amends ADR 0040 + ADR 0024.
- **Backend** (`internal/deploy`): `composeCmdProject`
  with explicit project + file; `DeployProject` /
  `StopProject` / `RestartProject` / `PullProject` /
  `RenderProject`; `Handler.composeRun` (state dir →
  adopted checkout); new `POST /stacks/{name}/restart`;
  mesh proxy twin + OpenAPI entry.
- **UI**: StackDetail Start/Stop/Restart/Deploy enabled
  for adopted rows (Restart button added); StacksTable
  bulk Start/Stop includes adopted rows (Remove stays
  state-only); Migrate dialog already covered adopted
  rows (backend did since 096) — now actually reachable.
- **Tests**: Go — `TestAdoptedLifecycleRunsInCheckout`
  (fake docker CLI records args: `-f docker-compose.yml
  -p <name> …` in the checkout, no state dir created);
  updated 409 tests to use unreachable checkouts. Web —
  StackDetail/StacksTable updated for ADR 0041.
  Layer 1 **6/0**, web **200/200**.

## Live proof (dev host, :8435)

Rebuilt dev peer + UI (`docker compose up -d --build
peer ui` with `FERRIAGE_IROH_ADDR` from
`/tmp/bootstrap-map.txt`; mesh 18/18 reachable).

- `adopted-demo` (self, origin adopted): start → healthy,
  stop → ok, restart → ok, render/pull → ok, deploy
  (update) → healthy. Origin stays `adopted` — no
  state dir was created.
- Migrate: `adopted-demo` (self) → test-p2 **done**
  (resolve/preflight/transfer/verify-render/start —
  start_mode=preserve). test-p1 correctly skipped
  (name already there from the 096 proof).
- Screenshots: Stacks table with the adopted row
  selected (Migrate/Start/Stop offered), StackDetail
  with Start/Stop/Restart/Deploy enabled and Export
  gated + updated adopted note.

## Notes / carry-overs

- The fleet's original `/tmp/adopted-demo` checkout was
  gone (outside the `/host-root` mount), so lifecycle
  409'd until I restored a copy at
  `/home/user/adopted-demo/`. Rule of thumb: a checkout
  outside the mount can be *read* (compose editor,
  migrate) but not *run* — the peer can't `cd` into it.
  The 409 hint (adopt-state) is the fallback.
- baselines: no new baseline PNGs (no layout change
  worth a tripwire; AppShell layer-3 untouched).
- **Not pushed** (release side stays operator-gated).

## Next session

1) #6 Defaults (needs operator decisions first);
2) #6b Notifications (needs operator decision);
3) #4 gap-check, #5.
