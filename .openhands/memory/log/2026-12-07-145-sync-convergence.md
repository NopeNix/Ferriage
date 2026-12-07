---
date: 2026-12-07
session: 145
slug: sync-convergence
topics: [mesh, sync, delta, join, blobhash]
---

# Session 145 — sync convergence: learnings

## The join was the storm, not the publish

Publish skip (M2) already worked: 0 `doc_set ok` converged.
The 90s `sync: upgraded` cadence came from same-ns
`ImportTicket` → `drop_doc` + re-import (M1, both layers),
forcing a full entry re-sync per peer pair. Fixing publish
again would have been churn with no effect. Lesson: count
log lines (`upgraded` vs `doc_set ok`) before blaming the
obvious loop.

## blake3 ≠ sha256 poisoned converged pull (M3)

Remote manifest `SHA256` carried blake3, local `BuildManifest`
carried sha256 → `r.SHA256 == l.SHA256` never true → `newer()`
tie-break re-pulled ~half the mesh every round. Populating
local `BlobHash` (blake3) + short-circuit on equal BlobHash
made converged pull a no-op without touching LWW/tombstone
policy. Same hash = same bytes = converged by definition.

## Empty-peer trap: set the flag on a publish *round*, not a Set

A fresh peer with an empty state dir publishes nothing, so
`hasPublished`/`wrote` must be set by a nil-returning publish
round — not by first `Set`. Otherwise empty peers re-import
forever. Residual (documented): a Read replica starting
empty and gaining files later stays stuck until restart;
only Write tickets exist, so this cannot occur today.

## Rust side must refuse the destructive op itself

Go skipping `ImportTicket` alone leaves `drop_doc` armed one
regression away from the storm. `wrote: AtomicBool` in
`iroh/src/doc.rs` makes the sidecar refuse same-ns drop for a
writable replica even if a future caller asks. Defense in
depth at the layer that performs the destruction.

## NetIO ≠ sync traffic — measure both or lie

Windows A/B: sync **0/0/0**, NetIO still **~24MB/5min**.
That residual is gossip chatter (Slice 3), not a Slice 2
regression. Pre-fix NetIO 68.1MB/5min + 253 files pulled
idle vs post-fix sync 0/0 is the proof; NetIO alone would
have hidden the fix (24MB looks "not zero"). Always pair
`docker stats` NetIO with `sync_status`
FilesPulled/BytesPulled deltas.

## Window B contamination is a real methodology trap

First Window B carried contamination from the prior window;
re-running clean gave identical 0/0 + 24.1MB. Identical-bytes
re-publish (new mtime) proving content-based skipping only
counts if the window is clean. Re-run, don't average.

## Blobs store does not GC — scale claims need the store number

163MB / 34 blobs vs 4KB state (iroh-blobs 0.103, no
automatic collection). Window C's 18.71MB/218s being 8.7x
below the store is the delta-only proof; without the live
store size the same number proves nothing. Slice 3+ must
not assume a small store.

## Dual-hash in one read

`sha256File` → single-pass helper computing sha256+blake3
in one file read. `PublishOnce` then reuses `e.BlobHash`
instead of a second read+hash per entry per tick. Two
hashes, one read — don't pay twice for the same bytes.
