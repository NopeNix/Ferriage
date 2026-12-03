---
date: 2026-12-03
session: 121
slug: split-ratio-restore
topics: [ui, stackdetail, split, regression]
---

# Session 121 — Split handle didn't move the panes (regression from 120)

Operator report: after session 120 the console/compose resize
split was dead — dragging did nothing.

Root cause: session 120's one-tree rewrite replaced the split
panes' `flex: ${splitFr} 1 0` / `${1 - splitFr} 1 0` with a
hardcoded `flex: 1 1 0`. The `splitFr` state (and its
persisted localStorage value) was still written on every drag
but read by nothing, so the panes stayed 50/50 and the handle
felt dead. The console still worked (separate problem),
which masked it.

Fix: `pane()` takes an optional fraction and renders
`flex: <fr> 1 0` when both panes are visible (wide split);
tabs mode still fills the single visible pane. Services gets
`splitFr`, compose `1 - splitFr`. Drawer: same class of
mistake avoided — the drawer shell host (`service-tools-host`)
owns `height: drawerHeight`; slots have none (new test pins
this).

Proof: real Chrome at :8435 — split handle drag +300px moved
the services pane +295px and persisted `split-fr=0.7887` in
localStorage (the 1:1 tracking from session 117, restored).
Unit: 34/34 across StackDetail/ServicesTable/ServiceTools/pins
suites (split-flex wiring test added).

Also fixed in this session (same file set): pinned consoles
now re-join after overview (see MEMORY.md 120 follow-ups —
pin id persisted per (stack, peer, service) in localStorage).
