# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-11, session 218 (**F4 PASS**, tester 217
PASS-F4, DG-15 both ways). Scribe close only.
Detail: `.openhands/memory/log/2026-12-11-218-f4-close.md`.

F4 (overwrite_stack, API-only):
DG-15 force-off job 00ce0ed6 skipped verbatim,
force-on job b3670c2e done 9 steps,
sha eefad4c0,
regression arms PASS (DIFF force-off skipped /
force-on done 9, NONSYNC-default done 9,
VOL-forceon-novolo done 9), Gate1 57/57,
Gate2 6/0, fleet peer 5275943e86e87cf57739192e7d0e3ba4
iroh d47a0534 0 stale 9/9.
Evidence `/tmp/wp7-evidence/F4/`.

OPEN: routed live + volume marker partial + UI follow-up
(MigrateDialog checkbox + destructive confirm) + fleet
quirks (nc PUT bug, stale-binary trap, namespace fork).

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume (session 219):** coder F10. Then F6, F14 backlog.
DG-37 vault job still open: restic password file 0600 at
~/.config/ferriage/restic-password (outside repo) — move to
vault; never print/store password.

Frozen: tester 217 `/tmp/wp7-evidence/F4/`;
rollback tag `pre-orchestrator-2026-12-05` @ `5587a80`;
ADR `docs/decisions/0051-migrate-validate-next-hop.md`.

Fleet now: peer 5275943e / iroh d47a0534, 0 stale, 9/9. No
tag/release/push; `main` untouched.

**Next free session: 219.**

**Previous:** session 215 (**F2 close, tester 214 PASS**):
`.openhands/memory/log/2026-12-11-215-f2-close.md`.
