---
date: 2026-11-24
session: 064
slug: migration-payload-throttle
topics: [migrate, payload, throttle]
---

## What shipped

ADR 0028 — operator-measured payload was ~3,600 requests /
~100 MB per 3 GiB migration. Root causes: persist+publish once
per 1 MiB slab (~3,072 ticks), undebounced `migrations`
topic, and every consumer refetching the full 34 KB list per
event.

- Bus: `migrations` topic debounced 350 ms (like `stacks`).
- Orchestrator: progress persists at most per 350 ms AND
  ≥1% gained (3 GiB → ~100 persists, final step always).
- New `GET /peer/mesh/migrations/summary` (ids/statuses/
  per-stack peers only — no steps, no settings). Stacks
  badge + Migrations list use it; the sheet keeps full
  `GET /{id}` at 1.5 s. Full list remains for CLI/compat.

## Verification

- Layer 1 **6/0** (`scripts/test.sh --fast`); new Go tests:
  throttle bound (`throttle_test.go`), summary shape +
  raw-wire no-step-history check (`summary_test.go`).
- **Live 3 GiB measurement through the real UI** (CDP
  in-page fetch instrumentation, `scripts/proof-measure.mjs`):
  **253 requests / 1.31 MB** total — vs ~3,600 / 100 MB
  before (~14× fewer, ~76× smaller). Screenshots: bar at
  3.0 GiB · 100%, start-target running.
- Dev stack rebuilt + redeployed (`:18080`/`:8435` serve the
  new binary; `gen:check` green). No release-side actions.

## Notes / next

- `big` (3 GiB) now lives on P1 (source_action=copy; the
  stacks' containers stopped-state noted — `docker compose
  up` on /stacks/big re-starts it if needed).
- Baselines from session 060 still pending sign-off.
