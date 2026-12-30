---
date: 2026-12-30
session: 608
slug: d6tombstone-coder
topics: [wp7, d6, tombstone, coder608]
---

- 608 WP-7 D6 TOMBSTONE STAMP coder (ADR 0060 accepted operator 2026-12-30 "a"; base 97aa0cc; commit 572d7f5 local-only NO push/tag): spec §3.1 fence exactly — stackfiles tombstoneDeleted + deploy deleteState + migrate deleteLocalState (new BlobHash) stamp max(lineage, deletion wall-time); pull.go absent-local Option C any-bytes time-strict guard only (ADR equal-stamp tie-break ratified); publish.go BYTE-IDENTICAL (empty diff evidence). §3.2 contract amended with ADR cite in test comment+commit body (deploy >=T2+window+BlobHash, exact-max sync fake arm; not a weakening).
- RED-first on HEAD: integrated stackfiles arm stamp=lineage 2h before delete window (01), C equal-stamp different-bytes revived pre-fix FilesPulled=1 (02), deploy/migrate stamp+BlobHash FAIL (03/04); exact-max fake arm passes pre-A by construction (predicate unchanged). GREEN targeted + full sync pkg + all named regressions unweakened (R-246/239/C2/second-delete/origin-first-row/235/first-emission/chain). Layer1 own `7 passed, 0 failed` (first attempt disclosed Ctrl-C interrupt, clean rerun governs); gen:check clean.
- LIVE Tier-1 refresh-go bindir 1031c939 (10 fresh mesh 9/9): G-B2' PASS never-flipped marker+deleted:true@delete-time 18:42:40.522Z by +35s held +90s p1/p2 gone; G-B' PASS post-flip settled-all-three then delete marker p1 gone 30.7s; G-residue PASS stack-remove compose gone p1/p2 by +35s, per-peer compose DELETE 409 quoted EXPECTED, residue counts 0/0/0. Final dev check EXIT:0. Evidence /tmp/wp7-evidence/d6-coder608/ (01-19 + SUMMARY.txt + run608.py/state).
- OPEN: tester 609 re-proof next; clock-skew fallback B only on evidence; pre-fix stuck rows heal by re-delete; Set-stamp R6 deep fix still open; push/tag operator-gated (ahead1 after 608).
