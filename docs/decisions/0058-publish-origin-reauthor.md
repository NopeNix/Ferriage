---
status: accepted
date: 2026-12-30
session: 596
---

# 0058 — Publish origin: base-checked API writes re-author (amends 0012, 0054)

> **Status: Accepted.** Operator accepted 2026-12-30 (PM chat,
> Option C pick). This ADR freezes the operator-picked
> Option C from `docs/work-packages/WP-7-publish-origin-spec.md`
> (session 595); implementation is session 598.

## Context

### The publish guard (`internal/sync/publish.go:204-212`)

`PublishOnce` reconciles disk→doc every tick. Its guard, verified
verbatim at spec 595 §1.1 (code at `196cbd2`):

```go
if le, ok := p.Ledger.Entries[e.Path]; ok && !le.Deleted {
    origin := le.OriginID
    if origin == "" { origin = le.PeerID }
    if origin != "" && origin != p.Store.PeerID { continue }
}
```

Any ledger-known, non-deleted path whose origin is another peer
is **never re-imported**, regardless of whether the local bytes
changed. A path with no ledger entry falls through as a genuine
local write (`publish.go:200-203`); there is no "changed since
pull?" test in the guard. The rationale (`publish.go:165-194`)
is that blindly re-importing a pulled copy re-authors it (origin
lost) and re-stamps its doc timestamp, so a stale re-imported
copy wins LWW over the true editor's new write and edits never
converge — observed live.

### Why the guard cannot simply be relaxed (235/239 lineage catalogue)

The chain 235/239/243/246/252 (comments `publish.go:85-91,
128-152, 213-218, 222-228`) is a catalogue of ways re-stamping a
held copy loses to or poisons real writes: holder content
re-stamped past a marker every tick (235), marker re-stamped
past a genuine origin revive (243 — lineage is
`max(local file time, ledger time)`, ledger only RAISES it,
tester 239), pre-pull marker emission poisoning the mesh
(246). "Just publish changed local bytes" is the bug-shaped
fix; any re-authorship design must pass these as regression
arms (see Gates).

### The edit-anywhere promise gap (proven live, tester 593)

Every stack-files surface promises edit-anywhere: list/read set
`Writable: true` unconditionally for state files and expose no
origin (`stackfiles.go:329-332`), PUT and upload apply no
origin check and write no ledger row, and the mesh proxy
forwards writes verbatim with no warning (spec §1.3). But the
sync engine honours only edit-at-origin:

- Tester 593 G5: a base-checked PUT edit of a non-origin file
  on p1 succeeded (200) and wrote v2 to p1's disk — but p1's
  ledger row for the path said origin=dev, so `PublishOnce`
  skipped it every tick, p1's doc head never moved, and dev
  never converged (>90s).
- Tester 593 G6: the stranded v2 then shielded the origin's
  later delete — the file stayed half-alive on p1 until deleted
  by hand there. ADR 0012's "edit beats delete by LWW"
  consequence silently held only for origin-side edits, because
  a non-origin peer's newer copy was unpublishable and thus
  invisible to LWW.

The UI/API promise edit-anywhere; the engine only honours
edit-at-origin. The gap is real, measured, and currently
silent.

### Ledger hash semantics (spec §1.4): `BlobHash` = blake3, by design

`Entry.BlobHash` is always the blake3 content address. In the
doc projection, `Entry.SHA256` is a **blake3 placeholder**
(equal to `BlobHash`) when the serving peer has no local copy
to hash (`doc.go:140-149`), and the common pull path therefore
leaves `LedgerEntry.SHA256` holding the blake3 too, despite
the `SHA256` naming. No production comparison symmetric-mixes the
two domains into a wrong decision (spec §1.4 inventory); the
one deliberate mixer, `pull.go:336`'s cross-domain equality
(`l.BlobHash == le.BlobHash || l.SHA256 == le.SHA256 ||
l.BlobHash == le.SHA256 || l.SHA256 == le.BlobHash`), is an
equality-only, delete-firing arm for recognizing the same bytes
across hash domains. This ADR does not rename or retype any of
these fields; the precondition below mirrors `pull.go:336`,
wart included.

## Decision

**Option C (operator-picked 2026-12-30): explicit API writes
re-author; raw disk writes stay origin-only.** The publish
guard is the load-bearing wall against the 235/239 class and
is **not touched**. Instead, a deliberate, base-checked API
save on the peer holding the file makes that peer the file's
recorded origin in its ledger, after which the existing guard
passes and the existing publish machinery does the rest.

1. **Base-checked API re-authorship.** On a successful
   owner-side PUT (existing-file arm) or upload-overwrite
   (`overwrite=true`) that replaces existing bytes, after the
   atomic rename the handler rewrites that path's ledger row:
   `OriginID = PeerID = self`, `Deleted = false`,
   `SHA256 = <sha256 of new bytes>`,
   `BlobHash = <blake3 of new bytes>`,
   `UpdatedAt = max(file mtime, handler stamp)`.
   `PublishOnce` then sees an own-origin row and publishes
   normally next tick — the guard at `publish.go:204-212` is
   untouched; the ledger row simply no longer claims a foreign
   origin. A same-bytes re-save (identical content, base ==
   current) also flips the origin label; this is harmless —
   content rows converge by hash (pinned by gate R-C2).
2. **Precondition: disk == ledger lineage (the load-bearing
   wall).** Re-authorship is allowed only when the current
   disk bytes are still the synced lineage, so a stale or
   out-of-band-modified disk cannot be blessed. For PUT: the
   existing base-hash check (`sha256(disk) == req.BaseSHA256`,
   `writes.go:148-152`) **and** `ledger.BlobHash ==
   blake3(disk bytes)`; when the ledger `BlobHash` is empty
   (pre-0050 row), fall back to `ledger.SHA256 ==
   req.BaseSHA256` OR the `ledger.SHA256 == ledger.BlobHash`
   placeholder logic — mirroring `pull.go:336`'s cross-domain
   equality exactly; the coder mirrors that one predicate and
   does not invent a new one. For upload-overwrite the same
   disk-vs-ledger lineage check applies to the bytes being
   replaced. Mismatch → **409** with the pinned copy (coder
   does not reword without PM):

   > `file changed outside Ferriage since it last synced — reload before saving`

   This precondition is what keeps the 235/239 class shut: C
   only re-authors a write whose base is the synced lineage; a
   restored/stale disk fails the precondition and stays
   origin-only (gate R-precondition).
3. **Raw disk writes stay origin-only, byte-identical.** No
   API involvement ⇒ no ledger change, guard applies exactly
   as today. A raw-disk edit on a non-origin peer remains
   stranded-but-now-documented (spec §3 fence) and detectable:
   disk hash != ledger lineage is precisely the §2.3.2
   precondition failing at the next API save.
4. **DELETE is unchanged.** `tombstoneDeleted`
   (`writes.go:405-443`) still writes a `Deleted: true` row
   preserving the existing `PeerID`/`OriginID`/`BlobHash`
   before unlink, so publish's deletes-first scan emits the
   doc marker and it propagates under ADR 0054's lineage
   predicate. Delete is already an explicit API act; this ADR
   does not change its attribution.
5. **Compose PUT is fenced IN.** `PUT
   /stacks/{name}/compose` on a non-origin ledger row follows
   the same rule minus base-hash: it re-authors only when
   disk == ledger lineage (precondition as item 2, base = disk
   bytes hashed handler-side; `compose.go:539-542` overwrite
   flag still applies). This is decided here, per spec
   §2.3 item 5 / §3 default ("in"); it is not left to be
   improvised mid-code. If implementation proves the compose
   handler's ledger access impossible within the fenced slice,
   that returns to PM for an ADR amendment — the coder does
   not silently fence it out.
6. **Shapes unchanged.** No change to the sync wire shapes
   (`Entry`, `Manifest`, `DeletedEntry` — ADR 0054 §Wire-1
   freeze holds), the ledger JSON shape, snapshot format/code,
   node identity, or Rust (`iroh/`). `internal/sync/publish.go`
   (guard `:204-212`), `pull.go`, and `doc.go` are untouched by
   the implementation slice; finding them necessary is a STOP
   back to PM (spec §3 fence). Accompanying spec §3 surface:
   list/read expose an additive `origin_peer` on
   `StackFileInfo` (sync wire unchanged) so the UI can label
   foreign-origin rows; the flip adds no second audit shape —
   the existing owner-side `stackfile.write` entry stands.

## Amends

This ADR amends ADR 0012 and ADR 0054 (retry-1 amendment) as
follows. All other clauses of both ADRs stand.

### ADR 0012 — origin-gated deletes: "origin" widens

ADR 0012 Decision ("Origin-gated deletes") states:

> "`origin_id`: the peer that last *wrote* the content, served
> from the ledger so copies never masquerade as originals"

> "A delete fires only when the **origin** peer drops the
> path."

**Amendment:** "last wrote" now includes **last base-checked
API writer**. A peer whose PUT/upload-overwrite (or compose
PUT, fenced in per Decision 5) passes the disk==ledger
precondition becomes the recorded origin for that path
(`OriginID = PeerID = self` in its ledger); copies pulled
elsewhere record that peer as origin, and "the origin peer" in
the delete clause is that peer. Raw disk writes never advance
origin — a written-to-disk copy held by a non-origin peer
still masquerades as nothing: it does not publish. The
origin-gated delete *mechanism* (fan-in safety, tombstone
lineage, edit-beats-delete by LWW) is unchanged; only who may
*become* the origin widens, and only via a deliberate,
base-checked API save.

### ADR 0054 — retry-1 lineage predicate gains the deliberate-API-rewrite advance

ADR 0054 §Wire-3 originally required:

> "`row.OriginID == origin`" where `origin` is the
> ledger/pinned origin of the local copy

Its 2026-12-17 retry-1 amendment replaced that with:

> "a path deletes when the serving manifest carries a
> `Deleted` row for it whose `UpdatedAt` is after the local
> ledger entry's `UpdatedAt`"

**Amendment:** the lineage in that predicate may advance by a
**deliberate API rewrite**. A re-authored row (Decision 1)
carries `UpdatedAt = max(file mtime, handler stamp)`; against
that advanced lineage a delete marker must be strictly newer
to fire, and a re-authored edit newer than a marker wins /
revives under the existing LWW and same-bytes arms
(`pull.go:189-209, 314-345`) — no predicate code change, no
wire change. `Deleted.OriginID` remains carried as provenance,
and the existing dial-label arm (`m.PeerID == origin`, for
pre-0054 manifests) is unchanged. Wire shape
(`Manifest.Deleted` / `DeletedEntry{Path, OriginID,
UpdatedAt}`) is frozen as ADR 0054 §Wire-1 froze it.

## Consequences

- **Simultaneous-edit residual, stated honestly.** Two peers
  base-checked against the same lineage can both flip and save
  locally; LWW then picks one stamp and the loser's edit is
  silently overwritten on next pull. The base-hash 409 only
  mitigates movement on the *same* peer's disk. Cross-peer
  simultaneity is inherent to the LWW mesh (ADR 0012 accepted
  it for origin edits); Option C extends it to puller edits.
  A conflict-copy feature (`<file>.conflict-<peer>`) would be a
  new spec, not smuggled into this slice (spec §6 OPEN-5).
- **Delete shielding is fixed for API saves, not raw-disk
  edits.** A precondition-passing API edit is publishable and
  therefore visible to LWW against later deletes (tester-593
  G6 closes). A raw-disk divergence still shields a delete —
  documented, and detectable via the 409 precondition at the
  next API save.
- **Rollback = revert the code; no migration.** Ledger, wire,
  and snapshot shapes are unchanged, so there is nothing to
  migrate or un-migrate. Ledger rows flipped while this design
  is live persist on their peer as own-origin rows; an old
  binary treats them as its own-origin rows (they were written
  `OriginID = PeerID = self`) — convergence continues, origin
  labels stay flipped, no data loss. Manual unwind, if ever
  needed, is delete+rewrite via API on the (new) origin
  (spec §5).
- **Mixed fleet behaves as today on the old side.** No wire
  bytes change, so old peers neither fork nor fail: a new
  peer's re-authored row is an ordinary author=self doc row.
  Edits made through an *old* peer's non-origin copy still
  strand exactly as today, until that peer upgrades.
- **The 235/239 guard machinery is untouched and stays
  load-bearing.** Publish dedup (`publish.go:246`), the
  marker-aware skip (`publish.go:219-232`), and the `max()`
  lineage rule (`publish.go:213-218`) all operate unchanged
  once a row is own-origin; Decision 1's
  `UpdatedAt = max(mtime, stamp)` preserves the `max()` rule
  by construction, and tombstone-clear lineage advance
  (`pull.go:393-399`) is not modified.

## Acceptance gates (pointer)

Accepted 2026-12-30 (operator, PM chat, Option C pick — see
header). Implementation acceptance is the spec's §4 arms —
`docs/work-packages/WP-7-publish-origin-spec.md` §4, not
restated here: owed-leg re-proofs **G-A** (edit-on-p1
converges ≤90s, ledger origin flips, doc head p1-authored),
**G-B** (delete-to-p1 ≤90s after G-A), **G-C** (5MiB upload
dev→p1 stands), and regression arms **R-239** (genuine origin
revive not eaten), **R-C2** (same-bytes re-create/re-save),
**R-tombstone-second-delete**, **R-origin-first-row** (foreign
stale copy never suppresses origin's first durable row),
**R-precondition** (out-of-band disk edit then API PUT → 409,
the load-bearing wall — a FAIL fails the slice), plus R-235/
B-never quiescence, Layer 1 green, and `scripts/dev check`
EXIT:0. Visual sign-off for the origin badge per AGENTS.md §2.
