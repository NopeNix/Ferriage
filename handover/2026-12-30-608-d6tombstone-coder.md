---
date: 2026-12-30
session: 608
slug: d6tombstone-coder
topics: [wp7, d6, coder608]
---

# 608 — WP-7 D6 tombstone stamp (coder, ADR 0060)

- Base HEAD `97aa0cc` (pushed ahead0) -> local commit `572d7f5` (ahead1, NO push/tag):
  `WP-7 D6 tombstone stamp (coder 608): API-delete writers stamp max(lineage, deletion wall-time) + ADR 0060 accepted + pull backstop C`.
- Spec: `docs/work-packages/WP-7-d6-tombstone-spec.md` §§1-5 (planner 605); ADR
  `docs/decisions/0060-d6-tombstone-stamp.md` flipped proposed->accepted
  ("operator accepted 2026-12-30 (PM chat 'a' after plain packet)") + README index row.
- Code fence (§3.1 EXACTLY): `internal/stackfiles/writes.go` tombstoneDeleted only;
  `internal/deploy/handler.go` deleteState only; `internal/migrate/orchestrate.go`
  deleteLocalState only (+ `BlobHash: e.BlobHash`); `internal/sync/pull.go`
  absent-local arm ONLY (Option C time-strict any-bytes backstop, ADR tie-break).
  `internal/sync/publish.go` BYTE-IDENTICAL — evidence quotes empty diff (0 bytes).
  OUT honored: doc.go, sync.go types, iroh/, flip writers, pull.go:145/:359,
  cmd/peer, routes/API/wire.
- Tests RED-first on 97aa0cc (evidence 01-04), GREEN after (05-08); §3.2 deploy
  contract amended with ADR-0060 cite in `remove_test.go` comment + commit body
  (>=T2 floor + deletion window + BlobHash; exact-max in sync fake-relative arm).
  Regressions unweakened green: R-246, R-239 (+full sync pkg), R-C2 a-g +
  tie-break, second-delete, origin-first-row (doc_test:241 + publish_origin all
  sub-arms), R-235, first-emission, chain multi-hop/re-offer.
- Layer1 `== Summary: 7 passed, 0 failed ==` (12-layer1.txt; first attempt
  disclosed Ctrl-C interrupt in 11, clean rerun governs); gen:check clean.
- Live (Tier-1 refresh-go, bindir `1031c93993909a384f9b25420b755287`, fixture
  `wp7d6608`, evidence 13-16 + run608.py):
  - G-B2' PASS: seed settled p1 21.1s/p2 16.0s origin dev; DELETE 204; dev marker
    + ledger `deleted:true @18:42:40.522263598Z` (delete wall-time) at +35s/+90s;
    p1/p2 gone + deleted:true by +35s.
  - G-B' PASS: edit-on-p1 settled-all-three; DELETE dev 204; marker; p1 gone 30.7s.
  - G-residue PASS: stack-remove 200; compose.yaml+siblings gone p1/p2 by +35s
    (deleted:true quoted); per-peer files-API DELETE compose.yaml 409 EXPECTED
    quoted, no retry-around, no rm. Cleanup residue counts dev/p1/p2 = 0/0/0.
  - Final `scripts/dev check` EXIT:0 (10 fresh, mesh 9/9).
- Evidence: `/tmp/wp7-evidence/d6-coder608/` (01-19 + SUMMARY.txt).
- OPEN: tester 609 independent re-proof; clock-skew/Open-1 fallback B only on
  skew evidence; pre-fix rows heal by re-delete; R6 Set-stamp deep fix open;
  push/tag operator-gated.
