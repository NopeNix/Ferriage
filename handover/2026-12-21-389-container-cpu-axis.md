---
date: 2026-12-21
session: 389
slug: container-cpu-axis
topics: [mesh, stats, container-stats]
---

# 389 — container stats CPU-axis garbage fix (coder-retry)

Operator-authorized defect fix for tester-388 arm 3 FAIL
(sole blocker): ~9 container series carried 1-2 isolated
cpu_percent samples ~9.5e10–1.95e11 at refresh/restart
windows; UI faithfully plotted them, axis 0..2e11 at
21-series view.

Mechanism proven from code + magnitudes: tick delta in
uint64 wraps to ~2^64 when a container restart resets
total_usage while host system_cpu_usage keeps rising.
20s-gap cluster (9.47–9.48e10 ×4 at 20:34:10Z) vs 10s-gap
(~1.9e11) tracks the gap exactly.

Fix (collection/query sanity only; no UI, no API shape,
no spec edits):

- peerstats tick: signed deltas; negative cpu delta or
  percent > MaxContainerCPUPercent → sample skipped,
  prev re-based so next tick recovers. Idle-0 preserved.
- stats.cpuPercent: signed guards + pct>online*100 → 0.
- statsdb: MaxContainerCPUPercent=2000 (ceiling online*100;
  hog proof 102.69%); refused at insert, dropped at query
  BEFORE thinning. Already-stored 20:05/20:35 spikes are
  filtered on read — tester re-probe of the existing
  window needs no DB surgery.

Tests (quoted): RED 1.801635336816354e+12 (sampler, both
paths), 1.0009085204535301e+11 (stats precpu), stored
1.9529548943783e+11 surfaced. GREEN: required packages
EXIT=0; Layer1 6/0 EXIT=0 (attempt1 internal/sync flake,
solo PASS — untouched package). Evidence:
`/tmp/wp7-evidence/container-stats-coder389/`.

No live proof by brief — tester-retry3 session 390
re-probes after a refresh-restart cycle. Committed
locally on orchestrator-work; NEVER pushed/tagged.
Dev host: home box (no fleet change this session).
