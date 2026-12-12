# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-12, session 226 (**F6 PASS**, tester 225
PASS-F6; ADR-0052 accepted operator 2026-12-12). Scribe close.
Detail: `.openhands/memory/log/2026-12-12-226-f6-close.md`.

F6 (MCP 35 tools): tools/list exact 35 in order, migrate_stack
job 4bd0f79a done sha eefad4c0, stop/start stack+service
docker ps, unknown -32602, audit actor mcp, Gate1 22/22
Gate2 6/0, fleet peer cb5e286d iroh d47a0534 0 stale 9/9.
Evidence `/tmp/wp7-evidence/F6/`.

**WHOLE PACKAGE DONE:** F2 A+B+C push + F4 + F10 + F6; F3
visual approved. F14 async exec backlog in STATUS queue.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume (session 227):** planner F14 session 227 (new PM
invocation, fresh context). DG-37 vault job still open:
restic password file 0600 at ~/.config/ferriage/restic-password
(outside repo) — move to vault; never print/store password.

Frozen: tester 225 `/tmp/wp7-evidence/F6/`; rollback tag
`pre-orchestrator-2026-12-05` @ `5587a80`; ADR
`docs/decisions/0052-mcp-tool-expansion.md` (accepted).

Fleet now: peer cb5e286d / iroh d47a0534, 0 stale, 9/9. No
tag/release/push; `main` untouched.

**Next free session: 227.**

**Previous:** session 222 (**F10 close, tester 221 PASS**):
`.openhands/memory/log/2026-12-11-222-f10-close.md`.
