# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-20, session 327 gen:check close (**records only — no product code, no fleet change beyond read-only dev check; gen:check skew CLOSED-BY-GENCHECK; estate five-vs-six CLOSED-BY-RECOUNT; PUSH PENDING OPERATOR DECISION**). Local commits only on `orchestrator-work`; ahead 11 after this commit (10 before) — **do not push** without operator word; no tag/release, `main` untouched.

**Next session: 328 — planner join_test `-race`** (pre-existing full-package `-race` failures; PM spawns on scribe callback wake). Push decision still pending operator explicit word (received none as of 17:2xZ).

**Done chain (telegraphic):** 291 records `a6dbc90`; WS race 292-296 `c9cea9d`; snake B/C/D 297-300 `cca911a`; sync_status 301-304 `ea1a80c`; refresh-snake fold 305-308 `e4e5114`; error_kind 309-312 `e518b5b`; exit-code 313-316 `20ea425`; snapshot parity 317-322 `967ccff` (+sign-off); wrap-up 323 `114b82f`; gen:check 324 planner spec (373 lines, NO ADR) -> 325 coder `8731804` (1 file `web/src/api/types.ts` +37/-3 md5 `9f4f00a5c3241b694fbfc5af09bb3944`) -> 326 tester PASS §5 (gen:check exit0 fresh :18926, regen-twice identical, tsc exit0, Layer1 6/0) -> 327 scribe this commit. Every slice tester-PASS + PM verification.

**PM-CALLBACK (paths only):** automation `14d3f020-2a80-4a00-9c27-53dcce015d54` bound to PM chat `9f48985b-15ba-4c5a-8968-71198a85c591` (this chat); hook `~/.config/pm-cb-hook-14d3f020.txt` (explicit `--hook-file` required); fire via `scripts/pm-callback.py fire <conversation_id> finished --hook-file /home/user/.config/pm-cb-hook-14d3f020.txt` as LAST action; pattern: worker prompt carries fire instruction + PM injects real conversation_id after spawn. Proven 324/325/326.

**Fleet / estate:** scribe-run dev check (this session, quoted): `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `c0be4253922f05fe9b26bb2559a29532`. Estate: SIX md5-verified `.rollback` artefacts in gitignored `.test-peers-bin/` (`680a0092…`, `c4f94eb2…`, `1c5278e4…`, `ae58ab95…`, `2be1b666…`, `32dae3e7…`, every md5 == filename/prefix; PM recount 2026-12-20T17:14Z; scribe 323 six was correct) — NEVER commit. `dev check` exits 1 on stale/unknown — PM gates must read EXIT.

**Push state:** ahead 10 before this scribe commit, ahead 11 after — **PUSH PENDING OPERATOR DECISION** (no push word received in this chat as of 17:2xZ 2026-12-20). No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` + tarball unchanged.

**OPENs carried (updated):** join_test `-race` pre-existing (NEXT 328), snake-d routed timeout, preserved-old-mtime by design, D6 skew, merged-row damping, roster wording, walk-semaphore, UI version-skew, Save&Deploy accepted-as-is, dev-check frozen-annotation cleanup, mesh-gating candidate, `handler.go:228` comment, generator-comment candidate + gen:check-wiring-into-fast candidate (spec §6, not started). gen:check skew + estate five-vs-six CLOSED above.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Spec:** `docs/work-packages/WP-7-gen-check-skew-spec.md` (373 lines, §0-6, frozen as-is).

**Evidence:** `/tmp/wp7-evidence/gen-check-planner/`, `gen-check-coder/`, `gen-check-tester/`, `gen-check-scribe/`.

**Next free session: 328** (planner join_test `-race`).
