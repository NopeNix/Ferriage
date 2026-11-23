---
date: 2026-11-23
session: 052
slug: peers-ui-session-b
topics: [ui, peers, recharts, ADR 0019]
---

## Operator decision

Session A shipped first (backend). Session B = the Peers
UI: Peer List renamed **Peers**, Peer Performance merged
in, traffic-light sparkline rows, click → tabbed detail.
Operator wanted the framework's full visualization power
("go deep, don't take the first thing").

## What shipped

- **Rename:** `Peer List` → **Peers** (nav + hash stays
  `#/mesh-peers`); `mesh-performance` placeholder deleted;
  `#/mesh-performance` aliases to `#/mesh-peers` (session
  043 pattern). Old baselines `ui-2026-11-23-peer-list*`
  are stale — replacements pending sign-off.
- **Rows:** traffic-light stat cells (CPU / Mem / Disk /
  Net↓ / Net↑ / Load) each with value + hand-rolled SVG
  sparkline. Thresholds 70/90 (green/amber/red). Flat or
  backwards counters render **"—"**, never fake zero.
  Sparklines are hand-rolled, not Recharts: per-cell
  Recharts needs ResizeObserver + re-layouts every tick.
- **Detail (click a peer):** Tabs — Performance (Recharts
  3 area charts: CPU/mem/disk/net/load + now-numbers),
  Connectivity (identity/probe/last-seen/error-kind),
  State (manifest entries/bytes for remote; self points
  to Stacks). Dark mode via CSS vars.
- **Deps:** `recharts@^3.11.0` + shadcn `Tabs` from the
  already-present `radix-ui` (no new primitive dep).
- **Live:** `stacks` (mesh freshness) + `peerstats`
  (self, 15s safety net). Self stats need no mesh hop —
  the reporting peer serves its own stored history.
- **Tests:** 123 web (was 109-in-session-046 → now
  +14: row cells/sparklines, tabbed detail, empty states,
  statsfmt thresholds/formatters/rates, Sparkline shape).
  Layer 1 **6/0**.

## Verification

- Baseline screenshot of old Peer List captured first
  (CDP); after: **4.92% pixel diff at 2% tripwire** =
  intended redesign (rename + stat cells). New screenshots
  at `/tmp/ferriage-baseline-out/peers-new.png`.
- Dev stack rebuilt + redeployed (peer+UI at `f9712ad`);
  mesh rows carry 60-sample history from all 5 test
  peers; screenshots show real live values.
- Detail-view CDP clicks raced the live refetch; the
  Recharts detail is verified by jsdom tests instead
  (charts + all three tabs asserted).

## Left open

- Fresh Peers baselines (light+dark) need operator
  sign-off, then commit (test.sh layer 3 only checks
  app-shell, so this is a manual baseline set).
- ROADMAP 5.2 next: **#4 Stacks list** (table + filters).
