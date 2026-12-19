# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-19, session 278 (**C3 done — PASS**). Next free: **279**.

**Current state — C3 dev-check snake coverage closed:** `scripts/dev check` now covers all 10 peers by name via running `/proc` exe hashes (peer+iroh independently), frozen snake reported stale never refreshed, exit 0 preserved. D1-D4 complete (259-262); C1 complete (264-267); C2 complete (268-274); C3 complete (275-278); C4-C6 remain.

**Mechanism (paths only):** `scripts/dev` (`check()` + `proc_exe_hash` only); spec `docs/work-packages/WP-7-c3-devcheck-snake-coverage-spec.md` §6; record: STATUS rows 275-278.

**Proof:** Planner 275: bindir peer=254fb794e41879665c28bee04aa5ea9a iroh=d47a05341e8ee0d3f9ad00b53e186ee9; snake-b/c/d running peer 680a00927722ef4f534ae4c5ec8b8674 STALE (exe deleted, started 2026-12-18T11:40Z) while mount-path hash lies at 254fb794; old dev check verbatim false-green (test peers 5 running 0 stale, mesh 9/9, exit 0, snake never enumerated, peer binary never hashed). Coder 276: `scripts/dev check()+proc_exe_hash` only (+47/-16); after-output 10 named lines, 7 fresh 254fb794/d47a0534, snake-b/c/d STALE 680a0092 != bindir with frozen annotation, summary peers 10 checked 7 fresh 3 stale 0 unknown, mesh block identical, exit 0; `bash -n` OK; Layer 1 6/0. Tester 277 PASS: Arm A ground-truth table matches check lines exactly (bindir 254fb794); Arm B refresh-go bindir 254fb794 -> 8d1146913c580a45661bf1293cb12f9b (iroh unchanged), 7 fresh vs new bindir, snake-b/c/d still STALE 680a != 8d11 frozen annotation, refresh-go NOTE completes exit 0, dev check 0 stale claim gone (now per-peer); Arm C stop ferriage-test-p1 14:17:02Z -> p1 unknown by name summary 6 fresh/3 stale/1 unknown mesh 6/6 exit 0, start 14:17:33Z -> p1 fresh/fresh restore 14:18:33Z summary back to 7/3/0 mesh 9/9; snake never stopped/restarted/refreshed (StartedAt 2026-12-18T11:40Z unchanged); Layer 1 6/0; evidence `/tmp/wp7-evidence/c3/` + `/tmp/wp7-evidence/c3-coder/`. PM independent rerun agreed (bindir 8d114691..., same 7 fresh / 3 stale frozen lines, exit 0).

**Closed OPENs:** session-256 F1-close OPEN (dev check snake B/C/D staleness hole) + session-260 D2 OPEN minor (sidecar-only hash blind spot) CLOSED-BY-C3 — recorded in STATUS 278 row, frozen rows not rewritten.

**OPENs carried:** exit-code semantics future slice; UI version-skew/C6; snake-b/c/d fleet upgrade operator decision (still 680a frozen); WS race fix slice (C1); snake identical-revive fleet upgrade + preserved-old-mtime fail-safe + publish D6 skew (C2); StacksHandler damping, merged-row damping, error_kind classification, sync_status honesty, session-256 roster wording, walk-semaphore degrade (C1/C2 carried). Also C4-C6 backlog (C4 first).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. No push/tag/release; `main` untouched.

**Next free session: 279** (C4 planner packet first).
