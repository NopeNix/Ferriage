---
date: 2026-11-28
session: 080
slug: wp5-blobs-snapshots
topics: [wp5, blobs, ADR-0037, dockerignore]
---

# Session 080 — WP-5 shipped: volume snapshots over iroh-blobs (ADR 0037)

Operator-approved design (target state A: provider-list fetch
through the sidecar). ADR 0037 (accepted) + indexed + ROADMAP
Phase 6 WP-5 checked. Commits to `7216151` on
`wp4-gossip-discovery` (not yet merged to `main`).

## What shipped

- **Dockerignore**: root `.dockerignore` now excludes
  `iroh/target` (713MB), `web/node_modules` (376MB),
  `web/dist`, `.test-peers-bin`, docs/tests/handover. Dead
  `deploy/.dockerignore` removed (BuildKit only reads
  `<context>/.dockerignore`). Context 363MB → **1.53MB**;
  peer build ~25min → ~9min (544s timed).
- **Rust sidecar** (`iroh/src/doc.rs`, `main.rs`):
  `blob_import` (Store::add_path, streamed, abs-path only),
  `blob_exists` (Store::has), `blob_export` (Store::export to
  abs tmp), `blob_fetch` (Downloader::download(hash, [from])
  → status check). Wire adds `blob_hash`/`from_id` IPC fields.
  `cargo check` clean (other warnings pre-existing).
- **Go** (`internal/snapshot/blobset.go`, `handler.go`):
  format-v2 manifest (`{path, sha256, blob_hash, size}`),
  manifest-only gzip+tar; `ExportBlobSet` imports every
  file into the source store; `RestoreBlobSet` probes the
  **target's own store per hash** (present → never fetch)
  and fetches only the complement from `sourcePeer`, then
  verify-before-install + fail-closed (no partial volumes).
  Handler negotiates: `Accept: application/tar` → v1,
  blobs present → v2; import peeks format (tee-replay) and
  routes v1/v2; `X-Ferriage-Blob-Source` header names the
  source peer_id. OpenAPI `x-snapshot-v2` on
  `POST /stacks/{name}/import`; `BlobFile` schema + types.
- **Go migrate** (`internal/migrate`): `SnapshotV2` on both
  clients + PeerOps; `ImportManifestFrom` with the source
  header (HTTP + carrier twins); `ExportTar` forcing tar
  for the fallback; `transferBlobSet` when src+tgt are v2
  (self-source resolves to `o.PeerID`); otherwise legacy
  tar stream (byte-identical; `transfer()` gate unchanged).
- **Twins**: carrier client `BlobImport/Exists/Export/Fetch`;
  no UI/CLI/MCP surface change (migrate modal default).

## Two real bugs found by the proof

1. **Self source lost its peer_id** — `peerBaseOf(src)`
   returns `SelfURL` (`http://…`), not `""`, so the delta
   path saw a URL source and fell back to tar *while the
   source defaulted to v2 export* — target got a v2 archive
   with no source header → `400 blob missing locally and
   no blob source given`. Fixed: self resolves to
   `o.PeerID`; the fallback now forces `ExportTar`
   (`Accept: application/tar`) so a URL source can never
   post a v2 archive it cannot name a source for.
2. **Restore loop self-exported without probing** (dedup
   test caught it): the loop now probes `BlobExists`
   first — a present hash is never fetched; a missing one
   is fetched then exported locally for install.

## Proof (hermetic, HTTP mesh, `ferriage:smoke` rebuilt)

- 3 peers (peer_id identities, shared namespace, relay off),
  stack+5MB volume written on A after sync (shared history
  for state files, volume not shared).
- B's stack dir wiped so preflight passes; migrate A→B
  (HTTP target, `X-Ferriage-Blob-Source=A-id`).
- **Job `done`**, all steps ok. **B blob store 73,728 →
  5,337,024 bytes** (delta: volume bytes only; manifest was
  a few KB). Volume files + stack dir verified on B.
- Layer 1 **6/0**. `gen:check` green. Dev rebuilt
  `7216151` :8435 healthy, `x-snapshot-v2: true` served.

## Next

Iroh Phase 6 complete (WP-1→WP-5). Queued: adopt-dialog
test vs `seed-legacy2`; ROADMAP Phase 5.2 #6 (peer naming /
TOFU known-hosts reader). Full routine + Layer 2.5/3
baselines pending operator sign-off before any ship.
