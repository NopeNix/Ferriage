---
date: 2026-11-24
session: 064
slug: migration-payload-throttle
topics: [migrate, payload, throttle]
---

## What shipped (ADR 0028)

- Operator-measured: ~3,600 requests / ~100 MB per 3 GiB migration. Root causes: persist+publish once per 1 MiB slab; undebounced `migrations` topic; every consumer refetching the *full* list (~34 KB) per event.
- Fix: `migrations` bus topic debounced 350 ms; progress persists at most per 350 ms AND ≥1% gained; new `GET /peer/mesh/migrations/summary` (no steps/settings) for Stacks badge + Migrations list; sheet detail uses full `GET /{id}` at 1.5 s.
- Re-measured live through the real UI during a 3 GiB transfer: **253 requests / 1.31 MB** (was 3,600/100 MB): ~14× fewer, ~76× smaller. Bar still smooth.

## Expensive learnings

- `useLiveTopic` refetches on every signal without throttle (serialized coalescing only) — bus-side debounce is the lever.
- Summary stacks need the source peer per stack (badge keys on `peerURL|stack`); top-level `Source` is "mixed" for multi-peer jobs — summary stacks are `{stack, peer}` objects.
- Live 3 GiB measurement driver: `scripts/proof-measure.mjs` instruments `window.fetch` in-page and counts migrations-endpoint traffic.

## Gotchas

- A downed (stopped) state stack is invisible to `FindStack` ("not found on source") until `docker compose up` gives it containers — seed/verify with containers present.
- P4→P1 `big` re-migration also confirmed: the completed step shows `3.0 GiB / 3.0 GiB · 100%`; dev stack on the new binary; layer 1 6/0.
