# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-11, session 215 (**F2 DONE, F2-C PASS**):
tester 214 VERDICT PASS, falsifier direction-holds.
Scribe close only.
Detail: `.openhands/memory/log/2026-12-11-215-f2-close.md`.

F2-C (orchestrator-push blob, both directions compose):
DG-11 vol job fa1fb10c7058833e8b51bc90 done 8/8 marker
wp7-marker-f2c sha f334ae18 compose 763c6931,
DG-13 vol job 54d084e4f13644e587f9b43b done 8/8 marker
identical DinD, Gate1/2 PASS 6/0, fleet peer
6da1e6c7a7495fbf7042893f7570a8b3 iroh
d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9.
Evidence `/tmp/wp7-evidence/F2-C-push/`. Arch verdict
PARTIAL recorded (212 spec: gossip no-flaw, Routes
lifecycle + target-pull YES-flaw, push correction),
SERVE-OK fence on `/peer/blob/serve`, priming protocol
rejected/recorded.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume (session 216):** coder F4, API-only.
Then F10/F6, F14 backlog. DG-37 vault job still
open: restic password file 0600 at
~/.config/ferriage/restic-password (outside repo) — move to
vault; never print/store password.

Frozen: tester 214 `/tmp/wp7-evidence/F2-C-push/`;
rollback tag `pre-orchestrator-2026-12-05` @ `5587a80`;
ADR `docs/decisions/0051-migrate-validate-next-hop.md`.

Fleet now: peer 6da1e6c7 / iroh d47a0534, 0 stale, 9/9. No
tag/release/push; `main` untouched.

**Next free session: 216.**

**Previous:** session 204 (**F2-B close, tester
203 PASS**):
`.openhands/memory/log/2026-12-10-204-f2b-close.md`.
