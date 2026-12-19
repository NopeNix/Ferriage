# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-19, session 274 (**C2 done — PASS retry-1**). Next free: **275**.

**Current state — C2 identical restore closed:** deleting then restoring an identical file is no longer mysteriously refused, the origin tombstone clears on the newer identical revive, and a second delete sticks. D1-D4 complete (259-262); C1 complete (264-267); C2 complete (268-274, bounded retry 1 of 2 used); C3-C6 remain.

**Mechanism (paths only):** `internal/sync/pull.go` (newer-identical gates ahead of same-bytes refusal, origin-clear, lineage writers, delete-propagation equivalence arm) + `internal/sync/delete_stick_test.go`; `internal/deploy/handler.go` (`deleteState` lineage stamp) + `internal/deploy/remove_test.go`; specs `docs/work-packages/WP-7-c2-identical-restore-spec.md` §6 + `docs/work-packages/WP-7-c2-retry1-origin-ledger-spec.md` §6; record: STATUS rows 268-274.

**Proof:** Planner 268: identical restore refused live (origin ledger stayed deleted=true across 3+ ticks; different-bytes control spread); root cause pull.go same-bytes continue before `newer()`. Coder 269: truth table a-g red b+f fail pre-fix then green; Layer 1 6/0. Tester 270 FAIL live: receivers revived identical (deleted=false 12:46:31Z) but origin ledger stayed deleted=true @12:42:10.982720869Z for 9+ min/18 ticks present 8/11 plateau; second delete resurrected in a loop 5+ min (origin/p1 deleted=false @13:03:01; D3 settle timeout present 11/11 honored-hits=0); final cleanup eventually 0/11 honored line 13:26:01Z; unit gates all passed. Planner amendment 271: Apply refresh present+deleted dead zone pull.go:305-309, stale lineage vs doc Set stamp, publish D6 interaction, deploy deleteState overwriting lineage; snake scope = new-code set self+test-p1-p5+snake-a, snake-b/c/d frozen OPEN. Coder retry 272: R-cases red on coder269 code, green after fix; Layer 1 6/0. Tester retry 273 PASS: peer md5 `9c8c99ea350735ada30fb1f9bd7a1fef` -> `254fb794e41879665c28bee04aa5ea9a`, iroh `d47a05341e8ee0d3f9ad00b53e186ee9` unchanged, dev check 0 stale 9/9; D1 origin row deleted=false @2026-12-19T13:48:07.553567139Z (at/after restore PUT 13:48:07Z, vs 270 deleted=true @12:42:10 for 9+ min), receiver p1 deleted=false @13:48:32.999959Z, present 7/7 new-code deduped, snake-b/c/d absent quoted; D2 absent 0/7, origin tombstone deleted=true @13:48:32.999959Z (= revived doc stamp), HOLD 120s 7 polls 13:51:12-13:53:20Z ZERO resurrections, honored deploy-peer-1=1 @13:50:03; D3 all receivers sha256 `38fe9b5f1fddf542e2f65bd3044783c29a727ad5b3f394ddf93d49d3a77624b0` = pre-arm B, origin deleted=false @13:56:04.542291306Z; D4 absent 0/7 + frozen 0/3, honored deploy=1 @14:00:33; Layer 1 6/0 both coder runs + tester. Evidence: `/tmp/wp7-evidence/c2-coder/`, `c2-tester/`, `c2-retry-coder/`, `c2-retry-tester/`.

**Deviation/adjustments:** two flagged in-fence adjustments (272): equivalence-arm widening in delete-propagation (cross-domain + pre-0050 forms, needed when lineage == marker) and two cited test-fixture stamp adjustments (`TestChainDeleteReOfferStaysDead` stale-copy stamp, `TestRevivePendingPullDoesNotEmit` step2 lineage>=marker) — intent preserved per tester273 judgement. Authority: ADR-0050 Decision 2 + ADR-0054 carry-forward (in code comments) + amendment decisions 2-4.

**OPENs carried:** snake-b/c/d frozen identical-revive (fleet upgrade); preserved-old-mtime restore still refuses (fail-safe); publish D6 under clock skew unmeasured; WS race fix slice (from C1); StacksHandler damping; merged-row damping; error_kind classification; sync_status honesty; session-256 roster wording; walk-semaphore degrade. Also C3-C6 backlog (C3 first).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. No push/tag/release; `main` untouched.

**Next free session: 275** (C3 planner packet first).
