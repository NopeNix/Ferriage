# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-15, session 230 (**F14 PASS**, tester 229
PASS; ADR-0053 accepted operator 2026-12-12). Scribe close.
Detail: `.openhands/memory/log/2026-12-15-230-f14-close.md`.

F14 (async exec start/poll): L1 job-0cd21058 sleep8 start 202
dt0.14s poll done exit0, L1b marker sha 27baa331, L2 cancel
recorded (daemon-finish latency OPEN), L3 sync byte-identical,
tools/list exact 38, audit ActionExec, Gate1 exec 12/12 MCP+audit,
Gate2 6/0, fleet peer bb058a0bda3b175bd0bd553d54ff7626 iroh
d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9.
Evidence `/tmp/wp7-evidence/F14/`.

**WP-7 tail:** F1/F5/F11/F12/F13 remain; planner order per
STATUS. F14 closed.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

Gate0 closed by `docs/decisions/0053-async-exec.md`
(accepted 2026-12-12, from slice spec D1-D5). Canonical spec
`docs/work-packages/WP-7-f14-async-exec-slice-spec.md`;
superseded draft `WP-7-f14-async-exec-spec.md` deleted.

Frozen: tester 229 `/tmp/wp7-evidence/F14/`; rollback tag
`pre-orchestrator-2026-12-05` @ `5587a80`.

Fleet now: peer bb058a0b / iroh d47a0534, 0 stale, 9/9. No
tag/release/push; `main` untouched.

**Next free session: 231.**

**Previous:** session 226 (**F6 close, tester 225 PASS**):
`.openhands/memory/log/2026-12-12-226-f6-close.md`.
