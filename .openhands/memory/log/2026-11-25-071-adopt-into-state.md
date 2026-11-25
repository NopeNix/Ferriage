---
date: 2026-11-25
session: 071
slug: adopt-into-state
topics: [adopt, stacks, ADR-0032]
---

# Session 071 — Adopt into state (ADR 0032): external stacks become Ferriage-managed

## What happened

Operator found the Import button dead-ends for external stacks: adopted
409 said "import it first" but no archive could ever be produced for one
(Export 409s too). Operator asked for a promotion path: external stack
stays where it lives, checkout/containers/volumes untouched, Ferriage
gains full control after adoption.

Built: `internal/adoptstate` — `GET /stacks/{name}/adopt-plan` (dry-run
inventory: working-dir files, env files, bind mounts classified
portable/non-portable, named volumes kept, secrets/configs file refs,
symlinks/`.git`/oversize reported, `compose config --format json` render
for classification — output never persisted, it carries interpolated
secrets) + `POST /stacks/{name}/adopt-state` (verbatim copy into
`stacks/<name>/`, compose renamed to `compose.yaml`, volumes registered
never created, 409 if already managed). UI "Import into Ferriage"
button + inventory dialog (AdoptDialog), CLI `adopt-plan`/`adopt`, MCP
`adopt_plan`/`adopt_stack`, mesh-proxy twins for both endpoints. 409
message now names the promotion path. ADR 0032 + README index row.
Layer 1 6/0; web tests incl. AdoptDialog (2) + StackDetail adopt gating.

Live proof (ephemeral peer :18099 + dev stack :8435): external
`extlegacy` (alpine, volume marker, `.env`) → adopt-plan (2 files,
render_ok, env-secret warning) → adopt (origin adopted→state, checkout
byte-identical, marker intact) → deploy healthy. Dev rebuild at
`08c3f85` + CDP screenshots (tests/proof-071/): before (adopted note,
disabled buttons), dialog (inventory + "Needs your eyes" warning),
after (Start/Stop/Deploy/Export enabled, adopt button gone).

Gotchas learned:
- web/src/api/types.ts is GENERATED — the committed copy had no AdoptPlan
  types, so the UI build failed TS7006 until regen against a *fresh*
  binary. Regenerating against the old dev peer silently produces the
  old types. `gen:check` in test.sh only runs in layer 1.5 (non-fast).
- The peer container only sees `/home/user` (`FERRIAGE_HOST_ROOT` at
  `/host-root`): external checkouts must live under it to be adoptable
  (seed stacks moved `/tmp` → `/home/user`). Render must pass the
  basename with Dir=resolved dir or it stats the labelled host path.
- A stray `go run ./cmd/peer` on :8080 once swallowed the port; check
  `ps aux | grep peer` before debugging "connection refused" on 8080.
- test-peers (DinD p1–p4) still run the session-070 binary — their
  stacks' state dirs are per-peer volumes; fine, no action needed.

## Seeds left for the operator

On the dev host, external (adopted, hand-runnable) test stacks:
- `seed-legacy` in `/home/user/seed-legacy/` (alpine + volume + `.env`)
  — NOT yet adopted on the dev peer; the live proof adopted a copy on
  an ephemeral peer, the dev instance's stack is still adopted. The
  browser proof adopted it via API (curl). Next operator test:
  `docker compose -p seed-legacy -f /home/user/seed-legacy/docker-compose.yml up -d`
  still works by hand after adoption.
- `seed-legacy2` in `/home/user/seed-legacy2/` (nginx, port 18081) —
  untouched, ready for the operator to adopt via the UI dialog.

## Next session

Operator tests the dialog on :8435 against seed-legacy2. Then ROADMAP
Phase 5.2 #6 (Settings → Defaults) per handover 070. Baselines from
session 060 still pending sign-off; MigrateDialog changed.
