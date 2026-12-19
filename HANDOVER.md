# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-19, session 259 (**D1 done** — source-copy errata PASS-F5, docs-only). Detail: `.openhands/memory/log/2026-12-19-259-d1-source-copy-errata.md` (prev 258: `.openhands/memory/log/2026-12-19-258-pm-v2.md`).

**What you'll see:** the written record now honestly says what a move does. Do nothing special and your original copy stays where it was — stopped, files + data kept, so nothing is lost by accident. Only the deliberate stronger "remove the original too" option removes it. Before D1, the big test record wrongly said the original always disappears.

Landed 259: new `docs/work-packages/WP-7-errata.md` (2026-12-19, session 259) correcting DG-07 — names `source_action` both arms (`move-stop` default keeps source, `move-full` removes), ADR 0025, `RunningCount=0`, tester 168 provenance (product right, spec sentence wrong). Closed campaign spec untouched/frozen. Tester 9aa9e020 PASS-F5; PM independent verification agreed. Docs-only, no live proof by design, no product behaviour change. PM default (logged, reversible): separate errata over in-place rewrite.

Prev (258, done): PM v2 masterplan — operator decides only plain outcomes/pain/irreversible/push; tech defaults logged, unasked.

**Next (260):** D2 (ex-F12) — a move that fails because no target was picked tells you, in plain words, what to pick and why it failed. Then D3 ex-F13 deploy failure reason (never empty), D4 ex-F11 partition-cut honesty (planner plain packet first). Full queue: STATUS "PM v2 deliverable queue".

OPEN carryovers (STATUS C1–C6): roster-flap flicker; same-bytes revive refusal; `scripts/dev check` snake B/C/D blind spot; meshread local-head stale view; adopted "api" 409 pane (observe only in 257, investigate-first); test UIs :8436/:8444 old image.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Fleet not measured this session; session-256 frozen fleet stands: peer 680a00927722ef4f534ae4c5ec8b8674 / iroh d47a05341e8ee0d3f9ad00b53e186ee9, 0 stale, 9/9. No push/tag/release; `main` untouched.

**Next free session: 260** (D2 planner/coder per STATUS v2 queue).
