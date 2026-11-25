---
status: accepted
date: 2026-11-23
---

# 0025 — Stack migration: peer-side async jobs, per-stack settings, Migrations page

## Context

Stacks can be exported/imported today (ADR 0002) and driven
on any mesh peer (ADR 0022), but a *move* is a runbook: stop,
snapshot, stream, restore, deploy, clean up the source — and
the state-sync engine (ADR 0001) will happily heal a copied
stack back onto the source if the source is not tombstoned
(ADR 0012). CONCEPT req 3 names this explicitly: *"Move stacks
between endpoints, including volumes — stop → snapshot →
restore → deploy, orchestrated as one operation."*

Operator decisions (2026-11-23):

- Selection: checkbox column on the Stacks table; one or many.
- **Browser-independent**: the reporting peer orchestrates
  peer-to-peer. A closed tab kills nothing.
- Per-batch settings in one modal (see below).
- Name conflict on target: **refuse that stack, continue**.
- Adopted stacks: capture the labelled compose + volumes.
- End state on target: **preserve source state** (was running
  → health-gated deploy; was stopped → import only).
- Source cleanup default: **move-stop**; `down -v` requires
  the operator to opt in and re-confirm in the modal.
- Job records live **only on the reporting peer** — every
  peer keeping its own copy would be a second sync problem
  for no benefit.
- Target list excludes self only when there is no remote
  target at all; if any remote peer exists, self stays an
  option.

## Decision

### 1. Async migration jobs on the reporting peer

- `POST /peer/mesh/migrate` (202, `{id}`) + `GET /peer/mesh/migrations`
  + `GET /peer/mesh/migrations/{id}` on the reporting peer.
- The peer runs the job in a goroutine: for each stack,
  sequentially, `stop? → snapshot → import → deploy? →
  cleanup?`. The snapshot streams **peer-to-peer in Go**
  (export on the source peer → import on the target peer);
  bytes never touch the browser.
- Source and target are both reached over plain HTTP with
  the same SSRF rule as the ADR 0022 proxy: each non-self
  endpoint must be in the live peer config
  (`peerconfig.Provider`); self is direct. UI never calls a
  peer directly.
- Durability: one JSON line per job *update* appended to
  `.ferriage/migrations.jsonl` (peer-local, never synced —
  `.ferriage/` is never walked, ADR 0001). A running job
  found at startup is marked `interrupted` — **never
  auto-resumed** (re-running a half-move could double-import).
- New SSE topic `migrations` (ADR 0013): the Migrations page
  and list stay live with no Refresh button.

### 2. Settings (one modal, captured per job)

The modal collects one settings object for the whole batch:

| Setting | Values | Default |
|---|---|---|
| `include_volumes` | bool | `true` — off = compose-only, fresh empty volumes; warned |
| `stop_before_snapshot` | bool | `true` — off = live volume capture; warned (DB inconsistency risk) |
| `source_action` | `copy` \| `move-stop` \| `move-full` | **`move-stop`**: copy keeps source untouched; move-stop stops it, keeps state+volumes; move-full `down -v` + state-dir delete + sync tombstone. Move-full needs a second explicit confirm in the modal (the `-v` destroys source volumes) |
| `remove_source_only_if_healthy` | bool | `true` — failed target health gate leaves the source up |
| `start_mode` | `preserve` \| `always` \| `never` | **`preserve`**: running source → health-gated deploy on target; stopped source (ADR 0024 `stopped_by`) → import only, stays stopped |
| `pull_images` | bool | `true` (ADR 0031; was `false` here — dead until 0031 made it live) — verify-pull preflight downloads every image on the target before any start |
| `backup_source_first` | bool | `false` — snapshot source (ADR 0002 file copy under `.ferriage/snapshots/`) before any source mutation |
| `notify` | bool | `true` — Shoutrrr `migrate.ok`/`migrate.failed` on settle |

Fixed, not settings: sequential order; name conflict →
skip that stack and continue; audit always (ADR 0008,
action `migrate`); host-path/bind references in compose are
copied verbatim and surfaced as a modal warning (rewriting
them is operator work, not magic).

### 3. Adopted stacks

Export 409s for adopted stacks (no state dir). Migration
captures the **labelled compose** (`config_files`, ADR 0022
resolution: same-filesystem → `/host-root` → daemon copy)
as `stack/compose.yaml`, plus volumes resolved by
label/prefix (works regardless of origin). Source stop for
adopted stacks uses the per-service lifecycle (ADR 0023,
daemon-level `stop`), never `compose stop` (409 without a
state dir). `move-full` for adopted: service stop + volume
removal; the operator checkout is never deleted.

### 4. UI

- `StacksTable`: checkbox column (shadcn `Checkbox`), select-all
  visible; ≥1 selected shows a toolbar (`N selected · Migrate ·
  Clear`). Row click still opens `StackDetail` (checkbox click
  stops propagation).
- Migrate dialog: target host (self excluded only when no
  remote target exists), settings above, per-stack summary,
  extra confirm for `move-full`.
- New menu leaf `Stacks → Migrations` (`nav/model.ts`):
  list table (started, source → target, progress, status,
  duration, actor) → Sheet detail (Peers → Performance
  pattern): Overview (settings snapshot + facts), Stacks
  (per-stack status), Steps (stop → snapshot → import →
  deploy → cleanup log). Live via `migrations` topic.

## Consequences

- Migration is one auditable, resumable-by-inspection
  operation; CLI/MCP can drive the same endpoint.
- Volume data crosses the mesh in Go, never through a
  browser; the reporting peer is the only new holder of
  job state — mesh independence is unchanged (a dead peer
  degrades the job to a per-stack error, never the page).
- `move-full` is a deliberate, doubly-confirmed destructive
  act on source volumes; `move-stop` is the safe default.
