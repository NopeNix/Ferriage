# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-11, session 222 (**F10 PASS**, tester 221
PASS DG-35 import arm). Scribe close only.
Detail: `.openhands/memory/log/2026-12-11-222-f10-close.md`.

F10 (MCP export gzip base64):
MCP export b64 516->386B sha 184d3f76 manifest eefad4c0
U+FFFD 0, MCP import p2+p3 sha eefad4c0 PASS, JSON
byte-identical, Gate1 19/19, Gate2 6/0, fleet peer
1468dfe744ea46116893e0a285de2f3f iroh d47a0534 0 stale 9/9.
Evidence `/tmp/wp7-evidence/F10/` + `/tmp/wp7-evidence/F10-retry/`.

OPEN: REST import 503 patchy residual (not F10 scope,
MCP gate PASS) + fleet quirks (nc PUT bug, stale-binary
trap, namespace fork).

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume (session 223):** planner F6 ADR.
DG-37 vault job still open: restic password file 0600 at
~/.config/ferriage/restic-password (outside repo) — move to
vault; never print/store password.

Frozen: tester 221 `/tmp/wp7-evidence/F10-retry/`;
rollback tag `pre-orchestrator-2026-12-05` @ `5587a80`;
ADR `docs/decisions/0051-migrate-validate-next-hop.md`.

Fleet now: peer 1468dfe7 / iroh d47a0534, 0 stale, 9/9. No
tag/release/push; `main` untouched.

**Next free session: 223.**

**Previous:** session 218 (**F4 close, tester 217 PASS**):
`.openhands/memory/log/2026-12-11-218-f4-close.md`.
