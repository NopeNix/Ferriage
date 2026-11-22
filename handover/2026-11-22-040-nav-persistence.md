---
date: 2026-11-22
session: 040
slug: nav-persistence
topics: [ui, nav, persistence, sidequest]
---

# Session 040 — Nav persistence (operator sidequests)

Refresh now restores the page the operator left, and the
sidebar collapse/expand state (both the outer offcanvas and
the section folds) is remembered across refreshes.

**What was done**

- Page: `web/src/nav/persistence.ts` (localStorage
  `ferriage:nav:leaf` + hash `#/leaf` mirror), validated via
  `findLeaf`; `App.tsx` restores on mount, persists on select,
  re-asserts the hash on mount, and handles `hashchange` for
  back/forward. The selected stack detail stays in-session
  only — it is not a page.
- Sidebar: `web/src/lib/sidebarState.ts` reads back the
  shadcn `sidebar_state` cookie (previously write-only) via
  localStorage `ferriage:sidebar:open`; `AppSidebar.tsx` is
  now a controlled `SidebarProvider` (`open`/`onOpenChange`)
  and persists section folds (`ferriage:nav:sections`),
  always force-opening the active leaf's section on restore
  and on late (hashchange) page changes.

**Verification**

- Web **94 tests** (was 77): persistence units, cookie/local
  precedence, App remount-refresh + deep-link + back/forward,
  AppSidebar fold + outer-fold restore. Layer 1 **6/0**;
  layer 3 **8/8** (app-shell 0.63%/0.64% diff, no baseline
  regen). CDP-driven real refresh proof on an ephemeral
  peer+bff (Audit Log + collapsed sidebar survived two
  navigations; screenshots in `/tmp/persist-check*.png`).

**Next**

- Dev stack was stopped for layer 3 and restarted on the
  pre-change build (`d4059c7`); rebuild + redeploy the new
  UI onto `:8435` and verify on the live instance. No
  baseline regeneration needed (fresh profile = default leaf).

**Wrap:** dev stack rebuilt + redeployed at `81f6751`
(peer + UI healthy, `/api/peer/mesh` live); operator
confirmed both persistences work. Not pushed to origin.
