---
status: accepted
date: 2026-11-27
---

# 0037 — Volume snapshots over iroh-blobs: blob-set format v2 (WP-5)

## Context

A volume snapshot today is one gzip+tar (ADR 0002): every volume
file is re-sent, re-hashed, re-gzipped on every move — even when
the destination already holds identical bytes from shared mesh
history. WP-3 (ADR 0035) put *state files* on iroh-blobs
(content-addressed, BLAKE3, deduped); volumes stayed on the tar
stream because the blob substrate had no volume-shaped API surface.

WP-5 extends the same store to **volume contents**. restic stays
untouched (ADR 0011: durable backup), the health gate stays
unchanged (ADR 0009), and the tar format stays importable forever.

## Decision

### Format v2 — blob-set snapshot

`manifest.json` at `format_version: 2`. Each file entry gains:

```json
{
  "path": "volumes/<name>/<rel>",
  "sha256": "<hex, Go LWW tie-break, ADR 0035 shape>",
  "blob_hash": "<blake3, iroh-blobs address>",
  "size": 1234
}
```

The archive carries **only `manifest.json`** (no tar entries).
Volume bytes live in the source peer's blobs store, imported at
export time. Import is two-phase:

1. **Plan** — the small archive arrives; the target asks its
   sidecar `blob_exists` for every `blob_hash` (one batch IPC).
2. **Fetch** — for hashes it lacks, the target pulls missing
   blobs *from the source* over the blobs ALPN, verifies each
   BLAKE3 address before installing, and reconstructs the volume
   dirs. Anything already present never crosses the wire.

### Capability + fallback

- `GET /openapi.json` `POST /stacks/{name}/import` gains
  `x-snapshot-v2: true` when the peer's sidecar advertises blob
  support (same pattern as ADR 0025 `x-merge-synced-dirs`).
- Migrate orchestration: source+target both v2 → blob-set
  transfer; either without → legacy tar stream (byte-identical
  to today). v1 archives import on every peer, unchanged.
- `POST /stacks/{name}/export` with `Accept: application/tar`
  forces the v1 tar output (old peers behind port-forwards
  that cannot join the mesh yet — bounded backward-compat).

### Rust sidecar (new IPC ops)

Same JSON-lines envelope, same store WP-3 uses:

- `blob_import(abs-path) → {hash, size}` — add bytes to the
  blobs store (`Store::add_path`, streamed, never in memory)
- `blob_exists(hash) → {exists}` — per-hash probe
- `blob_export(hash, tmp) → {size}` — write one blob to an
  abs temp file (`Store::export` / `get`)

### Errors

- Truncated / hash-mismatched blob: import **fails** with a
  named error (`blob hash mismatch: <path>`), never a partial
  restore — volumes are only populated after every blob verifies.
- Source without the blob (expired GC / foreign store): the
  fetch fails fast and the migration step records the hash.

### Scope fence (per WP-5 spec)

- No change to sync policy (ADR 0012) or doc store shape.
- No new peer↔peer HTTP endpoints — blobs ride the existing
  blobs ALPN; the carrier (ADR 0034) is untouched.
- No gossip changes (WP-4 owns discovery).

## Consequences

- "Mirror without re-sending": a stack whose volume history the
  target already shares moves delta-only (bytes on wire <
  total volume size, proven in the 3-peer hermetic test).
- Dedup across state files and volumes is free — same store.
- v1 tar remains the universal fallback; no flag day.
