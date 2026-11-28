---
date: 2026-11-28
session: 080
slug: wp5-blobs-snapshots
topics: [wp5, blobs, ADR-0037, dockerignore, sign-off-lesson]
---

# Session 080 — WP-5 + dockerignore

## Dockerignore (the big win)

- context was **1.2GB** (iroh/target 713MB, web/node_modules
  376MB) → now **1.53MB**. Peer build ~25min → ~9min (544s).
- Only the **root** `.dockerignore` is read by BuildKit;
  `deploy/.dockerignore` was dead — deleted.
- Rule: `docker build` without buildx uses the legacy
  builder, which reads `<context>/.dockerignore` — and
  `docker build -f deploy/Dockerfile` needs the context arg
  (`docker build -f ... .`), not the Dockerfile path alone.

## WP-5 design lesson (expensive)

Two real bugs, both from the mesh-fetch design space:

1. **Self source = URL base.** `peerBaseOf(src)` for a self
   client returns `SelfURL` (`http://127.0.0.1:…`), not `""`,
   so a "self" source looked like a URL source and the delta
   path silently fell back to tar — while the source's
   **default export was already v2**, so the fallback posted
   a v2 archive with no source header. Fixed by resolving
   self → `o.PeerID` AND forcing `ExportTar` on the
   fallback (a v2 archive can never be posted without a
   source). Lesson: *when a default flips, every fallback
   must name the format it expects.*
2. **Dedup probe must precede export.** Target restore
   `BlobExport`ed every blob without probing — the dedup
   test caught it. Final shape: probe → fetch missing →
   export present locally. Present hashes never cross the
   wire; missing fetch via `Downloader` from the source
   `EndpointId` over the blobs ALPN (already on the Router).

## Proof pattern that worked

HTTP mesh (Layer 2 style, `FERRIAGE_PEER` as URLs) +
peer_id identities + shared namespace. The migrate dial
stayed HTTP; blob fetch went over QUIC blobs ALPN by
peer_id. Proof signal: **target blob store grows by the
volume size only** (73KB → 5.3MB for a 5MB volume).

## iroh-blobs 0.103 API facts (probed live in rust:1.91-alpine)

- `Store::add_path(Path) -> AddProgress`, `add_bytes`, `add_slice`
- `Store::export(hash, path)`, `get_bytes`, `status -> BlobStatus::Complete{size}`
- `Downloader::new(&Store, &Endpoint).download(hash, Vec<EndpointId>)`
- `Hash::FromStr` accepts 64-hex.
