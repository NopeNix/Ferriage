---
status: accepted
date: 2026-12-12
accepted_date: 2026-12-12
approved_by: operator
---

# 0053 — Async exec: start + poll for long commands (F14)

Decided from the approved slice spec
`docs/work-packages/WP-7-f14-async-exec-slice-spec.md` (Decision D1–D5).
This file records exactly D1–D5; it invents nothing beyond them.
Gate 0 is closed by this file: tester 229 noted no decided ADR file
existed — this file is that decided ADR.

## Context

Sync exec (`POST /stacks/{name}/services/{svc}/exec`,
`internal/exec/exec.go`) is blocking with a 120 s request-scoped
timeout and a 1 MB output cap; a command outliving 120 s cannot run
at all and nothing is saved server-side. MCP `exec_in_service` is
sync too. The async shape already exists twice — deploy jobs
(ADR 0044) and migrate jobs (ADR 0025) — and F14 reuses that shape
beside the untouched sync route.

## Decision

### D1 — API job endpoints

- `POST /stacks/{name}/services/{svc}/exec-jobs` — body is the
  existing `api.ExecRequest`; validation mirrors sync exec exactly
  (400 bad names / empty cmd, 404 unknown or stopped stack/service);
  on success 202 `{id}`. The worker runs on a detached context,
  never the request context.
- `GET /stacks/{name}/services/{svc}/exec-jobs/{id}` — snapshot
  `id`, `status` (`running|done|failed|cancelled`), `exec_id?`,
  `exit_code?`, `output?`, `truncated?`, `started_at`,
  `finished_at?`, `error?`. Unknown id or id of another
  stack/service → 404. Path-id GET is a routing key (ADR 0033);
  audit-exempt by the blanket GET rule.
- `POST /stacks/{name}/services/{svc}/exec-jobs/{id}/cancel` —
  cancels the job context; running → `cancelled`, settled → no-op
  200 (ADR 0044 shape).

Wire impact: new peer-local REST endpoints (three routes, three
typed bodies, OpenAPI paths, one audit-classify branch) — fenced
behind this ADR. NOT a mesh/state-sync/snapshot wire change: job
state is peer-local in-memory, never synced; sync exec, its bodies,
`Run()` semantics, output cap and timeout default are frozen.
Audit: start + cancel classify as `ActionExec`; poll GET records
nothing.

### D2 — Job store

In-memory, peer-local, never synced (deploy shape). Persistence
across peer restart: none, by design — a restart drops all jobs;
poll after restart → 404. Settled TTL 20 min (running jobs never
evicted). Retained-count cap 200 jobs (evict oldest settled first);
worst-case hold bounded at 200 × 1 MB. No per-stack single-active
limit and no global running cap in v1. Output: 1 MB retained,
final-only — a `running` poll returns status only, output appears
once at settle, already capped (`truncated:true` past the cap).

### D3 — Cancel/kill semantics + job deadline

Cancel = stop collecting, stated honestly: `POST .../cancel`
cancels the job context and the record settles `cancelled`. The
`Client` interface has no exec-kill call, so cancel ends the
hijacked attach + inspect unwind while the daemon-side exec may
run to completion server-side. Job deadline = `Handler.Timeout`
(120 s default), always applied as the detached-context deadline:
the 120 s moves from request deadline to job deadline, every job
settles, a client polling past 120 s sees `failed`, not a hang.

### D4 — Routed exec

Direct peer only in this slice. No next-hop work, no proxy
registrations for `exec-jobs`; routed async is a named follow-up
with its own ADR amendment if proven needed.

### D5 — MCP surface + sync exec stays

Sync `exec_in_service` is kept byte-identical. New MCP rows
appended after the current 35 in table order:
`start_exec` (`ReadOnly: false, Destructive: true`) →
`POST .../exec-jobs`, returns the 202 `{id}`;
`get_exec_result` (`ReadOnly: true`) → `GET .../exec-jobs/{id}`,
returns the snapshot;
`cancel_exec` (`Destructive: true`) → `POST .../exec-jobs/{id}/cancel`.
Catalog 35 → 38. Dispatch/audit reuse ADR 0010 + ADR-0052:
in-process replay through the peer mux, actor `mcp`, inner call
audited as `ActionExec`, unknown tools stay `-32602`.

## Consequences

- Long commands become placeable and collectable later; the
  server-side hold is bounded by TTL + count + byte caps.
- The 120 s ceiling moves from request to job; cancel is honest
  about not killing the daemon exec.
- No mesh/state wire change; no UI change in this slice.
