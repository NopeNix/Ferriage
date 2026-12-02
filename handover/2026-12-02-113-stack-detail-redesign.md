---
date: 2026-12-02
session: 113
slug: stack-detail-redesign
topics: [ui, stack-detail, stats]
---

# Session 113 — Stack detail redesign (split + inline stats)

## Done

Operator brief: the stack-click page was broken; redesign.
Wide (Full HD) = services left + compose right; tight =
tabs. Services: same advanced table as Stacks, slimmer
actions. Stats (CPU/ram/IO/net) inline in the table as
sparkline + number.

- **Breakpoint**: ≥1600px → side-by-side (`detail-split`,
  services 3fr | compose 2fr); <1600 → tabs. Chosen over
  1280 because the services table needs ~940px + compose
  ~500px. One Monaco instance either way.
- **Inline stats**: `useContainerStats` (3s poll, 24-ring,
  `/name`→`name` normalization), `StatCell` (Sparkline +
  label + sub-line). CPU/Memory/IO/Network columns. Old
  `StatsPanel` deleted.
- **Backend**: additive `blkio_read_bytes/write_bytes` on
  `GET /stacks/{name}/stats` (Go + OpenAPI + regen types).
  This host reports 0 blkio → IO shows "—" honestly here.
- **Actions**: 7× 40px outline icons → `size-8` ghost in
  three divider groups.
- **Columns 15→10** (Container/Image ID/Restart/Net mode/
  Ports out of view; container+ports on the name tooltip).
- **`DataTable` `table-fixed` + `<col>` widths** from
  `ColumnDef.className`; services cells use `px-1.5!`.

## Test state

- Layer 1: **6/0**. Targeted web: 45/45 (StackDetail 8,
  ServicesTable 7, useContainerStats 4, StacksTable).
- Tier-1 deploy live on :8435 (peer `85168c3a`,
  UI host build). Browser-verified at 1920 (split,
  938/938 no overflow) and 1280 (tabs, 940/940).
- Baselines committed: `tests/baselines/stack-detail-*.png`.
- Not committed — branch/PR is operator-gated (§6).

## Next

- #6 Defaults (needs operator decisions); #6b Notifications;
  #4 gap-check, #5. Direction 2 stays scoped.
- Carry-overs: dev-peer recreate env trap (`FERRIAGE_IROH_ADDR`
  explicit), svc7/8 restart after peer recreates,
  `scripts/dev refresh` build-lock hang, restic pw / Hub
  rate limit.
