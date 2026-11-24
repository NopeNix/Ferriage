---
date: 2026-11-24
session: 063
slug: live-steps-progress
topics: [migrate, ui, progress]
---

## What shipped (ADR 0027)

- **Steps visible DURING a run**: the orchestrator now `Store.Put` + publishes on every step change and every progress tick. `snapshot-transfer` and `start-target` record a `Running=true` step first (spinner in UI), replaced in place by the finished value.
- **Progress bar**: `SnapshotManifest` gains additive `total_bytes`/`file_count` (computed in export's capture phase — the only moment every entry size is known). `PeerClient.Export` peeks the manifest (tar entry #1) and returns the total; the orchestrator counts **decompressed entry payload** (not wire bytes — gzip makes wire bytes meaningless for %) via a tee of the gzip stream while forwarding compressed bytes untouched. Manifest entry bytes excluded from both sides.
- **Unknown total stays honest**: `total_bytes=0` → bytes-only indeterminate bar, never a fabricated %.
- UI: shadcn `Progress` (radix-ui was already a dep, zero install), spinner/check/X icons, "running" badge, near-bottom auto-scroll (never yanks readers).

## Expensive learnings

- **Pipe-tee counting flaked**: the first design (tee → io.Pipe → counter counting *compressed* bytes) ticked 0% on compressible payload and showed mid-state 0. Fix: count on the decompressed side via gzip+tar parse of a tee; poll the test for a *ticked* record (ProgressBytes>0), not just "running".
- **Manifest entry double-count**: counter must skip `manifest.json` payload or final exceeds total by its size.
- **shadcn Progress gotcha**: `value` must be passed to `Progress.Root` for `aria-valuenow`, not just used for the indicator transform.
- **Test-peer binary**: `.test-peers-bin/ferriage-peer` is bind-mounted; refresh = `CGO_ENABLED=0 go build ... -o .test-peers-bin/ferriage-peer` + `docker restart` of each DinD peer (replacing the file alone does nothing to the running process).
- **Volume naming trap**: compose up creates `seed_bigdata`; my seedfill used bare `bigdata` → migrated stack was 157 B (empty volume). Check daemon volume list before assuming a seed landed.
- **Zero-fill fallback**: incompressible (urandom) payload via one-shot helper container `docker create -v vol:/data ... head -c N /dev/urandom` (daemon copy path inside DinD).
- **Live proof**: 1 GiB PRNG volume P1→P2, CDP screenshots at 4% and 100%, volume verified 1.0 GiB on target; `400 volume already exists` on first attempt was leftover P2 state (down -v doesn't remove when sync re-creates dir).
- `npm run gen` must run against the *new* peer binary — rebuild+redeploy peer first, then gen, then gen:check.
