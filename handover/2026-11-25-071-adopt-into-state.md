---
date: 2026-11-25
session: 071
slug: adopt-into-state
topics: [adopt, stacks, ADR-0032]
---

# Session 071 — Adopt into state (ADR 0032)

## Done

- **ADR 0032** (`docs/decisions/0032-adopt-into-state.md`): external
  (label-adopted) stacks can be promoted to Ferriage-managed in place.
- **Backend** (`internal/adoptstate`): `GET /stacks/{name}/adopt-plan`
  inventory + `POST /stacks/{name}/adopt-state` copy. Inventory covers
  every working-dir file, env files, bind mounts (portable vs
  non-portable), named volumes (kept, never recreated), secrets/configs
  file refs, symlinks/`.git`/oversize reported — nothing silently
  dropped. `docker compose config --format json` classifies; render
  output never persisted (holds interpolated secrets). Render failure
  degrades the plan with warnings, files still inventory.
- **Promotion**: verbatim copy into `stacks/<name>/`, compose renamed
  to `compose.yaml`, checkout/containers/volumes untouched, 409 when
  already managed. Stack flips `origin: adopted → state`; edit, deploy,
  export, migrate, sync all unlock.
- **UI**: StackDetail "Import into Ferriage" button on adopted stacks
  + AdoptDialog (inventory, env/volumes/binds, "Needs your eyes"
  warnings, skipped list) before confirm. Snapshot import stays for
  Ferriage-made archives. Adopted note text updated.
- **CLI**: `ferriage adopt-plan <stack>` / `ferriage adopt <stack>`.
  **MCP**: `adopt_plan` / `adopt_stack`. **Mesh proxy** twins for both
  endpoints. 409 message now names the promotion path.
- **Proof**: ephemeral peer — external `extlegacy` adopted, origin
  flips, checkout byte-identical, volume marker intact, deploy healthy.
  Dev stack rebuilt at `08c3f85` (:8435); CDP screenshots in
  `tests/proof-071/` (before / dialog / after — adopt button gone,
  Start/Stop/Deploy/Export enabled). Layer 1 6/0. Web tests incl.
  AdoptDialog (2).
- **Fix during ship**: render passes basename with Dir=resolved dir
  (labelled host path isn't on the peer fs under /host-root).

## Operator test seeds (dev host, external checkouts)

- `/home/user/seed-legacy/` — `seed-legacy` (alpine + volume + `.env`),
  adopted on the dev peer via API during this session.
- `/home/user/seed-legacy2/` — `seed-legacy2` (nginx :18081), adopted —
  untouched, ready for the operator to promote via the UI dialog.

Checkouts must live under `${FERRIAGE_HOST_ROOT:-/home/user}` to be
visible to the peer container (`/host-root` mount). Hand-run
`docker compose up -d` in either checkout still works after adoption.

## Test state

Layer 1 6/0 (gofmt, vet, golangci-lint, go test, web lint, web test).
Full routine not run (UI/backend session, dev redeploy instead).

## Next session

Operator tests the dialog on `ferriage-nbg.sec.nopenix.de` against
`seed-legacy2`. Then ROADMAP Phase 5.2 #6 (Settings → Defaults).
Baselines from session 060 still pending sign-off.
