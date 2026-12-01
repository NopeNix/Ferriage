---
date: 2026-12-01
session: 111
slug: collapsed-pages
topics: [ui, shell, sidebar, collapsed]
---

Operator call-out on 110: the collapsed lane showed
only the section icons (Stacks/Mesh/Settings — non-pages,
non-clickable), and peer/build info stayed in the head.

- **Collapsed = real pages only.** The icon lane now
  renders one icon button per leaf (Stacks, Migrations,
  Mesh Map, Peers, Audit Log, Defaults, About) in section
  order, divided by the same <hr> separators, each with
  its page tooltip. The section rows (headlines) are
  `group-data-[collapsible=icon]:hidden` in the expanded
  tree; the page lane shows only in icon mode. Two DOM
  trees share leaf testids — tests scope queries to the
  expanded subtree (`app-nav`) via `expandedLeaf()`; the
  icon lane is a separate nav (`app-nav-pages`).
- **Collapsed head = logo only.** Peer id/version/build +
  user block is now `group-data-[collapsible=icon]:hidden`,
  so the folded head is just the ship icon above the <hr>.

Test state: layer 1 6/0, web 203/203. Live :8435 via
refresh-ui: screenshots show collapsed (logo + 7 page
icons, footer trigger) and expanded (headline + Collapse)
states.

Next: #6 Defaults decisions, #6b Notifications, #4
gap-check, #5. Direction 2 stays scoped.
