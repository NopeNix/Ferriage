---
date: 2026-12-01
session: 107
slug: remove-or-or-simplify
topics: [remove, lifecycle, shell, sidebar, ui]
---

Three operator items:

**#3 remove left running containers.** Repro: DELETE a
running state stack (svc7) → 200, state dir gone (row now
reads external), but the hand-seeded container kept running.
Root cause: `compose down` only removes containers compose
itself created; seeded originals (session 102) survive it.
Fix: `downRemainder` (both Down and DownV) removes ALL
project containers daemon-direct; `lifecycleDirect` remove
now removes all containers, not newest-per-service, and
verifies 0 remain before answering ok. Live-proved: running
svc7 removed → 0 containers, no orphan. UI: RemoveDialog
now gates running stacks with a container-base confirm
(counts + "I understand the running containers will be
stopped and deleted", volumes-style), screenshot-verified.

**#1 headline above the <hr>.** `page-headline` restored
in ShellHeader (main-area top bar, above the <hr>); the
StacksTable's own "Stacks" h2 removed — single headline,
no double. Screenshot-verified.

**#2 Collapse label.** SidebarTrigger footer now shows
"Collapse" text when the sidebar is open, icon-only when
folded (offcanvas mode, so folded = gone; open = labeled).

Layer 1 6/0. Fleet reseeded (svc7 removed by the proof;
svc8 restarted). Dev :8435 fresh (fast overlay, bootstrap
map explicit).
