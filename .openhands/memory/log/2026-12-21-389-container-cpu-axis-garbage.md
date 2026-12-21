---
date: 2026-12-21
session: 389
slug: container-cpu-axis-garbage
topics: [mesh, stats, container-stats, cpu-percent]
---

# 389 — container CPU-axis garbage fix (coder-retry)

Tester-388 arm 3 FAIL: ~9 container series in dev peer store
carry 1-2 isolated cpu_percent ~9.5e10–1.95e11 at refresh/
restart windows (20:05-06Z, 20:34-36Z); UI faithfully plots
API values, axis blows to 0..2e11 at 21-series view.

## Mechanism (proven, not guessed)

`collectContainers` (peerstats.go:328 pre-fix) deltas the
cumulative cpu total in **uint64**:
`float64(snap.CPUTotalUsage-prev.cpuTotal)`. A container
restart resets `total_usage` to ~0 while HOST
`system_cpu_usage` keeps rising, so the subtraction wraps
to ~2^64 and percent explodes to ~1e11 for that one tick.
Guard only checked `SystemUsage > prev.systemUsage`.
Magnitude check: 2^64/sysDelta*18*100 with sysDelta≈1.8e10
(10s) → ~1.8e11 ✓; 20s gap → ~9.5e10 ✓ (the 20:34:10Z
4-container cluster at 9.47–9.48e10 is one tick, one gap).
Same wrap shape in `stats.cpuPercent` precpu path
(RED: restarted total vs precpu → 1.0009e11).

## Fix (collection/query sanity only, no wire/UI change)

- `peerstats.collectContainers`: signed int64 deltas;
  negative cpu delta (reset) or non-advancing system →
  SKIP sample (gap, not fabricated 0); percent >
  `statsdb.MaxContainerCPUPercent` → skip. prev still
  re-based → next tick recovers. cpuDelta==0 is a legit
  idle tick and survives (live series full of exact 0s).
- `stats.cpuPercent`: signed deltas, negative→0, plus
  `pct > online*100` → 0 (cannot burn more than all cores).
- `statsdb.MaxContainerCPUPercent = 2000`: hard ceiling is
  online*100 (1800% on 18-core dev host); hog proof =102.69%.
  Refused at `InsertContainers`; **dropped at
  `QueryContainers` BEFORE thinning** so already-stored
  20:05/20:35 spikes never reach UI — no DB surgery, the
  tester re-probe of the existing window comes back sane.
  Compaction leg uses `queryContainerLocked` (not the
  query path) — left untouched: thinned garbage buckets
  age out via retention; raw garbage never surfaces.

## RED→GREEN (quoted)

- RED sampler: `implausible cpu_percent stored:
  1.801635336816354e+12 @ 2026-12-21T20:06:00Z`; precpu
  frame: `1.801635336816354e+12 @ 20:34:55Z`; stats:
  `restarted total vs precpu: got 1.0009085204535301e+11`;
  statsdb: seeded `1.9529548943783e+11` surfaced (4 samples,
  want 3).
- GREEN: `go test ./internal/statsdb/ ./internal/peerstats/
  ./internal/api/ ./internal/stats/ -count=1` EXIT=0
  (statsdb 74.3s, others <0.1s). Layer1 attempt1: 5/1 —
  `TestPublishWithTracker_RejoinsPeriodically` in untouched
  internal/sync, solo PASS 0.06s (loaded-machine flake);
  detached retry: **6 passed, 0 failed, EXIT=0**.

Evidence: `/tmp/wp7-evidence/container-stats-coder389/`
(01-red-collector, 02-red-statsdb, 03-red-stats,
05/08-green-required, 06/09-layer1).

No live proof (by brief): tester-retry3 390 re-probes after
refresh-restart cycle. Commit local on orchestrator-work,
never pushed/tagged.
