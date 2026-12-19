---
date: 2026-12-19
session: 262
slug: d4-partition-honesty
topics: [WP-7, D4, F11, partition, docs-only]
---

# 262 — D4 done PASS-D4 labelling (ex-F11 partition honesty)

- Tester 32a876f8 PASS-D4. `bash -n scripts/test-partition.sh` clean exit0 (`bash-n.txt: bash-n-exit:0`). Demo exit0 full output verbatim: `== snake-refusal demo (no fleet touched) ==`; `REFUSED: ferriage-snake-b is a snake peer — the snake is frozen (WP-6 Slice 5). No config written.` + `  ferriage-snake-b refused (exit 1, no config written)`; `REFUSED: deploy-peer-1 is the deploy peer — not a test-fleet peer. No config written.` + `  deploy-peer-1 refused (exit 1, no config written)`; `  semantics: PARTIAL PARTITION (measured, DG-40): cut re-pins sync_peers on the test peers ONLY. It does NOT isolate the mesh doc carrier, gossip, or mesh-expand.`; `demo PASS: snake + deploy refusals proven (2/2, non-zero exits)`. Evidence `/tmp/wp7-evidence/d4/` (demo-output.txt, grep-verbatim.txt, diff-stat.txt, bash-n.txt).
- DG-40 measurement (frozen, spec §1): cut {p1,p2} vs {p3,p4,p5}; wp7-fork-a@p1 leaked to p4 within 20s via deploy bridge — pin partition did NOT fully isolate; heal exact inverse, all 5 converged [a,b] no resurrection. Partition = sync_peers pins only, not mesh/gossip/doc carrier — finding F11.
- Diff fence: `scripts/test-partition.sh` only, 1 file +8/-2 (`diff-stat.txt`), echo/comment lines only, zero logic lines: header x3 sentences L24-26, usage qualifier L105 (`partial partition — see header`), demo semantics L151, cut warning L211 (`cut done — PARTIAL partition: sync_peers pins only; bridge peers (deploy/snake) still carry doc/gossip between sides...`), heal line L226 (`heal done (exact inverse of cut) — pre-cut sync_peers pins restored.`). Verbatim greps in `grep-verbatim.txt`. Product behaviour byte-unchanged.
- PM independent verification agreed: PM ran `bash -n` + demo himself exit0, grepped all sentences, diff single file.
- Packet/no-veto chain (record assumption explicitly — do NOT claim explicit operator approval of labelling): STATUS D4 gate = planner plain packet first, PM leaning labelling; planner spec §0 presented both paths (labelling vs true isolation w/ delete-propagation risk — sealing could strand tombstone/delete propagation, which §1/Slice-5 delete-stick already proved works today); PM presented packet to operator 2026-12-19 ~09:57Z with veto window stated; NO veto received before landing — labelling proceeded on logged PM default per PM v2 (absent veto, sustainable default proceeds).
- Semantics citation point: STATUS D4 row (per spec 3.1.6/6c) — future partition proofs must cite either 5b preconditions (test-only mesh / bridge peers stopped) or accept the documented full-fleet partial leak. 5b proof stands under its test-only-mesh preconditions; frozen F11 section + 5b spec untouched.
- §5.2 live cut/heal cycle NOT run: no confirmed test-fleet window; spec 5.1 sufficient (labelling claim is about words matching DG-40's already-measured behaviour, frozen evidence). No Layer 1 gate per spec 5.3 (script+docs only; diff fence is the gate).
- Isolation path remains available only via future operator veto + re-plan (spec 3.2 sketch: gate points in publish/handledoc/effectivePeers, 5b delete-stick + DG-40 re-proof; likely ADR for effective-set semantics). Nothing in D4-close forecloses it.
- Fleet: NOT measured this session (no fleet commands in 262). Dev Tier1 bindir `5ca95c89...` @ `3c4f856` from D3 tester stands, iroh `d47a0534...` unchanged.
- OPENs carry (not D4 scope): C1-C6 untouched + D3 OPENs (audit-200 rows, pre-flight wget-blind, external status-only scripts).
- Next: C1 session 263 (host list flicker, planner packet first), then C2-C6 per STATUS.
