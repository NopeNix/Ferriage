---
date: 2026-12-01
session: 108
slug: headline-rail
topics: [ui, shell, sidebar, headline]
---

Errored session (1ad5a5f9, "Ferriage UI fixes and adopted
stack operations") = sessions 104–107 rolled into one long
conversation; died at 19:48 on a Google-provider BadRequest
(after an empty interactive_elements dump). Everything had
been committed (HEAD = 1bcb0f4) except the operator's 19:45
report — two real gaps, both fixed here:

- **Headlines**: 107 moved the headline into ShellHeader
  above the <hr> but only on Stacks. About/Defaults/Peers/
  Migrations/Mesh Map kept their own h2s. Rule now: ShellHeader
  owns the module headline; page bodies may carry badges,
  controls and explainer copy only. Six h2s dropped, all
  badges/controls kept. The errored session's heat-death
  lesson: an empty `interactive_elements` dump (the crash
  message) means the request died before summarising — check
  the event log tail to recover state instead of redoing.
- **Sidebar**: `collapsible="offcanvas"` + toggle only in
  the footer = unrecoverable fold — the toggle travels
  off-canvas with the sidebar. shadcn `SidebarRail` must be
  a sibling of `<Sidebar>` inside the provider wrapper;
  it's the standing way back. The "Collapse" text itself was
  already live in the served bundle — the operator's view
  was a stale dist (pre-fast-loop). Trust-but-verify lesson
  from AGENTS.md §2 again: screenshot said no label, bundle
  grep + fresh CDP screenshot proved otherwise.
- **cdp-interact gotcha**: clicking the footer trigger then
  sleeping >30s makes the terminal time out (the shot still
  lands); keep evals short and bundle them in one call.
