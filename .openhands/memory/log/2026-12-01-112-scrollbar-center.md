---
date: 2026-12-01
session: 112
slug: scrollbar-center
topics: [ui, shell, sidebar, scrollbar, alignment]
---

Fifth round on the sidebar. This time alignment was
verified by pixel-scanning the render (PIL), which is
also *how the hr question got answered*:

- **Three hrs collapsed** because the 111 build hid only
  the section rows, not the separators inside the
  expanded nav — both trees' <hr>s were painting. Hiding
  the whole expanded nav in icon mode left exactly one
  head hr (the pixel scan of the before-shot showed it
  already on the main border row at y=60 — the "off by a
  few px" fear was the two extra hrs, not a real offset).
- **Scrollbar**: shadcn's SidebarContent is
  `overflow-auto`, so Chrome paints its overlay scrollbar
  permanently. `scrollbar-none!` (Tailwind v4 utility)
  hides the chrome, keeps wheel scrolling.
- **Icon centring**: `SidebarMenuItem` is a block `li`;
  the button stretched. `flex justify-center` on the
  item + `w-auto! shrink-0` on the button put the glyphs
  on the lane centre (scan: centroids x≈24 in the 48px
  lane).
- **Headless chrome died again** (profile reuse: the
  9222 debug port stopped answering). Fresh
  `--user-data-dir` per session works; kill by exact
  `chrome.*9222` match, never `pkill chrome` (other
  chrome-for-testing instances exist on this box).
- `refresh-ui` aborts on container-name clash
  (`/deploy-ui-1` already in use) if a previous run was
  interrupted mid-start; just re-run it.
