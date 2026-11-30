---
date: 2026-11-30
session: 099
slug: datatable-chrome
topics: [ui, tables, grafana, pagination, variable]
---

# DataTable chrome: Grafana filters + pagination + Variable (099)

- New `web/src/components/DataTable.tsx`: scroll container (sticky
  header, both axes), per-column filter row (text box / enum
  multi-select dropdown, Grafana-style), sortable headers,
  pagination with directly editable page size (default 100,
  presets 10–500), Scroll/Variable mode toggle. Prefs persist
  per-table in localStorage.
- `Table` primitive: dropped the outer overflow-x wrapper div
  (DataTable owns scrolling); header is sticky with bg.
- Wired into StacksTable, ServicesTable, Migrations list.
  AuditLog keeps server-side paging but page size is now
  editable (default 100, was 50) + Variable toggle.
- Variable mode: flex-1 min-h-0 chain from page root to scroll
  area; page size auto-fits visible height (ResizeObserver),
  so the table fills the page with no scrollbars. Page roots
  (Stacks/Migrations/Audit/Services/StackDetail tab) became
  flex columns for this.
- Operator pre-existing chips (origin/health on Stacks) removed same
  session per operator request — per-column filters replace them.
  Audit actor/action/range kept (server-side search, no column twin).
- Live-proved on dev :8435: text filter 7→1, enum filter 7→4,
  Variable scroll area 772px, audit preset 25 → "1–25 of 165",
  migrations pager present. Layer 1 6/0, web 186/186.

- Follow-up (Variable on Migrations fix, same session): the
  Migrations table sits inside Card/CardContent — neither was
  a flex column, so Variable had no height to stretch against
  and collapsed to 1 row/page. Card + CardContent are now
  flex columns (flex-1), and the Variable fit measures the
  parent wrapper (not the scroll area itself — circular) with
  a viewport fallback + 5-row floor instead of 1. Live:
  17 rows/page filled (scroll 734px of 975px main).

- Follow-up (modes renamed, same session): Scroll -> Fixed,
  Variable -> Fill Height. Custom rows-per-page number input
  removed everywhere (presets 10/25/50/100/250/500 kept, Fixed
  mode only — hidden in Fill Height where size is automatic,
  pager shows only x-x of x + page nav). Audit pager likewise.
