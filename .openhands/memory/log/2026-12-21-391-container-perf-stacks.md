---
date: 2026-12-21
session: 391
slug: container-perf-stacks
topics: [ui, perf, stacks, peerstats]
---

# 391 — container-stats browser freeze: root cause + Stacks mode

Coder session 391 (WP-7 container stats perf fix + Stacks mode).
Evidence: `/tmp/wp7-evidence/container-stats-coder391/` (before/after
CDP logs, causal probes, stacks screenshots, layer1 logs).

## Root cause (proven, not guessed)

The freeze (tester-390: expand paint 5178ms, hover sweep 21-33s
longtasks in BOTH container and all-hosts views) was
`containerPanelRows` in `web/src/nav/statsCharts.tsx`:

- Algorithm was O(rows × series × samples): `rateOf()` (2×
  Date.parse/sample) re-invoked per row×series cell AND
  `samples.find()` scanning per cell. Measured (vitest probe):
  20×160 → 958ms, 20×800 → 22.8s, 1×800 → 1151ms, 300×160 → 14.0s.
- `ContainerPanels` called it UNMEMOIZED every render; PeerDetail
  re-renders on every ~5s mesh/peerstats poll → each poll landing
  mid-hover paid ~1-4s sync JS = the observed longtasks. Solo-to-1-line
  ablation stayed frozen because the cost is series-count-driven
  in the DATA prep, not the drawing. Idle (no mouse) was clean —
  polls only bite when they land during interaction... except each
  poll render always pays it; sweeps just made it obvious.

Red herrings ruled out by ablation: Recharts sync emits are
guarded in 3.11 (`isReceivingSynchronisation`); idle 4s = 0
longtasks; per-line SVG cost at 20×~300pts is not the freeze
mechanism (solo arm still froze).

## Fix (minimal, at the mechanism)

- `containerPanelRows` rewritten LINEAR (per-series maps built
  once). Byte-identical output semantics. 300×160: 14046ms →
  254.8ms; 20×800 shape now trivial.
- `ContainerPanels` = memo + useMemo(rows, seriesByKey).
- Default-visible cap: >25 series → top-25 by window-max CPU draw
  by default (`topSeriesByCpu`); honest count line; legend/search/
  solo/show-all reach the rest. NEVER silent.
- After-numbers (same tester-390 CDP probe, headless Chrome 151):
  expand paint 5214ms → **1843ms** (target ≤1500 MISSED narrowly —
  residual = 20-series×4-panel SVG mount + known 761ms CDP dispatch
  overhead; settle max LT 4308 → 909ms); container sweep total
  33181ms → **2590ms** (18 LT mostly ~50ms + two ~720-790ms outliers
  = poll renders, target ≤1000 missed); mid-sweep FPS 0.49 → **39.4**
  (target ≥30 MET); all-hosts sweep 24912ms → **718ms** (4 LT).
  Honest read: mechanism fixed (order-of-magnitude), two of three
  numeric targets missed in headless — tester-392 re-probes,
  possibly on a quieter host / warmer profile.

## A3 collector bound

`collectContainers` was an unbounded sequential loop. Added
`ContainerTickBudget = 4s`: between-containers deadline check,
remainder skipped with log line, partial batch stored. Unit test
with fake clock (TestCollectContainersTickBudgetSkipsRemainder).

## Stacks mode (operator amendments, NO wire change)

- Grouping reused from existing discovery: self `GET /stacks`,
  remote mesh-stacks entry by peer URL (adopt groups by
  `com.docker.compose.project` label). No stored stack field
  added; `(no stack)` fallback incl. pre-existing series.
  ADR-0055 amendment appended.
- View switch `peer-view-mode-containers|stacks`, expansion-local
  state only, per-mode selections.
- Aggregation frontend-only: CPU sum/bucket, MEM byte-sum (GiB),
  IO/NET per-container rates summed per bucket (rebased counters).
  No LOAD panel. Live proof: 8 stacks, solo=1 line.
- Legend suffix is its OWN sibling button (no nesting):
  `container (stack)`; plain=solo group, Shift=toggle group
  (`clickGroupSelection` in selection.ts).
- Search choice: container mode matches container name AND stack
  name (typing a stack lists its containers); stacks mode matches
  stack names.

## Gates

- go test peerstats ok; web vitest touched files 112/112;
  tsc -b clean; Layer1 6/0 run2 (run1 5/1 gofmt on test file,
  fixed + rerun — counted run is 6/0).
- Live: dev host (refresh-ui + refresh-go Tier-1), CDP before/after
  quoted above. NO push/tag. Tester-392 next.
