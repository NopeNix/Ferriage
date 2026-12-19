# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-19, session 267 (**C1 done — PASS-WITH-WAIVER**). Next free: **268**.

**Current state — C1 host-list flicker closed:** 60s last-good damping in meshread; a previously-seen peer failing a probe stays `reachable` with its frozen `last_seen` for the grace window, then goes offline; never-succeeded peers are never damped. D1-D4 complete (259-262); C1 complete (264-267); C2-C6 remain.

**Mechanism (paths only):** `internal/meshread/meshread.go` + `internal/meshread/meshread_test.go` (damping store/substitution/tests), `scripts/dev` (check/recreate lines), `scripts/mesh-flap-probe.py` (delivered probe script); spec `docs/work-packages/WP-7-c1-host-list-flicker-spec.md` §6; record: STATUS rows 264-267.

**Proof:** Planner 264: no-memory probe mechanism in meshread; dev peer all-offline that day (`FERRIAGE_IROH_ADDR` empty, not recreated via refresh), 0 transitions in 16 polls. Coder 265: red proof 2/5 damping tests FAIL on old code (`tests-red.log`); baseline refresh-go peer `20be8b99` at `6f53337`; BEFORE 30 depth=0 + 10 full, span 438.3s, `TOTAL_TRANSITIONS=0`, depth0 probe_ms 51-124; Layer 1 6/0. Tester 266 PASS-WITH-WAIVER: refresh-go peer `20be8b99` -> `77af9b49c3529416d13726583794f7c8`, iroh `d47a05341e8ee0d3f9ad00b53e186ee9` unchanged, dev check 0 stale 9/9; AFTER (probe script itself) span 437.2s, 30 depth=0 + 10 full, `TOTAL_TRANSITIONS=0`; dead-host arm: test-p1 `13258f4b` last_seen 11:56:58Z, damped reachable 11:57:13/28/43Z frozen last_seen, offline 11:57:58Z probe_ms=10002 carrier closed-connection error, dev check while down honest 5/6 + OFFLINE line, restart reachable first poll; never-succeeded arm: coder `devcheck-offline.txt` honest 0/6 lines + unit PASS (live arm is pre-refresh capture); Layer 1 6 passed 0 failed; damping `-race` PASS. Evidence: `/tmp/wp7-evidence/c1/` + `/tmp/wp7-evidence/c1-tester/`.

**Deviation + waiver:** Deviation (265, in-fence, logged): shared mutex pointer with `ensureLastGood()` source init (spec decision 7 wanted fresh-per-clone mutex, which cannot guard a shared map), deep-copied rows, eviction over grace — damping race-clean. Waiver (266, PM pre-logged, condition proven): full-package `-race` sole failure `TestServeWSQuicRoundTrip` DATA RACE in `carrierproxy_test.go` fakeStreamBody, reproduced at clean HEAD `6f53337` in temp worktree, carrier files untouched by C1.

**OPENs carried:** WS race fix slice (own slice); StacksHandler damping; merged-row damping; error_kind classification; sync_status honesty; session-256 roster wording; walk-semaphore degrade. Also C2-C6 backlog (C2 first).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. No push/tag/release; `main` untouched.

**Next free session: 268** (C2 planner packet first).
