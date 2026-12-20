# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-20, session 331 join_test `-race` close (**records only — no product/test code, no fleet change beyond read-only dev check; join_test `-race` CLOSED-BY-JOINRACE; PUSH PENDING OPERATOR DECISION**). Local commits only on `orchestrator-work`; ahead 13 after this commit (12 before) — **do not push** without operator word; no tag/release, `main` untouched.

**Next session: 332 — planner snake-d routed timeout hunt** (PM spawns on scribe callback wake). Push decision still pending operator explicit word (received none as of 17:34Z).

**Done chain (telegraphic):** gen:check 324 planner spec (373 lines, NO ADR) -> 325 coder `8731804` (1 file `web/src/api/types.ts` +37/-3 md5 `9f4f00a5c3241b694fbfc5af09bb3944`) -> 326 tester PASS §5 -> 327 scribe `a2cbf9a`; join_test `-race` 328 planner spec `WP-7-joinrace-spec.md` (315 lines §0-6, NO ADR; 3 warnings/2 FAILs all harness, 0 product races) -> 329 coder `0c8e5d5bf8143dac5cc70f6bb81e4dbec60b8649` (only `internal/sync/join_test.go` +62/-34, Class A mutex+snapshot / Class B rosterSource) -> 330 tester PASS §5 steps 1-6 (race `-count=3` warn0 ok 13.613s, targeted `-count=5` warn0, norace ok, Layer1 6/0 run1, fence/pins, no product surprise) -> 331 scribe this commit. Earlier: WS race 292-296 `c9cea9d`; snake upgrade 300 `cca911a`; sync_status 304 `ea1a80c`; fold 308 `e4e5114`; error_kind 312 `e518b5b`; exit-code 316 `20ea425`; snapshot 322 `967ccff`; wrap 323 `114b82f`; gen:check closed 327. Every slice tester-PASS + PM verification.

**PM-CALLBACK (paths only):** automation `14d3f020-2a80-4a00-9c27-53dcce015d54` bound to PM chat `9f48985b-15ba-4c5a-8968-71198a85c591`; hook `~/.config/pm-cb-hook-14d3f020.txt` (explicit `--hook-file` required); fire via `scripts/pm-callback.py fire <conversation_id> finished --hook-file /home/user/.config/pm-cb-hook-14d3f020.txt` as LAST action; proven 324-330.

**Fleet / estate:** scribe-run dev check (this session, quoted): `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `c0be4253922f05fe9b26bb2559a29532`. Estate: SIX md5-verified `.rollback` artefacts unchanged incl `680a` intact, gitignored — NEVER commit. `dev check` exits 1 on stale/unknown — PM gates must read EXIT.

**Push state:** ahead 12 before this scribe commit, ahead 13 after — **PUSH PENDING OPERATOR DECISION** (no push word received as of 17:34Z 2026-12-20). No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` + tarball unchanged.

**OPENs carried (updated):** join-race REMOVED (CLOSED-BY-JOINRACE 331); snake-d routed timeout (NEXT 332 planner), preserved-old-mtime by design, D6 skew, merged-row damping, roster wording, walk-semaphore, UI version-skew, Save&Deploy accepted-as-is, dev-check frozen-annotation cleanup, mesh-gating candidate, `handler.go:228` comment, generator-comment candidate + gen-wiring candidate.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Spec:** `docs/work-packages/WP-7-joinrace-spec.md` (315 lines, §0-6, frozen as-is).

**Evidence:** `/tmp/wp7-evidence/joinrace-planner/`, `joinrace-coder/`, `joinrace-tester/`, `joinrace-scribe/`.

**Next free session: 332** (planner snake-d routed timeout hunt).
