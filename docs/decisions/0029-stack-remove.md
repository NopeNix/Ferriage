---
status: accepted
date: 2026-11-24
---

# 0029 — Stack remove: DELETE /stacks/{name} with state-dir delete + ledger tombstone

## Context

Session 064 left the Stacks list with Migrate as its only
bulk action. The operator (session 065) asked for bulk
**stop / remove / start** next to it, in the order
Migrate, Start, Stop, Remove, all gated on row selection.

Start/stop already exist as stack-level endpoints (ADR
0024: `POST /stacks/{name}/start|stop`, stopped-by marker
in `.ferriage/stacks.json`). **Remove does not exist**:
today the only destructive per-stack API is
`POST /stacks/{name}/down-v` (containers + volumes,
ADR 0025 migration cleanup), which deliberately does
*not* delete the state dir — the migrate orchestrator
deletes it separately (`deleteLocalState`) and writes
sync tombstones so sync doesn't heal the stack back
(ADR 0012).

If remove deleted the state dir without tombstoning,
the next sync round would re-pull the stack from any
mesh holder and resurrect it forever — the exact bug
class ADR 0012 fixed. And "remove = just compose down"
would leave the compose file syncing forever: the
stack would reappear. Remove must therefore do the
full thing: stop the workload, delete the state dir,
tombstone the delete in the ledger.

## Decision

- **Wire**: `DELETE /stacks/{name}?volumes=<bool>`
  (additive; no existing endpoint changes). The
  `volumes` query param selects `docker compose down -v`
  vs plain `down`; absent/false = volumes kept. Response
  mirrors the other lifecycle actions:
  `ServiceAction{service: <stack>, action: "remove",
  ok: true}`.
- **Handler order** (adopted stacks 409 first, same as
  deploy/start/stop):
  1. `compose down` (or `down -v`) in the stack's state
     dir.
  2. Write **Deleted tombstones** for every ledger-known
     file under the stack dir (the
     `Orchestrator.deleteLocalState` pattern: same entry
     lineage, `Deleted: true`), then
     `os.RemoveAll(stackDir)`. Tombstoning before
     deletion makes the delete immediate and durable;
     sync's local-delete scan (`pull.go Apply`) is the
     backstop.
  3. Clear the peer-local stopped-by marker
     (ADR 0024); publish `stacks`; notify
     `deploy.ok` ("removed"); audit action `remove`
     (new `ActionRemove`; DELETE is mutating so the
     audit middleware records it).
- **Mesh proxy**: `DELETE /peer/mesh/stacks/{name}`
  joins the ADR 0022 proxy table verbatim, query string
  forwarded, so remote rows remove through their owning
  peer — which executes and tombstones locally. The UI
  never talks to a remote peer directly.
- **CLI + MCP twins**: `ferriage remove <stack>
  [--volumes]` and MCP tool `remove_stack` (destructive
  hint, explicit `volumes` boolean), same endpoint.
- **UI rules (Stacks selection bar)**:
  - Actions appear only when ≥1 row is selected.
  - Order: **Migrate, Start, Stop, Remove**.
  - **Start** shows iff ≥1 selected stack is stopped
    (`stopped_by` set or `running_count === 0`) *and*
    not migrating; press starts only that subset —
    never a running stack, never a migrating one.
  - **Stop** shows iff ≥1 selected stack is running
    (`running_count > 0`) *and* not migrating; press
    stops only that subset.
  - **Remove** opens a modal: (1) confirm removal
    (volumes kept, said so in words); (2) opt-in
    "also remove volumes" switch; (3) if volumes are
    on, a second explicit confirm before executing.
    Migrating stacks are excluded from the payload
    (same subset-filter rule as Start/Stop).
  - Adopted stacks: excluded from Start/Stop/Remove
    payloads (backend answers 409 for them anyway).

## Consequences

- Remove is the first endpoint that deletes state dirs
  outside the migrate orchestrator; the tombstone
  discipline (write-then-delete, same lineage) is now
  shared by both call sites.
- `down-v` keeps its migration-cleanup role unchanged;
  remove is the operator-facing deletion.
- Wire is additive: old peers answer 404/405 on the new
  route, which the UI surfaces as an honest error row
  — never a silent no-op.
