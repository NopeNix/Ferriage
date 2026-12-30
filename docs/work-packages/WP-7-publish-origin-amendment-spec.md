# WP-7 — publish-origin sync-side companion amendment (planner spec, session 599)

> Read-only planner slice. No code edits, no fleet mutations (no
> refresh/stop/restart, no PUT/DELETE probes; code reading +
> coder-598 evidence logs only). Evidence:
> `/tmp/wp7-evidence/publishorigin-amend-planner/` (00-head.txt,
> 01-code-pinned-arms.txt, 02-flip-and-stamps.txt, 03-foldins.txt,
> SUMMARY.txt).
> Ground inputs: spec `docs/work-packages/WP-7-publish-origin-spec.md`
> §§1–4 (session 595, frozen in `54d4df6`); ADR 0058 accepted
> 2026-12-30 (`docs/decisions/0058-publish-origin-reauthor.md`);
> coder-598 evidence `/tmp/wp7-evidence/publishorigin-coder598/`
> (SUMMARY.txt, 05-live-run2.log, 05-live-run3.log, 11-live3-stdout.log);
> code at HEAD `fcd3087` (ahead2 over `origin/orchestrator-work`,
> **DO NOT push/rebase/amend** — read-only fork point).
> PM live-spot 2026-12-30 confirms: all peers `init.sql` back to
> dev v1 `72f91dc3`, p1 `cf=0`, rounds advancing — fleet at rest,
> no stuck state to clean before planning.

## §0 Operator packet (plain words — PM presents this BEFORE any coder)

**The one-sentence problem.** The edit-anywhere fix (coder 598)
*records* your edit honestly — the computer you edited on now
correctly says "I'm the new home of this file" — but the sync
queue still holds a stale copy of the old version under the old
home's name, stamped *fresh every round*. When your new version
arrives in the queue, the computer holding the stale copy looks
at the two stamps, sees the stale copy's stamp is newer (it was
re-stamped seconds ago), and keeps the old version. Worse: on
the computer you edited, its own next sync round pulls that same
re-stamped stale copy back over your edit. Your edit vanishes
silently, usually within about a minute, with no error anywhere.
(A third computer that merely *reads* the queue converges fine —
which is why this looked half-fixed in testing.)

**What is broken today, in everyday words.** Edit a file that
was born on another computer, using the Ferriage screens:

- The save appears to work. The file's "home" label correctly
  flips to the computer you used.
- That computer publishes your edit correctly (proven: a third
  computer received it in run2 within seconds).
- The file's *original* home computer never accepts it — its
  disk still shows the old version 90 seconds later, and forever.
- Back on the computer you edited, within ~70 seconds your edit
  is quietly replaced by the old version, and the "home" label
  flips back. The save you made is gone. Nothing logged an
  error; sync counters stayed green throughout.

**Shipping coder 598 as-is would be worse than today's bug.**
Today a wrong-place edit strands *visibly* (the file differs on
that one computer and stays visibly different). With 598 alone,
the edit publishes, looks correct everywhere briefly, then
silently reverts on the editing computer — a data-loss-shaped
surprise with no trace. **598 must not ship without this
companion.** (598 stays as the base; the companion lands on top
— see §2.)

**What you will see if the companion lands.** Exactly what
Option C promised: edit from any screen, it just works. Save on
any computer → that computer becomes the file's home → every
computer converges within ~90 seconds → the home label follows
the last save. The no-silent-revert behaviour is the acceptance
test, not a hope (§4 G-A arm: settle on *all three* computers,
editor included, two consecutive identical polls).

**Tradeoff.** The companion touches the sync engine's publish
step for the first time in this WP — the exact machinery that
stops stale copies from overwriting fresh work (the 235/239
incidents). The design below is deliberately boring: it makes
the publish step *re-stamp less*, never more (§2). It does not
weaken the origin guard, change any wire format, or let raw
disk edits publish. The residual risks are the already-accepted
ones from ADR 0058 (two computers saving the same file at the
same moment → last save wins, loser overwritten).

**PM/planner recommendation.** Approve the companion + a short
supplemental ADR (0059) as one package (§2.3), coder briefed
only after the ADR is accepted. Do not ship 598 alone; do not
partially revert 598 (§2.4).

**Reversible?** Yes, in code (revert the companion commit; rows
already flipped stay flipped, same as 598's own rollback note in
ADR 0058). No migration, no wire change.

**ADR needed?** **Yes — new ADR 0059 (supplemental), accepted
before the coder starts.** ADR 0058's Decision item 6 says the
implementation slice must not touch `pull.go`/`publish.go`/
`doc.go` and that finding them necessary is a STOP back to PM —
this amendment is that STOP, landed honestly. The companion
changes `publish.go`, so it cannot hide inside 0058 (§2.3 quotes
the text and argues it).

---

## §1 Ground truth — both arms pinned in code

All citations verified by reading HEAD `fcd3087` (598 commits
present; `pull.go`/`publish.go`/`doc.go` byte-identical to
`196cbd2` — coder 598 touched none of them, `15-fence-commits.txt`).
Evidence excerpts: `01-code-pinned-arms.txt`, `02-flip-and-stamps.txt`.

### 1.0 The cast (one tick, three actors)

Per tick, `PublishWithTracker` (`publish.go:417-488`) runs:
**join → `PublishOnce` (publish, `:427`) → gated `StartSync` →
`SyncOnceDetailed` (pull, `:488`)**. Publish and pull share one
`Ledger` pointer (`cmd/peer/main.go:591` `Ledger: ledger`;
`Publisher.Ledger` = same instance the API handlers flip).

Manifests both ways are **doc-head projections**, not disk walks:

- Serving side: `docEntriesToManifest` (`doc.go:97-185`) picks,
  per path, the LWW winner over all `(author,key)` head rows —
  `newer()` (`pull.go:51-59`):

  ```go
  func newer(r, l Entry) bool {
      if !r.UpdatedAt.Equal(l.UpdatedAt) { return r.UpdatedAt.After(l.UpdatedAt) }
      if r.PeerID != l.PeerID { return r.PeerID > l.PeerID }
      return r.SHA256 > l.SHA256
  }
  ```

  Winner `UpdatedAt` = the sidecar doc row's `timestamp`
  (`iroh/src/doc.rs:419` `"updated_at_us": e.timestamp()`), i.e.
  **when that row was Set into the doc, not when the bytes were
  written**. `PeerID = OriginID = e.Author` (`doc.go:130-131,155-156`).
- Receiving side: `Apply`'s local entry `l` comes from
  `store.BuildManifest()` (`sync.go:194ff`): `UpdatedAt =
  info.ModTime()` (`sync.go:231`), `PeerID = self`,
  `OriginID = s.originOf(rel)` (ledger map; publish refreshes it
  every round via `SetOrigins`, `publish.go:67-70`).
- `pullOne` (`pull.go:420ff`) writes pulled bytes and preserves
  the origin write-time as mtime: `_ = os.Chtimes(abs,
  r.UpdatedAt, r.UpdatedAt)` (`pull.go:448`). So a *pulled* copy's
  disk mtime == the doc row stamp it was pulled from.

**The one sentence that explains everything below:** doc-row
stamps are *Set times*, and `PublishOnce`'s content dedup
(`publish.go:246`, below) fails to recognise dev's own v1 copy as
already-published once p1's row exists in the head — so dev
re-Sets v1 **every tick**, minting a fresh Set-time stamp each
tick. That fresh stamp is the poison in both arms.

### 1.1 What the 598 flip writes (the stamp entering the fight)

`reauthorAfterWrite` (`writes.go:106ff`, stackfiles) and its
compose twin `reauthorComposeAfterWrite` (`compose.go:566ff`)
write, post-rename, on the *live* ledger:

```go
ts := time.Now().UTC()
if info, err := os.Stat(abs); err == nil && info.ModTime().After(ts) { ts = info.ModTime() }
ledger.Entries[name+"/"+rel] = ferrsync.LedgerEntry{
    Deleted: false, UpdatedAt: ts, PeerID: h.PeerID, OriginID: h.PeerID,
    SHA256: shaHex(newData), BlobHash: blake3Hex(newData),
}
```

i.e. ADR 0058 Decision 1 verbatim: `UpdatedAt = max(file mtime,
handler stamp)`. Measured (run2): flip ledger row
`updated_at 2026-12-30T12:45:27.399284336Z`, `peer_id =
origin_id = 13258f4b…` (p1), `sha256 4eccaeb8…` (v2),
`blob_hash 71dbe626…`. Pre-edit lineage on p1 was
`12:45:14.069504Z` origin dev (the pull stamp of v1).
**Crucially, the flip does NOT stamp the doc.** The doc row for
v2 is minted later by `PublishOnce`'s `Backend.Set`
(`publish.go:249` → `CarrierDocBackend.Set` `doc.go:56` →
sidecar `set_file` `doc.rs:431ff`, `import_file` Copy mode) —
its doc timestamp is that Set's time (µs, sidecar-minted).

Dev's competing row, run2 dev ledger:
`updated_at 2026-12-30T12:45:00.669385545Z`, origin dev,
`sha256 72f91dc3…` (v1) — *unchanged all run* (dev never pulled
anything; its ledger row is the seed PUT's row). The ledger
stamps alone say p1's flip (12:45:27) beats dev's lineage
(12:45:00) by 27s. **The failure is not in ledger stamps. It is
in doc-row Set stamps**, which neither ledger records.

### 1.2 Arm (a) — dev-side refusal: NOT `pull.go:189-209`

Coder 598's SUMMARY hypothesised "same-bytes/time arms
`pull.go:189-209` vs dev lineage 12:45:00Z". **Pinned against
code: wrong family.** `:189-209` is the *absent-local tombstone*
arm (`if !ok { if le.Deleted … }`, `pull.go:160-216`): same-bytes
honour (`:202 if sameBytes && !r.UpdatedAt.After(le.UpdatedAt)`)
plus the `newer(r, lineage)` stale test (`:209`). Dev's row for
this path is **not deleted and the file is present locally**, so
that arm never executes on dev. (Evidence: dev ledger row
`deleted: false` throughout; file present on disk.)

Dev's actual refusal is the **present-local convergence arm**,
`pull.go:233-250`:

```go
if r.BlobHash != "" && r.BlobHash == l.BlobHash { continue }   // :242
if r.SHA256 == l.SHA256 { continue }                            // :245
if !newer(r, l) { continue // local write is newer; keep it }   // :248
```

with `r` = the manifest row dev fetched and `l` = dev's
`BuildManifest` entry. For dev to refuse, `newer(r, l)` must be
false, i.e. `r.UpdatedAt <= l.UpdatedAt` (tie-breaks aside).
`l.UpdatedAt` = dev disk mtime of v1 = **12:45:00.669Z** (seed
PUT stamp; dev never rewrote the file). `r` is the doc-head
*winner* row from p1's served manifest — `docEntriesToManifest`
already chose between p1's v2 row (Set ~12:45:3x, the first
publish tick after the 12:45:27 flip) and dev's own v1 row(s)
in the shared head. Two sub-cases, both refusing:

1. **Poison re-Set (measured mechanism).** Dev's `PublishOnce`
   content loop reaches `init.sql`: ledger origin = self → guard
   passes (`publish.go:209`); marker-skip inapplicable (winner
   is content); dedup at `:246`:

   ```go
   if winner, ok := headWinner[e.Path]; ok && winner.BlobHash == blob && winner.PeerID == p.Store.PeerID {
       continue
   }
   ```

   `headWinner` is the LWW winner over the *whole* head
   (`publish.go:97-118`). Once p1's v2 row is the head winner,
   `winner.BlobHash (v2) != blob (v1)` → dedup misses → dev
   `Backend.Set`s v1 again (`:249`), minting a **fresh doc
   timestamp (now)** under author=dev. Next tick dev re-Sets
   again (winner is still v2-or-fresh-v1 alternating; whenever
   the fresh v1 stamp wins the projection, dedup at `:246`
   *does* hit — `winner.BlobHash == blob && winner.PeerID ==
   self` — and dev pauses until p1's next re-Set… but p1 does
   not re-Set every tick: p1's dedup hits once its own v2 row
   wins its head, so p1 Sets once, dev Sets repeatedly whenever
   p1's row stops being dev's head winner). Net effect either
   way: **the served head winner for `init.sql` alternates
   between "v2 @ flip+ε" and "v1 @ now"**, and dev's pull sees
   whichever the projection picked at fetch time.
2. Whichever row dev fetches, dev refuses it:
   - If fetched `r` = fresh v1 (author dev): `:242` blob-equal
     → converged no-op `continue`. Dev keeps v1. (This is the
     steady state PM spot-checked: dev v1 forever, `cf=0`.)
   - If fetched `r` = p1 v2 @ ~12:45:3x: `newer(r, l)` compares
     `r.UpdatedAt` (~12:45:3x) vs `l.UpdatedAt` (**12:45:00.669Z**,
     dev's *disk mtime*) → v2 is newer → dev **would pull**.
     Run2 proves this branch is reachable — p2 pulled exactly
     that row (`P2 CONTROL CONVERGED? True elapsed 0.1`, origin
     `13258f4b…`). Dev never got a clean shot at it because in
     dev's fetches the projection winner was the poisoned fresh
     v1 (sub-case 1) — dev's own re-Set lands between p1's Set
     and dev's next manifest fetch (same tick order:
     `PublishOnce` at `:427` runs *before* `SyncOnceDetailed`
     at `:488` on the same peer). Run3 (p2 also failed) is the
     same race lost one tick later, before p1's revert (§1.3)
     removed the v2 row from contention entirely.

**Arm (a) verdict:** the refusing predicate is `pull.go:242`
(blob-equal continue) fed by `doc.go:97ff` projection winner =
dev's perpetually re-Set v1 row. The *cause* is upstream in
`publish.go:246-249`: the content dedup only suppresses a Set
when the head winner is *my own same-blob row*; when a foreign
newer row wins the head, an origin peer with older bytes
**re-publishes its stale bytes under a fresh stamp every time
the winner flips away from it**. There is no origin-equality
precondition in `Apply` at all (`newer()` is origin-blind,
`pull.go:51-59` — `OriginID` is never consulted in the
present-local arm); the origin guard lives only in publish
(`publish.go:204-212`), and on dev it *passes* (dev is origin),
which is precisely what licenses the poison re-Set.

Stamp arithmetic (run2, all Z):
seed v1 PUT 12:45:00 (dev ledger `12:45:00.669`, dev disk mtime
same) → p1 pull stamps lineage `12:45:14.069` → flip
`12:45:27.399` (p1 ledger) → p1 Set ~12:45:3x (doc, µs) →
dev re-Set v1 at its next publish tick, stamp = that tick's
now (≥12:45:57 poll boundary…) → every subsequent dev fetch:
winner v1@now (newer than p1's v2@12:45:3x) → `:242` continue.
90s window = ~3 ticks (30s interval) — three poison shots,
zero clean v2 fetches. Matches run2 (`dev sha stays 72f91dc3`
at every poll 0.0–75.1s) and run3 (wider 42s seed settle → tick
phase shifted; p2 lost the race too).

### 1.3 Arm (b) — p1-side re-imposition: present-local arm, origin-blind `newer()`

Run3 measured the revert: p1 ledger flipped at
`13:00:27.799085653Z` (origin p1, v2 `4eccaeb8`); by
`13:01:40.678738Z` p1's ledger row is origin dev again and disk
is v1 `72f91dc3` (cleanup ledger dump, 11-live3-stdout.log).
~73s ≈ 2 ticks. The writing arm is the same present-local arm,
this time on p1, `pull.go:248-261`:

```go
if !newer(r, l) { continue }                                    // :248
if err := pullOne(ctx, store, fetch, base, r); err != nil { … } // :251
stats.FilesPulled++; stats.BytesPulled += r.Size                // :259-260
ledger.Entries[r.Path] = LedgerEntry{UpdatedAt: r.UpdatedAt, PeerID: r.PeerID,
    OriginID: originOfEntry(r, m.PeerID), SHA256: r.SHA256, BlobHash: r.BlobHash} // :261
```

Sequence on p1 (flip state: disk v2 mtime ≈12:45:27/13:00:27;
ledger row origin=self, `UpdatedAt` = flip stamp; **ledger
`UpdatedAt` is never consulted in this arm** — `l` is the
disk-walk entry, `l.UpdatedAt = info.ModTime()`, `sync.go:231`):

1. Tick N: `PublishOnce` — guard passes (origin=self), dedup
   misses only if head winner isn't own-v2 → Sets v2 (doc stamp
   = now). Good.
2. Tick N pull (same tick, `:488`): fetches dev's manifest.
   Projection winner = dev's poisoned fresh v1 row
   (`r.UpdatedAt` = dev's latest re-Set time on tick N, *after*
   p1's tick-N publish in wall-clock terms only if dev's tick
   phase lands later — with 30s ticks and fleet phase skew this
   is a coin flip per tick, which is exactly the run2-vs-run3
   difference: run2 p1 survived the 90s window, run3 p1 did not).
   `newer(r, l)`: `r.UpdatedAt` (fresh, ~13:01:1x) >
   `l.UpdatedAt` (v2 disk mtime 13:00:27) → **true**.
3. `pullOne` overwrites disk with v1 bytes and
   `os.Chtimes(abs, r.UpdatedAt, r.UpdatedAt)` (`:448`) — disk
   mtime becomes the poison stamp. Ledger write `:261`:
   `OriginID = originOfEntry(r, m.PeerID)` = dev (manifest row
   `OriginID = e.Author` = dev, `doc.go:156`). **Flip erased.**
4. Tick N+1 publish: ledger origin now dev ≠ self → guard
   `continue`s forever (`publish.go:209`). p1's v2 doc row
   still exists in the head but is never re-Set (dedup would
   hit anyway: p1's head winner is now the fresh v1), and the
   projection winner is v1@13:01:40 — matching the measured
   revert ledger stamp `13:01:40.678738Z` exactly (that is
   `r.UpdatedAt` carried verbatim by `:261`).

**Why doesn't `newer()` protect the flip?** Three compounding
reasons, all code-verifiable:

- **Origin-blind:** `newer()` (`pull.go:51-59`) compares only
  `(UpdatedAt, PeerID, SHA256)`. `r.OriginID`/`l.OriginID` are
  never inputs. A self-origin row gets no defence.
- **Wrong local stamp:** the comparison is manifest-row vs
  **disk mtime** (`l.UpdatedAt = info.ModTime()`,
  `sync.go:231`), not vs ledger `UpdatedAt`. The flip writes
  its stamp only to the ledger (`writes.go:106ff`); the disk
  mtime is the PUT's rename time (~same value here, but the
  *poison* stamp is generated after it, so even a perfect
  ledger-aware compare loses — see §2 rejected shape R3).
- **Poison stamp generation:** `r.UpdatedAt` is a doc *Set*
  time minted by dev's re-Set (`publish.go:249`), not dev's
  ledger lineage (12:45:00.669 / 12:59:45.429 in runs 2/3).
  The ledger lineage never reaches the wire; the wire stamp
  is always ≥ the last Set. Any stamp-comparison defence
  against a peer that re-Sets every tick is unwinnable —
  **the fix must stop the re-Set, not win the comparison.**

### 1.4 What is NOT the mechanism (ruled out)

- `pull.go:189-209` tombstone arms: dev row non-deleted,
  file present — unreachable here (§1.2).
- Absent-local ledger write `:230`: same write shape as `:261`
  but unreachable (file present on both peers throughout).
- §592 per-entry failure collection (`pull.go:217-227,251-258`):
  no `PullFailures` in run2/run3 (`cf=0` throughout; SUMMARY
  quotes rounds advancing) — pulls *succeeded* with v1 bytes.
  The poison is a successful pull of the wrong winner.
- Delete-propagation arm (`pull.go:285ff`, mtime guard `:293`):
  path present in every manifest; never fires here.
- Refresh-pass (`pull.go:378ff`, `!ok` arm): all rows exist.

---

## §2 Decision — the minimal sync-side companion

### 2.1 Primary design: content-winner lineage skip in `PublishOnce` (publish.go only)

**One change, one file, one arm.** In `PublishOnce`'s content
loop (`publish.go:200-249`), after the existing D2.2 marker-skip
(`:219-232`) and before the `Backend.Set` (`:249`), add a
**content-winner lineage skip** mirroring the marker-skip's
lineage arithmetic (`:220-228`):

> If a head winner exists for this path, is **not** a marker,
> and is **newer than this peer's lineage** for the path —
> lineage = `max(e.MTime, e.UpdatedAt, ledger.UpdatedAt)`
> (same three-way max as `:220-228`, ledger row optional) —
> then `continue` (do not Set). I.e.: *never re-publish bytes
> the head has already superseded.*

Applied to the measured case on dev: head winner = p1 v2 @
~12:45:3x; dev lineage = max(disk mtime 12:45:00.669, ledger
12:45:00.669) = 12:45:00.669; winner is newer → dev **skips the
Set**. No poison stamp is minted. The projection winner stays
p1's v2; dev's next pull fetches v2@12:45:3x, `newer(r,l)` vs
`l.UpdatedAt` 12:45:00.669 → true → dev pulls v2, ledger write
`:261` records origin p1 (`originOfEntry`). Arm (a) dies at the
source. On p1: dev never re-Sets, so no fresh v1 row ever
appears; p1's pull sees winner = own v2 (`:242` blob-equal
continue) or dev's *original* v1 row @ seed Set time
(12:45:0x < flip 12:45:27 → `newer()` false → `:248` continue).
Arm (b) dies with it. **No `pull.go` change is needed** — the
existing origin-blind `newer()` becomes harmless once nobody
mints fresh stamps for stale bytes. This is the key insight
the brief's candidate shapes missed: both arms are one arm
(poison re-Set) observed from two sides.

Why this shape is the 239-safe one: it only ever *suppresses*
a Set. It cannot mint a stamp, cannot re-author, cannot
overwrite a ledger row. The 235/239/243 catalogue is entirely
about *minting/setting* past a marker or a revive; a skip is
the conservative direction (the existing `:246` dedup and
`:219-232` marker-skip are the same direction and stay
untouched). Genuine origin writes are unaffected: an origin
peer whose bytes changed has disk mtime > any head winner it
is superseding *by its own edit* — lineage includes
`e.MTime`, so a fresh local edit's lineage beats the older
winner and the Set proceeds. The marker-skip's
`le.BlobHash == e.BlobHash` refinement (`:228`) is **not**
copied here: for content winners, differing bytes + newer
winner = superseded, full stop; same bytes are already handled
by `:246` dedup when author=self, and by `:242` on pull.

Edge cases the coder must pin in tests (§4 R-arms):

- **Simultaneous genuine edits:** both peers edit at T1<T2;
  the T2 peer's disk lineage (mtime T2) beats the T1 winner →
  Sets; the T1 peer then sees winner@T2 > its lineage (T1) →
  skips → pulls T2. LWW preserved, loser overwritten silently
  — ADR 0058's accepted residual, unchanged.
- **Revive after delete:** winner is a marker → this skip does
  not apply (marker-skip `:219-232` governs, unchanged). A
  revive whose lineage beats the marker Sets as today (239).
- **First durable row:** holder with stale copy, origin's first
  row lands in head with Set stamp > holder's lineage → holder
  skips (today: holder re-Sets stale copy under own author —
  the exact `:189-194` hazard comment). Improvement, and
  R-origin-first-row (§4) must prove it.

### 2.2 Rejected shapes (one line each, code evidence)

| # | Shape | Why rejected |
|---|---|---|
| R1 | `Apply` flip-aware guard: don't overwrite self-origin ledger row when `r.UpdatedAt <= ledger.UpdatedAt` (`pull.go:248-261`) | Treats arm (b) only; dev still refuses (arm (a) untouched) — and a guard keyed on ledger stamp still loses whenever the poison row is fetched *before* the flip's Set lands (run3 p2 pattern). Fixes the symptom on one peer. |
| R2 | Origin-aware `newer()`: prefer self-origin row on stamp ties / origin≠self loses (`pull.go:51-59`) | `newer()` is the shared LWW primitive for projection + pull + publish winners; origin-awareness there forks the order per-peer (projection on dev vs p1 disagree → no convergence fixed point) and breaks the deterministic-tie rationale (`pull.go:158-162` comment). |
| R3 | Present-local arm compares vs ledger `UpdatedAt` instead of disk mtime (`pull.go:248`) | Poison stamp is minted *after* any ledger stamp (§1.3) — comparison still loses; also diverges from `BuildManifest` semantics every other arm relies on (`:293` mtime guard). |
| R4 | Flip writes a *future* stamp (`now + skew`) to out-stamp re-Sets (`writes.go:106ff`) | Arms race against a per-tick re-Set that always lands later; a future stamp also poisons tombstone lineage comparisons mesh-wide (ADR 0054 predicate) for hours. |
| R5 | Suppress dev's Set only when ledger origin == self && head winner author != self (`publish.go:246` extension) | Near-miss of the primary but wrong key: fires for *any* foreign winner even when local bytes are genuinely newer (origin re-edit race) and misses the case where the foreign winner is older-but-local-stale. Lineage (time) is the correct key, author is not. |
| R6 | Stamp the doc row with ledger lineage at Set time (sidecar/wire change) | Correct in theory (kills Set-time stamps everywhere) but touches `iroh/` Rust + wire semantics = ADR 0054 §Wire freeze territory; wildly disproportionate to one publish skip. |

### 2.3 ADR verdict: new ADR 0059 required, accepted BEFORE coder

ADR 0058 Decision item 6 (quoted verbatim from the accepted
file):

> "**Shapes unchanged.** No change to the sync wire shapes
> (`Entry`, `Manifest`, `DeletedEntry` — ADR 0054 §Wire-1
> freeze holds), the ledger JSON shape, snapshot format/code,
> node identity, or Rust (`iroh/`). `internal/sync/publish.go`
> (guard `:204-212`), `pull.go`, and `doc.go` are untouched by
> the implementation slice; finding them necessary is a STOP
> back to PM (spec §3 fence)."

The companion **edits `publish.go`** (the content loop,
`:200-249` region; the `:204-212` guard itself stays
byte-identical, but the file is touched). That is precisely
the STOP condition 0058 named — coder 598 correctly stopped.
Shipping the companion under 0058 alone would falsify its
Decision text. Options:

- **0058 amendment (in-place edit): worse.** 0058 is accepted
  and its Decision 6 is the record of what was decided; editing
  it in place rewrites history and breaks the "STOP back to PM"
  audit trail 598 just honoured.
- **0059 supplemental (recommended):** short ADR amending 0058
  Decision 6 + ADR 0054 lineage consequences, stating: (i) the
  publish content loop gains a lineage skip (§2.1) — guard
  `:204-212`, marker-skip `:219-232`, dedup `:246` unchanged;
  (ii) rationale: Set-time stamps are not lineage, re-setting
  superseded bytes mints poison (§1.2/1.3, run2/run3 evidence);
  (iii) wire/ledger/snapshot/Rust unchanged; (iv) 235/239
  regression arms are acceptance gates, not aspirations.
  Operator acceptance of 0059 = the §0 packet pick. **Coder is
  briefed only after 0059 is accepted** (AGENTS.md §3/§7 gate).

What 0059 must NOT do: widen OriginID semantics (that's 0058's
amendment to 0012/0054, already accepted), touch the
`:204-212` guard, the 235/239/243/246 catalogue arms
(`publish.go:85-91,128-152,213-218,222-228` comments + tests),
C2 same-bytes (`pull.go:202`), tombstone arms
(`pull.go:109-152,285-365,378-399`), or `OriginID` meaning for
non-flipped rows.

### 2.4 Fate of the 598 commits: stay as base, no partial revert

`54d4df6` + `fcd3087` stay untouched as the fork point; the
companion is a new commit on top. Rationale: every 598 hunk is
either correct-as-designed (flip, precondition, `origin_peer`,
badge modulo §3.2 asterisk) or the shared-ledger wiring (§3.3,
kept). The failure is *missing* machinery (the skip), not wrong
machinery — reverting any of it would re-open the 593 gap the
flip closed. The companion commit must nevertheless be
*independently revertible*: reverting it alone returns the
fleet to 598 behaviour (flip-with-silent-revert hazard) — §5
records that as a known-bad rollback state, acceptable only as
an emergency stop, never a ship state.

---

## §3 Exact fence (IN / OUT) + fold-ins

### 3.1 Companion fence

| IN | Detail |
|---|---|
| `internal/sync/publish.go` | Content loop only (`PublishOnce`, `:200-249` region): add content-winner lineage skip (§2.1) between marker-skip (`:219-232`) and dedup (`:246`). Guard `:204-212`, deletes-first `:120-165`, head-winner computation `:97-118` byte-identical. |
| `internal/sync/*_test.go` | New unit arms (§4): poison re-Set suppression, genuine-edit still Sets, revive-through-marker unaffected. Existing `delete_stick_test.go` (239 path `:1299`) unweakened. |
| `docs/decisions/0059-*.md` + README index | New supplemental ADR (§2.3), **accepted before coder touches publish.go**. |
| `web/src/components/StackFilesExplorer.tsx` (+ test) | §3.2 asterisk fix only (fold-in, same commit or its own — coder's call, PM records it; no other UI change). |

| OUT (explicit) | Why |
|---|---|
| `internal/sync/pull.go`, `doc.go`, `sync.go`, `iroh/` | Primary design needs none of them (§2.1); touching any reopens R2/R3/R6 shapes. |
| `publish.go:204-212` guard, `:219-232` marker-skip, `:246` dedup | Load-bearing 235/239 machinery (0058 Consequences); skip is additive before Set, never edits these. |
| 598 flip/precondition/badge hunks | Correct as-is (§2.4); asterisk is the sole web exception (§3.2). |
| Wire shapes (`Entry`/`Manifest`/`DeletedEntry`), ledger JSON, snapshot, identity | ADR 0054 §Wire-1 freeze; 0059 must restate unchanged. |
| Deploy/migrate shared-ledger hunks from 598 | **Stay IN** (§3.3) — they are the OPEN-3 prerequisite, already landed and unit-green. |

### 3.2 Fold-in: badge literal-asterisk wart

`StackFilesExplorer.tsx:484`:

```tsx
created on *{shortPeerLabel(file.origin_peer)}*
```

The `*…*` was markdown-italic intent from the spec copy
("created on *dev*") carried verbatim into JSX text — JSX does
not parse markdown, so users see literal asterisks
(`created on *eb04ac71…*`, coder SUMMARY shots-after). Test
enshrines the bug: `ComposeEditorTabs.test.tsx:678`
`expect(badge).toHaveTextContent("created on *c3e30701…*")`.
**Fix shape:** render without asterisks, keeping the short
label + full-id `title` (`:482` unchanged):
`created on {shortPeerLabel(file.origin_peer)}` and update the
test expectation in the same commit. If PM wants emphasis, use
a real `<em>`/italic class — coder must not ship bare `*`.
Visual arm: before/after PNG of the files popover at 1280 +
412 (AGENTS.md §2; baseline regen after operator sign-off).

### 3.3 Fold-in: RegisterWithLedger route duplication (cleanup)

598 added `RegisterWithLedger` by copy-pasting the route table
in two packages. Verified identical (evidence `03-foldins.txt`):

- `internal/deploy/handler.go`: `RegisterWithPeer` (`:43-55`)
  vs `RegisterWithLedger` (`:60-73`) — same 11 `mux.HandleFunc`
  lines; only the `Handler{…}` literal gains `Ledger: ledger`.
- `internal/compose/compose.go`: `RegisterWithPeer` (`:110-114`)
  vs `RegisterWithLedger` (`:116-121`) — same 2 routes; only
  `Ledger:` added. (`RegisterWith` `:102-108` is a third copy.)

`cmd/peer/main.go` calls only `RegisterWithLedger` in both
packages (`:184,189`); tests use the older forms. **Proposed
shape (design only):** one private `register(mux, h)` helper
per package holding the route table; `RegisterWithPeer` =
`register(mux, &Handler{…no Ledger…})`, `RegisterWithLedger` =
`register(mux, &Handler{…Ledger: ledger…})`. No signature
changes, no behaviour change; `go vet` + existing route tests
are the proof. Stackfiles needs nothing (single
`RegisterWith(mux, h)`, `stackfiles.go:107ff` — the model the
other two should match). Fence: `handler.go`/`compose.go`
register funcs only; `main.go` untouched.

### 3.4 Fold-in: cleanup tombstone-propagation gap (OPEN-3)

Coder 598 SUMMARY OPEN-3 + run2/run3 cleanup dumps: after
dev-side API deletes (`stackfile.delete 204` ×2 + stack remove
200), `big5.bin` + `compose.override.yaml` **files and
non-deleted ledger rows persist on dev/p1/p2 >90s**
(`deleted: false` quoted in run2 cleanup dumps; run3 shows 4
files standing). What 598 fixed: `tombstoneDeleted`
(`writes.go:529ff`, now on the live ledger via
`loadLedgerBestEffort`) + deploy `deleteState`
(`handler.go:789ff`, live ledger since 598) + migrate
`deleteLocalState` (`orchestrate.go:777ff`, live ledger since
598) now mutate the Publisher's in-memory ledger, so
`PublishOnce`'s deletes-first scan *sees* them. **What remains
unproven — two candidate code paths, coder must distinguish
live (§4 G-B arm), not guess:**

1. **Emission dedup D6 suppression** (`publish.go:150-152`):
   ```go
   if w, ok := headWinner[path]; ok && le.Deleted && w.UpdatedAt.After(le.UpdatedAt) {
       continue
   }
   ```
   The tombstone `le.UpdatedAt` for stackfile deletes is
   `max(info.ModTime(), cur.UpdatedAt)` (`writes.go:540-545`) —
   i.e. the *content* lineage, while the head winner's
   `UpdatedAt` is a recent *Set* time (publish re-Sets at rest
   when dedup misses, same poison class as §1.2). If
   `winner > le`, D6 reads it as "revive pending pull" and
   suppresses emission **every tick, forever** — the marker
   is never minted, nothing propagates, ledger rows on other
   peers stay `deleted: false`. This is the prime suspect and
   is the *same root cause* as §1 (Set-time ≠ lineage). Note
   the companion (§2.1) does **not** fix D6 — its skip is in
   the content loop, after deletes-first. Whether 0059 scopes
   a D6 lineage fix (compare winner stamp vs `le` only when
   winner author == tombstone lineage author? or stamp
   tombstones with `now`?) is a **PM/operator decision at the
   0059 packet** — this spec designs the live re-proof arm (§4)
   and pins both candidate paths; coder must not improvise a
   D6 change inside the companion commit without 0059 text
   covering it.
2. **Resurrection via publish:** a holder whose ledger row is
   still non-deleted re-Sets content the origin deleted
   (guard passes only if origin=self there — for
   `big5`/`override` origin=dev, holders skip; but dev itself
   after `deleteState` has files gone + rows deleted, so dev
   cannot resurrect; p1/p2 rows quoted `deleted: false` are
   *receivers* that never got a marker — consistent with (1),
   not independent resurrection).

Also note deploy `deleteState` stamps `ts = max(e.UpdatedAt,
cur.UpdatedAt)` (`handler.go:797-800`) while migrate
`deleteLocalState` stamps plain `e.UpdatedAt` = file mtime
(`orchestrate.go:800`) and omits `BlobHash`
(`orchestrate.go:796-803` vs deploy's `:805-812`) — pre-598
divergence, unchanged by 598; record, don't fix here.

**Live re-proof arm design (§4 G-B2):** seed → settle → API
delete *one file* (not stack remove) on dev → ≤90s: (i) dev
doc head carries a marker row for the path (`Entries`
`is_empty=true`), (ii) p1/p2 files gone, (iii) p1/p2 ledger
rows `deleted: true`. If (i) fails while dev ledger row is
`deleted: true`, D6 suppression (path 1) is proven live →
STOP to PM with quoted head-winner vs `le` stamps; the fix is
its own 0059-scoped decision, not companion creep.

### 3.5 Fixture `wp7pub598` residue (tester cleanup obligation)

PM spot 2026-12-30: fixture files present on all peers
post-revert (run3 cleanup: 4 files standing — `big5.bin`,
`compose.override.yaml`, `compose.yaml`, `init.sql` — with
ledger rows non-deleted except compose). API deletes on dev
were issued (204s) but propagation never landed (§3.4), and
coder "manually API-deleted per-peer between runs" — so the
fleet now holds a *divergent* fixture: dev may have deleted
rows where p1/p2 hold live files. Tester obligations for the
next live window (design, not executed here):

- Before G-A seed: API list `wp7pub598` on dev/p1/p2, quote
  divergences; delete remaining files **per-peer via API**
  (owner-side `stackfile.delete` works on any peer today) and
  the stack via `DELETE /stacks/wp7pub598` on dev; settle rule
  (2×5s identical + sha) **including empty-dir state quoted**
  (empty dir residue is acceptable, files are not).
- If per-peer API delete refuses (adopted/409), record verbatim
  and STOP to PM — no `rm`/docker-exec cleanup on prod-adjacent
  peers without operator word (AGENTS.md §5).
- The empty `wp7pub598/` directory itself may remain (harmless,
  593 G9 precedent); the tester report must state file count,
  not dir existence.

---

## §4 Acceptance gates

Settled rule (tester-593): two consecutive 5s polls identical
with all required paths present + sha match. All live gates on
the dev fleet, Tier-1 `refresh-go`/`refresh-ui`. **No gate may
be marked PASS on unit evidence alone where a live arm exists**
(the 598 lesson).

**Owed-leg re-proofs (the point of the slice):**

- **G-A (edit-on-p1 converges, ≤90s, no revert):** seed on dev
  → settle p1/p2 ≤60s shas match. PUT edit on p1 with correct
  base → 200, ledger origin flips to p1 (quoted). Then:
  **dev converges ≤90s** (sha=v2, ledger origin=p1 quoted);
  **p2 converges ≤90s**; **p1 still v2 at +90s and +180s**
  (the anti-revert polls 598 lacked — run2's p1 survival was
  luck of tick phase); doc head winner for the path is
  p1-authored v2 (quoted `Entries` row). Settled = all three
  peers identical (sha + origin) on 2×5s polls.
- **G-B (delete-to-p1, ≤90s):** after G-A settled, DELETE the
  file on dev → p1+p2 gone ≤90s, p1/p2 ledger rows
  `deleted: true` quoted. (593 G6 arm, now post-flip ordering:
  delete stamp after flip stamp.)
- **G-B2 (OPEN-3 tombstone emission, §3.4):** fresh file
  (never flipped), API delete on dev → dev doc head marker
  quoted (`is_empty`), p1/p2 file+row gone ≤90s. FAIL with
  marker absent → D6 path proven, STOP to PM (§3.4); do not
  fold a D6 fix into the companion without 0059 text.
- **G-C (leg f stands):** 5MiB upload dev→p1 settled sha-match
  (593 G7 / 598 run2 30.6s / run3 20.4s shape).
- **R-precondition (live):** out-of-band disk edit on p1
  (bytes + newer mtime, via test harness on dev fleet only),
  then API PUT based on edited bytes → **409 pinned copy**,
  ledger origin unchanged, nothing publishes. (598 unit arms
  green; live arm was NOT RUNNABLE — now owed.)

**Regression arms (unit names pinned, must stay green):**

- **R-239:** `delete_stick_test.go` tester-239 revive path
  (`:1299`) + full sync package green, unweakened.
- **R-C2 same-bytes:** identical re-create only when strictly
  newer (`pull.go:202`); identical PUT re-save flips origin,
  content converges fleet-wide (hash-equal after settle).
- **R-tombstone-second-delete:** delete → revive → delete
  propagates (D6 `publish.go:150-152` arm; 246 shape).
- **R-origin-first-row:** holder stale copy does not suppress
  origin's first row; **new companion assertion:** holder with
  foreign-newer head winner does not re-Set (unit arm with
  fake backend counting Sets — the §2.1 skip proven directly).
- **R-poison (new, unit):** two-author head, older-local-bytes
  peer publishes → zero Sets for the superseded path across
  ≥3 `PublishOnce` calls; genuine newer local edit (mtime >
  winner) → exactly one Set. This is the companion's own gate.
- **R-235/B-never quiescence:** at-rest rounds show no re-Set
  storm (`publish.go:246` intact); p1 `cf=0`, rounds advance.
- **Layer 1:** `scripts/test.sh --fast` 7/0; sync package green;
  `scripts/dev check` EXIT:0; gen:check clean if types touched
  (companion touches none — must stay clean regardless).
- **Visual (asterisk, §3.2):** before/after PNGs files popover
  1280 + 412, badge reads `created on <label>` with no `*`;
  operator sign-off before baseline regen (AGENTS.md §2).

## §5 Rollback

- **Code:** revert the companion commit (`publish.go` skip +
  tests) → Tier-1 rebuild. **Known-bad state:** reverting
  returns to 598-alone behaviour (flip-then-silent-revert,
  §0) — emergency stop only, never a ship state; if reverted
  in prod, 598's flipped rows must be treated as suspect
  (unwind = delete+rewrite via API on the flipped origin, per
  ADR 0058 Consequences).
- **ADR:** 0059 stays accepted-on-record even if code reverts
  (same precedent as 0058 vs pre-598 code); a revert commit
  cites it.
- **Fleet state after a bad companion deploy:** no wire/ledger
  change → nothing to migrate. Rows flipped while live persist
  as own-origin (0058 rollback note). Manual unwind as above.
- **Fold-ins:** asterisk fix + register-helper cleanup revert
  independently (no coupling to the skip); register-helper is
  behaviour-preserving by construction (route-table identity
  test = existing registration tests).

## §6 OPENs

1. **D6/tombstone emission (§3.4 path 1):** if G-B2 proves
   Set-time suppression live, the fix (lineage-aware D6
   compare vs tombstone re-stamp) needs explicit 0059 scope —
   PM decides at packet time whether 0059 covers it now or it
   becomes 0060. Companion must not silently include it.
2. **Doc-row Set stamps as lineage (R6):** the deep fix —
   sidecar rows stamped with origin write-time instead of Set
   time — remains the honest long-term answer to the whole
   poison class; out of scope here (Rust + wire semantics),
   candidate own ADR slice if the 235-family recurs a third
   time.
3. **Migrate `deleteLocalState` stamp/`BlobHash` divergence**
   (§3.4): `e.UpdatedAt`-only stamp + missing `BlobHash`
   (`orchestrate.go:796-803`) vs deploy's max-stamp + hash —
   pre-existing, align in a cleanup slice with OPEN-3 outcome.
4. **598 visual sign-off** for the badge PNGs (shots-after in
   coder evidence) is still owed to the operator; the §3.2
   asterisk fix reopens that arm — sign-off covers the fixed
   rendering only.
5. **Tick-phase sensitivity:** run2 (p2 converged, p1 survived
   90s) vs run3 (both failed) shows the race is phase-dependent;
   G-A's +90s/+180s anti-revert polls (§4) are mandatory, and
   the tester should run G-A twice if the first pass settles
   suspiciously fast (<1 tick).
6. **Ledger `SHA256` placeholder wart** (595 §1.4 / OPEN-1):
   unchanged; companion's lineage max uses `UpdatedAt` only,
   so no new cross-domain comparison is introduced — coder
   must not add hash-domain compares to the skip.
7. **Push state:** HEAD `fcd3087` ahead2, unpushed. This spec
   changes nothing about push/tag/image — operator word still
   required (AGENTS.md §6); 598+companion+0059 ship together
   or not at all (§0 hazard).

---

*Planner 599. Evidence: `/tmp/wp7-evidence/publishorigin-amend-planner/`
(00-head.txt, 01-code-pinned-arms.txt, 02-flip-and-stamps.txt,
03-foldins.txt, SUMMARY.txt). No code edited, no fleet mutated,
no commits.*
