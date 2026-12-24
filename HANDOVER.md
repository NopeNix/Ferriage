# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-23, session 480 close (**CONSOLE SESSIONS slice 3 CLOSED per spec sections 5-6**: 470 planner spec `WP-7-console-sessions-spec.md` 1290l frozen (anchored popover, pure join in pins.ts, Jump thread, open-only 3s polling, fence incl NEW ConsoleSessions.tsx, NO ADR); 471 coder 89/89 Layer1 7/0 PM eyeball desktop/phone PASS; 472 F1 landscape FAIL pre-existing (meta 131px starved scroll); 473 StackDetail compaction 131->30px + panelState lift 75/75 PM PASS; 474 End bug H-A proven instrumented, dialog guard, live End 42/42; 475 tester PASS arms 3/4/5/7/8/11/12+partial, FAIL Arm2/Arm9, arm13 fleet ENV; 476 remote pins die ~8s ENV-pattern + fresh landscape list CONFIRMED-DEFECT; 477 StacksTable CSS compaction scroll 115->273@869 85/85; 478 carrier PROVEN meshread serve() 10s ctx killed streams, detach watcher post-head red->green remote pins 130s; 479 re-probe PASS R2a/R2b/R9a-d/REND gates 99/99 Layer1 7/0 mesh 9/9; Routed Jump NOT ATTEMPTED env-quoted; **operator design sign-off desktop+mobile landscape 195px accepted**); prior HEAD `45d318f` + this records commit by scribe (ONE commit: 471-479 diff + spec + records); NO push/tag/release, `main` untouched, rollback intact**).

**Next session: 481 — none queued (push packet to operator).** Labels 470-480 in STATUS; history not renumbered. Feature slices1-3 COMPLETE — push decision is next operator packet.

**Done chain (telegraphic):** ... -> CONSOLE-PINS SLICE1 CLOSED (462) -> CONSOLE TABS SLICE2 CLOSED (469) -> **CONSOLE SESSIONS SLICE3 CLOSED** (470 planner -> 471 coder -> 472 finisher F1 pre-existing -> 473 landscape-detail fix -> 474 End fix -> 475 tester -> 476 finisher ENV+DEFECT -> 477 landscape-list fix -> 478 carrier fix -> 479 re-probe PASS -> 480 close). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-480 live, quoted verbatim):** `timeout 30 scripts/dev check` EXIT:0 — `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `dev healthz: OK` / `mesh: 9/9 reachable`, bindir peer=`fcbe53dd75b3ee163db0a7903695fe69` iroh=`d47a05341e8ee0d3f9ad00b53e186ee9`. Estate: **19** `.test-peers-bin/*.rollback` (count only).

**Push state:** PUSH PENDING OPERATOR WORD — ahead16 BEFORE this commit (HEAD `45d318f`); ahead17 AFTER this records commit (expected local-only — quote actual at emit). No tag/release, `main` untouched, branch `orchestrator-work`. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` preserved, never delete + tarball unchanged.

**Baselines (scribe-copied, sha256 measured):** `console-sessions-471-after-1920x1080-two-pins.png` `253dbc8e...ec68df`; `console-sessions-471-after-phone-412x869.png` `2dbaa6d6...fdda0`; `console-sessions-479-after-landscape-869x412-popover.png` `ef1ffeb1...416f94` (source reprobe s3-869-popover-livepin.png primary won); `console-sessions-471-after-fullscreen-popover.png` `177dbbe7...d7538` (full shas in STATUS 480).

**OPENs carried (updated):** slice-3 items REMOVED (closed); feature COMPLETE — push decision next operator packet; NEW/KEPT fleet mesh degradation hunt (476/475 2 peers OFFLINE closed-conn flapping; recovered 9/9 at 479 — watch, separate slice candidate); routed Jump re-probe when snake-chain remote surfaces services (479 OPEN3); `PeerList.tsx:1479` JSX-text em-dash (468); L5 real-device rotate++ (479 R9c CDP only); rest unchanged from 469 list (logviewer warts, PeerList CardTitle, compose_override watch, mesh stack-proxy one-liner, synthesised-offline 341, ls-cap 341, warmup 335, buildPerHostGraph 357, roster, walk-semaphore, dev-check frozen-annotation, mesh-gating, handler.go:228, generator candidates, detail-view truncation, perf 393, preserved-old-mtime, D6 skew, Save&Deploy as-is, browser-typing harness caveat, wsframe <=125B, search-toggle 31x36).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** 481 none queued — push packet to operator.

**Specs:** slices1-3 frozen (`WP-7-console-pins-bff-spec.md` 809l, `WP-7-console-tabs-spec.md` 940l, `WP-7-console-sessions-spec.md` 1290l); STATUS rows 454-480 govern (incl PM fence-widenings 473/477/478, carrier-only no wire change/no ADR).

**Evidence:** `/tmp/wp7-evidence/console-sessions-*/` incl `console-sessions-reprobe/`, `console-sessions-scribe/`.

**Next free session: 481** (none queued — push packet to operator; highest used label 480).
