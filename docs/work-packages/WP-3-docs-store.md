# WP-3 — Docs + blobs store: manifest → iroh-doc (session-proof)

## Why this exists (context)

WP-2 made the protocol ride QUIC. WP-3 is where Iroh
becomes *more than a carrier*: the sync manifest
becomes an **iroh-doc** (key-value store over
**iroh-blobs**), so Ferriage gets CRDT merge,
content-addressing, and dedup for free, on top of
the unchanged Go sync policy (ADR 0012). Rust is
required (blobs/docs/gossip aren't in the Go FFI) —
this is the "Iroh-first" read of the existing
protocol, and the highest product value in the tree.

## Read first — Tombstone rule, verbatim (do not re-derive)

> **Origin-gated deletes.** Each manifest entry
> carries `origin_id`: the peer that last *wrote* the
> content. A delete fires only when the **origin**
> peer drops the path. Absence from any other peer's
> manifest means "this source never had it".
>
> **Local deletes become tombstones.** At the top of
> every `Apply`, any ledger-known synced path that
> has vanished from the state dir is converted to a
> tombstone before pulling anything. The peer honors
> its own delete and refuses to re-pull the file.
>
> **Content-aware tombstones.** The tombstone keeps
> the deleted entry's lineage (`UpdatedAt`/`OriginID`/
> `SHA256`). The exact deleted bytes (same SHA) are
> honored-dead forever; a different, newer write
> revives the path.
>
> **Per-peer error tolerance.** Sync continues past a
> peer that fails to answer; it errors only when
> *every* source failed.
>
> (ADR 0012; this is the policy that killed the
> "operator rm healed back" bug.)

The doc must preserve all four properties on the new
carrier. If the doc model cannot express one of them,
that is a design blocker — stop and ADR it, do not
silently drop the rule.

## Input snapshot

- WP-2 carrier (dial-by-id + byte streams, docs/blobs
  *not yet used*).
- ADR 0001 wire shape: entries `{path, sha256, size,
  mtime, updated_at, origin_id}`; the on-disk layout
  is plain files under `stacks/<name>/…`; the ledger
  lives at `.ferriage/sync-ledger.json` and is never
  synced.
- `scripts/test.sh` Layer 2.5 (3-container full mesh:
  fan-in, cross-peer edit, partition heal, delete
  propagation) — the acceptance harness.

## Decision (target shape)

- One **iroh-doc** per state dir. Entries:
  `path → {blob_hash, updated_at, origin_id}`.
- File contents become **iroh-blobs**; the doc holds
  hashes, the Go policy does the fetch-apply.
- The 4 tombstone properties above are preserved
  on the doc; the "origin peer drops the path"
  predicate becomes "doc entry absent at the origin
  head" — everything else is identical.
- The HTTP `/sync/*` endpoints are retired with
  this WP (meshread proxies that depend on them
  collapse to stubs or are removed — no compatibility
  shim; this substrate swap is already a breaking
  change point).

## Scope fence

- The Go sync *policy* (LWW, tombstones, ledger)
  does not change — only its backing store.
- **blobs for volume snapshots is WP-5** — this WP
  stops at state-file blobs (documented, content
  addressed; the dedup-delta is WP-5's headline).
- Gossip is WP-4 — WP-3 must not need config to
  discover peers; WP-2's configured list still works
  as the dial candidates.

## Acceptance proof

- Layer 2.5 3-peer chaos tests pass on the doc store:
  fan-in, cross-peer edit convergence, partition heal,
  delete propagation (origin-gated).
- `rm` on an origin propagates to every peer whose
  origin points at it — no heal-back.
- Layer 1 6/0 + full `scripts/test.sh` green at
  WP close (chain on the layer-2 mesh).

## Contract with next WP

After this WP, mesh state is a doc + blobs; WP-5
(volume transfer) reuses the same blob store their
snapshots ride on. Gossip (WP-4) replaces the
configured dial list — WP-3 assumes it stays
configured until then.
