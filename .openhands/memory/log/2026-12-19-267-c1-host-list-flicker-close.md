---
date: 2026-12-19
session: 267
slug: c1-host-list-flicker-close
topics: [WP-7, C1, meshread, damping, flicker]
---

# 267 — C1 done PASS-WITH-WAIVER (host-list flicker, 60s meshread damping)

- Planner 264: no-memory probe mechanism in meshread; dev peer all-offline that day (`FERRIAGE_IROH_ADDR` empty, not recreated via refresh), 0 transitions in 16 polls.
- Coder 265: red proof 2/5 damping tests FAIL on old code (`tests-red.log`); baseline refresh-go peer `20be8b99` at `6f53337`; BEFORE series 30 depth=0 + 10 full, span 438.3s, `TOTAL_TRANSITIONS=0`, depth0 probe_ms 51-124; Layer 1 6/0. Logged in-fence deviation: shared mutex pointer with `ensureLastGood()` source init (spec decision 7 wanted fresh-per-clone mutex, which cannot guard a shared map), deep-copied rows, eviction over grace — damping race-clean.
- Tester 266 VERDICT PASS-WITH-WAIVER: refresh-go peer `20be8b99` -> `77af9b49c3529416d13726583794f7c8`, iroh `d47a05341e8ee0d3f9ad00b53e186ee9` unchanged, dev check 0 stale 9/9. AFTER series (delivered probe script itself) span 437.2s, 30 depth=0 + 10 full, `TOTAL_TRANSITIONS=0`. Dead-host arm: test-p1 `13258f4b` last_seen 11:56:58Z, damped reachable 11:57:13/28/43Z with frozen last_seen, offline 11:57:58Z probe_ms=10002 carrier closed-connection error, dev check while down printed honest 5/6 with OFFLINE line, restart reachable on first poll. Never-succeeded arm: coder `devcheck-offline.txt` honest 0/6 lines + unit PASS (live arm is the pre-refresh capture, stated honestly). Layer 1 6 passed 0 failed. Damping `-race` PASS.
- Waiver (PM pre-logged, condition proven): full-package `-race` sole failure `TestServeWSQuicRoundTrip` DATA RACE in `carrierproxy_test.go` fakeStreamBody — reproduced at clean HEAD `6f53337` in a temp worktree, carrier files untouched by C1. Needs its own fix slice (OPEN).
- Citation point (spec §6): STATUS rows 264-267 — baseline series, after series, grace 60s, never-succeeded fence. Evidence: `/tmp/wp7-evidence/c1/` + `/tmp/wp7-evidence/c1-tester/`.
- OPENs carry (not C1 gates): WS race fix slice; StacksHandler damping; merged-row damping; error_kind classification; sync_status honesty; session-256 roster wording; walk-semaphore degrade. C2-C6 backlog remains, C2 first.
- Next: C2 planner packet, session 268 (PM presents packet, does not auto-spawn).
