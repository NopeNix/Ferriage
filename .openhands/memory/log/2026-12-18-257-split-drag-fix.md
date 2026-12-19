---
date: 2026-12-18
session: 257
slug: split-drag-fix
topics: [split-pane, StackDetail, ResizableHandle, UI, stale-image]
---

# Split first-drag jump fix + stale UI rebuild (scribe 257)

Bug: first drag of the StackDetail split divider jumped to
max-left (flex 0.3 / SPLIT_MIN_FR); subsequent drags worked.

Root causes (two):
1. Stale dev UI image: `nopenix/ferriage-ui:skeleton`
   sha256:13cbc56e built 2026-12-01 18:22 UTC, predating split
   sessions 115-128 (Dec 2-4) — split never rendered at any width.
2. Render-derived value: `StackDetail.tsx` derived the
   ResizableHandle value from `splitHostRef` during render (null
   on mount → 0); handle froze `startValue=0`, so a first 1px
   drag clamped to `SPLIT_MIN_FR=0.3`.

Fix: host width in state via `useLayoutEffect`+`ResizeObserver`
([wide] dep) in `StackDetail.tsx`; optional `getStartValue` in
`ResizableHandle.tsx` re-measures live at pointerdown/keydown
(sidebar/drawer call sites untouched, fall back to `value`).
Regression test in `StackDetail.test.tsx`: first gesture after
mount, +1px asserts flex ~0.6006 (not 0.3), +100px ~0.6625 at
mocked 1600 host width. Pre-fix FAIL "expected 0.3 to be greater
than 0.59"; post-fix PASS. PM independent re-run: vitest
StackDetail+ResizableHandle+ServicesTable 34/34 (9+7+18);
tsc clean, oxlint clean (coder).

Live: PM rebuilt UI image from HEAD (9268e6a2, fixing stale
Dec-1 image), recreated `deploy-ui-1`; rebuilt again after drag
fix (3802c5933a57, bundle `index-Bk1epiWt.js`) and recreated
`deploy-ui-1`. Served bundle grep split-services/detail-split
1/1, /healthz ok. CDP live proof at 1920px, fresh profile:
first-gesture +1px drag, handle x=1249 pre-drag, screenshot
`/tmp/split-drag-1px.png` (ephemeral) shows divider still
~60% services / ~40% compose. OPERATOR VISUAL CONFIRMED
2026-12-18: "yup that works wrap it up!" — slice closes.

OPEN: WP-7 tail F5/F11/F12/F13 remains (next planner F5, 258);
session-256 OPENs carry over (roster-flap p1-p4 hysteresis
optional, same-bytes revive refusal pull.go:139-141,
`scripts/dev check` snake B/C/D staleness hole, meshread
local-head same-shape); NEW observed in CDP screenshot
(NOT investigated): adopted/external "api" stack compose pane
shows 409 "adopted only (no Ferriage state dir)" instead of
YAML despite ADR 0045 checkout-edit note on same page — own
slice if operator wants it; test-fleet UIs (scripts-ui2-1
:8436, snake-snake-ui-1 :8444) still run old image content
until next recreate (new skeleton tag already built).

Next tail order per STATUS: F5/F11/F12/F13 — next planner F5, session 258.
