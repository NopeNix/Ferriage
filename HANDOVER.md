# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-20, session 335 snake-d routed budget close (**records only — no product code, no fleet change beyond read-only dev check; snake-d routed timeout CLOSED-BY-SNAKED-HUNT per spec §6; PUSH PENDING OPERATOR WORD**). Local commits only on `orchestrator-work`; ahead 2 after this commit (1 before: `b93cdf4`) — **do not push** without operator word; no tag/release, `main` untouched.

**Next session: 336 — planner merged-row damping investigate-first** (PM spawns on scribe callback wake). C1-carried: planner measures whether merged rows flip without last-good damping, live evidence before any code.

**Done chain (telegraphic):** snake-d hunt 332 planner spec `WP-7-snaked-hunt-spec.md` (514 lines §0-6, NO ADR; 0/66 routed polls failed pre-fix, latent 10s<15s arithmetic proven) -> 333 coder `b93cdf487847eacc93b0d0cb2153fcaf609480f3` (3 meshread files +162/-3, routedCallBudget=fetchTimeoutFloor at 4 routed arms + stacks walkLog; Layer1 first 5/1 QF1001 fixed -> 6/0) -> 334 tester PASS §5.3 (0 snake-d failures ≥66 routed polls, bindir `c0be4253…`->`90fba69a…`, log nuance recorded, PM PASS ruling) -> 335 scribe this commit. Earlier: gen:check 324-327 `a2cbf9a`; join_test `-race` 328-331 CLOSED-BY-JOINRACE; WS race 292-296 `c9cea9d`; snake upgrade 300 `cca911a`; sync_status 304 `ea1a80c`; fold 308 `e4e5114`; error_kind 312 `e518b5b`; exit-code 316 `20ea425`; snapshot 322 `967ccff`. Every slice tester-PASS + PM verification.

**PM-CALLBACK (paths only):** automation `14d3f020-2a80-4a00-9c27-53dcce015d54` bound to PM chat `9f48985b-15ba-4c5a-8968-71198a85c591`; hook `~/.config/pm-cb-hook-14d3f020.txt` (explicit `--hook-file` required); fire via `scripts/pm-callback.py fire <conversation_id> finished --hook-file /home/user/.config/pm-cb-hook-14d3f020.txt` as LAST action; proven 324-334.

**Fleet / estate:** scribe-run dev check (this session, quoted): `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `90fba69aa8a500418c1535d5318fe8cf`. Estate: SEVEN md5-verified `.rollback` artefacts (6 pre-existing unchanged incl `680a00927722ef4f534ae4c5ec8b8674` + `c0be4253…` saved by 334 refresh-go), gitignored — NEVER commit. `dev check` exits 1 on stale/unknown — PM gates must read EXIT.

**Push state:** origin==`1faae81` — EXTERNAL PUSH during 332 hunt caught origin up to HEAD (planner ahead13-at-start -> synced, no git writes beyond untracked spec; PM ls-remote 17:49Z + scribe ls-remote agreed). Local after: `b93cdf4` + this scribe (ahead1 before, ahead2 after) — **PUSH PENDING OPERATOR WORD**. No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` + tarball unchanged.

**OPENs carried (updated):** snake-d REMOVED (CLOSED-BY-SNAKED-HUNT 335, §6 both halves met); log-nuance warmup watch (post-rebuild expand/stacks timeouts for non-snake-d peers at 334 warmup, stabilized same window; snake-d-targeted stacks=0, walkLog budget=45s/elapsed/err_kind on every stacks-arm failure line); merged-row damping (NEXT 336 planner investigate-first), preserved-old-mtime by design, D6 skew, roster wording, walk-semaphore, UI version-skew, Save&Deploy accepted-as-is, dev-check frozen-annotation, mesh-gating candidate, `handler.go:228` comment, generator-comment + gen-wiring candidates.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Spec:** `docs/work-packages/WP-7-snaked-hunt-spec.md` (514 lines, §0-6, frozen as-is; §6 close definition governs).

**Evidence:** `/tmp/wp7-evidence/snaked-planner/`, `snaked-coder/`, `snaked-tester/`, `snaked-scribe/`.

**Next free session: 336** (planner merged-row damping investigate-first).
