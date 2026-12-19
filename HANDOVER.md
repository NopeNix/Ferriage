# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-18, session 257 (**split first-drag jump fixed** + stale UI
rebuild; operator visual confirmed). Scribe close. Detail:
`.openhands/memory/log/2026-12-18-257-split-drag-fix.md` (prev 256: `.openhands/memory/log/2026-12-18-256-f1-close.md`).

Bug: first split-divider drag jumped max-left (flex 0.3), later drags fine.
Cause: `StackDetail.tsx` derived handle value from `splitHostRef` during render
(null on mount → 0), handle froze `startValue=0`, first 1px drag clamped to
`SPLIT_MIN_FR=0.3`. Fix: host width in state via `useLayoutEffect`+`ResizeObserver`
([wide] dep) in StackDetail; optional `getStartValue` in `ResizableHandle.tsx`
re-measures live at pointerdown/keydown (sidebar/drawer untouched, fall back to value).

Stale UI prequel: dev UI ran `nopenix/ferriage-ui:skeleton` sha256:13cbc56e built
2026-12-01 18:22 UTC, predating split sessions 115-128 (Dec 2-4) — split never
rendered. PM rebuilt from HEAD 9268e6a2, then 3802c5933a57 with drag fix (bundle
`index-Bk1epiWt.js`), recreated `deploy-ui-1`; served grep split 1/1, /healthz ok.

Tests: `StackDetail.test.tsx` first-gesture regression (+1px ~0.6006 not 0.3,
+100px ~0.6625 @ mocked 1600 host); pre-fix FAIL "expected 0.3 to be greater than
0.59", post-fix PASS. PM vitest StackDetail+ResizableHandle+ServicesTable 34/34
(9+7+18); tsc+oxlint clean (coder). CDP 1920px fresh profile first-gesture +1px:
handle x=1249 pre-drag, ~60/40 after, `/tmp/split-drag-1px.png` (ephemeral).
Operator 2026-12-18: "yup that works wrap it up!" — visual sign-off, slice closes.

**WP-7 tail:** F5/F11/F12/F13 remain; next planner F5 (258).

OPEN: roster-flap p1-p4 hysteresis optional; same-bytes revive refusal
pull.go:139-141; `scripts/dev check` snake B/C/D hole; meshread local-head
same-shape (256 carryovers). NEW observed (CDP, NOT investigated): adopted "api"
compose pane 409 "adopted only (no Ferriage state dir)" vs ADR 0045 checkout-edit
note — own slice if wanted. Test UIs scripts-ui2-1 :8436 / snake-snake-ui-1 :8444
still old image until next recreate (new skeleton tag already built).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth
→ :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Fleet
(session-256 frozen, not re-measured 257): peer 680a00927722ef4f534ae4c5ec8b8674 /
iroh d47a05341e8ee0d3f9ad00b53e186ee9, 0 stale, 9/9. No push/tag/release; `main` untouched.

**Next free session: 258** (F5 planner per STATUS order).
