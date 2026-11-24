---
date: 2026-11-24
session: 061
slug: volume-bugs-fixed
topics: [migrate, snapshot, bugs, mesh]
---

## State at wrap

- **Both session-060 volume bugs fixed + two more found live and fixed.**
- Dev stack rebuilt + redeployed: peer :18080 / UI :8435 on commit
  `0339933`+fixes (uncommitted, this session). DinD p1–p4 restarted
  on the new binary (stop → copy `.test-peers-bin/` → start).
- Live proof: **3 GB `big` P3→P4 move, md5 match both sides**
  (`7d6503ebe52d1a6372f5445cba1ea281`), job `131f51a1d39ddbc848da4d54`
  status `done`, all 6 steps OK. Screenshot of settled Stacks page at
  `/tmp/badge-stacks.png` (badge itself not captured — settled by
  the time of the shot; the 3.5-min transfer window is the E2E chance
  next time).
- Layer 1 **6/0** (`scripts/test.sh --fast`).

## What shipped (session 061)

1. **Bug 1 — unlabeled volumes** (`internal/snapshot/snapshot.go`):
   `Backend` gains `ListStackVolumes` (docker backend inspects the
   stack's containers' mounts — the only way to discover a bare
   `docker volume create bigdata`). `resolveVolumes` = mounts-first,
   label/prefix fallback, and returns `skipped []SkippedVoldesc` for
   anything mounted but un-archive-safe. `Manifest` gains
   `skipped_volumes` (snapshot + `internal/api` types/openapi +
   web types regenerated, 72 interfaces). `PeerClient.ImportManifest`
   decodes the import response; migrate surfaces skips in the
   `snapshot-transfer` step detail. **Same blind spot fixed in
   backup** (`internal/backup/backup.go:resolveBackupVolumes`).
   Tests: `volumes_test.go` (unlabeled-mounted captured, unsafe
   recorded, mounts used).
2. **Bug 2 — `stripVolumes` buffering** (`internal/migrate/orchestrate.go`):
   now `io.Pipe` + `filterVolumes` goroutine — only the manifest is
   buffered, entries stream via `io.Copy`. Test proves `0/283` bytes
   consumed at return (`strip_test.go`).
3. **Bug 3 (found live) — transfer total timeout**: export/import
   reused the 150s `LongTimeout`; a 3GB capture takes ~3min.
   Fix: **no total timeout** on transfers; an idle-progress watchdog
   goroutine (`transferWatchdog`, 150s of no-flow → cancel) +
   generous `ResponseHeaderTimeout` (10 min — Export captures volumes
   before the first byte). Tests: `TestTransferWatchdogFiresOnStall`,
   `TestTransferWatchdogAllowsSlowFlow`.
4. **Bug 4 (found live) — Restore `io.ReadAll` + 2GiB cap**: Restore
   streamed `r` straight into `gzip.NewReader` (disk-spooled temp
   dir, no memory buffer) and the handler cap went 2GiB → 64GiB.
   The 3.2GB archive had failed at `volumes/bigdata/big.bin`.

## Live mesh state at wrap (DinD)

- p3: `big` (stopped by move-stop; **source `bigdata` 3GB still on p3**
  — move-stop keeps the source), `cache` (2/2).
- p4: `big` (1/1 running), **`big_bigdata` 3GB restored on p4**,
  `big_data` empty (compose-created). **Wart:** the running
  container mounts `big_data` (empty), not the restored
  `big_bigdata` — see follow-up 1 below.
- p1: `data` (stopped), `web` (2/2). p2: `data` (2/2), `web` (stopped).

## Next session

1. **Restore name-mapping wart**: a captured volume whose short name
   ≠ compose name (bare `bigdata` → restored as `big_bigdata`) is
   not the volume compose will mount (`big_data`). Decide: record
   the full daemon name in `Voldesc` and restore under it, or map
   via the compose `volumes:` declaration.
2. Follow-ups from ADR 0025 (unchanged): CLI/MCP twins for migrate,
   `pull_images` wiring, remote adopted-stack volume capture.
3. Then ROADMAP Phase 5.2 #6 (Settings → Defaults) as planned.
4. Commit this session's work (fixes + watchdog + streaming Restore);
   baselines from session 060 still pending operator sign-off.
