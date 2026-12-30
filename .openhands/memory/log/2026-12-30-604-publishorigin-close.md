---
date: 2026-12-30
session: 604
slug: publishorigin-close
topics: [wp7, publish-origin, scribe, close]
---

- 595-604 WP-7 PUBLISH-ORIGIN CLOSED (scribe 604 records-only + 2 baselines, ONE local commit, ZERO product edits, NO push/tag/release, main untouched): 595 planner PASS spec 747l A/B/C+BlobHash by-design -> 596 operator pick C -> 597 ADR0058 drafting PASS -> 598 coder FAIL-G-A honest STOP (54d4df6+fcd3087 flip publishes p2 run2 but dev refuse + p1 re-pull revert ~70s; PM PASS-with-deviations shared-ledger justified) -> 599 amendment PASS spec783l one poison re-Set root publish.go:246/pull.go:242/248-261 companion=PublishOnce lineage skip ADR0059 req -> 600 operator A approve -> 601 ADR0059 PASS->accepted -> 602 companion PM PASS-WITH-DEVIATIONS (903e840+2e855ec publish.go 27ins/0del guard byte-identical same-blob exemption accepted G-A ~95s tick-edge G-C/R PASS G-B unrun harness G-B2 FAIL-D6-PROVEN asterisk+RegisterWithLedger dedup) -> 603 tester T2 G-A PASS outright 80.0s T3 G-B PASS 20.5s T5 G-C T6 R-precond 409 pinned T7 sync/L1/gen PASS T8 visual PASS T4 G-B2 D6-PROVEN T1/T9 residue PASS-with-residue.
- 604 criterion per amendment sec4: G-A settled-all-three+anti-revert +90/+180, G-B/G-C/R-live, regressions R-239/C2/tombstone-second-delete/origin-first-row/R-poison green, Layer1 7/0 PM+coder+tester, gen clean, OPERATOR VISUAL "looks good" 2026-12-30 after PM presented 1280+412 inline badge asterisk-free. DEVIATIONS: 602 ~95s (603 80.0 governs); 602 G-B unrun (603 T3 governs); same-blob exemption accepted unit-pinned; 409 strip browser-shot NOT driven (unit+live T6 not faked); G-B2/D6 FAIL-D6-PROVEN x3 own follow-up not companion scope; residue compose.yaml p1/p2 409 route no rm.
- Baselines scribe-measured actual==quoted: 1280 b65ed817c8fbe7e1c94e1b34ab0a4d051f8b2ca3b6fb80c00adf5061c836d44c; 412 a362d9b12c54f0d56666450575e517468199dd0eebea68cf50500dae45131c46. Legs a/b/f clean-proven via 603 (589 history frozen).
- Scribe fleet verbatim EXIT:0 bindir peer c3674f34fcec7ace8045bb51fb787bf0 iroh 715487c562f862faafd769cff1102e91 10 fresh mesh 9/9; estate 68 rollbacks (was 64 at 594).
- OPEN: (1) D6 tombstone planner 605 FIRST own ADR-scope sec3.4 PM packet; (2) fixture residue compose.yaml rides D6; (3) iroh spin-wedge still OPEN; (4) 590 carries minus closed (legs a/b/f via 603).
- Next 605: none queued, D6 planner candidate first. Mirror 594/196cbd2 exactly.
