---
status: accepted
date: 2026-11-26
---

# 0035 — Docs + blobs store: manifest → iroh-doc (WP-3 substrate)

## Context

WP-2 made the protocol ride QUIC (ADR 0034): the sync
manifest + blobs travel over dial-by-id HTTP/1.1
frames on Iroh streams. WP-3 is where Iroh becomes
more than a carrier — the sync state becomes an
**iroh-doc** (CRDT key-value over `iroh-blobs`),
giving content addressing, dedup, and set
reconciliation for free, under the unchanged Go
sync policy (ADR 0012 LWW + tombstones).

The Phase-1 architecture (state files on disk,
manifest = derived view) is preserved: files stay
source of truth on disk; the doc is the sync
substrate, not a new owner.

## Decision (confirmed against the 0.101 API, 2026-11-26)

- **One doc per state dir** under
  `.ferriage/iroh-data/` (docs store + blobs store,
  fs-store). The **namespace secret is peer-local
  and is the peer's identity seed**, persisted in
  `.ferriage/iroh-doc.json` (never synced — same
  rule as ledger/identity). The doc id (namespace
  id) is the shared mesh id; peers join it by
  importing the **read capability** (`Capability::Read`,
  the namespace id alone) — no deterministic
  `H(peer_id)` derivation needed, since the doc id
  simply *is* the namespace's public key.
- **Author == peer identity.** Each peer writes
  doc entries under `AuthorId = EndpointId = peer_id`
  (the identity's ed25519 public key; the secret
  is the identity seed, never exported). The doc
  author's public key *is* the peer id, so origin
  metadata is intrinsic to the entry — it cannot
  be forged by a copy — and `origin_id` needs no
  out-of-band channel. The doc value envelope is
  `{sha256, size, updated_at_micros, origin_id}`
  where `origin_id` is the `AuthorId` bytes; for
  the common case (author == this peer) it is
  redundant but harmless, and it is the explicit
  field the Go policy gates on (ADR 0012 unchanged).
- **Namespace id wire:** the manifest carrier
  (the sync loop's per-peer manifest) carries the
  doc ticket (`DocTicket` string) so a joining peer
  learns the namespace from its first sync peer,
  then persists the secret/capability in
  `.ferriage/iroh-doc.json` for restarts. This
  removes the ticket-bootstrap problem by putting
  the ticket *in* the first sync round the peer
  already performs.
- Entries: `path → {blob hash, size, updated_at,
  origin_id}`. The doc entry's value is the blob
  content itself (via `import_file`, streamed,
  never fully in memory); the entry's content hash
  *is* the blob hash, and the Go policy reads the
  envelope fields (sha256 for LWW ties, size,
  updated_at, origin_id) from the doc entry — the
  sha256 is computed at import and stored in the
  envelope, so no second hash pass is needed for
  `AtomicWrite` verification. File bytes sync as
  blobs; the disk file remains the source of truth,
  the doc is its manifest.
- **The Go policy does not change.** Tombstone
  scan, LWW `(updated_at, peer_id, sha)`, origin
  gating, and per-peer tolerance are untouched;
  only the backing read/write path for "what does
  the doc say" and "what bytes go where" moves.
- **Deletes**: `doc.del(author, path)` inserts an
  empty entry — the doc-side tombstone. The Go
  ledger tombstone is unchanged and still gates
  re-pull of the exact deleted SHA. The doc entry
  is the transport of the delete; the ledger is
  the policy.
- **Read-only mesh** (`meshread` manifest probes,
  `/mesh`, `/mesh/expand`) is served from the doc
  head via a `doc_entries` IPC op — no `/sync/*`
  HTTP at all. `/sync/manifest` and `/sync/blob`
  are **retired**, no compatibility shim (WP-3 is
  the breaking change point, per the WP spec).
  Callers that grouped by URL (Layer 2 pytest,
  test.sh `curl …/sync/manifest`) move to
  `/peer/mesh` + file-existence checks.
- **Discovery**: WP-3 does not need gossip
  (WP-4). `doc.start_sync` is fed by the existing
  configured `sync_peers` (peer_ids) — the same
  dial candidates WP-2 wired. Gossip replaces
  this list in WP-4 without touching the doc.
- **Scope fence**: volume-snapshot blobs are WP-5
  (state-file blobs only here). `sync.sync` /
  mesh transport is unchanged. No changes to
  ledger shape, wire fields, or the UI contract.

## Tombstone properties → doc mapping (the four, verbatim)

1. **Origin-gated deletes** — `Entry.origin_id`
   rides in the doc value envelope; a delete
   fires only when the *origin* peer's doc head
   lacks the path (same predicate, backed by the
   doc entry instead of the manifest entry).
   Copies served by non-origin peers can never
   masquerade. ✅ (value envelope carries
   `origin_id`; the Go `Apply` gate is byte-identical)
2. **Local deletes become tombstones** — the
   `Apply`-head scan is unchanged: any
   ledger-known synced path gone from disk is
   tombstoned in the ledger *first*. The doc
   write that publishes it is `doc.del`. ✅
   (policy untouched; publisher maps the ledger
   tombstone → `del` on the doc author)
3. **Content-aware tombstones** — the tombstone
   keeps `UpdatedAt/OriginID/SHA256` lineage;
   the exact deleted SHA is honored-dead, a
   different newer write revives. ✅ (ledger
   unchanged; the doc entry for the revival is a
   fresh `set` with the new hash)
4. **Per-peer error tolerance** — a peer whose
   doc sync fails is an offline row; the round
   errors only when *every* source failed. ✅
   (sync engine untouched; doc sync is one more
   per-peer input)

No property needed re-derivation or dropping; the
doc model expresses all four.

## Amendment (2026-11-27 — as built, session 078)

The identity-seed namespace as written above
does not work: deriving the namespace from each
peer's own identity gives *every peer a
different doc*, so no two peers ever sync.
The shipped bootstrap is:

- **Operator/test namespace pin**
  (`FERRIAGE_IROH_NAMESPACE`): a shared string
  whose blake3 is the namespace secret. Every
  peer opens the same namespace id
  deterministically with no ticket exchange.
  This is the hermetic-test and operator shape.
- **Mesh join by ticket** (production shape):
  the first peer to serve a doc ticket over
  `GET /peer/doc` (QUIC carrier dial path) is
  imported by joining peers, which then pin the
  namespace id in `.ferriage/iroh-doc.json`
  for restarts. Once joined, a peer never
  re-imports.

The rest of the decision stands. Three WP-3
implementation findings, each pinned by a
regression test (full routine 66/2 — Layer 3
baselines pending operator sign-off, a known
item since session 060):

1. **Tombstones win the projection.** The doc
   head is keyed `(author, key)`, so one path
   has N rows and `doc.del` adds an empty row
   without removing the old content rows.
   `docEntriesToManifest` must collapse by the
   same `(updated_at, peer_id, sha)` LWW across
   *all* rows with markers included — ignoring
   markers makes a deleting peer look like it
   still serves the file and the origin-delete
   gate never fires.
2. **Publish never re-authors copies.** A
   ledger-known pulled copy whose origin is
   another peer is never re-imported under the
   local author (that would stamp it with a
   fresh doc time and flip its ledger origin,
   permanently breaking edit convergence and
   the delete gate). Only the origin's own
   writes import, and only when the head winner
   is not already that same author+blob.
3. **Export picks the LWW winner.** The
   sidecar's `export_entry` selects the same
   winner `get_exact(author, key)` — a bare
   `get_one(key_exact)` may return a stale
   holder's copy. `AtomicWrite` writes pulled
   files 0644 (`CreateTemp`'s 0600 made synced
   files unreadable to operator tooling and
   broke the Layer 2.5 host-side content check).

## Consequences

- All peer↔peer state sync now rides doc sync +
  blobs sync (QUIC, already the carrier); the
  HTTP `/sync/*` surface is gone, and the
  `/peer.sock` serving path loses its /sync
  consumers (kept for WP-4/5 peers that still
  speak HTTP internally — meshread probes switch
  to the doc head, so it becomes dead code for
  sync, retained only for the operator API).
- State files on disk remain the source of truth;
  the doc + ledger are rebuildable views (a peer
  that loses `.ferriage/iroh-data/` re-imports
  the doc and re-derives entries from disk).
- The blobs store now holds every synced file
  content — WP-5 reuses it for volume snapshots
  (same store, bigger blobs), so dedup across
  state files and volumes is free.
- The doc ticket rides in the first sync round,
  so a joining peer needs no out-of-band ticket
  exchange; WP-4 gossip supplies dial candidates
  for `start_sync`, not doc identity.
