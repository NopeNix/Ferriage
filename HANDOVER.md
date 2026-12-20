# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-20, session 304 sync_status honesty close (**sync_status honesty DONE — PASS; WS race fix done (296); snake upgrade done (297-300); next free 305**). Local commits only on `orchestrator-work`; no tag/release, `main` untouched.

**Next session: refresh-snake fold — sb/sc/sd recreate into refresh-go (snake-spec D1 follow-up), PM reprioritized ahead of error_kind (logged PM call, reversible).**

**Current state:** D1-D4 + C1-C6 COMPLETE (259-290); WS race 292-296 DONE; snake upgrade 297-300 DONE; sync_status honesty 301-304 DONE (spec `WP-7-sync-status-honesty-spec.md` §0-5, 765 lines; computation-only, no wire change, no ADR — ADR 0018 semantics). PM-verified verdicts: H1 partial-rounds-counted-ok, H2 un-attempted=success, H3 local-head fallback masquerade all CONFIRMED code-proven; H4/H6/H7/H8 not found; H5 explained by H3.

**Proof (telegraphic):** Coder 302: F1 RecordRound outcomes-map ok-ness, F2a abort-fill "not attempted (round aborted)", F3 Manifest.fallbackErr provenance — 7 files +349/-28, OUT hashes identical to spec pins, sync PASS (PM 3.979s), full-package -race 2 join_test FAILs+3 DATA RACE identical on stashed HEAD baseline (pre-existing OPEN). Tester 303 **PASS** §4.0-4.6: healthy ok==total cf0; new F1/F2a/F3 unit arms PASS, docentries golden keys identical; LIVE p3 stop 11:48:57Z → rounds 25 ok24 cf1, 26 ok24 cf2, frozen last_success, other5 cf0, F3 fallback fired (F2a unit-proven, no abort strings — §4.3 allows either); restore 11:50:22Z → cf0, ok resumes (28/25); Layer1 run1 `== Summary: 6 passed, 0 failed ==`; §4.4 UI skipped by design (no web change).

**Closed OPENs:** sync_status honesty **CLOSED-BY-SYNCSTATUS** (303 evidence incl F2a-unit/F3-live split). Prior: WS-race/C1-C4 CLOSED-BY-WSRACE (296); C2/C4/C3-frozen CLOSED-BY-SNAKEUPGRADE (297-300).

**DEVIATION (PM ruling):** final dev check is 7 fresh/3 stale, mesh 9/9, exit0 — coder's §3.3 refresh-go moved bindir c4f94eb2…→3d317e96… and snake-b/c/d (read-only per §3.3) stayed on the 298 binary, invalidating spec §4.3-step5's "back to 10 fresh" assumption (planner assumption error, not a coder/tester regression; all honesty criteria met). Fleet left healthy (mesh 9/9, p3 restored).

**OPENs carried:** (a) NEW priority refresh-snake fold (7 fresh/3 stale vs bindir 3d317e96…, b/c/d on c4f94eb2…, mesh 9/9); (b) join_test full-package -race pre-existing (2 FAIL/3 warnings identical baseline); (c) gen:check live skew (types.ts committed drift vs live API; tester restored after probe, pin hash intact); (d) error_kind (next after refresh-snake); (e) exit-code semantics; (f) snapshot parity; (g) snake-d routed timeout (not hit in 299); (h) preserved-old-mtime by design; (i) D6 skew; (j) merged-row damping, roster wording, walk-semaphore, UI version-skew, Save&Deploy visual accepted-as-is.

**Fleet note:** dev check 7 fresh/3 stale, mesh 9/9; bindir 3d317e96…, snake-b/c/d on c4f94eb2… pending refresh-snake fold; rollback artefact 680a0092… untouched; peer binary now carries 302 code on 7 peers.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Push local-only ahead, no tag/release, `main` untouched.

**Next free session: 305** (refresh-snake fold planner first).
