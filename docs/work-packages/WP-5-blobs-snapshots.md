# WP-5 — Volume snapshots over iroh-blobs (session-proof)

## Why this exists (context)

A volume snapshot today is a gzip+tar the mesh
streams peer-to-peer (ADR 0002 snapshot format,
ADR 0009 update-before-snapshot, ADR 0011 restic for
*durable* backup). WP-3 put state files on iroh-blobs;
WP-5 extends the same store to **volume contents** —
content-addressed, BLAKE3, deduped, resumable.
The "mirror without re-sending" property comes free:
if both peers share history, only the delta crosses
the wire. (restic stays untouched — blobs are for
*mesh transfer*, restic for *durable backup*.)

## Read first

- ADR 0002 (single gzip+tar snapshot; volume capture
  via helper-container exec capture) and ADR 0011
  (restic CLI-in-peer; repo in `.ferriage/
  restic-repo`; password env/file-only; restore
  health-gated; retention 7).
- WP-3's doc+blob store — WP-5 reuses its blob
  substrate extended to volumes.
- ADR 0009 (snapshot-before-update; stateful→poll
  default).
- ADR 0025/0026 (stack migration; original volume
  name).

## Decision (target shape)

- Export produces a **blob set** (per-file content
  hashes) rather than a tarball; import fetches the
  missing blobs by hash and reconstructs. Dedup is
  automatic: files the destination already has never
  cross the wire (prove with a same-history volume).
- The tar stream is retained only as a *fallback*
  export format for hosts that cannot join the mesh
  yet (behind-port-forward NAN peers keep working
  with the old format — backward-compat during the
  transition, explicitly bounded).
- Health gate unchanged (ADR 0009): restore→deploy
  → healthy, or the migration fails.
- restic is **not** moving onto blobs — its repo
  semantics are durable backup, not mesh transfer.

## Scope fence

- No change to the sync policy (ADR 0012 tombstones
  / LWW) or the doc store's shape.
- No peer↔peer HTTP additions (wire freeze is active
  — blobs are the new surface).
- No gossip changes (WP-4 owns discovery).

## Acceptance proof

- A stack + volume (with pre-existing volume
  history) moves across the mesh with **delta-only
  transfer** (prove dedup: bytes-transferred <
  total volume size).
- Restore of an empty/delta snapshot validates;
  a truncated blob fails with a clear error, not a
  partial restore.
- Layer 1 6/0 + live 3-peer mesh proof, final
  `scripts/test.sh` run green.

## Contract with next WP

None — WP-5 is the last Iroh-native piece. After it,
"Ferriage = docs + blobs over Iroh" is the true
mesh architecture (ADR 0001's carrier swap is done).
