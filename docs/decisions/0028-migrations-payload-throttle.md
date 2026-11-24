---
status: accepted
date: 2026-11-24
---

# 0028 — Migrations payload & throttle: summary endpoint + publish/persist throttling

## Context

ADR 0027 made the Steps tab live, but at this cost (measured
from a live 3 GiB transfer through the real UI): ~3,600 HTTP
requests and ~100 MB transferred. Three root causes:

1. The orchestrator persisted + published **once per 1 MiB
   slab** (~3,072 ticks per 3 GiB).
2. Every `migrations` SSE event (undebounced) made every
   mounted consumer — Migrations page *and* Stacks page
   (badge) — refetch the **full list** (~34 KB with 37 jobs,
   growing with step history).
3. The open sheet additionally re-fetched the full record
   every 3s.

## Decision

- **`migrations` topic debounced at 350ms** in the event
  bus (like `stacks` at 250ms). Bursts collapse to one
  signal; consumers refetch at most ~3×/s during a run.
- **Progress persists throttled**: at most once per 350ms
  *and* once per ≥1% gained (plus the final step). A 3 GiB
  transfer now emits ~100 persists instead of ~3,000.
- **`GET /peer/mesh/migrations/summary`** (new): per job
  `id/started_at/finished_at/actor/source/target/status/error`
  + `stacks[{stack, peer}]` — no step history, no settings.
  The Stacks migrating-badge and the Migrations list
  consume this; the detail sheet keeps the full record
  from `GET /{id}` at 1.5s while open. Full list stays
  for CLI/compat.
- Wire: additive endpoint + schemas
  `MigrationSummary{,Stack,List}`. No sync-wire change.

## Consequences

- Same live proof re-measured through the real browser:
  **253 requests / 1.31 MB** for a 3 GiB transfer (was
  ~3,600 / 100 MB) — ~14× fewer requests, ~76× less
  traffic. The bar still animates smoothly (throttled
  ticks are invisible at human scale).
- `migrations.jsonl` grows ~30× slower during transfers.
- The detail sheet is the only full-record consumer;
  the list/badge never carry step history.
