---
status: accepted
date: 2026-12-30
session: 600
---

# 0059 — Publish-origin companion: content-winner lineage skip (supplements 0058)

> **Status: Accepted.** Operator accepted 2026-12-30 ("A" after
> the §0 plain packet, accept packet via PM). Drafted session 600
> from `docs/work-packages/WP-7-publish-origin-amendment-spec.md`
> (planner 599) §§0–2, §4–§5. Implementation is session 602
> (coder retry-1). It supplements ADR
> `0058-publish-origin-reauthor.md` (accepted 2026-12-30).

## Context

### What 598 got right, and where it stops

Coder 598 (commits `54d4df6` + `fcd3087`, on top of `196cbd2`)
implemented ADR 0058 exactly as decided: base-checked API writes
re-author the live ledger row to self, the disk==lineage
precondition 409s out-of-band edits with the pinned copy, and
`origin_peer` surfaces additively. Run2 proved the flip publishes
correctly: a PUT edit on p1 (v2, `4eccaeb8…`) flipped p1's ledger
origin to p1 at `2026-12-30T12:45:27.399284336Z`, p1's next
`PublishOnce` tick Set v2 into the doc, and p2 pulled it within
seconds (`P2 CONTROL CONVERGED? True elapsed 0.1`, origin
`13258f4b…`).

What 598 cannot do alone is stop the *original* owner's stale
copy from being re-published over the flip. Two measured arms,
one root cause (spec §§1.2–1.3, evidence run2/run3):

- **Arm (a) — dev-side refusal (the original owner).** Dev holds
  v1 (`72f91dc3…`, seed PUT `12:45:00.669Z`, ledger origin dev,
  unchanged all run). Once p1's v2 row is the shared head winner,
  dev's content-loop dedup at `publish.go:246-249` misses — it
  requires `winner.PeerID == self` and same blob — so
  `Backend.Set` re-stamps dev's stale v1 bytes fresh every round
  the winner is not dev's own row. Each re-Set mints a new doc-row
  timestamp (doc stamps are *Set times*, `doc.go:97ff` projection
  / sidecar `updated_at_us`, not write times). Dev's own pull then
  fetches the poisoned fresh-v1 winner and refuses it at the
  **present-local arm `pull.go:242`** (blob-equal `continue`;
  `pull.go:248-261` is never reached for it). Dev keeps v1 at
  every poll 0.0–75.1s in run2.
- **Arm (b) — flipper-side silent revert.** On p1 the same
  poisoned row is fetched as `r` with `r.UpdatedAt` = dev's latest
  re-Set time, newer than p1's v2 disk mtime, so the origin-blind
  present-local arm `pull.go:248-261` pulls v1 over the flip:
  `newer()` (`pull.go:51-59`) never consults `OriginID`, and the
  local side of the compare is disk mtime (`sync.go:231`), not
  the ledger flip stamp. The ledger write at `pull.go:261`
  records origin dev again — the flip is erased. Run3 measured
  it: flip at `13:00:27.799085653Z` (origin p1, v2), reverted by
  `13:01:40.678738Z` (ledger origin dev, disk v1 `72f91dc3…`) —
  ~73s, about two ticks, no error logged, `cf=0` throughout.
  Run2's p1 survival was tick phase, not safety.

**Not** the mechanism: `pull.go:189-209` (absent-local tombstone
arms) — dev's row is non-deleted and the file present, so that
arm never executes here (spec §1.2). 598's SUMMARY hypothesised
that family; the amendment spec pinned it wrong against code,
and this ADR does not repeat the hypothesis.

Shipping 598 alone is therefore worse than the pre-598 bug-shape:
a wrong-place edit publishes, looks correct briefly everywhere,
then silently reverts on the editing peer — a data-loss-shaped
surprise with no trace (spec §0). 598 stays as base (see Fate
of 598 below); this companion lands on top.

### Why the fix must stop the re-Set, not win the compare

Any stamp comparison against a peer that re-Sets every tick is
unwinnable: the poison stamp is minted *after* every lineage
stamp it must beat. The fix must stop superseded bytes from being
re-Set at all. Both arms above are that one poison re-Set
observed from two sides.

## Decision

**One change, one file, one arm: a content-winner lineage skip
in `PublishOnce`'s content loop.** In `internal/sync/publish.go`,
content loop (`:200-249`), after the existing D2.2 marker-skip
(`:219-232`) and before `Backend.Set` (`:249`), add the mirror
of the marker-skip's lineage arithmetic for *content* winners:

> If a head winner exists for this path, is **not** a marker,
> and `winner.UpdatedAt` is newer than this peer's lineage for
> the path — lineage = `max(e.MTime, e.UpdatedAt, ledger.UpdatedAt)`
> (same three-way max as `:220-228`, ledger row optional) — then
> `continue` (skip the Set). Never re-publish bytes the head has
> already superseded.

Applied to the measured case: on dev, head winner = p1 v2
(~12:45:3x Set), dev lineage = 12:45:00.669 → dev skips the Set,
no poison stamp is minted, the projection winner stays p1's v2,
and dev's next pull (`pull.go:248-261`) converges to v2 with
ledger origin p1. On p1, no fresh v1 row ever appears, so arm
(b) dies with the same skip.

- **Guard, marker-skip, dedup unchanged — byte-identical.** The
  origin guard (`publish.go:204-212`), the marker-skip
  (`:219-232`), and the same-blob dedup (`:246`) are not edited,
  weakened, or re-keyed. The skip is additive before `Set` and
  only ever *suppresses* a Set: it cannot mint a stamp,
  re-author, or overwrite a ledger row — the conservative
  direction the whole 235/239 catalogue requires.
- **No `pull.go` change.** Once nobody mints fresh stamps for
  stale bytes, the existing origin-blind `newer()` is harmless.
  `pull.go`, `doc.go`, `sync.go`, and `iroh/` are untouched.
- **Genuine writes unaffected.** An origin peer whose bytes
  changed has disk mtime above the winner it supersedes, and
  lineage includes `e.MTime`, so the Set proceeds. Revive through
  a marker is governed by the untouched marker-skip. Same-bytes
  convergence stays with dedup (`:246`) and pull (`pull.go:242`).
- **Shapes unchanged.** No change to sync wire shapes (`Entry`,
  `Manifest`, `DeletedEntry` — ADR 0054 §Wire-1 freeze), ledger
  JSON shape, snapshot format/code, node identity, or Rust
  (`iroh/`).
- **Non-flipped rows unchanged.** Origin-only behaviour for rows
  that were never flipped is byte-identical; `OriginID` meaning
  is not widened (that widening was ADR 0058's amendment to
  0012/0054, already accepted).
- **Simultaneous-edit LWW residual is ADR 0058's, accepted.**
  Two peers editing at once: the later lineage Sets, the earlier
  skips and pulls — last save wins, loser overwritten silently.
  Unchanged by this ADR.

Rejected shapes (spec §2.2, one line each): R1 pull-side
flip-aware guard (fixes arm (b) only, loses the race);
R2 origin-aware `newer()` (forks the shared LWW order per-peer,
no convergence fixed point); R3 compare vs ledger stamp instead
of disk mtime (poison stamp is minted after any ledger stamp);
R4 future-stamp the flip (arms race, poisons lineage mesh-wide);
R5 author-keyed Set suppression (wrong key — lineage/time is
the key); R6 stamp doc rows with lineage at Set time (correct
deep fix, Rust + wire semantics, disproportionate — candidate
own ADR if the 235-family recurs a third time).

## Amends

### ADR 0058 Decision item 6 — quoted, then supplemented

ADR 0058 (accepted) Decision item 6 states verbatim:

> "**Shapes unchanged.** No change to the sync wire shapes
> (`Entry`, `Manifest`, `DeletedEntry` — ADR 0054 §Wire-1
> freeze holds), the ledger JSON shape, snapshot format/code,
> node identity, or Rust (`iroh/`). `internal/sync/publish.go`
> (guard `:204-212`), `pull.go`, and `doc.go` are untouched by
> the implementation slice; finding them necessary is a STOP
> back to PM (spec §3 fence)."

**Supplement (this ADR):** the `publish.go` *content loop*
(`:200-249`) may be touched by this supplemental ADR to add the
lineage skip above. The `:204-212` guard itself stays
byte-identical; `pull.go` and `doc.go` remain untouched. The
STOP clause in Decision 6 was found necessary exactly as written
and **was honoured by coder 598** — 598 stopped, planner 599
pinned both arms against code, and this package is the honest
STOP-landing, not a silent widening. Editing 0058 in place was
rejected: it would rewrite the accepted record and break the
STOP audit trail 598 just honoured. Every other clause of 0058
stands, including its shapes-unchanged freeze for wire/ledger/
snapshot/Rust.

### ADR 0054 lineage consequences

ADR 0054 §Wire establishes lineage (`max()` of local/ledger
times, retry-1 predicate) as the authority stamps compare
against. This ADR records the consequence 598 exposed: **Set-time
stamps are not lineage.** A doc-row `UpdatedAt` is when a row was
Set into the doc (`doc.rs` timestamp), and re-setting superseded
bytes mints a fresh Set-time that masquerades as lineage in both
the projection winner and `newer()` compares. The lineage skip
restores the invariant by construction — superseded bytes are
never re-Set, so no false lineage is minted.

**Explicitly NOT widened:** the 235/239/243/246 catalogue arms
(`publish.go:85-91,128-152,213-218,222-228` comments + tests),
C2 same-bytes (`pull.go:202`), the tombstone arms
(`pull.go:109-152,285-365,378-399`), and the
deletes-first/D6 machinery. The D6 tombstone-emission question
(spec §3.4 OPEN-3) is proven or cleared live under gate G-B2 and
is **not** folded into this companion without text here covering
it — if G-B2 proves D6 suppression live, that fix is its own
0059-scoped decision or a new ADR, decided at the packet.

### Fate of the 598 commits (spec §2.4)

Commits `54d4df6` + `fcd3087` stay untouched as the base — no
partial revert. Every 598 hunk is either correct-as-designed
(flip, precondition, `origin_peer`, badge modulo the §3.2
asterisk fold-in) or the shared-ledger wiring; the failure is
*missing* machinery (this skip), not wrong machinery. The
**deploy/migrate shared-ledger hunks stay IN** — they are the
OPEN-3 prerequisite, already landed and unit-green. The
companion lands on top and must be independently revertible
(see Rollback).

## Consequences

- **Edit-anywhere converges; the editor is included.** Save on
  any peer → that peer becomes origin (0058) → nobody re-Sets the
  superseded bytes (0059) → all three peers, editor included,
  settle identical within the ≤90s bound. The no-silent-revert
  property is the acceptance test (gate G-A anti-revert polls),
  not a hope.
- **Mixed fleet:** no wire bytes change, so old peers neither
  fork nor fail; a new peer's ordinary author=self rows are just
  rows to them. Edits through an old peer's stale copy still
  strand exactly as today until it upgrades.
- **Rollback = revert the companion commit alone.** That returns
  the fleet to the 598-alone state (flip-then-silent-revert) —
  an **emergency stop only, never a ship state** (spec §5).
  Rows already flipped persist as own-origin rows (ADR 0058
  rollback note); no migration exists to run or undo, because
  wire, ledger JSON, snapshot, and Rust are unchanged. A revert
  commit cites this ADR; 0059 stays on record even if its code
  reverts (same precedent as 0058 vs pre-598 code). If reverted
  in production, 598-flipped rows are suspect: unwind =
  delete+rewrite via API on the flipped origin (ADR 0058
  Consequences).

## Acceptance gates (pointer)

Acceptance is amendment spec §4
(`docs/work-packages/WP-7-publish-origin-amendment-spec.md` §4),
not restated here: **G-A** (edit-on-p1 converges ≤90s on *all
three* peers including the editor, anti-revert polls at +90s and
+180s, 2×5s identical settled polls), **G-B** (delete-to-p1
≤90s after G-A), **G-B2** tombstone-emission re-proof (§3.4 —
D6 STOP arm), **G-C** (5MiB leg stands), **R-precondition**
(out-of-band disk edit then API PUT → 409 pinned copy, live),
and regression arms **R-239**, **R-C2**, **R-tombstone-second-delete**,
**R-origin-first-row** (incl. the new no-re-Set assertion),
**R-235-quiescence** (R-235/B-never), plus the new R-poison unit
arm, Layer 1 green, and `scripts/dev check` EXIT:0. Coder is
briefed only after this ADR is accepted (AGENTS.md §3/§7 gate).
