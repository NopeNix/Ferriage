---
status: accepted
date: 2026-11-25
---

# 0032 — Adopt into state: promote an external stack to Ferriage-managed

## Context

Label-adopted stacks (`origin: adopted`, ADR 0022) are observable
but not file-manageable: Deploy/Export/compose-PUT answer 409
"import it first". The only import is a Ferriage snapshot restore
(ADR 0002), which requires an archive nobody can produce for an
external stack — Export 409s too. The error message points at a
door that doesn't open. Operator demand (2026-11-25): external
stacks must be promotable to Ferriage-managed *without touching
the running stack* — files stay where they live, the operator can
still `docker compose` by hand, and Ferriage gains full control
after adoption.

## Decision

**`GET /stacks/{name}/adopt-plan`** (dry-run inventory) and
**`POST /stacks/{name}/adopt-state`** (promote). Both work on an
adopted stack, local or via the ADR 0022 mesh proxy. Neither
stops, removes, or recreates containers or volumes.

- **Inventory (never silent).** The plan resolves the labelled
  compose (ADR 0022: same-filesystem → `/host-root` → daemon
  copy), then enumerates the working dir: every regular file is
  listed as `will_copy` (path + bytes). Symlinks and `.git/`
  are `skipped`/`ignored` with a reason. `docker compose config
  --format json` rendered in the checkout classifies the
  effective model — the render output is **never persisted or
  logged** (it contains interpolated secrets):
  - `env_files` (`.env`, `*.env`) → `env_files` list, flagged
    `secret_like` (and copied verbatim; secrets now sync
    mesh-wide like any state file — disclosed in the dialog).
  - bind mounts → `bind_mounts`: relative binds inside the
    working dir copy; absolute binds outside it are
    `non_portable` warnings (other peers lack the host path).
  - named volumes → `named_volumes`: already live — kept as-is,
    never recreated.
  - `secrets:`/`configs:` with `file:` → `secret_files`:
    inside the working dir = copied; outside = warning.
  - render failure → the plan still answers with
    `render_ok:false` and the stderr tail as a warning; adoption
    of files proceeds.
- **Promotion.** Creates `stacks/<name>/` and copies the inventoried
  files verbatim (atomic per file; `compose.yaml` always present
  — the labelled file renamed if it was `docker-compose.yml`).
  The original checkout is never written. Volumes are registered,
  not created. Containers are untouched. A stack that already has
  a state dir answers 409 (already managed). A torn copy leaves
  `.adopt-<id>` temp dirs for inspection and removes them.
- **After promotion** the stack is `origin: state`: edit, deploy,
  export, migrate, sync all work. Diverging copies: the Ferriage
  copy becomes canonical; the operator's checkout is untouched.

## Consequences

- New endpoints are additive (no wire change to existing ones);
  the 409 message now names the promotion path.
- UI: adopted stacks gain "Import into Ferriage" → inventory
  dialog (files, env, warnings) → confirm. Snapshot import stays
  for Ferriage-made archives.
- CLI twin: `ferriage adopt-plan <stack>`, `ferriage adopt <stack>`.
- Secrets in `.env` files now sync to all peers on adoption —
  disclosed; per CONCEPT, per-host env files are the model.
