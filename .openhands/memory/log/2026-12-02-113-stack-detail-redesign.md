---
date: 2026-12-02
session: 113
slug: stack-detail-redesign
topics: [ui, stack-detail, stats, datatable]
---

# Stack detail redesign — split at ≥1600px, inline stats

Operator brief: stack-click page was broken; wanted services
left + compose right on wide screens, tabs when tight; same
advanced table style as Stacks (filters + snappy updates);
slimmer row actions; CPU/ram/IO/net inline in the table with
small graphs + current numbers.

## What shipped

- **Layout** (`StackDetail.tsx`, new `hooks/useMedia.ts`):
  `WIDE_QUERY = (min-width: 1600px)` → `detail-split` grid
  (services 3fr | compose 2fr); below → tabs. 1600 not 1280:
  the services table needs ~940px + compose ~500px, so at
  1280 the split would force horizontal scroll. One editor
  instance either way (no React key swap → no lost edits on
  resize). Testids preserved/additive (`detail-split`,
  `split-services`, `split-compose`).
- **Inline stats** (new `hooks/useContainerStats.ts` +
  `components/StatCell.tsx`): one 3s poll (old StatsPanel
  cadence), 24-sample ring per container, keys normalized
  (`/deploy-peer-1` → `deploy-peer-1` — the daemon slash was
  a silent join miss). Four columns: CPU (sparkline + %),
  Memory (sparkline + % + used/limit), IO (↓/↑ blkio rates),
  Network (↓/↑ rates). Sparklines reuse `nav/Sparkline`
  (jsdom-safe; Recharts-per-cell was rejected — layout
  thrash). Rates are client-derived from cumulative counter
  deltas; flat/backwards → "—", never fake zero. The old
  `StatsPanel` card grid was deleted (sole caller was
  StackDetail).
- **Backend** (additive, no ADR): `ContainerStats` gains
  `blkio_read_bytes`/`blkio_write_bytes` (Go type + OpenAPI
  + regenerated `web/src/api/types.ts` vs the new peer).
  Summed from `IoServiceBytesRecursive` per Read/Write op
  (Total excluded). This host reports 0 blkio → IO cells
  honestly show "—" here; hosts with blkio accounting get
  live rates. Wire-compatible: old consumers ignore fields.
- **Slim actions**: 7 per-row buttons went `size="icon"`
  outline (40px, ~280px cell) → `size-8` ghost with
  lifecycle | update | tools divider groups (~208px cell,
  tooltips/aria unchanged).
- **Columns dropped for width**: Container, Image ID,
  Restart, Net mode, Ports removed from the visible services
  table (Container/Ports survive in the service-name title
  tooltip; Image ID was a hash nobody reads). 15 → 10
  columns. Filters/sort/page/Fill-Height untouched
  (same `DataTable`).
- **DataTable `table-fixed` + `<col>` widths** (session 113):
  `ColumnDef.className` now carries a `<col>` width;
  table is `table-fixed` so wide tables truncate inside
  narrow panes instead of horizontal-scrolling. StacksTable
  has no widths → auto layout inside fixed (unchanged
  behaviour). Cell padding on the services table needed
  `px-1.5!` — plain `px-1.5` lost to `TableCell`'s `p-2`
  in the cascade (Tailwind merge order, not specificity).

## Verification (visual-first contract)

- Baselines: `tests/baselines/stack-detail-before-113.png`
  (pre-change, 1280) + `stack-detail-final-1920.png` /
  `stack-detail-final-1280.png`.
- Real browser on :8435 (Tier-1 deploy): **1920 → split,
  table scrollWidth == clientWidth (938/938), no horizontal
  scroll**; **1280 → tabs, table 940/940**. Rates live
  (Network ↓37 B/s etc.), IO honestly "—" (blkio 0 here).
- Console errors on the page are pre-existing noise
  (Monaco worker `doValidation`/`findLinks` warnings from
  the vendored editor, auth/me 404 in dev-off mode);
  services/stats 502s during refresh-go peer restart only.
- Layer 1: 6/0. Web targeted: 45/45 (StackDetail 8 incl.
  wide-split + narrow-tabs, ServicesTable 7 incl. inline
  cells + slash-join, useContainerStats 4, StacksTable).
  Go stats blkio test added.

## Notes / carry-overs

- The breakpoint is a judgement call (1600). If the
  operator wants split at 1280, drop `WIDE_QUERY` and
  shrink the services table further (drop IO/Network
  columns) — or accept horizontal table scroll.
- `scripts/dev check` hash table stays the stale-binary
  guard; `refresh-ui` runs `tsc -b` so TS6133s surface
  early.
