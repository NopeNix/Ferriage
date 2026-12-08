---
status: accepted
date: 2026-12-08
---

# 0050 — Content-domain-stable tombstone arm (ledger BlobHash + doc Delete emission)

## Context

WP-6 Slice 5 live confirmation (2026-12-08, tester session 153,
VERDICT PASS-5B) exposed one anomaly: the **first** origin
`DELETE /stacks/s5b-far` on test peer p5 returned 200 OK, but
within ~30s the origin's ledger still showed `deleted:false`
and the state dir had been recreated (publish entries back to
12). A retry 2 min later persisted (`deleted:true`) and held
through heal + ~9-min idempotency. 5i-A harness repro
(`internal/sync/delete_stick_test.go`, sessions 154–155) proved
the mechanism in code, not just in the field:

- **M1 (primary):** WP-3 made the iroh-doc head the manifest,
  so carrier entries carry blake3 as `SHA256` and doc publish
  clock as `UpdatedAt` (`doc.go` projection). The tombstone
  carries real sha256 + file mtime. At the absent-path
  honored-tombstone branch (`pull.go:118–129`) the SHA test
  therefore always mismatches cross-domain, and `newer()`
  revives the path on the publish clock — matching the
  field resurrection at 08:10:27Z. The retry stuck only
  because `pullOne` re-stamped the mtime to the doc clock.
- **M2:** `PublishOnce` skips ledger-deleted paths
  (`publish.go:85–87`), so **no doc tombstone marker is ever
  emitted** — head propagation of a delete depends entirely
  on the manifest path, and the origin can pull a stale row
  back from another holder.
- **M3** (handler fresh-ledger-instance save clobber,
  `deploy/handler.go deleteState`) does **not** bite without
  M1 — modeled, not fixed.

M1's fix requires persisting the deleted bytes' **blake3**
(`BlobHash`) in the ledger — a ledger-shape change, fenced
out of Slice 5 by its spec ("Ledger format frozen — no new
`LedgerEntry` fields") and gated by AGENTS.md §7. The 5i-A
coder correctly stopped at NEEDS-ADR with zero product diff,
repro tests preserved (skipped, tree green).

## Decision

**Accepted direction (operator-approved 2026-12-08, text accepted):** make the honored-tombstone arm
content-domain-stable, restoring ADR 0012 semantics under
the WP-3 doc-as-manifest projection:

1. **`LedgerEntry.BlobHash`** — new optional field
   (`json:"blob_hash,omitempty"`), populated wherever the
   deleted entry's `BlobHash` is known (sync-entry refresh
   pass + handler delete path). `internal/sync/sync.go`
   `LedgerEntry` gains exactly one field; no other ledger
   shape change.
2. **Tombstone arm compares `BlobHash`** at
   `pull.go:118–129` when both sides carry it (mirror the
   existing blob-hash short-circuit `pull.go:147–149`):
   same-bytes re-offer ⇒ honored-dead (no revive); a
   different, genuinely newer write still revives (both
   SHA/BlobHash arms preserved).
3. **`PublishOnce` emits the doc `Delete`** for
   ledger-deleted missing paths instead of skipping them
   (`publish.go:85–87`) — the doc head carries deletion
   markers (already projected by `docEntriesToManifest`),
   so head propagation no longer depends on the manifest
   path alone.

Explicitly **not** decided here: M3 ledger-instance sharing
(fix only if a post-fix repro shows it biting), tombstone
SHA tie-break (frozen wart), P6 fan-out, blobs GC.

## Consequences

- **Ledger JSON (on disk, per-peer):** additive optional
  field. Old ledgers parse unchanged (missing ⇒ `""`);
  old binaries reading new ledgers ignore the unknown
  field (Go JSON default) ⇒ **partial rollback is safe**
  in both directions. Pre-existing tombstones written
  before this change carry no `BlobHash` and keep the old
  SHA-path behavior (documented residual risk, not a
  migration).
- **Wire:** **no change.** `SyncEntry` already carries
  `BlobHash`; doc deletion markers already exist in the
  doc protocol (`doc.go` projection). Manifest,
  `/peer/doc`, rebase body, `?peer=` key, IPC framing all
  byte-identical. No Zone-1 surface touched.
- **Sync policy:** tombstone honoring becomes
  domain-stable; convergence arguments of ADR 0012 hold
  under the doc projection without relying on mtime
  re-stamping luck. LWW order unchanged.
- **Doc growth:** one deletion-marker row per
  ledger-deleted path per publish cycle — bounded by the
  existing marker design (append-only doc log, no
  compaction — GC remains a separate WP).
- **Gates before this ADR leaves `proposed`:** harness
  repro unskipped and green (both arms), full
  `internal/sync`, Layer 1 6/0, cargo 8/8, live re-proof
  on the test fleet via a **separately-gated** operator
  window (fresh pre-cut baseline, cut, `DELETE /stacks/`
  on origin, 9-min idempotency, snake frozen), Tier 1
  rebuild gated if product code changes. Coder implements
  only after this ADR is `accepted`.
