# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-23, session 469 close (**CONSOLE TABS slice 2 CLOSED per spec sections 5-6**: 463 planner spec `WP-7-console-tabs-spec.md` 940l frozen (tabs+per-tab pin, pins.ts v2 lazy migration, mounted-hidden, ConfirmDestructive pinned close, fence 5 files, NO ADR); 464 coder 5 files vitest 57/57 tsc Layer1 7/0 screenshot 1920+1280/FS/412 PM eyeball PASS; 465 retry1 compact header 145->89px portrait xterm 480, landscape OUT-OF-FENCE quantified; 466 retry2 PM fence-widened +ServicesTable 1-line CSS sheet `h-[min(309px,78dvh)]!` under max-height:500px landscape xterm 195 visible 869x412+844x390 portrait 480 desktop 224 preserved; 467 tester arms1-12+L1-L4/L6 PASS, L5 harness-limited, arm6 cosmetic \u2014 FAIL, arm13 fleet FAIL-ENVIRONMENT; 468 microfix literal em-dash ServiceTools.tsx only live-proven 30/30 Layer1 7/0 (`PeerList.tsx:1479` same-class OPEN); **operator sign-offs 2026-12-23: desktop `looks good`, mobile `signed off` (195px accepted as-is, +5px NOT taken)**); prior HEAD `b3f065b` + this records commit by scribe (ONE commit: 464-468 diff + spec + records); NO push/tag/release, `main` untouched**).

**Next session: 470 — slice 3 planner queued next by PM.** Labels 463-469 in STATUS; history not renumbered.

**Done chain (telegraphic):** ... -> CONSOLE-PINS SLICE 1 CLOSED (462; `b3f065b`) -> **CONSOLE TABS SLICE 2 CLOSED** (463 planner -> 464 coder -> 465 retry1 compact -> 466 retry2 landscape sheet -> 467 tester PASS/deviations -> 468 microfix -> 469 close, operator desktop+mobile sign-offs). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-469 live, quoted verbatim):** `timeout 30 scripts/dev check` EXIT:1 — `peers: 10 checked, 8 fresh, 0 stale, 2 unknown` / `dev healthz: OK` / `mesh: 0/0 reachable`, bindir peer=`66c1f76cee1336517146fe9c5741d727` iroh=`d47a05341e8ee0d3f9ad00b53e186ee9` (earlier same-session run `mesh: 6/8 reachable`, `13258f4b`/`3d95d98a OFFLINE ... use of closed network connection`). Estate: **18** `.test-peers-bin/*.rollback` (count only).

**Push state:** PUSH PENDING OPERATOR WORD — ahead15 BEFORE this commit (HEAD `b3f065b`); ahead16 AFTER this records commit (expected local-only — quote actual at emit). No tag/release, `main` untouched, branch `orchestrator-work`. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` preserved, never delete + tarball unchanged.

**Baselines (scribe-copied from `/home/user/console-tabs-pics/`, sha256 measured):** `console-tabs-464-after-1920x1080-1tab.png` `71747270...f1`; `console-tabs-464-after-1920x1080-3tabs.png` `e9ce3eee...7b`; `console-tabs-464-after-fullscreen-3tabs.png` `f99939fd...34f`; `console-tabs-464-after-phone-412x869-3tabs.png` `f48da34c...30`; `console-tabs-466-after-landscape-869x412-3tabs.png` `70e1d921...cfd` (full shas in STATUS 469; before-PNGs evidence-only).

**OPENs carried (updated):** slice-2 items REMOVED (closed); NEW fleet mesh degradation hunt (2 peers OFFLINE closed-conn iroh reads, dev check EXIT1 while present — separate slice candidate, PM load ~7/RSS<=280MiB 19:51Z nothing wedged); `PeerList.tsx:1479` JSX-text \u2014 microfix candidate; L5 real-device rotation spot-check; search-toggle 31x36 pre-existing sizing (467 L3); rest unchanged from 462 list (logviewer warts, PeerList CardTitle, compose_override watch, mesh stack-proxy one-liner, synthesised-offline 341, ls-cap 341, warmup 335, buildPerHostGraph 357, roster, walk-semaphore, dev-check frozen-annotation, mesh-gating, `handler.go:228`, generator candidates, detail-view truncation, perf 393, preserved-old-mtime, D6 skew, Save&Deploy as-is, browser-typing harness caveat 461, wsframe <=125B unmask note).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** 470 slice 3 planner queued next by PM.

**Specs:** `WP-7-console-tabs-spec.md` (940l, frozen as-is); STATUS rows 463-469 govern (incl. retry fence-widening 465->466 PM decision).

**Evidence:** `/tmp/wp7-evidence/console-tabs-planner/`, `console-tabs-coder/`, `console-tabs-coder-retry1/`, `console-tabs-coder-retry2/`, `console-tabs-tester/`, `console-tabs-microfix/`, `console-tabs-scribe/`.

**Next free session: 470** (slice 3 planner queued next by PM; highest used label 469).
