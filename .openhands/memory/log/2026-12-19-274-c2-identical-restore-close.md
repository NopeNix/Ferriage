---
date: 2026-12-19
session: 274
slug: c2-identical-restore-close
topics: [WP-7, C2, sync, pull, tombstone, lineage]
---

# 274 — C2 done PASS retry-1 (identical restore, origin tombstone clearing)

- Planner 268: identical restore refused live (origin ledger stayed deleted=true across 3+ ticks; different-bytes control spread); root cause pull.go same-bytes continue before newer().
- Coder 269: truth table a-g red b+f fail pre-fix then green; Layer 1 6/0.
- Tester 270 FAIL live: receivers revived identical (deleted=false 12:46:31Z) but origin ledger stayed deleted=true @12:42:10.982720869Z for 9+ min/18 ticks present 8/11 plateau; second delete after identical revive resurrected in a loop 5+ min (origin/p1 deleted=false @13:03:01 after delete; D3 delete settle timeout present 11/11 honored-hits=0); final cleanup eventually 0/11 honored line 13:26:01Z. Unit gates all passed — live FAIL.
- Planner amendment 271: root causes (Apply refresh present+deleted dead zone pull.go:305-309, stale lineage vs doc Set stamp, publish D6 interaction, deploy deleteState overwriting lineage); snake scope ruling = new-code set self+test-p1-p5+snake-a, snake-b/c/d frozen OPEN.
- Coder retry 272: R-cases red on coder269 code (origin-clear, second-delete, tie-break, lineage advance x3 writers, deploy lineage), green after fix; two flagged in-fence adjustments: equivalence-arm widening in delete-propagation (cross-domain + pre-0050 forms, needed when lineage == marker) and two cited test-fixture stamp adjustments (TestChainDeleteReOfferStaysDead stale-copy stamp, TestRevivePendingPullDoesNotEmit step2 lineage>=marker) — intent preserved per tester273 judgement. Layer 1 6/0.
- Tester retry 273 PASS: peer md5 9c8c99ea350735ada30fb1f9bd7a1fef -> 254fb794e41879665c28bee04aa5ea9a, iroh d47a05341e8ee0d3f9ad00b53e186ee9 unchanged, dev check 0 stale 9/9. D1 identical: origin row deleted=false @2026-12-19T13:48:07.553567139Z (stamp at/after restore PUT 13:48:07Z, vs 270 deleted=true @12:42:10 for 9+ min), receiver p1 deleted=false @13:48:32.999959Z, present 7/7 new-code deduped (270 double-counted self), snake-b/c/d absent quoted. D2 second-delete: absent 0/7, origin tombstone deleted=true @13:48:32.999959Z (= revived doc stamp), HOLD 120s 7 polls 13:51:12-13:53:20Z ZERO resurrections, honored hits deploy-peer-1=1 @13:50:03 same-bytes honored tombstone. D3 B hash-verified: all receivers sha256 38fe9b5f1fddf542e2f65bd3044783c29a727ad5b3f394ddf93d49d3a77624b0 = pre-arm B, origin deleted=false @13:56:04.542291306Z. D4 delete-propagation holds absent 0/7 + frozen 0/3, honored deploy=1 @14:00:33. Layer 1 6/0 both coder runs + tester.
- Citation point (amendment section 6): STATUS rows 268-274 — the two criteria tester270 failed now green (origin ledger clears on identical revive, second delete sticks). Authority: ADR-0050 Decision 2 + ADR-0054 carry-forward (in code comments) + amendment decisions 2-4. Evidence: `/tmp/wp7-evidence/c2-coder/`, `c2-tester/`, `c2-retry-coder/`, `c2-retry-tester/`.
- OPENs carry (not C2 gates): snake-b/c/d frozen identical-revive (fleet upgrade); preserved-old-mtime restore still refuses (fail-safe); publish D6 under clock skew unmeasured; WS race fix slice (from C1); StacksHandler damping; merged-row damping; error_kind classification; sync_status honesty; session-256 roster wording; walk-semaphore degrade. C3-C6 backlog remains, C3 first.
- Next: C3 planner packet, session 275 (PM presents packet, does not auto-spawn).
