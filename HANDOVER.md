# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-19, session 282 (**C4 done — PASS-WITH-WAIVER**). Next free: **283**.

**Current state — C4 mesh stacks truth closed:** mesh summary manifest now dials each named peer for its own head instead of substituting the reporter's local head on every row; stacks lists were already truthful, manifest is now honestly per-peer. D1-D4 complete (259-262); C1 complete (264-267); C2 complete (268-274); C3 complete (275-278); C4 complete (279-282); C5-C6 remain.

**Mechanism (paths only):** `internal/meshread/meshread.go` (`CarrierFetcher.GetManifest` per-peer dial, `DocEntries` dropped from Carrier interface); tests `internal/meshread/carrierproxy_test.go` (`TestC4`); spec `docs/work-packages/WP-7-c4-mesh-stacks-truth-spec.md` §6; record: STATUS rows 279-282.

**Proof:** Planner 279: stacks lists already truthful live 10/10 (self 18, test-p1..p5+snake-a 10, snake-b/d 5, snake-c 4 at 14:23:50Z) but mesh summary manifest substituted reporter's local head on every row (CarrierFetcher.GetManifest meshread.go:503-539 local DocEntries stamped PeerID=base) — latent-wrong on converged fleet (10/886 everywhere), proven in code. Coder 280: red 4 TestC4 FAIL + URL PASS pre-fix (distinct-heads local sentinel 2/16665 want 3/300 etc, decision-9 gate); green 5/5 TestC4 incl distinct A 3/300 vs B 5/750 generated_at, dial-failure manifest_err no local fallback, URL unchanged; DocEntries dropped from Carrier interface grep-verified no production callers (fake retains dead sentinel method only, recorded); meshread pkg ok; Layer 1 6/0; full race sole pre-existing TestServeWSQuicRoundTrip DATA RACE (carried waiver). Tester 281 PASS-WITH-WAIVER: refresh-go peer md5 8d1146913c580a45661bf1293cb12f9b -> 6cc1b7fcdb779fa0bc5690e9e6cfc3c4 (iroh d47a05341e8ee0d3f9ad00b53e186ee9 unchanged), dev check 0 stale (per-peer lines); distinct-heads unit rerun PASS incl dial-failure arm; live settled mesh entries == direct /peer/doc/entries per peer, stacks names == direct per peer 9/10 incl self (snake-d reachable:false carrier i/o timeout honest row, no substitution — spec 5.1 correct behavior, direct serves 5 names quoted); two polls 14:34:23Z/14:35:31Z identical hash 0 transitions (C1 damping intact); sync_status rounds ok 0 consecutive failures; Layer 1 6/0; race 92 PASS sole TestServeWSQuicRoundTrip DATA RACE carrierproxy_test.go (C1 waiver precedent 266-267); evidence `/tmp/wp7-evidence/c4-coder/` + `/tmp/wp7-evidence/c4-tester/`. PM independent spot: go test -run TestC4 PASS 5/5; mesh self stacks == direct self stacks identical 14/14 names (fleet counts churned since planner via probe cleanups — agreement invariant holds).

**Waiver:** sole full-race failure is the pre-existing TestServeWSQuicRoundTrip DATA RACE (C1 waiver precedent 266-267, carrier untouched) — needs its own fix slice.

**Closed OPENs:** session-256 F1-close OPEN ("meshread.go local-head same-shape") CLOSED-BY-C4; C1 "StacksHandler damping" OPEN RESOLVED-BY-MEASUREMENT per C4 spec section 6 (no damping needed) — recorded in STATUS 282 row, frozen rows not rewritten.

**OPENs carried:** WS race fix slice; snake-d routed-hop intermittent timeout (honest row); transitive frontier local-head until snake fleet upgrade (frozen binaries self-report stale-head rows in their own views); C1 carried (merged-row damping, error_kind classification, sync_status honesty, session-256 roster wording, walk-semaphore degrade); C2 carried (snake identical-revive fleet upgrade, preserved-old-mtime fail-safe, publish D6 skew unmeasured); C3 carried (exit-code semantics future slice, UI version-skew); backlog C5-C6 (C5 first).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. No push/tag/release; `main` untouched.

**Next free session: 283** (C5 planner packet first; PM spawns under standing go and presents packet).
