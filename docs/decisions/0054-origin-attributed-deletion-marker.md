---
status: accepted
date: 2026-12-16
session: 233
---

# 0054 — Origin-attributed deletion markers in the sync manifest (F1 multi-hop delete propagation)

## Context

F1 (WP-7 tail, `docs/work-packages/WP-7-f1-tombstone-reslice-spec.md`, planner session 231)
is the cross-peer **propagation-lag** defect: an origin `DELETE /stacks/{name}`
tombstones on the origin peer only (`deleteState` → `PublishOnce` doc-`Delete`
emission, ADR 0050), and sync-delivered copies on remote peers linger
>60s to >10min. ADR 0050 fixed the **resurrection** arm (origin ledger sticks)
and is not re-litigated here; ADR 0012 fixed origin-gated deletes; ADR 0046
fixed multi-hop *routing* (sync stayed epidemic, peers dial their `Effective()`
direct set — on the snake, a far peer dials only its neighbors).

Coder session 232 executed the reslice spec's arm (a) —
re-`StartSync` on deletion-marker count + `DeletedPaths` observability
(`publish.go` +50, `pull.go` +9, `delete_stick_test.go` +247, all uncommitted
at HEAD `7bb7655`). The Step-3 multi-hop regression tests prove Go alone cannot
meet the bound:

- `TestChainDeletePropagatesMultiHop` **FAILS** — `peer-c: f1-del/compose.yaml should not exist`
- `TestChainDeleteReOfferStaysDead` **FAILS** — same assertion
- All other `internal/sync` tests PASS.

Chain shape (coder 232, read verbatim): A (origin) → B (holder) → C (far peer).
C only ever pulls from B; B only from A. A deletes, B deletes (B dials A, so
`m.PeerID == origin` fires), **C never deletes**.

### Current wire/manifest shape (planner-read at HEAD `7bb7655`, not a guess)

- `internal/sync/sync.go` `Entry` (the manifest row; `SyncEntry` in
  `internal/api/openapi.go:2093` / `web/src/api/types.ts:113` is its
  API-surface mirror): `path, sha256, size, mtime, updated_at, peer_id,
  origin_id,omitempty, blob_hash,omitempty`. `Manifest`: `peer_id, generated_at,
  entries[], ticket?, peers?`.
- `docEntriesToManifest` (`internal/sync/doc.go:96`, prod path via
  `CarrierFetcher.GetManifest`, `carrier_fetch.go:64`): projects the
  iroh-doc head (`carrier.DocEntry{path, author, hash, size, updated_at_us,
  is_empty}`). **Deletion markers are excluded from `entries`** (`doc.go:165-167`):
  a winning marker (`IsEmpty`, LWW under `newer()`) makes the path *absent* from
  the projected manifest. The marker's `author` — the peer that deleted — is
  **discarded**; today's `Manifest` *cannot express* "X was deleted by Y".
- `Apply`'s origin gate (`pull.go:204-237`): a local path absent from the
  remote manifest deletes **only if `m.PeerID == origin`**, where
  `origin = le.OriginID` (fallback `le.PeerID` for pre-origin ledgers).
  `m.PeerID` is the **dial label** (`base` — the peer we dialed), not anything
  from the manifest body. A far peer dialing a non-origin holder can therefore
  **never** satisfy the gate, no matter how live the doc-sync dial set is.
  Arm (a) fixes reachability; it never fixes attribution.
- `carrier.DocEntry` carries no origin beyond `author` (`internal/carrier/
  carrier.go:279`); the sidecar head entries are `{path, author, hash, size,
  updated_at_us, is_empty}` (`iroh/src/doc.rs` `entries()`); `delete()` is
  `doc.del(self.author, path)` — the author *is* the deleter, and the iroh-doc
  key is **per-(author, key)**, so one path can hold N rows (content rows from
  A *and* a marker row from B). LWW winner selection already handles this.
- No other producer/consumer of `sync.Manifest`/`Entry` exists beyond
  `BuildManifest` (`sync.go:168`, disk-walk, serves local peer) and
  `docEntriesToManifest`. `/sync/manifest` HTTP is retired (WP-3/ADR 0035);
  `internal/api/openapi.go` `SyncManifest`/`SyncEntry` schemas document the
  (retired) HTTP manifest surface. Snapshot (`internal/snapshot`) has its own
  unrelated `Manifest` type — untouched.

### Root cause (one line)

The delete signal reaches the far peer's *doc head* fine (arm (a) now keeps the
dial set live), but the projected manifest gives it only **absence** plus the
**dial label** — and the origin gate compares the dial label against a
*content* origin. A chained peer can therefore apply an origin-gated deletion
only if it happens to dial the origin. ADR 0012's gate is correct; the wire
simply does not carry the identity the gate needs across hops.

## Decision

**Operator-approved wire direction Option 1** (PM-recommended over policy-only
Option 2, operator-approved in the session-233 brief): **project the deletion
marker's origin into the sync manifest** so a chained peer can apply an
origin-gated deletion without over-deleting.

### Wire addition design (exact)

1. **New `Manifest` field** (`internal/sync/sync.go`):
   `Deleted []DeletedEntry \`json:"deleted,omitempty"\`` where
   `DeletedEntry{Path string, OriginID string \`json:"origin_id"\`, UpdatedAt
   time.Time}` — one row per path whose LWW head winner is a deletion marker.
   `DeletedEntry.OriginID` is the marker's doc `author` (the deleter — for an
   origin delete, the origin peer; for a chained propagation delete, the peer
   that *applied* it and re-emitted the marker: still a valid delete
   authority for that path, because Apply only deletes under the origin gate
   and then publishes the tombstone).
   - Field name/type, JSON tag `deleted`, and the `DeletedEntry` shape are
     **frozen by this ADR**; coder does not rename without an amendment.
   - No new field on `Entry`; no change to the doc head, carrier IPC, or the
     iroh sidecar (evidence: `entries()` already returns `author`+`is_empty`
     for every marker; `docEntriesToManifest` only has to stop discarding it).
   - `BuildManifest` (disk walk) emits `Deleted: []` (nothing is deleted by
     absence on disk — local deletes are ledger tombstones emitted via the doc
     path; see § Rejected why `BuildManifest` stays empty).
2. **Projection** (`internal/sync/doc.go` `docEntriesToManifest`): collect the
   winning-marker rows into `Manifest.Deleted` instead of only suppressing the
   path from `entries`. Same LWW (`newer()`) winner rule as today — a winning
   marker ⇒ a `Deleted` row; a newer content row ⇒ no row (genuine rewrite
   revives, ADR 0012/0050 semantics preserved). Sort by path like `entries`.
   `nil` → `[]` if the package invariant requires non-nil slices (mirror the
   existing `entries` handling), with `omitempty` on the wire either way.
3. **Apply arm** (`internal/sync/pull.go` delete-propagation, `:204-237`): after
   the existing absence check, accept a deletion when **either**
   - `m.PeerID == origin` (pre-0054 manifests/peers, unchanged — the
     backward-compat path), **or**
   - the manifest `Deleted` list carries a row for the path whose `OriginID`
     satisfies the origin test against the local copy:
     **`row.OriginID == origin`** where `origin` is the ledger/pinned origin of
     the local copy (existing `le.OriginID` / `le.PeerID` fallback).
     This is *the same predicate* as today's gate with the identity moved from
     the dial label to the marker's author. Nothing else changes: the
     ledger-known guard, the `MTime.After(le.UpdatedAt)` local-edit guard, the
     tombstone lineage write, and `DeletedPaths` observability all stay.
   - Precedence: the `Deleted`-row arm requires a row to exist; absence alone
     (a `Deleted` row nobody sent) still deletes nothing. An old peer sending
     no `Deleted` field falls back to the `m.PeerID` arm only.
4. **Test harness** (`internal/sync/mesh_test.go` `docFetcher.GetManifest`):
   mirror the production projection (project winning markers into `Deleted`),
   because the harness claims to build manifests "exactly like the production
   projection" and the F1 tests must exercise the wire, not a parallel
   invention. `internal/sync/delete_stick_test.go` chain tests may need
   their marker `UpdatedAtUs`/author carried through unchanged (helpers already
   carry author — no test-shape change anticipated; coder records any drift).

### Backward compatibility / migration note (per AGENTS.md §3)

- **Additive, optional, omitempty both ways.** Old peers never emit `deleted`;
  new peers never *require* it (fallback arm above). Old peers ignore an
  unknown `deleted` field (Go `encoding/json` default) and keep their
  single-hop behavior — no fork, no migration, no config gate. Mixed fleets
  converge at the speed of their weakest hop's dial set, not worse than today.
- **Wire freeze:** this amends the ADR 0034 wire freeze for the peer→peer sync
  substrate exactly as ADR 0012's `origin_id` addition did — additive-only
  (new optional field, no field removed/renamed/retyped, no new endpoint, no
  Zone-1 surface). `openapi.go` `SyncManifest` schema and the
  `openapi_test.go` mirror struct gain the same optional field so the schema
  test stays green **only if** it asserts field-for-field mirroring — coder
  checks; the retired HTTP surface documents the same shape for correctness.
  If the schema test would reject the field, amend it in the same commit (it
  is a mirror of `sync.Manifest`; additive is backward compatible there too).
- **Ledger shape: unchanged.** `LedgerEntry` gains no field (origin is already
  pinned there — that is what makes the predicate work after dialing through
  a holder). Pre-0054 tombstones behave as before.
- **Rollback:** reverting the peer binary restores origin-only propagation;
  in-flight manifests with `deleted` rows are ignored by the old decoder.
  No ledger migration to roll back, no doc-head migration (markers already
  exist in the doc since ADR 0050).

### Peer / Rust impact

- **Rust sidecar: no change expected.** The needed facts (`is_empty`, `author`,
  `updated_at_us`) are already emitted by `iroh/src/doc.rs` `entries()` and
  modeled by `carrier.DocEntry`. **Fence:** if the coder's evidence shows a
  needed field missing from the sidecar payload, stop — that is a Tier-2
  (image rebuild) gate and needs a separate operator grant, do not assume it
  in this slice.
- **Go peer only**, Tier-1 `refresh-go` rebuild (AGENTS.md §5 fast loop).
  Cargo 8/8 is **not** required (no Rust touched); if Rust is touched, stop
  and re-plan.

### Alternatives rejected

- **Option 2 (policy-only: relax the origin gate to "absence from any holder
  whose manifest shows a marker")** — rejected by the PM and the operator.
  Without an attributed origin on the wire there is no safe predicate: "the
  serving peer doesn't have it" is exactly the fan-in bug ADR 0012 fixed
  (C pulls web/ from A; B's manifest lacks web/; absence now reads as a
  delete). Any policy-only variant either over-deletes (fan-in returns) or
  needs the same attributed identity — i.e. it *is* Option 1 with worse
  encoding. Coder must not invent a variant of it inside this slice.
- **Push/broadcast DELETE over the mesh** (new wire message): rejected, as in
  the reslice spec — a new message is a bigger wire change than one optional
  field, and polling already carries the marker.
- **Arm (b) tick-budget / arm (c) origin-resolution fixes as the whole fix:**
  both stay in coder 232's diff where landed (arm (a) fence + observability
  are kept — they are the reachability half of the fix); neither alone meets
  the bound (coder 232's failing tests are the proof). This ADR does not
  reopen them.
- **`BuildManifest` emitting `Deleted` rows for missing ledger paths:**
  rejected — disk-walk manifests cannot distinguish "deleted" from "never
  had it"; the doc marker is the only authoritative delete signal, and the
  dial-label arm stays for pre-0054 peers.

### ADR amendment statement

This ADR **amends ADR 0012** (origin-gated deletes: the gate's identity source
gains a wire-attributed path — content-origin is now carried for *absences*,
as it already was for *content* via `Entry.OriginID`) and **narrows ADR 0050**'s
"wire: no change" claim to the origin arm; 0050's ledger `BlobHash` and
doc-Delete emission arms are untouched. It is the AGENTS.md §3 decision record
required before the coder implements the wire addition. **Coder must not start
until the operator accepts this ADR** (AGENTS.md §7 always-ask:
mesh/state-sync wire-format change).

### Amendment to ADR 0054 (2026-12-17, session 237, retry-1)

> **Amendment to ADR 0054 (2026-12-17, session 237, retry-1):** §Wire-3's
> predicate `Deleted.OriginID == origin` is replaced by a lineage predicate:
> a path deletes when the serving manifest carries a `Deleted` row for it
> whose `UpdatedAt` is after the local ledger entry's `UpdatedAt` (the
> existing dialect-label arm `m.PeerID == origin` is unchanged for pre-0054
> manifests). Rationale: `Deleted.OriginID` is the doc-marker author, which
> `doc.del(self.author)` (`iroh/src/doc.rs:445`) always stamps as the
> *emitting/applier* peer; a chained applier therefore re-emits under itself
> and can never equal the downstream ledger's content origin. ADR 0054
> §Wire-1 already anticipated chained re-emission as valid authority; this
> amendment makes the predicate match that intent. `Deleted.OriginID`
> remains carried as provenance. Fan-in safety is preserved by requiring an
> explicit `Deleted` row newer than the local lineage (absence alone never
> deletes; the ledger-known and mtime guards are unchanged). Wire shape
> (`Manifest.Deleted`/`DeletedEntry`) is unchanged; only the receiver
> predicate and `PublishOnce`'s marker-aware re-import skip change (Go-only,
> no Rust, no ledger shape change).

## Consequences

- Chained far peers delete within the dial-set reachability bound (operator
  bound: ≤90s healthy mesh, ≤180s including snake far peers, ≤300s tester cap)
  regardless of which holder serves them, because the delete carries its
  origin. Origin gating is preserved per-path (same predicate, attributed
  identity) — fan-in stays safe.
- Doc growth is unchanged (markers already shipped since ADR 0050); manifests
  grow by one small row per winning delete marker, bounded by open tombstones.
- The reslice spec's Arm (c) remains correctly empty; `originOfEntry` and the
  ledger refresh pass are untouched.

## Gates before this ADR leaves `proposed`

Harness proof (the 2 currently-failing coder-232 tests turn PASS with the
`Deleted`-row arm, no test weakening), `internal/sync` green, Layer 1 **6/0**,
live `f1-del` chain proof on the dev fleet via a **separately-gated** operator
window (peer hash moves, iroh unchanged, per-peer `/stacks` absence + wall
clock, regression arms revive/delta-0/mesh/sync pins/RSS-fd per the F1 slice
spec). Coder implements only after this ADR is `accepted`.
