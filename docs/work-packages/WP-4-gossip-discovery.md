# WP-4 — Gossip discovery: peers find each other, no config (session-proof)

## Why this exists (context)

Today a peer connects only to peers it is *configured*
to know (`FERRIAGE_PEER` + `PUT /peer/config`, ADR
0016; transitive *revelation* of configured links via
`GET /peer/mesh`, ADR 0017 + the known-set POST in
ADR 0033). The operator asked whether the mesh could
build itself. Iroh's answer: **iroh-gossip** — a
publish-subscribe overlay where peers announce
presence and neighbors converge, without anyone
being configured. WP-4 replaces peer discovery with
gossip; `sync_peers` becomes a preference/pinning
list, not the source of truth for *who exists*.

## Read first

- ADR 0016 (mutable `sync_peers`, `PUT /peer/config`,
  SSH teardown, live swap) and ADR 0017 (transitive
  mesh discovery over sync_peers links, `sync_peers`
  wire field on `/peer`, BFS in `meshread.Aggregate`,
  MeshMap edges from sync_peers).
- ADR 0033 (known-set known-peer dedup) — gossip
  supersedes it as *discovery*, but the *caller's
  known-set* pattern is what bounds expansion at
  scale. Keep both: gossip discovers, known-set dedupes.
- WP-2 (sidecar, dial-by-endpoint-id) — gossip
  output feeds the sidecar's dial candidates.
- ADR 0012 (tombstones) — the test-peer mesh proving
  this WP runs on the same LWW/delete semantics as
  WP-3.

## Decision (target shape)

- **Announce**: each peer's sidecar joins a gossip
  room (e.g. a well-known topic) and advertises
  `{endpoint_id, peer_id}`; presence is *best-effort*
  discovery, not authority.
- **Neighbors**: a peer converges its neighbor table
  to *reachable, speaking* peers. **The MeshMap
  graph model must not change** for this WP — edges
  are still derived from (gossip-discovered)
  sync/neighbor lists the same way ADR 0017 edges
  were derived from `sync_peers`.
- **Policy survives**: `PUT /peer/config` stays as a
  *pinning/max-fanout* preference (operator can pin a
  peer in/out, cap fan-out). The operator no longer
  needs it to grow the mesh.
- **First contact still needs a ticket**: a gossip
  room identifies *presence*; the initial dial uses
  the endpoint invitation (a connection string/ticket
  handed from one peer's sidecar to the other's).
- **Self-assembling mesh acceptance**: test peers
  converge without any `PUT /peer/config` — start
  all 14, watch MeshMap draw the self-built graph.

## Scope fence

- The host-level *identity* does not change:
  gossip never accepts a peer's identity on a
  peer's word alone; the endpoint key proves it.
- Tombstone/sync policy unchanged (WP-3 owns it).
- Blobs snapshots unchanged (WP-5).
- **Paid relay fallback stays out** — hero-path:
  hole-punching on public NATs, relay only if Iroh
  itself falls back. No new relay operator process.

## Acceptance proof

- Test-peer mesh self-assembles: `docker compose down;
  up`, no `PUT /peer/config`, MeshMap shows all
  peers with edges within <1 min.
- A peer started later joins via gossip and pulls
  state from the converged mesh.
- Layer 1 6/0 + CDP shot of the self-assembled
  MeshMap.

## Contract with next WP

Peer discovery is a mesh property. WP-5 (blobs for
volumes) assumes dial-by-id + gossip-discovered
candidates.
