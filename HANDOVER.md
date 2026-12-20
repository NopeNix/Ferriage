# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-20, session 308 refresh-snake fold close (**Refresh-snake fold DONE — PASS; sync_status honesty done (301-304); snake upgrade done (297-300); WS race fix done (292-296); next free 309**). Local commits only on `orchestrator-work`; push local-only ahead 5 after this commit, no tag/release, `main` untouched.

**Next session: 309 planner — error_kind classification (carried OPEN, next slice per STATUS 308).**

**Done list:** D1-D4 + C1-C6 COMPLETE (259-290); WS race 292-296 DONE; snake B/C/D upgrade 297-300 DONE; sync_status honesty 301-304 DONE; refresh-snake fold 305-308 DONE (spec `WP-7-refresh-snake-fold-spec.md` §0-5, 911 lines, frozen as-is; `refresh_snake_fold()` in `scripts/dev` ONLY between snake_reattach and check in refresh_go + Tier-2 refresh() call site + refresh-snake debug arm, B->C->D, save-before-recreate full-md5, skip-if-fresh, settle gates, stop-on-first-failure + fold_rc with check() always running).

**Proof (telegraphic):** Coder 306: run1 healed 7/3->10/0 (bindir `1c5278e4601067243ca394344b4800b6`; saved `c4f94eb24a772ddb1e562ade8f9b9d9b.rollback` md5-verified + 2 verified-skips; b/c/d StartedAt 12:37:20/29/38Z) + run2 all fresh-skipped 10/0; `bash -n` OK; PM diff-read faithful, OUT hashes identical. Tester 307 **PASS** §4.0-4.6 + PLANNER-FLAW adaptation (§4.1 literal sequence flawed — refresh_go rebuilds bindir BEFORE fold overwriting sim bindir; positioned b/c/d onto simulated `ae58ab95…` via spec-sanctioned refresh-snake debug arm, then §4.2/4.3/4.4 verbatim; spec unchanged): run1 exit0 86.32s settle 10/0 mesh9/9 x2; run2 exit0 74.90s fresh-skipped; §4.3 exit1 verbatim `FAIL save … no peer recreated, ferriage-snake-c/d NOT refreshed` + `FAILED at ferriage-snake-b`, check honest 7/3, StartedAts bit-identical; §4.4 restore exit0 102.37s 10/0 mesh9/9 cf0; Layer1 `== Summary: 6 passed, 0 failed ==`; caveats in-run mesh 6/6 mid-settle, Tier-2 refresh() not live-exercised (Tier-2 forbidden; debug arm exercised 4.1/4.3).

**Closed OPENs:** refresh-snake fold priority **CLOSED-BY-FOLD** (306/307 evidence incl §4.1 adaptation + §4.3 verbatim lines); sync_status honesty CLOSED-BY-SYNCSTATUS (301-304, earlier); WS-race/C1-C4 CLOSED-BY-WSRACE (292-296); C2/C4/C3-frozen CLOSED-BY-SNAKEUPGRADE (297-300).

**Fleet / estate:** dev check 10 fresh/0 stale/0 unknown, mesh 9/9, exit0, bindir `1c5278e4…`; estate FOUR artefacts each md5==filename in `.test-peers-bin/ferriage-peer-<md5>.rollback` (gitignored, NEVER commit): `680a0092…` first (prefix-name, 17535160B, intact), `c4f94eb2…`, `1c5278e4…`, `ae58ab95…`.

**OPENs carried (STATUS 308):** error_kind classification (NEXT slice 309 planner), exit-code semantics, snapshot wording parity, join_test full-package -race pre-existing, gen:check live skew, snake-d routed timeout (not hit 299/307), preserved-old-mtime by design, D6 skew, merged-row damping, roster wording, walk-semaphore, UI version-skew, Save&Deploy visual accepted-as-is, dev-check frozen-annotation cleanup candidate (snake §2 D4, cosmetic).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Push local-only ahead 5 after this commit, no tag/release, `main` untouched.

**Next free session: 309** (error_kind planner first).
