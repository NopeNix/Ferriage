# WP-7 — D6 tombstone emission/persistence hunt (planner spec, session 605)

> Read-only planner slice. No code edits, no fleet mutations, no API
> writes/deletes (code reads + coder-602/tester-603 evidence logs
> only). Evidence: `/tmp/wp7-evidence/d6-planner/` (00-head.txt,
> 01-publish-d6-arm.txt, 02-pull-arms.txt, 03-tombstone-writers.txt,
> 04-stamp-arithmetic.txt, 05-regression-catalogue.txt,
> 06-compose-residue.txt, SUMMARY.txt).
> Ground inputs: amendment spec
> `WP-7-publish-origin-amendment-spec.md` §3.4 + §4 G-B2 (session
> 599, frozen); ADR 0054 incl. retry-1 amendment (session 237) and
> the retry-4 emission-race spec (`WP-7-f1-retry4-emission-race-spec.md`,
> session 247, tester-246 five-second-deletes catalogue); coder-602
> SUMMARY OPEN-3; tester-603 SUMMARY T4; code at HEAD `97aa0cc`
> (pushed, ahead0). HANDOVER carried OPENs (1) D6 first, (2)
> `compose.yaml` residue rides D6.

## §0 Operator packet (plain words — PM presents this BEFORE any coder)

**The one-sentence problem.** Deleting a file on one computer does
not delete the copies on the other computers: you delete it, the
screen says it is gone, but within a minute the file quietly comes
back on the computer you deleted it from, and the copies on the
other computers never leave. (This was proven twice, independently,
on the dev fleet — sessions 602 and 603 — with timestamps quoted in
§1. It is *not* proven broken on your real stacks yet only because
nobody has tried this exact delete there; the mechanism is in the
shared sync code, so assume it is broken everywhere until fixed.)

**Why, in everyday words.** Every file carries two stamps: when its
contents were last changed, and when the sync system last
*announced* it to the mesh. Those are usually seconds apart. When
you delete a file, the computer stamps the deletion note with the
*contents* stamp — "this kills the version from 15:00:46". But the
mesh announcement the other computers see is stamped *later*
(15:01:04), because announcing happens on the next sync round. On
every following round, the deleting computer compares the two
stamps, decides "the mesh version looks newer than my deletion
note — there must be a fresh copy on its way to me that I should
accept", and does nothing. The fresh copy never comes; it is the
file's own original announcement. Meanwhile the same round's pull
fetches that announcement back, un-deletes the file locally, and
from then on the computer has a live file again and forgets it ever
deleted anything. Files that arrived from *another* computer don't
hit this: their contents stamp and announcement stamp are the same
(the copy is stamped with the announcement it arrived by), so the
comparison comes out equal and the deletion goes through — which
is exactly why the post-edit delete in session 603 worked in 20
seconds while the plain delete never did.

**What the fix changes.** Three small delete paths (delete one
file, remove a stack, migrate-away cleanup) currently stamp the
deletion note with the killed contents' stamp. The fix stamps it
with **the later of the contents stamp and the moment you actually
deleted** — "this kills everything up to now". That is what
everyone already assumes the stamp means. The mesh announcement of
the deletion, the wire format, and every other computer's behaviour
stay byte-identical. A deliberate *re-create* of the same file
after deleting it still wins (its stamp is even later), and a
genuine fresh edit made by someone else after your delete still
wins over your deletion — the existing protections against stale
copies overwriting fresh work are untouched. A small second guard
on the receiving side (see §1.3) is included as a backstop so a
failed announcement on the delete round can never resurrect the
file locally.

**What you will see.** Delete a file on any computer → the
deletion announcement appears within about a minute → the copies
on the other computers disappear within ~90 seconds, ledger
included — the same behaviour the post-edit delete already showed
in session 603. Stack removal (the `compose.yaml` residue in
§3.3) propagates the same way; no new buttons, no new screens.

**The pain / tradeoff.** The deletion note's stamp changes meaning
slightly: from "stamp of the contents killed" to "newest moment
this deletion kills" (the later of the two — never earlier than
today, so nothing already deleted can come back). This touches
the exact machinery that stops stale copies overwriting fresh
work (the 235/239/246 incidents), so the design is deliberately
the boring one: it changes *when the note is stamped*, never the
comparisons, the announcement, or the wire. One honest residual:
if a computer's clock is far ahead of the others, a deletion
stamped "now" there could look newer than a genuine re-create
stamped by a behind-clock computer — the same clock-skew class
the whole system already assumes away (fleet peers are
time-synced; §6 OPEN-1).

**PM/planner recommendation.** Approve Option A (re-stamp the
three deletion writers) plus the Option C backstop guard, under a
new short ADR 0060 accepted before the coder starts (§2.3). Reject
Option B (smarter comparison) for the reasons in §2.2.

**Reversible?** Yes, in code (revert the coder commits). No wire,
ledger-shape, or doc-head change, so mixed-version fleets keep
working and rows written by the fixed code remain valid under the
old code (§5). Files already stuck undeleted by this bug heal by
deleting them once more after the fix lands.

**ADR needed?** **Yes — new ADR 0060, accepted before the coder
starts.** ADR 0054's retry-4 D6 semantics stay untouched, but the
stamp *meaning* at the deletion writers was itself a decided
semantic (retry-1 decision 4: "stamp the tombstone with the newest
stamp it kills", pinned by tests) — changing it to "…or the
deletion moment, whichever is later" is a decision change that
must be argued on the record, not smuggled into a code fix (§2.3).

---

## §1 Ground truth — both halves pinned in code, stamps quoted

All citations verified by reading HEAD `97aa0cc`. Evidence excerpts:
`01-publish-d6-arm.txt`, `02-pull-arms.txt`, `03-tombstone-writers.txt`,
`04-stamp-arithmetic.txt`.

### 1.0 The cast (one tick, three actors)

Per tick, `PublishWithTracker` (`publish.go:378ff`) runs: join →
`PublishOnce` (`:454`) → gated `StartSync` → `SyncOnceDetailed`
(`:515`, i.e. `Apply` per peer). Publish and pull share one
`Ledger` pointer (`cmd/peer/main.go:591` `Ledger: ledger`; handlers
flip rows on the same instance via `loadLedgerBestEffort`,
`stackfiles.go:301-310`). The doc-head winner per path is the LWW
row over all `(author,key)` rows (`publish.go:96-119`); its
`UpdatedAt` is the sidecar **Set time** (`time.UnixMicro(h.UpdatedAtUs)`,
`:110`), never the bytes' lineage. `Backend.Delete`
(`doc.go:59-61` → carrier → `doc.del(self.author)`) takes no
timestamp: the marker wire stamp is emission-time `now`, whatever
the ledger stamp says.

### 1.1 Half (a): emission suppression — D6 compares Set-time to lineage

Deletes-first loop (`publish.go:124-164`). After D4 (`:138-140`,
winner already a marker → skip):

```go
// publish.go:150-152 (D6, retry-4)
if w, ok := headWinner[path]; ok && le.Deleted && w.UpdatedAt.After(le.UpdatedAt) {
    continue
}
```

The comment's designed premise (`:146-149`): "Genuine first
emission (winner == deleted content @ lineage) … keep
`After == false` and still emit." That premise requires
`winner.UpdatedAt == le.UpdatedAt`. It holds in exactly one shape
and fails by construction in the other:

- **Never-flipped own-origin file (the broken shape).** Seed PUT
  writes file mtime + ledger lineage at T_write. The next publish
  tick Sets the doc row at T_set > T_write. API DELETE stamps the
  tombstone `ts = max(info.ModTime(), cur.UpdatedAt)` =
  T_write (`writes.go:540-545`). Head winner stamp = T_set.
  `T_set.After(T_write)` is **true at every tick, forever** →
  `continue` → marker never minted. Measured twice:
  - 603 T4 `gb2f.yaml`: lineage `15:00:46.020161847Z` (seed
    15:00:46Z, ledger pre-delete quoted), winner
    `15:01:04.456059Z` (Set +18.4s), DELETE 15:01:21Z → 204;
    `After` true by 18.44s at +35s and +90s; `deleted=[]`,
    content-only entry both polls.
  - 602 `gb2.yaml`: lineage `14:34:55.67898016Z`, winner
    `14:35:04.411416Z` (+8.73s), DELETE 14:35:16Z; same verdict.
- **Post-flip / pulled copy (the working shape, 603 T3).** PUT on
  p1 14:57:18Z flips p1's ledger stamp (`reauthorAfterWrite`,
  `writes.go:115-126`, `max(mtime, now)` = `14:57:18.609768036Z`);
  p1's doc Set lands `14:57:41.644565Z`. Dev pulls it: disk mtime
  := row stamp (`pullOne` Chtimes, `pull.go:448`) and ledger :=
  row stamp verbatim (`pull.go:261`), both
  `14:57:41.644565Z`. DELETE on dev 15:00:24Z stamps
  `max(mtime, cur)` = `14:57:41.644565Z` — **exactly equal** to
  the head winner. `After` false → emission first tick → marker
  `15:00:34.416256Z`, p1/p2 gone in 20.5s, dev ledger
  `deleted:true @14:57:41.644565Z` (all quoted in 603 T3).

**Discriminator, one sentence:** equality holds iff the deleted
copy arrived by pull (mtime and ledger both inherit the winner's
Set stamp); for an own-origin never-flipped file the winner stamp
is the deleter's own later Set, so D6 misreads its own publish
tick as a revive pending pull — the same Set-time≠lineage poison
class as the 598 companion (§1.2 of the amendment), one loop
earlier. The companion skip (`publish.go:248-259`) sits in the
content loop *after* deletes-first and cannot help: the file is
absent, so only the deletes loop sees this path.

### 1.2 Half (b): ledger resurrection — no guard survives the stamp gap

Same tick, after the suppressed `PublishOnce`, `Apply`
(`pull.go:515` round order) pulls a peer manifest still carrying
the content row `@T_set`. The file is absent locally, so the
absent-local arm (`pull.go:160-231`) runs. Its only tombstone
guards, both keyed on the same poisoned gap:

1. `:202` same-bytes honored-dead requires
   `!r.UpdatedAt.After(le.UpdatedAt)` — false here
   (`T_set > T_write`), does not fire. (Bytes *are* identical;
   only the stamp moved.)
2. `:209` stale guard `!newer(r, lineage)` — `newer()` (`:51-59`)
   sees a strictly later time → true, does not fire.

Fallthrough: `pullOne` (`:217`, writes bytes, Chtimes to
`r.UpdatedAt` `:448`) + ledger write (`:230`)

```go
ledger.Entries[r.Path] = LedgerEntry{UpdatedAt: r.UpdatedAt, PeerID: r.PeerID,
    OriginID: originOfEntry(r, m.PeerID), SHA256: r.SHA256, BlobHash: r.BlobHash}
```

`Deleted` zero-value **false**; `originOfEntry` (`:408-413`)
resolves `r.OriginID` = deleter itself (dev `c3e30701…`), so the
resurrected row reads as legitimate own-origin content. Quoted at
+35s/+90s in both arms: dev ledger `deleted:false
@15:01:04.456059Z` (603) / `@14:35:04.411416Z` (602) — the winner
stamp carried verbatim, real sha256 replaced by the blake3-domain
placeholder (the known `SHA256` wart, orthogonal). Next tick the
file is present (`localByPath` hit, `publish.go:125`) → deletes
loop skips the path forever. The resurrection is **permanent**,
not a one-tick race: tombstone, emission opportunity, and head
marker all die together. The present-local arm (`:242-261`,
identical write shape at `:261`) is unreached in this shape (file
absent at pull time) but is the same write if a copy is present.

Why no other guard stops it: the local-delete scan (`:126-152`)
only tombstones `!le.Deleted` rows; delete-propagation
(`:285-365`) needs a `Deleted` marker row, which was never
emitted; origin-clear (`:393-400`) needs a present local file
newer than lineage — after resurrection the row is already
non-deleted, so it never re-fires. Every guard agrees with the
poisoned comparison; there is no second opinion in the code.

### 1.3 The three API-delete writers (stamp divergence)

| Writer | Stamp today | BlobHash | Evidence |
|---|---|---|---|
| stackfiles `tombstoneDeleted` (`writes.go:529-567`) | `max(info.ModTime(), cur.UpdatedAt)` (`:540-545`) | copied from `cur.BlobHash` (`:558-561`) | live ledger since 598 |
| deploy `deleteState` (`handler.go:783-816`) | `max(e.UpdatedAt, cur.UpdatedAt)` (`:795-798`) | `e.BlobHash` (`:805`) | live ledger since 598; max() pinned by `remove_test.go` `TestDeleteStatePreservesAdvancedLineage` |
| migrate `deleteLocalState` (`orchestrate.go:777-818`) | plain `e.UpdatedAt` = file mtime (`:798`) — **no max with `cur`** | **omitted** (`:796-802`, empty) | amendment §3.4 noted; test pins only stopped-marker clearing |

All three stamp *lineage only* — none includes the deletion wall
time, which is the missing term in §1.1/§1.2. The two sync-internal
`Deleted:true` writers are **not** in this set and must not be
re-stamped: the local-delete scan (`pull.go:140-151`, advances to
the newest remote row it kills) and the delete-propagation
receiver (`pull.go:358-365`, `markerAt`). Retry-1 decision 4
pinned those semantics deliberately (`pull.go:133-139`,
`:351-357` comments); Option A touches only the three API writers
above (§2.1). Flip writers (`reauthorAfterWrite` `writes.go:106ff`
and its compose twin) already stamp `max(mtime, now)` — the
pattern Option A mirrors.

### 1.4 What is NOT the mechanism (ruled out)

- D4 (`publish.go:138-140`): winner is content, not marker — the
  D4 arm never fires here (603 heads quote `entries=[content]`,
  `deleted=[]`).
- Content-loop guard/companion (`:204-212`, `:248-259`): file
  absent on dev after unlink; loop never sees the path.
- Receiver origin gate (ADR 0012/D1 `pull.go:343`): no marker
  exists to gate on; holders simply never receive a delete.
- Per-peer refusal (adopted/409): plain stackfile DELETE returned
  204 on dev in both arms; the `compose.yaml` 409 route is a
  separate cleanup affordance gap (§3.3), not this bug.

---

## §2 Decision — re-stamp the writers (A), backstop the pull (C)

### 2.1 Primary design: Option A — tombstones stamped at deletion time

**Change:** in all three API-delete writers (§1.3), stamp
`ts = max(<today's lineage stamp>, time.Now().UTC())`, and in
migrate also carry `BlobHash: e.BlobHash` (aligning the third
writer with the other two, closing the §1.3 divergence). Nothing
else in those functions changes: same rows, same hashes, same
unlink/RemoveAll order (tombstone-first discipline unchanged).

Why this is the 246-safe shape — walk the catalogue:

- **246 five second-deletes (D4+D6 must not regress).** Holder H
  applied a delete at wall-time T_del with tombstone lineage T0;
  post-A its stamp is `max(T0, T_del) = T_del`. A genuine revive
  is *written after* the delete in wall-clock order, so its Set
  stamp T3 > T_del, hence `winner.After(le)` stays **true** and
  D6 still suppresses H's emission until Apply pulls v2 —
  byte-identical decision to today. The poison case required
  emitting *past* a revive row; A cannot cause that because the
  revive row is necessarily stamped after the deletion it
  revives from. `TestRevivePendingPullDoesNotEmit`
  (`delete_stick_test.go:1910`) keeps passing unweakened (§4).
- **Never-flipped delete (the bug).** Winner Set stamp T_set
  predates the DELETE (the file was published and settled before
  it could be deleted — both live arms settled p1 first), so
  `le = max(T_write, T_delete) = T_delete > T_set` →
  `After` false → marker emitted **first tick**, before that
  tick's Apply can resurrect. If the file was deleted before any
  publish tick, headWinner has no row (`!ok`) → emits. There is
  no interleaving where T_set > T_delete for a settled file.
- **239 lineage revive.** Reviver's PUT/Set stamps post-date the
  deletion; holders suppress per above and pull the revive.
  Marker-skip lineage arithmetic (`publish.go:219-232`, ledger
  only raises) untouched.
- **C2 same-bytes identical revive.** Pull arm `:202` is
  unchanged: identical re-create written at T_new > T_del has
  row stamp > `le` → revives; stale replay `@T_set < T_del` →
  honored-dead (now with a wider margin — the guard no longer
  depends on Set-vs-lineage equality). Truth table a–g
  (`delete_stick_test.go:216`) constructs tombstones directly and
  stays green unweakened; writer-integrated arms are added (§4).
- **Tombstone-second-delete sticks (603 T3 shape).** Second
  delete stamps `max(revive lineage, now) = now >` winner →
  emits. Today's equality path (`After` false at equal stamps)
  becomes strict-greater; same outcome.
  `TestRetry1SecondDeleteSticks` (`:406`) unweakened.
- **Origin-first-row / R-235 quiescence.** A only ever raises a
  tombstone stamp; it mints no Sets, no markers by itself, and
  does not touch the content loop, guard, or dedup. At rest there
  are no deletes, so no behaviour change.
- **Chain/multi-hop.** Receiver-side writers (`pull.go:145/:359`)
  unchanged; chained re-emission still stamps the marker at
  emission `now` on the wire. A chained applier's *local*
  tombstone stamp stays its lineage/markerAt per retry-1 — its
  next emission decision is governed by D4/D6 exactly as today
  (winner marker → D4 skip; winner content @ or before its
  lineage → emit).

**Semantic restatement (the ADR point):** for API-delete
tombstones, `LedgerEntry.UpdatedAt` becomes *the newest moment
the tombstone kills* = `max(killed content lineage, deletion
wall-time)`. This is a strict widening of the killed set (never
earlier than today), so no previously-honored delete can become
unhonored; the only newly-killed rows are same-content rows
whose Set stamp falls between lineage and deletion time — i.e.
the deleted file's own announcements, which is the bug.

### 2.2 Options B and C evaluated; rejections

**Option B — D6 predicate refinement** (suppress only for a
genuine revive). Exact discriminators available in the D6 arm:
head-winner `Entry` carries `PeerID=OriginID=author`
(`publish.go:111-112`), `BlobHash=h.Hash` (blake3 domain, `:113`),
Set-time `UpdatedAt` (`:110`); `LedgerEntry` carries
`PeerID/OriginID/SHA256/BlobHash` (`sync.go:380-396`) — but **no
deleter field**: on receivers `le.PeerID` is the *content* peer
(`pull.go:144-151` copies the prior row), so "tombstone author"
can only be proxied by `p.Store.PeerID` (self). The workable B
predicate would be: suppress iff `le.Deleted &&
w.After(le) && !(w.PeerID == self && (le.BlobHash == "" ||
w.BlobHash == le.BlobHash))` — emit when the winner is own-authored
rows of the very bytes killed. It discriminates both live shapes
and is clock-skew-immune. **Rejected** as primary, one line: it
performs surgery on the 246-proven predicate using an author
proxy the ledger does not record (and a foreign same-bytes
phantom row at the origin would be misread as a revive), while
migrate's missing `BlobHash` forces writer work anyway — negating
its only advantage over A. (Recorded as the fallback if A fails
its §4 gates on skew grounds; §6 OPEN-1.)

**Option C — pull-side resurrection guard** (absent-local arm:
content row must not overwrite `deleted:true` when tombstone
stamp ≥ row stamp). **Adopted as sequenced backstop, not primary:**
alone it is dead code against this bug (`le` lineage < `T_set`
always, §1.2 — the guard never fires pre-A, which is why the
brief's "or sequenced A+C if evidence demands" applies). Post-A
it closes the one remaining resurrection path: `PublishOnce`
returns an error on the delete tick (e.g. `Backend.Delete` IPC
failure, `publish.go:161-163`) — the round logs and *still runs
Apply* (`:454-455` → `:515`) — or a crash between unlink and the
next tick followed by a failed first publish. Pin: in the
absent-local arm (`pull.go:161-215`), before the `pullOne`
fallthrough, `if le.Deleted && !r.UpdatedAt.After(le.UpdatedAt)
{ continue }` for **any** bytes (time-strict), generalising the
existing same-bytes `:202` test and superseding `newer()`'s
tie-break at equal stamps for tombstoned paths. That tie-break
supersession contradicts retry-1 decision 3's comment
(`pull.go:193-201`, "different-bytes arm keeps full newer()") at
the equal-stamp edge only — ADR 0060 must ratify it explicitly or
the coder drops C to the redundant strictly-before form and A
stands alone (§4 R-C2 arm must pin whichever form ships). C does
not touch the present-local arm or delete-propagation.

**Rejected without a letter:** lineage-stamped marker emission
(doc.del takes no timestamp — retry-4 spec, Rust frozen);
reordering Apply before PublishOnce (ADR 087 blast radius);
suppress-all-tombstone-emission (kills chained delete).

### 2.3 ADR verdict: new ADR 0060 required, accepted BEFORE coder

ADR 0054-as-amended + retry-4 spec accepted D6's *predicate*
under 0054 without a new ADR (`GATE_NEEDED: no`, spec 247), and
Option A indeed leaves that predicate byte-identical. But A
changes the *meaning* of `LedgerEntry.UpdatedAt` at the three
API writers, which retry-1 decision 4 decided ("stamp the
tombstone with the newest stamp it kills" — `pull.go:133-139`,
deploy `handler.go:788-794`) and C2/deploy tests pin. Shipping A
under 0054 alone would falsify that decision text. **ADR 0060
(short, supplemental) must state:** (i) API-delete tombstone
stamp = `max(killed lineage, deletion wall-time)`, migrate gains
`BlobHash`; (ii) rationale: winner stamps are Set-times, a
lineage-only tombstone stamp is beaten by the deleted file's own
Set stamp every tick (602/603 quoted arithmetic, §1.1); (iii)
the 246 non-regression argument (revive Set post-dates deletion
wall-time, §2.1); (iv) C's equal-stamp tie-break supersession, if
C ships; (v) wire/ledger-shape/snapshot/Rust/identity unchanged.
**Coder is briefed only after 0060 is accepted** (§0 packet pick).

What 0060 must **NOT** widen: D6/D4 predicates, D1 receiver
predicate, origin gate, C2 strictly-newer-revive semantics,
marker wire stamp (emission `now`), sync-internal tombstone
writers (`pull.go:145/:359`), or any wire shape.

---

## §3 Exact fence (IN / OUT) + fold-ins

### 3.1 Coder fence

| IN | Detail |
|---|---|
| `internal/stackfiles/writes.go` | `tombstoneDeleted` (`:529-567`) only: `ts = max(info.ModTime(), cur.UpdatedAt, time.Now().UTC())`. Imports already present (`time` `:30`). |
| `internal/deploy/handler.go` | `deleteState` (`:783-816`) only: `ts = max(e.UpdatedAt, cur.UpdatedAt, now)`. |
| `internal/migrate/orchestrate.go` | `deleteLocalState` (`:777-818`) only: `ts = max(e.UpdatedAt, cur.UpdatedAt, now)` + `BlobHash: e.BlobHash`. |
| `internal/sync/pull.go` | Option C only: absent-local tombstone arm (`:161-215`), time-strict any-bytes guard before `pullOne` fallthrough (§2.2). Nothing else in the file. |
| `internal/sync/publish.go` | **Byte-identical** (D6/D4/guard/companion untouched — the point of A). Coder must show empty diff. |
| `*_test.go` (same packages) | §4 unit arms; deploy `TestDeleteStatePreservesAdvancedLineage` expectation amended to the new contract with ADR cite (not weakened: asserts `== max(T2, deleteNow)` shape per harness clock), migrate stamp+BlobHash arm added (none exists today), stackfiles writer-stamp arm added. |
| `docs/decisions/0060-*.md` + README index | New ADR (§2.3), **accepted before coder touches writers**. |

| OUT (explicit) | Why |
|---|---|
| `publish.go` (all), `doc.go`, `sync.go` types, `iroh/` | A+C need none of them; wire freeze (ADR 0054 §Wire-1). |
| `pull.go:126-152` scan, `:242-261` present-local, `:285-365` propagation, `:378-400` refresh | Retry-1/C2 pinned semantics; C fence is the absent-local arm only. |
| Flip writers (`reauthorAfterWrite` + compose twin) | Already now-stamping; untouched. |
| `cmd/peer/main.go`, route tables, API shapes | No new route (§3.3); shared-ledger wiring already live. |

### 3.2 Writer-test contract change (not a weakening)

`TestDeleteStatePreservesAdvancedLineage` (`remove_test.go`) today
asserts tombstone `== T2` (advanced lineage). Post-A the contract
is `== max(T2, deletionNow)`; in the test's real-clock harness
deletionNow > T2, so the assertion becomes `>= T2 && Deleted &&
BlobHash carried` plus a fake-relative arm in sync tests (§4)
pinning the exact max. The coder records the contract change in
the test comment citing ADR 0060 — a silent expectation edit is a
STOP.

### 3.3 Fold-in: `compose.yaml` residue route — cleanup arm, no new route

Verified route map: stackfiles `DELETE
/stacks/{name}/files/{file...}` (`stackfiles.go:120`) →
`serveDeleteFile` (`writes.go:481`) → `writeTarget` (`:149-153`)
refuses `rel == "compose.yaml"` with 409 `use the compose editor`
before any tombstone; the compose package registers only
GET/PUT `/stacks/{name}/compose` (`compose.go:109-110`) — **no
DELETE arm exists**. Stack-remove (`DELETE /stacks/{name}`,
`handler.go:60`, `remove()` `:735` → `deleteState`) *does*
tombstone `compose.yaml` correctly on the removing peer (603:
dev `deleted:true @14:57:02.502246526Z` quoted) — propagation to
holders then dies of the same D6 stamp gap (holders keep
`deleted:false`, files stand). **Design:** residue is not a
second bug; it is this bug on the stack-remove arm. Cleanup arm =
post-fix stack-remove propagation (§4 G-residue), no `rm`, no
per-peer writes. Explicitly OUT: widening the files API with a
`compose.yaml` DELETE (breaks the compose-ownership rule,
`writes.go:9-10`) and any new compose DELETE route. Tester
cleanup obligation post-fix: stack-remove on dev, then *wait*
(≤90s) for holders — per-peer `DELETE .../files/compose.yaml`
stays 409 by design and must be quoted as expected, not retried
around.

---

## §4 Acceptance gates

Settled rule (tester-593): two consecutive 5s polls identical with
all required paths present + sha match. Live gates on the dev
fleet, Tier-1 `refresh-go`. **No gate passes on unit evidence
alone where a live arm exists** (the 598 lesson). Push/tag/image:
operator-gated, unchanged (§6).

**The §3.4/G-B2 re-proof (the point of the slice):**

- **G-B2′ (never-flipped delete propagates, ≤90s):** fresh file
  seeded on dev, settled on p1/p2 (origin dev quoted), API DELETE
  on dev → 204. Quoted at ≤90s: (i) dev doc head carries the
  marker row (`deleted=[{path, origin dev, @marker stamp}]`,
  entries empty for path); (ii) dev ledger `deleted:true` with
  stamp `== DELETE wall-time` (≥ lineage, quoted — the §2.1
  contract, distinguishing pre-fix lineage stamps); (iii) p1/p2
  files gone AND ledger rows `deleted:true`. Polls at +35s/+90s
  minimum (the 602/603 observation points).
- **G-B′ (post-flip delete still propagates — 603 T3 shape):**
  edit-on-p1 settled all-three, DELETE on dev → marker + files
  gone p1/p2 ≤90s, ledger stamps quoted. Must stay PASS.
- **G-residue (stack-remove propagation):** stack-remove on dev
  for a settled stack → `compose.yaml` (and siblings) gone on
  p1/p2 ≤90s with `deleted:true` rows; per-peer files-API DELETE
  of `compose.yaml` quoted 409 expected (§3.3). No `rm` used.

**Regression arms (unit names pinned, must stay green unweakened
except §3.2):**

- **R-246:** `TestRevivePendingPullDoesNotEmit`
  (`delete_stick_test.go:1910`) + `TestReviveSurvivesHolderReemission`
  (`:1561`) — D6 false-positive arm intact post-A.
- **R-239:** marker-skip lineage (`publish.go:219-232`) via
  `TestPublishOnceMarkerSkipTruthTable` (`:1418`) + full sync
  package green.
- **R-C2:** `TestApplyTombstoneIdenticalRestoreTruthTable`
  (`:216`, a–g) + `TestRetry1EqualStampTieBreakHonoredDead`
  (`:477`); **plus** if C ships, a new equal-stamp
  different-bytes arm pinning the ADR-0060-ratified supersession
  (today's tie-break-revive expectation amended *in the ADR*, not
  silently); if C does not ship, this arm asserts current
  behaviour unchanged.
- **R-second-delete:** `TestRetry1SecondDeleteSticks` (`:406`).
- **R-origin-first-row:** `TestPublishOriginReimportsAgainstForeignWinner`
  (`doc_test.go:241`) + `TestPublishOriginPoisonNoReSet`
  (`publish_origin_test.go:89`, all sub-arms incl. same-blob).
- **R-235/B-never:** D4 arm via `TestChainDeleteHolderReimportDoesNotOutrunMarker`
  (`:1060`); at-rest rounds show no re-Set storm, `cf=0`.
- **R-first-emission:** `TestPublishOnceEmitsDocDeleteForLedgerDeleted`
  (`:702`, empty-head).
- **R-chain:** `TestChainDeletePropagatesMultiHop` (`:753`),
  `TestChainDeleteReOfferStaysDead` (`:831`).
- **New RED-first unit arms (A's own gates):** (1) writer-integrated
  emission: own-origin file, head winner Set stamp strictly
  between lineage and delete-time (the 603 gb2f shape as a unit) →
  `PublishOnce` emits exactly one marker first tick (pre-A: zero,
  every tick); (2) per-writer stamp tests (§3.1) incl. migrate
  `BlobHash`; (3) 246-shape control inside arm (1)'s sibling:
  revive Set *after* delete-time → zero emission (pre/post-A
  identical).
- **Layer 1:** `scripts/test.sh --fast` 7/0; sync package green;
  `scripts/dev check` EXIT:0; gen:check clean (no types touched —
  must stay clean regardless). `publish.go` diff empty (quoted
  `git diff` stat in evidence).

## §5 Rollback

- **Code:** revert the coder commit(s) → Tier-1 rebuild. No wire,
  ledger-shape, or doc-head migration exists to unwind: markers
  emitted under A are ordinary ADR 0050/0054 markers; tombstone
  rows stamped `max(lineage, now)` remain *valid* under reverted
  code (a now-stamp only makes D6/pull comparisons more
  conservative in the safe direction — emission and honored-dead
  both still fire correctly, §2.1 walk). Mixed fleets are safe
  in both directions during rollout.
- **Known-bad state:** reverting returns to the §1 behaviour
  (never-flipped deletes silently resurrect). Emergency stop
  only, never a ship state.
- **Fleet state:** pre-fix stuck tombstones (lineage-stamped,
  file re-pulled present) heal by one re-delete post-fix (new
  stamp) — operator/tester cleanup note, no migration tool.
  ADR 0060 stays accepted-on-record even if code reverts.

## §6 OPENs

1. **Clock skew:** A's suppression margin is wall-clock order
   (revive Set > delete wall-time). A deleter clock far ahead
   could stamp `le` past a genuine revive's Set and re-open the
   246 poison for that revive. Fleet peers are NTP-synced in
   practice; a skew test arm is out of fence. If G-B2′/R-246 ever
   fail on skew-shaped evidence, fallback is Option B (§2.2) —
   PM decides then, with evidence, not preemptively.
2. **Pre-existing stuck rows:** tombstones written pre-fix keep
   lineage stamps and remain suppressible/resurrectible until
   re-deleted (§5). No fleet-wide migration designed; tester
   cleanup obligations (§3.3) cover fixtures.
3. **C tie-break ratification:** decision-3 equal-stamp
   different-bytes tie-break vs C's time-strict guard (§2.2) —
   ADR 0060 ratifies one; coder implements whichever the ADR
   says. If ratification fails, C drops, A stands alone.
4. **Legacy `BlobHash`-empty tombstones** (pre-0050 rows, old
   migrate rows): pull fallback path (`pull.go:188-192` SHA arm)
   unchanged; new migrate rows carry `BlobHash`. Old rows heal
   via re-delete/revive cycles, no migration.
5. **Deep fix remains open:** doc-row Set stamps as lineage
   (amendment §6.2 / R6, Rust+wire) — A works around the poison
   class at the tombstone writers; it does not retire it.
6. **Push state:** HEAD `97aa0cc` pushed ahead0. This spec
   changes nothing about push/tag/image — operator word still
   required (AGENTS.md §6); 0060 + coder + tester ship as one
   slice or not at all.

---

*Planner 605. Evidence: `/tmp/wp7-evidence/d6-planner/` (00-head.txt,
01-publish-d6-arm.txt, 02-pull-arms.txt, 03-tombstone-writers.txt,
04-stamp-arithmetic.txt, 05-regression-catalogue.txt,
06-compose-residue.txt, SUMMARY.txt). No code edited, no fleet
mutated, no commits.*
