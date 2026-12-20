# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-20, session 341 merged-row damping close **WITH DEVIATION** (**records only — no product code, no fleet change beyond read-only dev check; merged-row OPEN CLOSED per spec §6 AS AMENDED BY PM RULING on 340; PUSH PENDING OPERATOR WORD**). Local commits only on `orchestrator-work`; ahead 6 after this commit (5 before: `b93cdf4,13bbc7e,275c671,6866f8e,d3afdfe`) — **do not push** without operator word; no tag/release, `main` untouched.

**Next session: 342 — planner UI version-skew display investigate-first** (PM spawns on scribe callback wake).

**Done chain (telegraphic):** merged-row 336 planner spec `WP-7-merged-row-damping-spec.md` (465 lines §0-6, NO ADR; direct damped 60s, merged none, flicker = natural ABSENCE 18:18:41Z) -> 337 coder `275c671203f51964e6cb9a06ff3c1f57aac98ffe` + records `6866f8e` (merged damping+absence sweep, LastSeen-keyed) -> 338 tester PASS-WITH-FINDING **REJECTED by PM ruling** (deepest row d absent first poll Arm A; LastSeen-keyed entries spend grace pre-failure) -> 339 coder-retry `d3afdfee9cec58b9cff6fb5de053723941d81374` (dual-bound: entry ≤60s AND LastSeen ≤90s, merged-only) -> 340 tester-retry **FAIL B3-only** (A1/A2/A3/B1/B2/B4 PASS; B3 deploy never honest-offline, 3 silent-absent polls) -> 341 PM ruling accepted + this commit. Earlier: snake-d 332-335 `b93cdf4` CLOSED-BY-SNAKED-HUNT; gen:check 324-327 `a2cbf9a`; join `-race` 328-331 CLOSED-BY-JOINRACE; WS 292-296 `c9cea9d`; snake 300 `cca911a`; sync_status 304 `ea1a80c`; fold 308 `e4e5114`; error_kind 312 `e518b5b`; exit-code 316 `20ea425`; snapshot 322 `967ccff`.

**PM ruling (341, verbatim-sense):** B3 FAIL stands in record; PM ACCEPTS deviation and closes slice — B3 criterion (honest offline by +120s, ≤2 absent polls) conflicts with spec §3.4 (past grace serve nothing; never synthesise rows) AND measured reporter behavior (chain intermittently omits dead target; offline percolation walk-timing dependent, +102s in 338, absent in 340). Transient-absence blink PROVEN FIXED both arms (A1/B1 first-poll incl deepest d, B2 no overstay, recoveries clean). No retry 2 (budget used: 1); synthesised-offline needs spec amendment — carried OPEN candidate, not smuggled in.

**PM-CALLBACK (paths only):** automation `14d3f020-2a80-4a00-9c27-53dcce015d54` bound to PM chat `9f48985b-15ba-4c5a-8968-71198a85c591`; hook `~/.config/pm-cb-hook-14d3f020.txt` (explicit `--hook-file` required); fire via `scripts/pm-callback.py fire <conversation_id> finished --hook-file /home/user/.config/pm-cb-hook-14d3f020.txt` as LAST action; proven 324-340.

**Fleet / estate:** scribe-run dev check (this session, quoted): `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `9615cbdf3fd7b5ef743262e6bec01ef2`. Estate: NINE md5-verified `.rollback` artefacts (incl `680a00927722ef4f534ae4c5ec8b8674` intact, `c0be4253…`, `90fba69a…`, `66cd4803…`; every md5 == filename/prefix), gitignored — NEVER commit. `dev check` exits 1 on stale/unknown — PM gates must read EXIT.

**Push state:** origin==`1faae81` (external push during 332). Local ahead5 before, ahead6 after this commit — **PUSH PENDING OPERATOR WORD**. No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` + tarball unchanged.

**OPENs carried (updated):** merged-row REMOVED (closed-with-deviation); NEW (i) merger-synthesised honest offline past grace (spec-amendment planner-first, only if operator wants offline-vs-absent), (ii) ls-cap margin watch (Arm A first-poll ls age 86s vs 90s cap; baseline lag up to 42s), (iii) warmup watch from 335; others unchanged: preserved-old-mtime by design, D6 skew, roster wording, walk-semaphore, UI version-skew (NEXT 342), Save&Deploy accepted-as-is, dev-check frozen-annotation, mesh-gating candidate, `handler.go:228` comment, generator-comment + gen-wiring candidates.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Spec:** `docs/work-packages/WP-7-merged-row-damping-spec.md` (465 lines, §0-6, frozen as-is; §6 as amended by PM ruling 341 governs close).

**Evidence:** `/tmp/wp7-evidence/mergedrow-planner/`, `mergedrow-coder/`, `mergedrow-tester/`, `mergedrow-coder-retry1/`, `mergedrow-tester-retry1/`, `mergedrow-scribe/`.

**Next free session: 342** (planner UI version-skew display investigate-first).
