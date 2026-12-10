# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-10, session 204 (**F2-B PASS**):
tester 203 VERDICT PASS. Scribe close only.
Detail: `.openhands/memory/log/2026-12-10-204-f2b-close.md`.

F2-B: DG-11 volume job aad4470331c2ba2213836ef3 done 8/8
marker wp7-marker-f2b sha 07d4ea1b compose 763c6931,
DG-13 compose-only job 49d020a205b15053a399a1fd done 8/8,
Gate1 128 tests Gate2 6/0, fleet peer
8e9be477be4a4f68404370089911a653 iroh
d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9.
Evidence `/tmp/wp7-evidence/F2-B-retry/` +
`/tmp/wp7-evidence/F2-B/`. Volume streaming PASS both
directions compose.

OPEN for F2-C: DG-13 volume blob-fetch (gzip arrives
now, blob direct dial fails — D4 scope). L6 proxy 502
transient noted (closed iroh.sock read, D proxy).

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume (session 205):** coder F2-C per ADR-0051 D4.
Then F4/F10/F6, F14 backlog. DG-37 vault job still
open: restic password file 0600 at
~/.config/ferriage/restic-password (outside repo) — move to
vault; never print/store password.

Frozen: tester 203 `/tmp/wp7-evidence/F2-B-retry/` +
`/tmp/wp7-evidence/F2-B/`; rollback tag
`pre-orchestrator-2026-12-05` @ `5587a80`; ADR
`docs/decisions/0051-migrate-validate-next-hop.md`.

Fleet now: peer 8e9be477 / iroh d47a0534, 0 stale, 9/9. No
tag/release/push; `main` untouched.

**Next free session: 205.**

**Previous:** session 199 (**F2-A re-slice close, tester
198 PASS**):
`.openhands/memory/log/2026-12-10-199-f2a-reslice-close.md`.
