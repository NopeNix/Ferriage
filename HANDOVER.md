# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-20, session 291 wrap-up (**push done — `origin/orchestrator-work` == `236754c`, ahead 0 before this records commit; queue COMPLETE, backlog deferred to next session**). Next free: **292** (no queued slice).

**Next session starts WS race planner per PM recommended backlog order in STATUS 291 row (not started now); queue remains complete, no auto-queued slice.**

**Current state — C6 test UIs current closed:** `scripts/dev refresh_ui` now reaches all three UIs (--no-deps on every arm, env-or-cat-file bootstrap guard on main arm), frozen snake reported not touched. D1-D4 complete (259-262); C1 (264-267); C2 (268-274); C3 (275-278); C4 (279-282); C5 (283-286); C6 (287-290) — D1-D4 + C1-C6 COMPLETE (259-290 with gaps as recorded).

**Mechanism (paths only):** `scripts/dev` `refresh_ui` arms (ui2 plain-name ^scripts-ui2-1$, snake-ui gate ^snake-snake-ui-1$ generated dist+bff overlay `-p snake up -d --no-deps --force-recreate snake-ui`, main/ui2 --no-deps, main guard FERRIAGE_IROH_ADDR env-or-/tmp/bootstrap-map.txt non-failing); spec `docs/work-packages/WP-7-c6-test-ui-current-spec.md` §6; record: STATUS rows 287-290.

**Proof:** Planner 287: all 3 UIs already served today's host bundle byte-equal via dist bind-mounts (index-BoIw5wQF.js sha256 814ab8898d4b040f52736e62735104a5d8fb3fc2991e59ad739e4c36141cb0d0, index.html 74131c5bae6da697454135b9d5af2d60e802ccc448c949e629b5d02749f3f2b4); defects dead ui2 grep at scripts/dev:275, no snake-ui arm, main arm omits bootstrap env + --no-deps. Coder 288: scripts/dev ONLY +46/-5, dead string gone, snake-ui arm + --no-deps x3 + env-or-cat-file guard (comment-stated); refresh-ui once + refresh-go LAST mesh 9/9; Layer 1 run1 sole fail known-flaky TestPublishWithTracker_RejoinsPeriodically (5 passed, 1 failed per layer1.log), rerun 6 passed, 0 failed (layer1-rerun.log). Tester 289 PASS: refresh-ui x2 served JS 814ab889...d0 identical x3 == host dist after EACH, healthz 200 x3; order refresh-go then refresh-ui -> dev check 7 fresh/3 stale/0 unknown mesh 9/9, peer FERRIAGE_IROH_ADDR present len 580; freeze snake-b/c/d Ids 0385e187.../aa904891.../6a4c1e81... StartedAt 2026-12-18T11:40:49.538190744Z / 11:40:57.89809785Z / 11:41:05.804571632Z byte-equal throughout; p2 unchanged across refresh-ui (--no-deps proof); snake-a delta Id 7071cfe4... StartedAt 2026-12-20T06:52:07.586644928Z inside refresh-go window, present pre-refresh-ui snapshot, unchanged through refresh-ui = pre-existing snake_reattach in refresh-go, NOT refresh-ui touch; Layer 1 6/0 no rerun. PM spots: fence +46/-5, bash -n clean, env len 581 incl newline, bindir 3185a8d9944bd46afb41ae4b756582f7 peers 7 fresh/3 stale mesh 9/9 exit 0, assets identical :8435/:8436/:8444 healthz ok x3. Evidence `/tmp/wp7-evidence/c6/` + `c6-coder/` + `c6-tester/`. **Lesson kept: run refresh-go LAST (headers now state it).**

**Closed OPENs:** session-257 OPEN (test UIs :8436/:8444 old image) CLOSED-BY-C6 — recorded in STATUS 290 row, frozen 257 row not rewritten.

**OPENs carried:** WS race fix slice; snake-b/c/d fleet upgrade (operator decision; still 680a frozen, identical-revive + transitive frontier ride along); snake-d routed-hop intermittent timeout; exit-code semantics future slice; snapshot export wording parity; preserved-old-mtime fail-safe (by design); publish D6 skew unmeasured; merged-row damping; error_kind classification; sync_status honesty; session-256 roster wording; walk-semaphore degrade; UI version-skew display; Save & Deploy dark-when-disabled minor visual (operator accepted as-is in C5).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Push done 2026-12-20 (`fcfc1a1..236754c`, ahead 0 at push); no tag/release; `main` untouched.

**Next free session: 292** (no queued slice).
