---
date: 2026-12-01
session: 111
slug: collapsed-pages
topics: [ui, shell, sidebar, collapsed]
---

Fourth round on the sidebar. Operator: the collapsed lane
Showed only section headlines (Stacks/Mesh/Settings —
which don't navigate), and the head kept peer/build info.
Lesson (AGENTS.md §2 again, harder this time): the 110
"icon mode" screenshot actually showed exactly this
defect and I described it as done. Pixels beat
descriptions — look at the render, not the data model.

- Collapsed lane now renders the leaves (7 pages) with
  tooltips, sections still split by <hr>; section rows
  hidden via `group-data-[collapsible=icon]:hidden`.
- Head in icon mode: logo only (`peerBadge` wrapped in
  the same hidden gate).
- Two DOM trees share `nav-leaf-*` testids; tests use
  `expandedLeaf()` scoped to `app-nav`. Headless chrome
  CDP at 9222 died mid-session (profile dir replaced) —
  fresh `--user-data-dir` fixed it.
