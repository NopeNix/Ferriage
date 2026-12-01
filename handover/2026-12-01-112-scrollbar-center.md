---
date: 2026-12-01
session: 112
slug: scrollbar-center
topics: [ui, shell, sidebar, scrollbar, alignment]
---

Three operator points, all measured this time:

1. **Permanent scrollbar in the expanded menu** — the
   SidebarContent primitive (`overflow-auto`) rendered
   Chrome's native chrome scrollbar as a second vertical
   line. Added `scrollbar-none!` to the primitive;
   overflow still scrolls (wheel/trackpad), just without
   the visible chrome.
2. **Collapsed icons not centred** — the icon lane's
   items stretched full-width (32px button + gap padding).
   Items are now `flex justify-center` with the button at
   natural width (`w-auto! shrink-0`), so icons sit on the
   lane centre (measured: centroids x≈23–25 in the 48px
   lane).
3. **Three hrs between logo and first page** — the
   expanded nav tree's separators stayed in the DOM
   alongside the page lane's. The whole expanded nav is
   now `group-data-[collapsible=icon]:hidden`, so the
   collapsed lane shows exactly one head hr + one hr per
   section boundary. The head hr carries `my-3!` to set
   the logo off from the page hrs, and pixel-scanning the
   collapsed render showed the sidebar hr at y=60 exactly
   on the main header border row y=60 (720px run) — the
   "almost aligned, off by a few px" worry from before is
   resolved by the hiding, not by nudging.

Test state: layer 1 6/0, web 203/203. Live :8435 via
refresh-ui: collapsed + expanded screenshots; hr alignment
and icon centring verified by pixel scan of the collapsed
render. Note: refresh-ui once hit a container-name clash
(/deploy-ui-1 already in use) from the interrupted run —
a second invocation succeeded.

Next: #6 Defaults decisions, #6b Notifications, #4
gap-check, #5. Direction 2 stays scoped.
