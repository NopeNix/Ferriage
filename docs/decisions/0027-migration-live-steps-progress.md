---
status: accepted
date: 2026-11-24
---

# 0027 — Migration steps are live: running steps + transfer progress bar

## Context

ADR 0025 made migrations async peer-side jobs with a Steps
tab, but the orchestrator recorded a stack's steps in a
local `StackResult` and only persisted/published after the
*whole stack* finished. During a multi-GB volume transfer
(minutes) the Steps tab was completely blank — everything
popped in at completion. Operators asked for: each step
visible **while** it proceeds, and a **progress bar with
percentage and size** for the file transfer.

## Decision

- **Incremental persistence**: every step change — and
  every progress tick during the snapshot transfer — is
  immediately `Store.Put` + `migrations` SSE publish. The
  Steps tab is never blank during a run.
- **Running steps**: `Step.Running=true` (OK undecided)
  is persisted the moment a step starts (`snapshot-transfer`,
  `start-target`) and replaced in place by its finished
  value. Completed steps carry their final progress.
- **Progress units are decompressed entry payload**:
  `SnapshotManifest` gains additive `total_bytes` /
  `file_count`, computed in the export capture phase (the
  only moment every entry's size is known). The source
  peer's `Export` peeks the manifest (tar entry #1) and
  returns the total alongside the stream; the orchestrator
  counts decompressed entry payload via a tee of the gzip
  stream as it forwards to the import. Manifest entry
  bytes are excluded from both sides. The wire format
  stays format v1 (additive manifest fields).
- **Unknown total stays honest**: a source running an old
  binary (no `total_bytes`) yields progress with
  `total_bytes=0` — the UI shows a bytes-only
  indeterminate bar, never a fabricated percentage.
- **Wire**: additive optional fields on `MigrationStep`
  (`running`, `total_bytes`, `progress_bytes`,
  `progress_pct`) and `SnapshotManifest`
  (`total_bytes`, `file_count`). No sync-wire change:
  job records stay peer-local in `.ferriage/migrations.jsonl`.

## Consequences

- Steps tab shows resolve/preflight/stop as they finish,
  then the transfer with a live bar (`6.2 MiB / 21.0 MiB ·
  30%`), then deploy running, then the finished list.
- Ticks publish on every counted slab (1 MiB), so the
  JSONL grows faster during transfers — acceptable (one
  line per tick, folded to latest on open).
- Deploy health gates block on the 120s gate; the bar
  simply holds its final value there.
