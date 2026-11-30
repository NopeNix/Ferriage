---
date: 2026-11-30
session: 101
slug: adopted-lifecycle
topics: [adopted, lifecycle, migrate, ui]
---

# Adopted lifecycle from the checkout (101)

- Operator: migrate existing stacks without adopting first; also
  restart/stop/update them. Migrate already worked backend-side
  (096) — the gap was UI + stack-level lifecycle 409s.
- **ADR 0041** (`docs/decisions/0041-adopted-lifecycle-checkout.md`),
  amends 0040/0024: `start/stop/restart/deploy/render/pull` run
  `docker compose` in the operator checkout (label `working_dir`
  through `/host-root`, else same-fs) — no state dir created,
  nothing syncs, checkout never written. down-v/remove/backup/
  update-policy/export/edit stay 409. New
  `POST /stacks/{name}/restart` (+ mesh proxy twin).
- `deploy`: `composeCmdProject(compose, project, file, dir)` —
  project = stack name, file = labelled basename
  (`docker-compose.yml`, not always `compose.yaml`); health gate
  keys on project, not dir basename. `Handler.composeRun`
  resolves state dir first, then adopted checkout.
- Quirk found live: the dev fleet's `adopted-demo` checkout had
  been wiped (`/tmp/...` outside the `/host-root` mount), so
  lifecycle 409'd even with the new code. Restored a copy at
  `/home/user/adopted-demo/` (under the mount) — start/stop/
  restart/deploy + render/pull now 200, origin stays `adopted`.
  `/tmp` checkouts remain unreachable for *running* compose
  (only the file read works there); the 409 hint (adopt-state)
  is the honest answer for those.
- UI: StackDetail enables Start/Stop/Restart/Deploy for adopted
  (Export still gated, copy updated); StacksTable bulk
  Start/Stop now includes adopted rows (`actionableRow` drops
  the origin check; new `removableRow` keeps remove state-only);
  Migrate was already offered for adopted rows. Live on :8435
  (peer + UI rebuilt), layer 1 6/0, web 200/200.
- Live migrate proof: `adopted-demo` (self) → test-p2 done
  (all steps ok, start_mode=preserve). Note: test-p1 already
  had its own `adopted-demo` state copy, so it skipped —
  that's the name-conflict refuse path working.
