---
date: 2026-12-02
session: 116
slug: resizable-comfort
topics: [ui, resizable, sidebar-width, drawer-height, split-ratio, services-select, stack-header]
---

# Session 116 — Resizable panes + compact header + services select

Operator requests: (1) drag-resizable sidebar width,
drawer/console height, split-pane editor width — all
persisted in localStorage; (2) compact stack header
(`name (host) (external)` + `workdir:/compose:` line);
(3) services select column mirroring Stacks (checkbox +
select-all + bulk lifecycle); (4) Fill Height +
console: the "scrollbar" was the variable page-size
overshoot (18→8 rows, correct) — drawer now takes
exactly its height and the table pager sits below it,
no page scrollbar; (5) tighter table→drawer spacing
(`gap-4` → `gap-2`).

Verified live at 1920 (split) + 1280 (tabs):
compact header, select column, console drawer tighter
+ no page scrollbar. Layer 1 6/0, web 228/228.
Detail: `handover/2026-12-02-116-resizable-panes-header-select.md`.

Expensive lesson: jsdom's PointerEvent constructor
drops clientX/clientY — drag tests must dispatch real
MouseEvents. `Number("")` is 0, so empty-string
localStorage values look finite (treat empty as
corrupt).
