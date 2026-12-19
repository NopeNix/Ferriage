# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-19, session 258 (**PM v2 masterplan landed** —
process change, no product code). Detail:
`.openhands/memory/log/2026-12-19-258-pm-v2.md` (prev 257:
`.openhands/memory/log/2026-12-18-257-split-drag-fix.md`).

**What you'll see from now on:** no more tech questions to the
operator. You decide only plain outcomes / pain / irreversible /
push, as one packet (what you'll see / if it breaks / tradeoff /
my call / reversible?) → veto-or-proceed. All tech choices are
PM/planner calls under your defaults — quality > speed,
sustainable/future-proof, reversible preferred — logged in specs,
never asked. Slices are deliverables: done = you can observe the
outcome (screenshot / timing / verbatim message / file present).

Landed 258: `.agents/orchestrator.md` decision rights + v2 gates,
planner packet-first spec, coder OUTCOME_SEEN, tester OPERATOR_SEEN,
scribe logs defaults taken; `AGENTS.md` §1/§7 amended; new root
`PRODUCT.md` (journeys/anti-goals/defaults, from CONCEPT.md,
veto any line in plain words). STATUS queue re-cut (historical
tables frozen). PM-authored process docs, operator-approved in
chat 2026-12-19 — explicit deviation from scribe-commits norm.
Docs-only diff; hook Layer 1 5/6 (unrelated sync timing flake,
3/3 isolated PASS) → committed SKIP_TESTS=1, local only, no push.

Prev (257, done): split first-drag jump fixed (StackDetail
host-width state + ResizableHandle live re-measure); regression
pre-fix FAIL 0.3, post-fix PASS, vitest 34/34; stale Dec-1 UI
image rebuilt + deploy-ui-1 recreated; operator visual confirmed
"yup that works wrap it up!".

**Next (259):** D1 = ex-F5 — record honestly says move-stop keeps
source copy (safe default), move-full removes it. PM default
(logged, reversible): separate errata, closed spec stays frozen.
Then D2 ex-F12 plain move-failure message, D3 ex-F13 deploy
failure reason (never empty), D4 ex-F11 partition-cut honesty
(planner plain packet first). Full queue: STATUS "PM v2
deliverable queue".

OPEN carryovers (STATUS C1–C6): roster-flap flicker; same-bytes
revive refusal; `scripts/dev check` snake B/C/D blind spot;
meshread local-head stale view; adopted "api" 409 pane (observe
only in 257, investigate-first); test UIs :8436/:8444 old image.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth
→ :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Fleet
(session-256 frozen, not re-measured 257/258): peer 680a00927722ef4f534ae4c5ec8b8674 /
iroh d47a05341e8ee0d3f9ad00b53e186ee9, 0 stale, 9/9. No push/tag/release; `main` untouched.

**Next free session: 259** (D1 planner/coder per STATUS v2 queue).
