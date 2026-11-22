---
date: 2026-11-22
session: 040
slug: nav-persistence
topics: [ui, nav, persistence, sidequest]
---

# Session 040 — Nav persistence (operator sidequests)

Operator asked: (1) refresh should land on the page left last
time, not the default; (2) the left sidebar's collapse/expand
state should be remembered too.

**What shipped**

- `web/src/nav/persistence.ts` — page (`ferriage:nav:leaf`) +
  section folds (`ferriage:nav:sections`) in localStorage,
  validated against `findLeaf` (stale/unknown ids fall back to
  `stacks-list`); the page is also mirrored to the URL hash
  `#/leaf` (replaceState on select) so back/forward works and
  `#/settings-audit` deep-links. Hash wins over stored value on
  load; section restore always opens the active leaf's section.
- `web/src/lib/sidebarState.ts` — the outer offcanvas fold.
  The shadcn `SidebarProvider` already wrote a
  `sidebar_state` cookie on every toggle but nothing ever read
  it back, so a refresh always re-opened the sidebar. Now
  `getStoredSidebarOpen` (localStorage `ferriage:sidebar:open`
  → cookie → default-open) seeds a **controlled**
  `SidebarProvider` (`open`/`onOpenChange`), so `SidebarTrigger`
  and Cmd/Ctrl+B flow through the persisted state. Note:
  passing `defaultOpen` alongside `open` is a silent no-op in
  the shadcn impl (it prefers `open`); tests must drive the
  controlled path.
- `App.tsx` — `activeLeaf` initialised from `getStoredLeaf()`,
  persisted on `select`, re-asserted into the hash on mount,
  and re-synced on `hashchange` (back/forward). The selected
  stack detail deliberately does NOT persist — in-session
  context, not a page.
- `AppSidebar.tsx` — section `open` initialised from stored
  folds, always persisted on toggle; a late active change
  (hashchange to a folded section) auto-opens that section.

**Tests**

- `nav/persistence.test.ts` (7) + `lib/sidebarState.test.ts`
  (4, cookie/localStorage precedence) + App remount-refresh,
  hash deep-link, hashchange back/forward, AppSidebar fold
  persistence, outer-fold restore, late-active auto-open.
  Web 77 → **94 tests**. Layer 1 **6/0**; layer 3 **8/8**
  (app-shell light 0.63%, dark 0.64% at 2% threshold — no
  baseline regeneration needed).
- CDP drive against an ephemeral peer+bff proved the real
  refresh loop: navigate → Audit Log → collapse sidebar →
  reload → restored Audit page + collapsed sidebar; fold
  Settings → expand → reopen sidebar → reload again → both
  restored. Screenshots captured.

**Notes for next agent**

- Presentation-only state: never synced, never mesh state —
  same bucket as theme / mesh layout. If a stored leaf is
  removed in a later release, the validator drops it to the
  default on next load.
- Dev stack was stopped for layer 3 (port clash) and
  restarted — it serves the pre-change build (commit
  `d4059c7`); this session's build was not deployed yet.
- Dev stack rebuilt + redeployed at `81f6751` (peer + UI
  healthz ok, `/api/peer/mesh` live). Operator confirmed the
  persistence works ("ok that works") — session wrapped.
