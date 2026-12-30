---
status: accepted
date: 2026-12-30
session: 606
---

# 0060 — D6 tombstone stamp: API-delete tombstones carry the deletion moment (supplements 0054)

> **Status: Accepted.** Operator accepted 2026-12-30 (PM chat 'a' after plain packet). Operator approved Option A+C 2026-12-30
> ("a" after the §0 plain packet in the planner spec below;
> acceptance of this ADR itself is a later PM packet). Drafted session 606
> from `docs/work-packages/WP-7-d6-tombstone-spec.md` §§0–3
> (planner 605), freezing spec §2.1 (Option A) + §2.2 backstop-C
> under the spec §3.1 fence. It supplements ADR
> `0054-origin-attributed-deletion-marker.md` (accepted) as
> amended by retry-1 (session 237) and the retry-4 D6 emission
> spec (session 247). Evidence:
> `/tmp/wp7-evidence/d6-architect-606/` (drafter dir) and the
> planner evidence indexed at
> `/tmp/wp7-evidence/d6-planner/SUMMARY.txt` +
> `04-stamp-arithmetic.txt`. The coder is briefed only after this
> ADR is accepted (AGENTS.md §3/§7 gate); no code is written by
> this ADR.

## Context

### The bug, proven twice with stamps quoted

Deleting a file that this peer originated — and that was never
since edited elsewhere (never-flipped) — does not propagate, and
the file resurrects permanently on the deleting peer. Proven
independently by coder 602 and tester 603 (spec §1.1, quoted
arithmetic in planner evidence `04-stamp-arithmetic.txt`):

- **603 T4 `gb2f.yaml`:** seed mtime/ledger lineage
  `15:00:46.020161847Z`; head winner
  `15:01:04.456059Z` (own publish-tick Set stamp, +18.4s);
  API DELETE `15:01:21Z` → 204, tombstone stamped
  `max(mtime, cur) = 15:00:46.020161847Z`. At +35s and +90s:
  `deleted=[]`, content-only head, dev ledger
  `deleted:false @15:01:04.456059Z`, file present.
- **602 `gb2.yaml`:** identical shape — lineage
  `14:34:55.67898016Z`, winner `14:35:04.411416Z` (+8.73s),
  DELETE `14:35:16Z`, same verdict at +35s/+90s.
- **603 T3 (post-flip, works):** PUT on p1 flips lineage; dev
  pulls it, so dev disk mtime and ledger both inherit the
  winner stamp `14:57:41.644565Z` verbatim. DELETE on dev
  stamps exactly that; `After` is false; marker emits first
  tick (`15:00:34.416256Z`); p1/p2 gone in 20.5s.

**Half (a) — emission suppression.** The D6 arm
(`publish.go:150-152`, retry-4) suppresses marker emission iff
`w.UpdatedAt.After(le.UpdatedAt)`. Its designed premise
(`publish.go:146-149` comment) is that a genuine first emission
has winner == deleted content @ lineage, so `After == false`.
Head-winner stamps are doc-row **Set times**, never lineage
(§1.0 of the spec; the same Set-time≠lineage poison class 0059
recorded for the content loop). For a never-flipped own-origin
file the winner stamp is the deleter's own next-tick Set, which
is strictly after the lineage stamp the API writers stamp —
so `After` is true at every tick, forever, and no marker is
ever minted. Equality holds exactly when the deleted copy
arrived by pull (mtime and ledger both inherit the winner
stamp), which is why post-edit deletes work and plain deletes
do not.

**Half (b) — resurrection.** `PublishOnce` runs before that
round's `Apply` (`publish.go:454` → `:515`). With emission
suppressed, `Apply` pulls a peer manifest still carrying the
content row @ winner stamp. In the absent-local arm
(`pull.go:161-231`) the only tombstone guards are keyed on the
same poisoned gap: the same-bytes honored-dead test at `:202`
requires `!r.UpdatedAt.After(le.UpdatedAt)` (false) and the
stale guard at `:209` requires `!newer(r, lineage)` (false —
strictly later time). Fallthrough `pullOne` (`:217`) plus the
ledger write at `:230` (no `Deleted` field → false) resurrects
the file with `deleted:false` @ winner stamp, origin resolving
to self — indistinguishable from a legitimate own-origin
re-import. Next tick the file is present, the deletes loop
skips the path (`publish.go:125`), and the tombstone, emission
opportunity, and head marker are all dead. Permanent, not a
one-tick race. No other guard gives a second opinion (spec
§1.2): the local-delete scan only tombstones `!le.Deleted`
rows, delete-propagation needs a marker that was never
emitted, and origin-clear needs a present newer local file.

### The three API-delete writers (divergence)

| Writer | Stamp today | BlobHash |
|---|---|---|
| stackfiles `tombstoneDeleted` (`writes.go:529`) | `max(info.ModTime(), cur.UpdatedAt)` (`:540-545`) | copied from `cur.BlobHash` |
| deploy `deleteState` (`handler.go:783`) | `max(e.UpdatedAt, cur.UpdatedAt)` (`:795-798`) | `e.BlobHash` (`:805`) |
| migrate `deleteLocalState` (`orchestrate.go:777`) | plain `e.UpdatedAt` = file mtime (`:798`), no max with `cur` | **omitted** (`:796-802`, empty) |

None includes the deletion wall-time — the missing term.
The two sync-internal `Deleted:true` writers are **not** in
this set: the local-delete scan (`pull.go:145`) and the
delete-propagation receiver (`pull.go:359`, `markerAt`).
Retry-1 decision 4 pinned those deliberately; this ADR does
not re-stamp them. Flip writers (`reauthorAfterWrite`
`writes.go:106ff` and its compose twin) already stamp
`max(mtime, now)` — the pattern Option A mirrors — and are
unchanged.

### `compose.yaml` residue rides this fix (spec §3.3)

The files-API DELETE of `compose.yaml` 409s by design
(`writes.go:149-153`, compose-ownership rule) and no compose
DELETE route exists — both explicitly OUT, unchanged.
Stack-remove (`DELETE /stacks/{name}` → `deleteState`) does
tombstone `compose.yaml` correctly on the removing peer (603),
then propagation to holders dies of the same D6 stamp gap.
Residue cleanup arm = post-fix stack-remove propagation
(gate G-residue, § Acceptance below), per-peer wait ≤90s, no
`rm`, no per-peer writes. It is this bug on the stack-remove
arm, not a second bug.

## Decision

Frozen from spec §2.1 + §2.2-backstop-C under the §3.1 fence.
Operator approved Option A+C 2026-12-30.

**(i) Option A — the three API-delete writers stamp
`max(killed lineage, deletion wall-time)`.**

- stackfiles `tombstoneDeleted` (`writes.go:529-567`):
  `ts = max(info.ModTime(), cur.UpdatedAt, time.Now().UTC())`.
- deploy `deleteState` (`handler.go:783-816`):
  `ts = max(e.UpdatedAt, cur.UpdatedAt, now)`.
- migrate `deleteLocalState` (`orchestrate.go:777-818`):
  `ts = max(e.UpdatedAt, cur.UpdatedAt, now)` **plus**
  `BlobHash: e.BlobHash` (aligning the third writer with the
  other two; closes the §1.3 divergence).

Nothing else in those functions changes: same rows, same
hashes, same unlink/`RemoveAll` order (tombstone-first
discipline unchanged), same `BlobHash` sources as today
(stackfiles from `cur`, deploy/migrate from `e`).

**Semantic restatement (the ADR point, spec §2.1):** for
API-delete tombstones, `LedgerEntry.UpdatedAt` becomes *the
newest moment the tombstone kills* = `max(killed content
lineage, deletion wall-time)`. This is a strict widening of
the killed set — never earlier than today, so no
previously-honored delete can become unhonored; the only
newly-killed rows are same-content rows whose Set stamp
falls between lineage and deletion time, i.e. the deleted
file's own announcements, which is the bug.

**(ii) Option C backstop — absent-local guard in `pull.go`.**
In the absent-local tombstone arm (`pull.go:161-215`), before
the `pullOne` fallthrough, add exactly (spec §2.2):

```go
if le.Deleted && !r.UpdatedAt.After(le.UpdatedAt) { continue }
```

for **any** bytes (time-strict), generalising the existing
same-bytes `:202` test. This closes the one remaining
resurrection path post-A: `PublishOnce` returns an error on
the delete tick (e.g. `Backend.Delete` IPC failure,
`publish.go:161-163`) — the round logs and *still runs Apply*
(`:454-455` → `:515`) — or a crash between unlink and the next
tick followed by a failed first publish. Alone, C is dead
code against this bug (pre-A, lineage < `T_set` always, so
the guard never fires — §1.2); it ships sequenced after A as
backstop, not as primary. C does not touch the present-local
arm (`:242-261`), the local-delete scan (`:126-152`), or
delete-propagation (`:285-365`).

**Equal-stamp tie-break, stated exactly (spec §2.2).** The
guard above supersedes `newer()`'s tie-break at equal stamps
for tombstoned paths in the absent-local arm: when
`r.UpdatedAt == le.UpdatedAt`, `!r.UpdatedAt.After(le.UpdatedAt)`
is true, so a tombstoned path honors dead for **any** bytes —
including different-bytes rows at the equal stamp — whereas
today `newer()`'s PeerID/SHA tie-breaks would let a
different-bytes equal-stamp row revive. Rows strictly after
the tombstone stamp are unaffected and still revive/pull
through the existing arms. This ADR explicitly ratifies that
equal-stamp supersession (see Amends, retry-1 decision 3);
if ratification had failed, C would drop to the redundant
strictly-before form and A would stand alone (spec §2.2/§6).
As approved (A+C), the time-strict any-bytes form ships.

**(iii) `publish.go` BYTE-IDENTICAL.** The D6 predicate
(`publish.go:150-152`), D4 (`:138-140`), the origin guard
(`:204-212`), marker-skip (`:219-232`) and the 0059 companion
skip (`:248-259`) are untouched — changing *when the note is
stamped*, never the comparisons, is the point of A. The coder
shows an empty `publish.go` diff in evidence (spec §4). Wire
shapes (`Entry`/`Manifest`/`DeletedEntry`, ADR 0054 §Wire-1
freeze), ledger JSON shape, snapshot format/code, node
identity, and Rust (`iroh/`) are unchanged. Sync-internal
tombstone writers `pull.go:145`/`:359` are OUT (unchanged —
their decision-4 stamps are marker/remote-row stamps they
actually kill, not a deletion moment of their own). Flip
writers are unchanged (already now-stamping). No new route,
no API shape change, no depends change (`AGENTS.md` §3).

### 246 non-regression argument (reproduced, spec §2.1)

The D6 predicate itself is **not widened** (see Amends);
retry-4 accepted semantics stand. Under A:

- **Genuine revive (246 five second-deletes):** a revive is
  written after the delete in wall-clock order, so its Set
  stamp `T3` post-dates the deletion wall-time and hence the
  new tombstone stamp `max(T0, T_del) = T_del`. `winner.After(le)`
  stays **true** → D6 still suppresses emission until Apply
  pulls the revive — byte-identical decision to today.
  `TestRevivePendingPullDoesNotEmit` (`delete_stick_test.go:1910`)
  holds unweakened.
- **Never-flipped winner:** the Set stamp `T_set` predates the
  DELETE (the file was published and settled before it could
  be deleted; both live arms settled p1 first), so
  `le = max(T_write, T_delete) = T_delete > T_set` → `After`
  false → marker emitted **first tick**, before that tick's
  Apply can resurrect. Deleted before any publish tick:
  `headWinner` absent (`!ok`) → emits. There is no interleaving
  where `T_set > T_delete` for a settled file.
- **239 revive / C2 same-bytes / second-delete / chain:**
  reviver stamps post-date the deletion (holders suppress,
  then pull); identical re-create written at `T_new > T_del`
  revives, stale replay `@T_set < T_del` honors dead with a
  wider margin; second delete stamps `now >` winner → emits
  (today's equal-stamp emit becomes strict-greater, same
  outcome); receiver-side stamps and chained re-emission are
  unchanged (marker wire stamp still emission-time `now`).
- **Origin-first-row / R-235 quiescence:** A only ever raises
  a tombstone stamp; it mints no Sets or markers by itself
  and does not touch the content loop, guard, or dedup. At
  rest there are no deletes, so no behaviour change.

### Rejected shapes (spec §2.2)

- **Option B — D6 predicate refinement** (suppress only for a
  genuine revive, via winner author/blob discriminators):
  rejected as primary. One line: surgery on the 246-proven
  predicate using a tombstone-author proxy the ledger does
  not record (`LedgerEntry` has no deleter field; on receivers
  `le.PeerID` is the content peer), while migrate's missing
  `BlobHash` forces writer work anyway — negating its only
  advantage over A. Recorded as the fallback if A fails its
  §4 gates on clock-skew grounds (spec §6 OPEN-1), decided
  then with evidence, not preemptively.
- **Rejected without a letter:** lineage-stamped marker
  emission (`doc.del` takes no timestamp — retry-4 spec, Rust
  frozen); reordering Apply before PublishOnce (ADR 087 blast
  radius); suppress-all-tombstone-emission (kills chained
  delete).

## Amends

### ADR 0054 retry-1 decision 4 — stamp meaning, quoted then supplemented

Retry-1 decision 4 (`WP-7-c2-retry1-origin-ledger-spec.md` §3,
the spec behind ADR 0054's 2026-12-17 retry-1 amendment;
carried verbatim in the code comments at `pull.go:133-139`,
`pull.go:351-357`, `handler.go:789-794`) states:

> "**Tombstone lineage = newest stamp killed**, at the two
> `Apply` writers that know it"

> "Lineage advance (WP-7 C2 retry-1, decision 4): stamp the
> tombstone with the newest stamp it kills — the remote row
> for this path in this Apply's manifest when present."

and for the deploy writer specifically:

> "deploy `deleteState` (handler.go:735-742):
> `UpdatedAt := max(e.UpdatedAt, existing ledger row's
> UpdatedAt)` when a row exists."

**Supplement (this ADR), API-delete writers only:** "newest
stamp it kills" now reads, for the three API writers in
Decision (i), **the later of the killed lineage and the
deletion moment** — `max(killed lineage, deletion
wall-time)`. Rationale (spec §2.3(ii)): winner stamps are
Set-times; a lineage-only tombstone stamp is beaten by the
deleted file's own Set stamp every tick (602/603 quoted
arithmetic above), so the lineage-only reading of decision 4
cannot express "kills everything up to now" for a file this
peer itself published. The two sync-internal `Apply` writers
(`pull.go:145` local-delete scan, `pull.go:359`
delete-propagation) keep decision 4's original meaning
**unchanged**: they stamp the newest remote-row/marker stamp
they actually kill, they perform no API deletion, and
re-stamping them with a local wall-time `now` would advance
an already-deleted row's lineage toward a pending revive —
the exact trap decision 4 fences ("The scan must **not**
advance lineage of already-deleted rows from `m`").
Every other clause of decision 4 (only rows this writer
tombstones advance; already-deleted rows keep lineage)
stands. Editing the retry-1 spec or 0054 in place was
rejected, mirroring 0059: it would rewrite the accepted
record; this supplemental ADR is the honest amendment trail.
Every other clause of 0054 stands, including the §Wire-1
freeze and the retry-1 lineage predicate for the
delete-propagation receiver arm.

### ADR 0054 retry-1 decision 3 — equal-stamp tie-break, quoted then supplemented

Retry-1 decision 3 (same spec §3; code comment
`pull.go:193-201`) states:

> "drop the `newer()` PeerID/SHA tie-breaks **for the
> same-bytes arm only** (different-bytes keeps full `newer()`
> at :166)"

> "the different-bytes arm below keeps full newer()."

**Supplement (this ADR, absent-local arm only):** the
Decision-(ii) time-strict any-bytes guard supersedes
`newer()`'s tie-break **at equal stamps for tombstoned
paths**: `r.UpdatedAt == le.UpdatedAt` with different bytes
now honors dead in the absent-local arm, instead of
reviving via PeerID/SHA tie-break. This contradicts decision
3 only at that equal-stamp edge (spec §2.2) and is ratified
explicitly here — the alternative (C dropped to
strictly-before; A alone) was the fallback if ratification
failed, and did not happen (operator approved A+C). Decision
3's same-bytes time-strict form, its cross-hash-domain
justification, and truth-table a–g outcomes are otherwise
unchanged; a different-bytes row *strictly after* the
tombstone stamp still revives through the existing arms.
The present-local arm and delete-propagation keep full
`newer()` semantics, untouched.

### Retry-4 D6 predicate — NOT widened (semantics stand)

Retry-4 (accepted semantics shipped under ADR 0054-as-amended
with `GATE_NEEDED: no`, spec 247) decided D6 verbatim:

> "D6 (retry-4): revive pending pull — head winner is content
> NEWER than the tombstone lineage: the file is absent only
> because Apply (later this round) has not pulled it yet.
> Emitting now stamps a fresh marker past the revive row and
> poisons the mesh (tester 246 five second-deletes)."
> `if w, ok := headWinner[path]; ok && le.Deleted && w.UpdatedAt.After(le.UpdatedAt) { continue }`

with the semantics that genuine first emission (winner ==
deleted content @ lineage, `After` false) still emits,
revive-pending-pull (winner `T3 > T0`) is suppressed, and
re-delete after a settled revive (lineage == winner stamp)
emits a fresh marker. **This ADR changes none of that.** The
D6 predicate, D4, the D1 receiver predicate, the origin
gate, C2 strictly-newer-revive semantics, and the marker wire
stamp (emission-time `now`) are all byte-identical after this
ADR. What changes is only what the three API writers write
into `le.UpdatedAt` before D6 ever compares against it — so
the premise D6 was written against ("winner == deleted
content @ lineage") stops being false by construction for
never-flipped own-origin files (the Set stamp of the deleted
file's own announcement is now inside the killed set, and a
genuine revive's Set necessarily post-dates the deletion
wall-time — §246 argument above). 0059's deferral stands
honoured: "if G-B2 proves D6 suppression live, that fix is
its own … decision or a new ADR" — this is that ADR.

### What is explicitly NOT widened

D6/D4 predicates, D1 receiver predicate, origin gate, C2
strictly-newer-revive semantics (except the equal-stamp
absent-local edge ratified above), marker wire stamp,
sync-internal tombstone writers (`pull.go:145`/`:359`), flip
writers, wire shapes, ledger JSON shape, snapshot
format/code, node identity, Rust (`iroh/`), route tables, API
shapes. The deep fix — doc-row Set stamps as lineage
(amendment §6.2 / R6, Rust + wire) — remains open and is not
retired by this ADR; A works around the poison class at the
tombstone writers (spec §6 OPEN-5).

## Consequences

- **Plain deletes propagate like post-edit deletes.** Delete
  a never-flipped own-origin file on any peer → marker within
  ~a tick, holders' copies and ledger rows gone within ≤90s
  (gate G-B2′), the same behaviour 603 T3 already showed for
  the post-flip shape. Stack-remove propagation (incl.
  `compose.yaml` residue) rides the same fix; no new buttons,
  routes, or screens.
- **Clock-skew residual, honestly stated (spec §6 OPEN-1).**
  A's suppression margin is wall-clock order: a genuine
  revive's Set must post-date the deletion wall-time. If the
  deleting peer's clock is far ahead of a reviver peer's
  behind-clock, the deletion stamp `now` could sit past the
  genuine revive's Set and D6 would emit past it — re-opening
  the 246 poison for that revive. This is the same clock-skew
  class the whole fleet already assumes away (peers are
  NTP/time-synced in practice; every lineage compare in
  0054/0059 already trusts wall-clock order). No skew test
  arm is fenced here; if G-B2′/R-246 ever fail on
  skew-shaped evidence, the fallback is Option B (§2.2),
  decided by PM then, with evidence — not preemptively.
- **Pre-fix stuck rows heal by re-delete.** Tombstones
  written pre-fix keep lineage stamps and remain
  suppressible/resurrectible until re-deleted once post-fix
  (new stamp) — operator/tester cleanup note, no migration
  tool (spec §5, §6 OPEN-2). Legacy `BlobHash`-empty
  tombstones (pre-0050 rows, old migrate rows) keep the
  existing pull fallback path unchanged; new migrate rows
  carry `BlobHash` (§6 OPEN-4).
- **Mixed fleet:** old side is exactly today's behaviour
  (lineage-stamped tombstones, same D6 suppression, same
  resurrection shape) — no fork, no failure, no wire change
  to reject. New-side tombstone rows stamped `max(lineage,
  now)` remain valid under old code (§ Rollback). Rolling
  upgrade converges at the speed of the upgraded deleter.
- **Rollback = revert the coder commit(s) only** (Tier-1
  rebuild). No wire, ledger-shape, or doc-head migration
  exists to unwind: markers emitted under A are ordinary
  ADR 0050/0054 markers, and tombstone rows stamped
  `max(lineage, now)` remain *valid* under reverted code —
  a now-stamp only makes D6/pull comparisons more
  conservative in the safe direction (emission and
  honored-dead still fire correctly; the stamp is merely
  weaker in effect, never invalid). Reverting returns to
  the §1 behaviour (never-flipped deletes silently
  resurrect): **emergency stop only, never a ship state**
  (spec §5). A revert commit cites this ADR; 0060 stays
  accepted-on-record even if its code reverts (0058/0059
  precedent).

## Writer-test contract (spec §3.2 — recorded, not weakened)

`TestDeleteStatePreservesAdvancedLineage` (`remove_test.go`)
today asserts the deploy tombstone `== T2` (advanced lineage).
Post-A the contract becomes `== max(T2, deleteNow)` in shape:
in the test's real-clock harness `deleteNow > T2`, so the
assertion is `>= T2 && Deleted && BlobHash carried`, plus a
fake-relative arm in sync tests pinning the exact max. The
coder records the contract change in the test comment citing
this ADR — a silent expectation edit is a STOP. This is a
contract *change* (the stamp meaning this ADR amends), not a
weakening: the superseded expectation is replaced by strictly
stronger assertions (lineage preserved as a floor, deletion
moment carried, `Deleted` and `BlobHash` intact). Migrate
gains a stamp+`BlobHash` arm (none exists today); stackfiles
gains a writer-stamp arm (§4).

## Coder fence (spec §3.1, pointer)

IN: `internal/stackfiles/writes.go` (`tombstoneDeleted` only),
`internal/deploy/handler.go` (`deleteState` only),
`internal/migrate/orchestrate.go` (`deleteLocalState` only),
`internal/sync/pull.go` (Option C absent-local guard only),
same-package `*_test.go` (§4 arms + §3.2 contract), and this
ADR + decisions README index row (accepted before the coder
touches writers). OUT: `publish.go` (all — byte-identical,
empty diff quoted), `doc.go`, `sync.go` types, `iroh/`,
`pull.go` scan/present-local/propagation/refresh, flip
writers, `cmd/peer/main.go`, route tables, API shapes.

## Acceptance gates (pointer)

Acceptance is spec §4
(`docs/work-packages/WP-7-d6-tombstone-spec.md` §4), not
restated here: **G-B2′** (never-flipped delete propagates
≤90s: dev marker row + `deleted:true` @ DELETE wall-time
quoted, p1/p2 files gone AND ledger `deleted:true`, polls at
+35s/+90s), **G-B′** (603 post-flip shape stands), **G-residue**
(stack-remove: `compose.yaml` gone on holders ≤90s with
`deleted:true`; per-peer files-API DELETE of `compose.yaml`
quoted 409 expected, no `rm`), regression arms **R-246**,
**R-239**, **R-C2** (incl. the new equal-stamp
different-bytes arm pinning this ADR's ratified supersession),
**R-second-delete**, **R-origin-first-row**, **R-235**,
**R-first-emission**, **R-chain**, new RED-first unit arms
(writer-integrated emission + per-writer stamps incl. migrate
`BlobHash` + 246-shape control), Layer 1 7/0, `scripts/dev
check` EXIT:0, gen:check clean, `publish.go` diff empty.
Settled rule: two consecutive 5s polls identical with all
required paths present + sha match; no gate passes on unit
evidence alone where a live arm exists. Coder is briefed
only after this ADR is accepted (AGENTS.md §3/§7 gate);
push/tag/image stay operator-gated (§6).
