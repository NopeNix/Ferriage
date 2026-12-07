---
date: 2026-12-07
session: 145
slug: sync-convergence
topics: [mesh, sync, delta, join, blobhash]
---

# Session 145 — WP-6 Slice 2 PASS: sync convergence delta-only

Dev host only. Spec: `docs/work-packages/WP-6-slice-2-sync-convergence.md`
(session-proof spec, HEAD `6dbd797`). No push/tag/release.
Evidence below is tester-verified; scribe transcribed, not re-measured.

## Done

Delta-only transfer at both layers; no wire / sync-policy / IPC
change (no ADR needed, per spec assessment):

- **M1 Go (`internal/sync/publish.go`):** `Publisher.hasPublished`,
  set at end of first nil-returning `PublishOnce`.
  `joinMeshDoc` skips `ImportTicket` when `cur == ns &&
  hasPublished` (logs `already joined … skipping re-import`).
  Periodic ticket fetch stays (ADR 0047/0048 drift detection);
  only the destructive import is removed. Read→Write upgrade
  preserved (`!hasPublished` still imports).
- **M1 Rust defense-in-depth (`iroh/src/doc.rs`):**
  `Substrate.wrote: AtomicBool`, set on first successful
  `set_file`/`delete`. `join_ticket` same-ns fast path returns
  `Ok` without `drop_doc` when `wrote`. Different-ns path +
  lineage guards untouched.
- **M3 (`internal/sync/sync.go`, `pull.go`):** `BuildManifest`
  populates `Entry.BlobHash` (blake3) via single-pass dual-hash
  (one read, sha256+blake3). `Apply` short-circuits when
  `r.BlobHash != "" && r.BlobHash == l.BlobHash`, before the
  SHA256/`newer` path. `carrier_fetch.go` / `doc.go` verified
  no-change (`nil` shaByPath stays).
- **Publish dedupe:** `PublishOnce` reuses `e.BlobHash` from the
  manifest instead of `os.ReadFile` + blake3 per entry per tick.

Files changed (`git diff --stat`, HEAD `6dbd797`):

```
 internal/sync/join_test.go  |  49 +++++++++++++++++++--
 internal/sync/publish.go    |  55 ++++++++++++++++++------
 internal/sync/pull.go       |  12 ++++++
 internal/sync/sync.go       |  25 ++++++++---
 internal/sync/sync_test.go  | 104 +++++++++++++++++++++++++++++++++++++++++++++
 iroh/src/doc.rs             |  64 +++++++++++++++++++++++++++-
 6 files changed, 285 insertions(+), 24 deletions(-)
```

## Tests

- Layer 1 **6/0** (`scripts/test.sh --fast`).
- `cargo test` in `iroh/` **8/8** (run explicitly; Layer 1
  may not cover Rust).
- Guardrails live (verified via `docker inspect`, Slice 1
  values untouched).

## Live proof

Pre-fix baseline (current binary, converged idle, passive):

- Fleet NetIO **68.1MB/5min**, **+253 files pulled** idle,
  `sync: upgraded` **27–52 / 600 lines** — the M1/M3 storm.

Post-fix, fresh `b5ff1f89` / `ee615035` all **10 peers**:

- **Window A — converged idle (5 min, no writes):** sync
  **0/0/0**, NetIO **24.272MB**. FilesPulled/BytesPulled
  delta **0** on every peer.
- **Window B — identical re-publish (5 min):** sync **0/0**,
  NetIO **24.1MB** (contamination removed). Same bytes, new
  mtime → still no transfer: content-based, not mtime-based,
  skipping. `doc_set ok` **0**, `sync: upgraded` **0**.
- **Window C — genuine delta (s3probe2 4098→8194B):**
  exactly **1 file / 8194B per receiver**, `upgraded` **0**,
  `doc_set` **1 origin only**, fleet NetIO **18.71MB/218s**
  (**8.7x below** the 163MB blobs store). Transfer scales
  with changed bytes × receivers, not store size.
- Mesh walk **9 peers, 2.28s** (Slice 1 baseline 15.6s).
  Fleet left **UP**, UIs healthy.

**NetIO overhead ~24MB/5min is gossip chatter, not a Slice 2
regression** — sync itself reads 0/0/0 in Windows A/B.
Gossip cost is Slice 3 scope.

## Open / next

- **Slice 3 (next):** mesh walk timeout + Mesh Map visual
  sign-off. May assume converged sync ≈ 0 (sync_status reads
  0 on converged rounds); must NOT assume gossip NetIO ≈ 0
  (~24MB/5min) or a small blobs store (no GC).
- **F1 — s3probe origin trap** (ADR 0012, operator question):
  origin-gating interaction with the probe file; needs an
  operator call, not a code fix here.
- **F2 — dev ledger cosmetic.**
- **F3 — snake-c missing s3probe.**
- **F4 — blobs no GC** (163MB residual vs 4KB state;
  iroh-blobs 0.103 has no automatic collection). Future WP.
- **Snake A GOMEMLIMIT fallback gap** (carried from Slice 1).
- **Pre-existing `TestServeWSQuicRoundTrip` race** (carried).

## Gate state

Slice 2 **PASS**, recorded session 145. Layer 1 6/0, cargo
8/8, Windows A/B/C PASS (converged sync 0/0/0; genuine
delta exactly 1 file/8194B per receiver). Committed locally
only; never pushed/tagged/released.
