---
date: 2026-11-24
session: 061
slug: volume-bugs-fixed
topics: [migrate, snapshot, bugs, timeout]
---

## What shipped

- **Bug 1 (unlabeled volumes)**: `snapshot.Backend.ListStackVolumes`
  discovers bare volumes via container mounts (VolumeList alone can
  never see them — confirmed live: P3 `big-app` mounts `bigdata`,
  inspect shows the mount). `resolveVolumes` = mounts first,
  label/prefix fallback, `skipped []SkippedVoldesc` recorded in
  `manifest.skipped_volumes`, surfaced in migrate step detail via
  `PeerClient.ImportManifest`. Backup shared the blind spot —
  `resolveBackupVolumes` mirrors the fix.
- **Bug 2 (`stripVolumes`)**: `io.Pipe` + `filterVolumes` goroutine;
  only the manifest is buffered. Test: `0/283` bytes consumed at
  return.
- **Bug 3 (transfer timeout, found live twice)**: (a) 150s total
  `LongTimeout` killed the 3GB transfer at `snapshot-transfer` —
  transfers now have **no total timeout**, an idle-progress watchdog
  goroutine (`transferWatchdog`, 150s no-flow → cancel, fires even
  while a Read is blocked) + `ResponseHeaderTimeout: 10min` (Export
  captures before the first byte). (b) `Restore` did `io.ReadAll` +
  handler `MaxBytesReader` 2GiB → `400 unreadable entry` at the
  volume entry. Fixed: gzip streamed direct from `r`, cap 64GiB.

## Expensive learnings

- **Export emits the first byte only after all volume temp-tars are
  captured** — a 3GB volume means minutes of silence before headers.
  Any header/first-byte timeout must be minutes, not seconds.
- **A watchdog that only checks on Read return cannot fire while a
  Read is blocked.** The goroutine + context-cancel pattern is the
  correct shape for idle-progress deadlines on streams.
- **Restore name-mapping wart (open)**: captured short name
  `bigdata` restores as `big_bigdata` on the target (prefix applied
  blindly), but compose mounts `big_data` — the running stack did
  NOT use the restored data. Data was safe (md5 match), wiring was
  not. Needs an ADR decision (record full daemon name vs map via
  compose declaration).
- **DinD binary refresh**: stop → copy → start (bind-mount + running
  process = "Text file busy" on copy, and a replaced file does
  nothing to a running process).
- **Live proof**: P3→P4 `big`, 3GB, ~3.5min, `done`, md5
  `7d6503eb…` both sides. Layer 1 6/0.
