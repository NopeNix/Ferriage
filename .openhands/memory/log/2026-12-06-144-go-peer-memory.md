---
date: 2026-12-06
session: 144
slug: go-peer-memory
topics: [mesh, memory, carrier, meshread, guardrail]
---

# Session 144 — Go peer memory: learnings

## F1 eviction-free cache was real but not the whole story

`Aggregator.cache` retained every mesh response forever (500 distinct
keys → 500 entries, ~74KB/entry, ~1MB/entry full mesh). Sweep + cap
16 fixed the retention, yet tester FAIL #1 still showed snake slopes
1.36/1.58/1.71 MB/min with no plateau. Retained-growth suspects
F2–F5 were exonerated by retry instrumentation (transient-only,
~0 post-GC retained) — the slope was in-flight accumulation, not
retained state. Lesson: fix the confirmed cause, then re-measure
before declaring the slice done; a plateau that merely slows the
climb still fails.

## F10 unbounded in-flight was the slope

No concurrency bound anywhere on the shared carrier path: every
`call()` dialed a new Unix conn, `Aggregate` single-flighted per
cache key only, and the F1 cap exempted in-flight walks. Under slow
snake carrier calls, **300–500 in-flight conns** piled up vs 11 on
test; each blocked call held a conn + base64/JSON buffers until the
sidecar answered, and Go GC cannot return that high-water heap.

## Semaphore sizing rationale (32 calls / 4 walks)

- **Carrier semaphore 32:** well above the healthy working set
  (11 in-flight on test, 6–7-peer walks at 12–32s) and well below
  the 300–500 pile-up. One `Client` per process, so 32 bounds
  sync + meshread + gossip together.
- **Mesh walks 4:** distinct `(MaxDepth, Known)` keys each start a
  walk; 4 concurrent walks keep 9-peer reachability (15.6s live)
  without letting distinct-key walks become the new unbounded path.
  Excess degrades to the existing self-only/empty shape, never
  queues unboundedly.
- **IPC cap 22MB:** above the legitimate max (16MB mesh-expand
  decode limit → ~21MB base64 IPC line), oversize = per-peer error.

## DinD guardrail split (outer yml vs inner sh overlay)

Inner peer env is injected at up-time by the `.sh` `overlay()`
generators, not declared in the `.yml` — so `mem_limit` lives in
the outer `.yml` and `GOMEMLIMIT` in the inner `.sh` overlay.
Dev: `2GB`/`1536MiB`; snake/test DinD (also running `dockerd` +
inner stacks, so dev 2GB must not be copied blindly):
`1536m`/`1152MiB`. Verified live via `docker inspect`, not by
reading the file.

## Snake A fallback overlay gap

`scripts/dev refresh-go` snake re-attach drops the `GOMEMLIMIT`
overlay for snake A (pre-existing code + new guardrail interaction).
Tester worked around it by re-running `snake-peers.sh` last.
Flagged for coder — do not paper over it in a proof run.

## Stale-binary traps

- `test-peers.sh` recreating dev from image drops the host-built
  binary — re-run `refresh-go` / check hashes after any fleet
  recreate.
- `dev-up.sh` dropping the overlay has the same effect: always
  verify freshness (`dc1700e7` all 10 peers here) before trusting
  a churn series. A stale binary has faked "bugs" before.

## Pre-existing race (not this slice)

`TestServeWSQuicRoundTrip` race in `carrierproxy_test` fake,
reproduced on pristine HEAD. F3/F4 streaming polish deferred per
spec v2 — transient-only, not the slope.
