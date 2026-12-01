---
date: 2026-12-01
session: 108
slug: headline-rail
topics: [ui, shell, sidebar, headline]
---

Recovered the errored session "Ferriage UI fixes and adopted
stack operations" (conv 1ad5a5f9). It shipped session 107
(remove-remainder + headline-above-hr + Collapse label) but
died on a provider BadRequest (Google backend, Muse Ember)
mid-verification at 19:48. Git was clean; nothing uncommitted.

The operator's 19:45 report named the leftover gaps; both
were real and are now fixed:

- **Headline duplication below the <hr> (all pages).**
  ShellHeader already renders the module name + icon above
  the <hr>, but About, Defaults, Peers, Migrations and Mesh
  Map each still rendered their own h2 ("About", "Defaults",
  ...) with badges/controls underneath. Dropped all six h2s
  (StacksTable's went in 107); the lower lines keep their
  badges (peer count, migration count), Dev-mode badge,
  controls (Legend/UpdateControls, Add/remove-a-peer) and
  the Defaults explainer paragraph. Dead icon imports
  (CircleDot, Network) removed. `App.test.tsx` Mesh Map
  assertion repointed at `page-headline`.
- **Sidebar: Collapse label + uncollapse.** Root cause of
  "menu gone 4 ever": the sidebar is `collapsible="offcanvas"`
  and the only toggle lived in its footer, which travels
  off-canvas with it. Added shadcn `SidebarRail` as a
  sibling after `<Sidebar>` (the peer for the `peer` group)
  — the standing way back after a fold. The Collapse label
  itself was already in the bundle; the operator's stale
  view was pre-fast-loop dist caching. Sidebar test
  updated: collapse via footer trigger, reopen via rail,
  persistence asserted both ways.

Test state: layer 1 6/0, web 203/203 (32 files). Live on
:8435 via `scripts/dev refresh-ui`: About/Defaults/Mesh
Map screenshots show one headline above the <hr>; served
bundle contains both `Collapse` and `sidebar-rail`.

Carry-overs: #6 Defaults decisions, #6b Notifications,
#4 gap-check, #5; Direction 2 scoped. Chrome CDP on
9222 was left running for ad-hoc shots (kill if unwanted).
