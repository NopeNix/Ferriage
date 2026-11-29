---
date: 2026-11-29
session: 88
slug: i2-write-side-fix
topics: [iroh, migrate, carrier]
---

# Session 088 — I-2 fixed live: dial-stream write-side rethink

## I-2 — FIXED and live ✅

State-stack migration to a peer_id target hung at
`snapshot-transfer` with `carrier: read response head:
use of closed network connection`, target never audited
the import. Live repro first (job 0fe62ed3 → 2m31s →
connection-closed), then fixed, then live proof green.

### Root cause (three stacked issues)

1. **Deadlock by design**: target `stream_into_mux`
   pump holds `peer.sock` write half open until the
   response is fully read (to avoid the Go ctx-cancel
   on half-close). But the Go import handler needs
   its body EOF before it can write any response.
   A close-delimited body never EOFs while the pump
   waits for QUIC input that never comes.
2. **TE stripped**: `inject_connection_close`
   stripped `Transfer-Encoding: chunked` and the
   pump re-emitted framing by hand — but the pump
   forwarded raw bytes, so Go read framing bytes as
   body under a close-delimited length.
3. **Duplicate Content-Length** (found during the
   fix): `streamHeadBytes` forwarded caller-supplied
   `Content-Length` headers AND emitted its own when
   `ContentLength >= 0`, yielding dual CL headers
   the far Go server rejects.

### Fix

- Go `internal/carrier/stream.go`:
  - New `StreamRequest.ContentLength` field; known
    lengths ride `Content-Length`, unknown rides
    `Transfer-Encoding: chunked`.
  - Caller-supplied `Content-Length` headers are
    never forwarded — the computed framing is
    authoritative (`strings.EqualFold` filter).
  - Removed dead `hasContentLength` helper.
- Go `internal/migrate/carrier_client.go`:
  - `importManifestRemote` takes the length from a
    `*bytes.Reader` (v2 blob-set manifest is tiny
    and arrives as one); large v1 streams keep
    unknown-length chunked framing.
  - `export` marks `ContentLength: -1` (no body).
- Rust `iroh/src/main.rs`:
  - `inject_connection_close` forwards TE/CL
    verbatim (only Connection: close injected).
  - Request pump forwards the framed body raw —
    no re-chunking.
  - `serve_stream`: request pump spawned before
    `accept_uni` for the response (previously the
    spawn happened after — it was moved-but-wrong;
    now correctly ordered).
  - Added pinning tests + tracing at stall points.
- `deploy/Dockerfile`: fixed a latent rustbuild
  bug — `cargo fetch` without `src/` fails on
  cargo 1.91; the cached layer predated the
  toolchain. Now creates a dummy `src/main.rs`
  before `cargo fetch`, keeps the manifest-only
  caching intent.

### Live proof

- Dev stack + 14 test peers rebuilt/redeployed,
  mesh 14/14 reachable.
- Migration `541a03d3`: `ferriage-smoke-f043b86b`
  self → p1 (77bc3e07), **done in 2s**,
  `snapshot-transfer` total/progress 372B = 100%,
  `compose.yaml` present on target.
- Env note: test-peer Docker IPs reshuffle per
  `test-peers.sh up`, so `FERRIAGE_IROH_ADDR`
  must be rebuilt and the dev peer redeployed
  after any fleet restart (bootstrap map is
  ephemeral by design).

### Tests

- Layer 1: 6/0 (`scripts/test.sh --fast`).
- Rust: 5 new `inject_connection_close` tests
  pass in `ferriage-iroh` (TE verbatim, CL kept,
  upgrade untouched, conn replace, insert before
  body).
- Go: 3 new carrier tests (CL head, chunked
  fallback, no duplicate CL).

## Next session

1. sccache / prebuilt rust stage if the 9-min Rust
   build stays the floor.
2. Freshness gate in the pre-commit hook (optional).

Env gaps carried over from 086: restic password
unset, Docker Hub rate limit, stale UI image.
