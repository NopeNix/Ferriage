---
date: 2026-11-28
session: 87
slug: iroh-fix-dev-efficiency
topics: [iroh, dev, tooling]
---

# Session 087 — I-1 fixed live; I-2 still open; dev-efficiency pass

Fix session for the two P0s from session 086, plus the
operator's dev-efficiency audit of every handover/memory log.

## I-1 — FIXED and live ✅

`doc_set` read-only replica, publish dead, mesh health lying.

What was 3 bugs stacked:
1. `iroh/src/doc.rs::ticket()` shared `ShareMode::Read` →
   every join was a read-only replica. → `ShareMode::Write`.
2. `join_ticket` re-import on the same namespace was a
   no-op in iroh-docs (and the peer's pin-file open
   restored the read-only replica across restarts). →
   drop + re-import (upgrade), never trust `open()`.
3. `internal/sync/publish.go`: join ran **after** publish
   — a peer published into its solo minted doc, then
   dropped it on join. → join before publish, plus
   re-import on same-namespace to self-heal pins.

Live proof: no `read only replica` for 3+ sync ticks,
`doc_ticket` returns `docaaac…`, publish rows clean.
Test fleet rebuilt via `scripts/dev refresh` pattern
(hot-swap; `.test-peers-bin` reuse was the trap).

## I-2 — still open ❌ (next todo, with the new wire)

State-stack migration to a peer_id target fails at
`snapshot-transfer`. Originally "400 not a gzip
snapshot" (upload arrived empty: no Content-Length on
the dial-stream head, Go server treated it as 0-length).
Fix attempts shipped, all in tree, none green yet:
- Go: `streamHeadBytes` now sends `Transfer-Encoding:
  chunked` for body-carrying streams.
- Rust: `stream_into_mux` strips TE and de-chunks on the
  fly; `inject_connection_close` strips TE + rewrites
  Connection: close with offset-safe splices.
- Rust: `serve_stream` spawns the request pump (the
  join() blocked the response pump when the source idled).

New signature after those: **hangs at
`carrier: read response head: use of closed network
connection`**, target never audits the import — the
response stream never opens. Latest suspect: the
chunked pump waits for QUIC EOF before the terminal
chunk, while Go's import handler still waits on
`ContentLength>0` semantics. Needs a rethink of the
full write side (drop chunked: either always buffer
imports — v2 archives are tiny — or add a real
Content-Length to the head) before next attempt.
Do **not** re-litigate the gzip peek; that part is
correct.

## Dev-efficiency findings (mined 88 handovers + 87 logs)

Five repeat clusters, in order of repeat count:
1. **Stale binaries / wrong-end debugging** (083/066/060
   inodes, 076/081/082 port poison): test-peers reuse
   bindir "if missing", so DinD runs old code silently.
2. **Blind spots**: no freshness gate, no diag bundle;
   suspect-side logs only via manual docker exec.
3. **Port/socket poison**: stray `go run` peers on
   :18082, stale peer.sock files, "offline row" that is
   really a dead listener. Fixed per-incident, never
   guarded systematically.
4. **Build cost**: Rust release ~9 min untouched since
   WP-2; Docker context was 336 MB before .dockerignore;
   Go test cache needed `-count=1` manually.
5. **Tooling time sink**: live CDP took ~1.5h (session
   065); gen drift / test.sh layers always manual.

## Dev tooling shipped today

- `scripts/dev` (new): `refresh` (rebuild peer+sidecar,
  restart peers, reload dev peer), `check` (hash
  freshness bindir vs dev vs p1..p14 + mesh health),
  `diag` (config + sync logs + sidecar logs).
- `deploy/Dockerfile` rust stage: `cargo fetch` now
  cached on manifests only — `src/` edits no longer
  re-fetch (cargo cache stays warm across builds).
- `.dockerignore` already aggressive; verified.
- `scripts/test.sh --fast` 6/0; cargo check + release
  green; `scripts/dev check` itself caught a stale
  bindir hash mismatch on first run (the gate works).

## Next session

1. I-2 write-side rethink (see above) — biggest item.
2. Consider sccache / prebuilt rust stage if Rust
   stays the 9-min floor.
3. Add a freshness check to the pre-commit hook?
