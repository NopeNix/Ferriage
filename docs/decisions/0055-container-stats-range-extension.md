---
status: accepted
date: 2026-12-21
session: 381
---

# 0055 — Per-container stats: additive extension of the stats-range surface (WP-7 container stats)

## Context

`POST /peer/stats/range` (ADR 0033, ADR 0019 store) serves one host
series per peer. Per-container stats existed only as a live one-shot
(`GET /stacks/{name}/stats` via `internal/stats.ContainerStatsOneShot`
mapping) — never stored, no history. The operator-approved WP-7
container-stats spec (`docs/work-packages/WP-7-container-stats-spec.md`,
session 380 planner, operator packet approved 2026-12-21 including the
LOAD-out amendment) asks for per-peer expanded views showing that
peer's containers (CPU/MEM/IO/NET per container) over the detail-view
ranges, with shared legend selection semantics in both graphs.

This ADR records the wire decision required before implementation
(AGENTS.md §3: wire changes need a decided ADR). It is accepted on the
operator packet's authority — the packet already approved the additive
range extension, its fallback behaviour, and its reversibility.

## Decision

Additive-only extension of the ADR-0033 range surface; no field is
removed, renamed, or retyped, and no new endpoint is created.

- `PeerStatsRangeRequest` gains optional `containers?: string[]`.
  Absent or empty = host-only response, **byte-identical to today**
  (no `container_series` key anywhere). A present list names the
  containers whose stored history is returned alongside the host
  series. Names are matched against the container dimension stored by
  the reporting peer's sampler; an unknown name yields an empty series
  for it, host series intact (never an error).
- The range response (`PeerStats` / `PeerStatsResponse`) gains optional
  `container_series`:
  `[{container, samples:[{ts, cpu_percent, memory_bytes,
  memory_limit, net_rx_bytes, net_tx_bytes, blkio_read_bytes,
  blkio_write_bytes}]}]`, omitted entirely when not requested. Samples
  are the stored per-container rows, thinned with the same step
  semantics as the host series. Cumulative counters are stored raw;
  rates are derived display-side exactly like the host IO/NET panels.
- Storage lives beside the host series in the same statsdb SQLite file
  (`container_samples`, index on `(container, ts)`) with the same
  `Compact()` retention policy — no new retention policy, no new store.
  Collection rides the existing 5s sampler tick: after the host
  reading, the sampler lists containers and takes one-shot stats per
  container reusing the `internal/stats` mapping/formulas; a failing
  container is skipped, Docker down leaves the host sample exactly as
  today with an empty container batch.
- Distribution is on-demand only: container series are **never** added
  to `POST/GET /peer/mesh` `stats_history`. Mesh polls stay
  byte-shape-identical. Fetches go through the existing range proxy
  only when a peer is expanded.
- Old peers ignore the unknown request field and answer without
  `container_series`; the UI then falls back to the host graphs with a
  plain honest label (never an empty panel pretending data). The same
  fallback covers a proxy/routed-leg error.
- **No LOAD panel in the container view** (operator amendment
  2026-12-21): LOAD is a host-wide kernel metric with no
  per-container form. The all-hosts LOAD panel is untouched.
- `internal/api/types.go` + `internal/api/openapi.go` are updated in
  the same commit as the backend; web types are regenerated and the
  `gen:check` md5 change is expected this slice.

## Backward compatibility / migration note (per AGENTS.md §3)

- Additive and `omitempty` both ways: old peers ignore `containers`
  and omit `container_series`; new peers never require it. No
  migration, no config gate, no snapshot/identity change. Existing
  statsdb files gain the new table via `CREATE TABLE IF NOT EXISTS`;
  the host table and its query path are untouched.
- Rollback: reverting the peer binary restores host-only range
  responses; the `container_samples` table is simply unused metrics
  data in a deletable-by-design store (ADR 0019).

## Consequences

- Each peer collects per-container stats on the existing 5s tick
  (modest CPU/storage cost; same retention as host history).
  Container churn ages out naturally — no tombstones.
- The range response grows only when a caller explicitly asks for
  containers; background mesh traffic is unchanged.

## Alternatives rejected

- Riding `stats_history` in mesh polls: rejected — payload/CPU guard
  (the fan-incident lesson); container history is on-demand data.
- A new endpoint for container history: rejected — the range surface
  already carries window+step in the body (ADR 0033) and the existing
  proxy pass-through; a second surface would fork thinning/retention.
- Per-container LOAD: rejected — no such kernel metric exists, and the
  operator removed LOAD from the container view entirely.

## Amendment statement

This ADR amends the ADR-0033 range surface additively (the optional
`containers` request field + `container_series` response field) and
extends the ADR-0019 store with the container dimension. No other ADR
is superseded.

## Amendment (session 391, 2026-12-21) — Stacks grouping metadata

The expanded peer view gains a Stacks mode (per-stack aggregated
CPU/MEM/IO/NET panels, no LOAD) and a `container (stack)` legend
suffix with group-select. **No wire change**: containers carry no
stored stack field in `container_samples`, and none is added. The
grouping is frontend-only, sourced from the already-existing
discovery surfaces — the peer's own `GET /stacks` (self) or the
mesh stacks aggregate entry for that peer URL (remote), which group
containers by the `com.docker.compose.project` label
(`internal/adopt`). Containers absent from every reported stack
(or when discovery fails/is pending) render as `(no stack)` —
including for pre-existing stored series, which is exactly the
fallback this amendment specifies. Aggregation and suffix
group-select are computed in the browser from the same
`container_series` payload; mesh `/peer/mesh` shape is untouched.
