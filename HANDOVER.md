# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-23, session 462 close (**CONSOLE-PINS slice 1 CLOSED per spec sections 5-6 AS AMENDED BY PM RULING: 454 planner spec `WP-7-console-pins-bff-spec.md` 809l frozen (BFF GET /api/console-pins + POST kill, fence web/bff pins/index/test, NO ADR, resurrection race); 455 coder pins/index/pins.test 13/13 Layer1 7/0; 456 tester Arm2 PASS peer-down 200/auth 401+CSRF, Arm1 step4 literal FAIL; 458 finisher P2 SIGKILL CLOSE_WAIT >=18s + P3 graceful CLOSING 35s; 459 coder-retry1 PM-widened +wsframe (G close-frame drop, H FIN end-not-close CLOSE_WAIT) 21/21 Layer1 7/0; 460 re-probe R2/R3/R4/R5 PASS, R1 re-attributed keep-alive; 461 finisher2 B1 unpin ~1s + B2 drawer-close attached:true + B3 GATE overview-unmount flips; **PM RULING: spec 5.2 step4 "close drawer => attached:false" conflicts session-120/123 keep-alive (slot display:none, socket OPEN) — re-scoped to true detach contract proven 460/461**); prior HEAD `0e9b063` + this records commit by scribe (ONE commit: 455+459 diff + spec + records); NO push/tag/release, `main` untouched**).

**Next session: 463 — slice 2 planner queued next by PM.** Labels 454-462 in STATUS; history not renumbered.

**Done chain (telegraphic):** ... -> RESPONSIVE CLOSED (453; `0e9b063`; operator `looks good`) -> **CONSOLE-PINS SLICE 1 CLOSED** (454 planner -> 455 coder 13/13 -> 456 tester Arm2 PASS/step4 literal FAIL -> 458 finisher CLOSE_WAIT/CLOSING -> 459 retry1 wsframe G/H 21/21 -> 460 re-probe R2-R5 PASS + R1 keep-alive root cause -> 461 finisher2 B1/B2/B3 GATE PASS -> 462 close, PM deviation ruling on step 4). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-462 live, quoted):** `timeout 30 scripts/dev check` EXIT:0 — bindir `66c1f76cee1336517146fe9c5741d727` iroh `d47a05341e8ee0d3f9ad00b53e186ee9`, `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / `dev healthz: OK`. Estate: **18** `.test-peers-bin/*.rollback` (count only).

**Push state:** PUSH PENDING OPERATOR WORD — ahead14 BEFORE this commit (HEAD `0e9b063` vs `origin/orchestrator-work`); ahead15 AFTER this records commit (expected local-only — quote actual at emit). No tag/release, `main` untouched, branch `orchestrator-work`. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` preserved, never delete + tarball unchanged.

**Baselines:** none written this slice (BFF/server slice, no UI pixels).

**OPENs carried (updated):** slice 1 REMOVED (closed); NEW slice-2 notes: tabs must preserve keep-alive attached semantics; `pins.ts` schema migration from single-pin record; carried rest unchanged from 453 list (logviewer warts: End-key auto-reattach/Jump works, scrollbar-drag harness-unproven, new-below count step; PeerList CardTitle rename candidate; old-target `compose_override` watch 415; mesh stack-proxy one-liner; synthesised-offline 341; ls-cap 341; warmup 335; buildPerHostGraph 357; roster; walk-semaphore; dev-check frozen-annotation; mesh-gating; `handler.go:228` comment; generator candidates; detail-view truncation; perf watch 393; preserved-old-mtime by design; D6 skew by design/unmeasured; Save&Deploy as-is) + browser-typing caveat from 461 (xterm typing via finisher2 harness did not reach shell; 460 R1 echo WAS visible — harness variance, not product) + wsframe close-payload unmask offset assumption (legal <=125B only; illegal extended-length echo may differ — harmless, noted).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** 463 slice 2 planner queued next by PM.

**Specs:** `WP-7-console-pins-bff-spec.md` (809l, frozen as-is); STATUS rows 454-462 govern (incl. PM ruling amending 5.2 step 4).

**Evidence:** `/tmp/wp7-evidence/consolepins-planner/`, `consolepins-coder/`, `consolepins-tester/`, `consolepins-finisher/`, `consolepins-coder-retry1/`, `consolepins-reprobe/`, `consolepins-finisher2/`, `consolepins-scribe/`.

**Next free session: 463** (slice 2 planner queued next by PM; highest used label 462).
