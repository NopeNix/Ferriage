---
status: accepted
date: 2026-11-30
---

# 0041 — Adopted stacks: stack-level lifecycle from the checkout (no adopt-state first)

## Context

ADR 0040 codified: daemon-direct actions work on adopted
stacks; file-backed actions 409. That left an operator
gap (reported 2026-11-30): an existing stack that was
never promoted with `adopt-state` could not be
**migrated** from the UI, nor **restarted / stopped /
updated** at the stack level — only per-service
start/stop/restart worked. Migrate already handled
adopted sources in the orchestrator (labelled compose +
volumes, session 096), but the UI never offered it and
the stack-level lifecycle endpoints 409'd.

The operator's model is simpler: "existing stacks are
mine; let me move them and control them." Forcing an
adopt-state copy first is friction, not safety — the
checkout is already the compose the operator runs.

## Decision

- **Stack-level lifecycle works on adopted stacks**,
  running `docker compose` in the **operator checkout**
  (the label's `working_dir`, resolved through
  `/host-root` when the peer is containerised, else
  same-filesystem). No Ferriage state dir is created,
  nothing syncs, the checkout files are never written.
  - `POST /stacks/{name}/start` → `pull` + `up -d`, health-gated
  - `POST /stacks/{name}/stop` → `compose stop` (+ stopped-by marker)
  - `POST /stacks/{name}/restart` → `compose restart` (new; stack-level)
  - `POST /stacks/{name}/deploy` → `pull` + `up -d`, health-gated (= update)
  - `POST /stacks/{name}/render` / `/pull` → same, in the checkout
- **Still 409 on adopted** (unchanged): `down-v`
  (except the migrator, ADR 0040), `DELETE` (remove),
  backup run/restore, update policy/run, export,
  compose PUT (edit). These need a Ferriage-owned
  definition or destroy state — adopt-state first.
- **Migrate**: adopted sources are a first-class UI
  path (they already were backend-side). The Stacks
  table offers Migrate for adopted rows; the dialog
  badges them "adopted".
- **UI**: StackDetail enables Start/Stop/Restart/
  Deploy-update for adopted rows; Export stays gated
  with the import hint. Bulk Start/Stop on the Stacks
  table includes adopted rows (not migrating).
- **Resolution order** for a stack dir:
  1. state dir (`<state>/<name>` with `compose.yaml`) — unchanged
  2. adopted checkout: label `working_dir` via
     `/host-root` (peer container) else same-fs; must
     contain a compose file. If the checkout is not
     reachable from the peer, the endpoint 409s with
     the existing `state.ErrAdopted` hint (adopt-state
     is the fallback).

## Consequences

- Amends ADR 0040's matrix (deploy/start/stop move to
  "works on adopted via checkout") and ADR 0024's
  "adopted stacks: 409" line.
- Health gate keys on the compose **project (= stack
  name)**, not the dir basename — a checkout dir is
  almost never named after the project.
- The peer never writes to the checkout: `docker
  compose up/stop/restart/pull` only talks to the
  daemon (plus `.env`/relative binds are read, not
  written). State sync is untouched.
