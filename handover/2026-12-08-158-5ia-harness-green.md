---
date: 2026-12-08
session: 158
slug: 5ia-harness-green
topics: [mesh, slice-5, 5i-A, ADR0050]
---

# Session 158 — WP-6 Slice 5i-A harness-green, NEEDS-WINDOW

Scribe record only. No product code changed by scribe; no fleet
commands run. Facts below are PM/tester-verified (coder 156,
tester 157, PM independent verify) — transcribed, not re-derived.

## ADR 0050 accepted

Operator accepted ADR 0050 on 2026-12-08
(`docs/decisions/0050-content-domain-stable-tombstone.md`,
README index row): ledger `BlobHash` + tombstone-arm compare +
`PublishOnce` doc-Delete emission. No wire change, no Zone-1
surface.

## Coder 156 implementation (inside ADR fence)

- `internal/sync/sync.go`: +1 `LedgerEntry.BlobHash` field,
  additive optional (`json:"blob_hash,omitempty"`).
- `internal/sync/pull.go`: tombstone arm compares `BlobHash`
  when both sides carry it; SHA fallback for pre-existing
  `BlobHash==""` tombstones; `BlobHash` propagation at 4 sites.
- `internal/sync/publish.go`: `PublishOnce` doc-Delete emission
  for ledger-deleted missing paths.
- `internal/deploy/handler.go`: +1 line (`BlobHash` from
  `BuildManifest`, no invented computation).
- M3 untouched (no ledger-instance sharing change).
- Pre-existing tombstone residual documented in ADR + pull.go
  comment.
- Tests: `internal/sync/delete_stick_test.go` (new, unskipped),
  `internal/sync/sync_test.go` (+1 back-compat test).

## Tester 157 verdict: NEEDS-WINDOW

- Diff line-reviewed vs ADR: no deviations.
- Repro 2/2 PASS unskipped, assertions intact.
- Full `internal/sync` ok; known-flaky PASS first run.
- Layer 1 6/0; cargo 8/8 (`rust:1.91-alpine`).
- `TestLedgerWithoutBlobHashParses` proves legacy ledger
  back-compat.
- Zero fleet commands run by tester; tripwire intact
  throughout (snake a2/b2/c2/d1, test `[]`).

## PM independent verify

Both repros PASS unskipped (ok 0.022s); full `internal/sync`
ok 0.459s; `git diff` inside ADR fence; pins unchanged.

## Fixture decision: s5b-near LEAVE on p1-p5

Tester reasoning: window spec needs near fixture present on
all 5 as convergence control; removing now is itself a mesh
delete through the still-unproven-live tombstone path.
Recorded as LEAVE, not silently removed.

## NEEDS-WINDOW (verbatim window design from tester)

Live re-proof still required — harness closes code-level
ordering only, NOT Slice 5 (fake backend, single peer, fix
not deployed, pre-existing tombstones on old SHA path; ADR
0050 lists it as a gate). Window design:

fresh pre-cut baseline, cut via `scripts/test-partition.sh`,
`DELETE /stacks/` on origin, 9-min idempotency (zero
pulls/doc_set/REFUSED beyond converged), s5b-far-equivalent
absent on all 5 + s5b-near present on all 5, p1-p5 only,
snake frozen with pins before/after, Tier 1
`scripts/dev refresh-go` before/after + `scripts/dev check`
hash table.

Operator confirmation required before any of it runs — PM
is asking separately. NOT started by scribe.

## Status

- 5i-A: harness-green, slice NOT closed.
- 5i-B (Mesh Map verify) after Slice 5 closes.
- Next free session: 159.
- Committed locally on `orchestrator-work`, never pushed.
