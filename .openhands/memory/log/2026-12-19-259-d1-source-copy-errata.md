---
date: 2026-12-19
session: 259
slug: d1-source-copy-errata
topics: [WP-7, D1, F5, migrate, errata, docs-only]
---

# 259 — D1 source-copy errata (ex-F5, docs-only)

Plain outcome: **the record now honestly says** a normal move
keeps the source copy (stopped, files kept) and only the stronger
remove-original option removes it. Before, the campaign record
wrongly said the original always disappears. Product behaviour
unchanged and was already correct.

Landed: new `docs/work-packages/WP-7-errata.md` (dated 2026-12-19,
session 259) + planner spec `WP-7-d1-source-copy-errata-spec.md`.
Errata names `source_action` both arms — `move-stop` (default)
keeps source stopped/state kept/`RunningCount=0`, `move-full`
removes+tombstones (adopted caveat: checkout never deleted) —
cites ADR 0025, quotes the superseded DG-07 sentence verbatim,
provenance tester 168 NOTE: product right, spec sentence wrong.

Tester 9aa9e020 VERDICT PASS-F5, verbatim: HEAD `be161ce`;
`git status --short` only untracked
`WP-7-d1-source-copy-errata-spec.md` and `WP-7-errata.md`;
campaign diff empty (`git diff HEAD --
WP-7-dogfood-migration-campaign.md` no output, exit 0); errata
greps `source_action`:3, `move-stop`:3, `move-full`:2, `0025`:1,
`RunningCount`:1 (`grep -o`); verbatim quote errata:7 matches
campaign :261; both arms correct incl adopted caveat; Gate 3
re-grep hit only :47, :157, :261 baseline. `LIVE_PROOF: none`
(docs-only, by design). PM independent verification agreed:
errata names both arms, ADR 0025, `RunningCount=0`, dated
2026-12-19 session 259, tester 168 provenance, product
right/spec sentence wrong, campaign frozen/untouched.

PM default taken (unasked, logged, reversible): separate
errata over in-place amendment — closed campaign spec (session
174) stays frozen, correction lives beside it; delete the
errata to reverse. No code, no fleet, no live run.

Fleet: not measured this session; session-256 frozen fleet
stands (docs-only slice).

Next: D2 session 260 (ex-F12 plain move-failure message).
