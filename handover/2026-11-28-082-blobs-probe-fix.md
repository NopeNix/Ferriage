---
date: 2026-11-28
session: 82
slug: blobs-probe-fix
topics: [wp5, snapshot, blob-probe, test-harness, baselines]
---

# Session 082 — WP-5 sidecar-less snapshot regression fixed (per-request probe)

## What happened

The baseline sign-off pass (queued since 078/080) ran the full
routine and found 22 failures in three clusters. Two were
environmental poison (`:18082`/`:19082` held by leftover
`exe/peer`/`bff` children from earlier failed runs — the 076/081
pattern, now fixed at its root in `cleanup_vis`); one was a
genuine WP-5 regression.

**Root cause:** `cmd/peer/main.go` passed `snapshot.BlobOps(quic)`
where `quic` is `*carrier.Client{}` — never nil — so `Handler.Blobs`
was always non-nil and the handler's "no blobs → v1 tar" fallback
was dead code. Sidecar-less peers (layer-1.5 ephemeral binary,
layer-2 smoke containers) exported v2 blob-sets they could never
import (`snapshot: probe blob …: carrier: sidecar unreachable
(/run/ferriage/iroh.sock): connection refused`). Session 080's
hermetic DinD proofs always had sidecars, so it slipped through.

**Fix (option B, per operator):** capability is a live property,
probed per request, never latched:
- `internal/carrier/available.go` — `Client.Available(ctx)` probes
  sidecar IPC live (2s timeout).
- `internal/snapshot/blobset.go` — `BlobAvailable` interface,
  `blobsAvailable()` per-request probe (plain fakes without the
  method still count as available — existing tests untouched),
  `ErrBlobsUnavailable` 503 error, `blobsAvailableWithRetry`
  (5×1s) for the import path only (export falls to v1 immediately,
  which is always valid).
- `internal/snapshot/handler.go` — export probes per request
  (unavailable → v1 tar); v2 import while unavailable → clean 503
  `blob store unavailable` (no more "sidecar unreachable" leak,
  no partial install). `clientFor` became a var for test injection.
- `cmd/peer/main.go` — passes the carrier client directly; the
  never-nil latch is gone.
- `internal/snapshot/probe_test.go` — 4 regression tests: sidecar
  absent → v1 export/import round-trip works; late sidecar →
  flips to v2 without restart (and back down); v2 import while
  down → 503 + no partial install; fake-without-probe default.

**Collateral fixes (same session):**
- Layer-2 smoke export pins `Accept: application/tar` (v1). v2 is
  manifest-only by design and can't round-trip a raw-curl import;
  the blob path stays covered by migrate/mesh hermetic proofs.
- `cleanup_vis` kills process-group children (`go run`'s `exe/peer`,
  BFF `node`), not just wrapper pids — the `:18082`/`:19082`
  poison was breaking layer 3 on every run after the first.
- `scripts/cdp-shot.mjs` waitText "stacks adopted" went stale with
  the Stacks copy change; now waits for the `Live` indicator
  (stable settle signal for a live page).
- `web/src/api/types.ts` gained the WP-5 `BlobFile`/`blob_files`
  entries — committed types were stale since WP-5; `gen:check`
  correctly caught it.

**Baselines:** regenerated app-shell light/dark after operator
sign-off (5.8%/6.7% drift vs Nov-22 baselines was host-state
content, not layout regression). Full routine **68/0** — layers
1, 1.5, 2, 2.5, 3 all green. One intermediate run flaked on
mesh partition timing (passed the run before and after;
timing-sensitive, same family as 078).

## State
- Dev stack rebuilt at this session's commit and verified on `:8435`.
- Branch still `wp4-gossip-discovery`; merge to main on operator say-so.

## Next
ROADMAP Phase 5.2 #6 decisions (peer naming storage; TOFU
known-hosts reader scope), then §6 Defaults (per-peer update
default) / Notifications split.
