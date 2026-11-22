---
date: 2026-11-22
session: 037
slug: mesh-incremental-paint
topics: [phase5, mesh-status, adr-0017]
---

# Session 037 — Incremental paint for Mesh Status

- Mesh Status no longer hard-gates on `mesh === null`:
  header + legend render immediately with a small
  loading line. Load is two-phase via new
  `GET /peer/mesh?depth=N`: depth=0 (direct) paints
  first, full depth expands. Concurrent `Promise.all`
  with per-call error capture; first real error
  surfaces when both fail.
- Load-tally bug: tallies reset at every refetch start
  flashed "0 of 0" mid-refresh; now persist until
  phase 1 lands.
- `?depth=` out-of-range degrades to 0 (never an
  error). Documented in the openapi `parameters` array.
- A true live per-peer counter would need peer-side SSE
  streaming — deferred as out of scope.
