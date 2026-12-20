# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-20, session 296 WS race fix close (**WS race fix DONE — PASS; C1/C4 waiver debt CLOSED-BY-WSRACE; next free 297, no queued slice**). Local commits only on `orchestrator-work`; no tag/release, `main` untouched.

**Next session: backlog item 2 — snake B/C/D fleet upgrade OPERATOR decision packet (pending, not started); queue D1-D4+C1-C6 remains COMPLETE, no auto-queued slice.**

**Current state — WS race fix closed:** test-only fake sink made concurrency-safe, assertions unchanged. D1-D4 complete (259-262); C1 (264-267); C2 (268-274); C3 (275-278); C4 (279-282); C5 (283-286); C6 (287-290) — D1-D4 + C1-C6 COMPLETE (259-290 with gaps as recorded); WS race slice 292-296 closes the C1/C4 waiver.

**Mechanism (paths only):** `internal/meshread/carrierproxy_test.go` `wsWriteSink` (mutex-guarded copy-out sink; handler copy goroutine writes, test goroutine polls `Len` + `bytes.Equal`); spec `docs/work-packages/WP-7-ws-race-fix-spec.md` §0-5; record: STATUS rows 292-296.

**Proof:** Planner 292 FAIL/incomplete (root verified, spec truncated mid-§2) → 293 retry spec COMPLETE (389 lines §0-5, fence single-file, acceptance §4 a-f). Coder 294: `carrierproxy_test.go` only +33/-5, OUT hashes unchanged. Tester 295 PASS (a)-(f): race count5 exit0 5/5 PASS 0 warnings; fullpkg `-race` ok 0 warnings; norace ok; Layer1 `== Summary: 6 passed, 0 failed ==` run1 counted; fence hashes identical; §4f poll (:405) + `bytes.Equal` (:408) unchanged. PM spot rerun §4a agreed (exit0, 0 warnings, 5 PASS). Evidence `/tmp/wp7-evidence/wsrace-planner/`, `wsrace-coder/`, `wsrace-tester/`.

**Closed OPENs:** C1/C4 WS-race waiver debt (`TestServeWSQuicRoundTrip` DATA RACE) CLOSED-BY-WSRACE — full-package `-race` `internal/meshread` is now a clean gate, no waiver; recorded in STATUS 296 row, frozen 266/281 waiver rows not rewritten.

**OPENs carried (WS race REMOVED):** snake B/C/D fleet upgrade (backlog item 2, OPERATOR decision packet pending — not started; identical-revive + transitive frontier ride along); then sync_status honesty; error_kind classification; exit-code semantics; snapshot export wording parity; snake-d routed-hop intermittent timeout; preserved-old-mtime fail-safe (by design); publish D6 skew unmeasured; merged-row damping; session-256 roster wording; walk-semaphore degrade; UI version-skew display; Save & Deploy dark-when-disabled minor visual (operator accepted as-is in C5).

**Fleet note (unchanged):** no fleet action this slice; snake-b/c/d still frozen stale `680a0092…`, bindir `3185a8d9…`.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Push state: local commits only (`orchestrator-work` ahead of origin by local session commits); no tag/release; `main` untouched.

**Next free session: 297** (no queued slice).
