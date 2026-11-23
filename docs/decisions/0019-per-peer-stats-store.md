---
status: accepted
date: 2026-11-23
---

# 0019 — Per-peer stats store: SQLite, tiered thinning, mesh-served history

## Context

The ADR 0014 sampler keeps a 60-sample in-memory ring (~5 min at
5s ticks) served at `GET /peer/stats`. Three consequences the
operator rejected:

- History is **lost on restart** — a peer restart erases the
  last 5 minutes.
- History is **only ever the last 5 minutes** — no trend, no
  "when did this start going wrong".
- Cross-peer views (mesh rows, ADR 0018) forward only the
  **latest sample**; history for remote peers does not exist
  on the wire.

The operator's requirement, verbatim in intent: performance
(and future Ferriage) data is **collected and stored on the
peer itself, in a DB owned by the peer's container**, and
**served on demand over the mesh** — including when the UI
has no direct connection to that peer. The UI only ever talks
to its own peer; that peer aggregates from mesh peers, so
every viewable peer's data must live *on that peer* for the
aggregation to work.

Explicit non-goal, by design: **stats are never synced
between hosts.** When a peer is gone, its stats are gone.
There is no central store, no replication, no reconciliation.
A peer that is down degrades to "offline" (ADR 0012/0015 mesh
independence); its stored history is simply unreachable.

## Decision

### Storage: SQLite, peer-local, never synced

- New `internal/statsdb` package owns a SQLite database at
  `<stateDir>/.ferriage/stats.db` (`.ferriage/` is never
  walked by state sync, so the DB can never leak into the
  mesh — same guarantee as the audit JSONL and restic repo).
- Driver: **`modernc.org/sqlite`** (pure Go, no CGO). The
  peer image stays `CGO_ENABLED=0` (deploy/Dockerfile), and
  the peer remains a single static binary. This is the
  CONCEPT.md-sanctioned choice ("State metadata: SQLite").
- The DB holds **metrics, not state**: compose files stay
  the source of truth on disk (AGENTS.md §3 untouched).
  Deleting the DB loses history only; the peer is unaffected.
- **Store failures are non-fatal.** A corrupt/locked/full DB
  must never take the peer down: writes are best-effort
  (logged, counted), reads fall back to the in-memory
  sampler view. Same rule as ADR 0014's `docker_ok`.

### Sampling + tiered thinning

The sampler is unchanged (5s ticks, Docker Info + /proc).
Every tick is appended to the store. Rows older than a
tier boundary are **thinned** (aggregated into coarser
steps) by a background compaction job, so a 2-year
retention stays bounded and queryable:

| Samples older than | Stored step |
|---|---|
| — (fresh) | 5s (raw) |
| 24h | 10s |
| 2 days | 20s |
| 7 days | 60s |
| 14 days | 5 min |
| 30 days (1 month) | 30 min |
| 6 months | 60 min |

(The operator's sketch listed both "7 days = 60s" and
"a week = 5min"; the 14-day step for 5 min resolves the
overlap. Boundaries are constants in `internal/statsdb`.)

- **Retention: 2 years.** Rows older than 2 years are
  deleted by the compaction job.
- Thinning is **lossy aggregation**, not sampling: each
  thinned step keeps the **mean** of the underlying ticks
  for continuous gauges (CPU %, mem, disk, load) and
  the **sum of deltas** for cumulative counters (net/disk
  bytes — a thinned counter row preserves total bytes so
  rates stay derivable). `docker_ok` thins as "any false
  in window"; `containers` as max. Thinned rows are
  marked (`step_sec`) so readers know the resolution.
- Compaction runs on a coarse timer (hourly is plenty;
  bounded work per run), is idempotent, and never blocks
  the 5s sampler or the request path.

### Wire (additive, backward-compatible)

- **`GET /peer/stats?since=&until=&step=`** — range queries
  over the store. `since`/`until` are RFC 3339; `step`
  (seconds) is a *minimum* resolution: the reader returns
  rows at the stored resolution, thinned further on the
  fly if `step` exceeds it. Unset params = today's
  behavior (`latest` + full in-memory window). Served
  from cache/store only — **zero daemon calls on the
  request path** (ADR 0014 invariant, unchanged).
- **`GET /peer/mesh` peer rows gain `stats_history`:**
  a bounded window (last N samples, N capped server-side,
  e.g. 60) from the remote peer's store, forwarded by
  `meshread` exactly like `stats` already is (ADR 0018).
  Old peers omit it; the UI renders latest-only rows.
  Per-peer 3s timeout and offline-row semantics are
  unchanged — history fetch failures degrade to
  latest-only, never to a failed row.
- **No new fan-out, no relay protocol.** The UI talks to
  its peer; aggregation hops peer→peer over the existing
  HTTP mesh. Any UI peer added later reads the same
  aggregated views, so it lights up with zero peer-side
  work — the data already lives where it must.

## Consequences

- Peers page (session B) renders real per-peer sparklines
  from **peer-stored** history — no client-side sample
  accumulation, no "empty until you watch it" rows.
- A peer restart loses at most the in-memory ring; stored
  history survives (this is the fix over ADR 0014's ring-only
  design).
- The stats DB is a **derived, rebuildable view**: it can be
  deleted and recreated empty at any time without affecting
  state sync, stacks, or config (AGENTS.md §3's SQLite
  allowance, applied to metrics).
- Cost: one new pure-Go dependency (`modernc.org/sqlite`),
  ~2y of 5s-tick data thinned to ~50k rows/peer at the
  coarsest tier — single-digit MB.
- Session A ships this ADR's backend (store, thinning,
  range queries, mesh history field). The Peers UI rename /
  sparklines / detail page is session B and needs no
  further wire change.
