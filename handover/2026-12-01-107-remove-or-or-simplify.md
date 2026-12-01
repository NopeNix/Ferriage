---
date: 2026-12-01
session: 107
slug: remove-or-or-simplify
topics: [remove, lifecycle, shell, sidebar, ui]
---

Three operator items shipped:

- **#3 remove left running containers (root cause found).**
  `compose down` only removes containers compose created;
  hand-seeded originals survived → 200 remove with a still
  running stack (hence "external" rows after delete).
  Fixed both paths: `downRemainder` (Down/DownV) and
  all-containers remove + 0-verify in `lifecycleDirect`.
  Live-proved on running svc7. UI: RemoveDialog gates
  running stacks with a container-base confirm.
- **#1 headline above the <hr>.** `page-headline` back in
  the main-area top bar; table's own "Stacks" h2 removed.
- **#2 Collapse label.** "Collapse" text when the sidebar
  is open, icon-only when folded.

Test state: layer 1 6/0; live-verified (remove proof,
headline screenshot, confirm-gate screenshot). Fleet
reseeded; mesh 18/18; dev :8435 fresh.

Next: #6 Defaults (needs operator decisions), #6b
Notifications, #4 gap-check, #5.
