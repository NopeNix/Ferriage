---
date: 2026-11-30
session: 099
slug: datatable-chrome
topics: [ui, tables, grafana, pagination, variable]
---

# Session 099 — DataTable chrome (Grafana filters + pagination + Variable)

Operator ask: tables need scrollbars, Grafana-style filter
options, pagination with directly changeable items/page
(default 100), plus a "Variable" mode that fills page height
with no scrollbars.

Done: shared `DataTable` (scroll container + sticky header,
per-column text/enum filters, editable page size default 100,
Scroll/Variable toggle, localStorage prefs) wired into
StacksTable, ServicesTable, Migrations, and AuditLog
(server pager, default 50→100, editable + Variable).
`Table` primitive updated (no outer wrapper, sticky header).
Page roots made flex columns so Variable stretches.

Verification: layer 1 6/0, web 186/186 (6 new DataTable
tests), dev stack rebuilt :8435, live-proved filters,
pagination and Variable fill in browser.

Not done / notes: PeerList/MeshMap have no data tables
(stats grid, graph — unchanged). Table prefs are per-table,
not synced (presentation-only). Dev instance shows the
work; no tag/release (operator-gated).
