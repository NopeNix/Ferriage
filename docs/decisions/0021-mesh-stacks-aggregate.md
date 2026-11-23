---
status: accepted
date: 2026-11-23
---

# 0021 — Mesh stacks aggregate: all stacks in the mesh, one endpoint

## Context

Phase 5 menu point #4 (Stacks list) wants "all stacks *in the
mesh*, as a list with filters". Today `GET /stacks` only
covers the reporting peer's own adopted stacks — the UI
cannot see what another peer runs. The operator confirmed
(2026-11-23) that mesh aggregation ships in the same pass
as the Stacks table, not deferred.

The mesh-read layer (ADR 0015) already aggregates peer
identity + manifest across `FERRIAGE_PEER` peers with
per-peer tolerance; the stats range proxy (ADR 0020)
already proxies `peer=<url>` queries to one configured
peer. A stacks aggregate is the same shape in both
respects.

## Decision

**`GET /peer/mesh/stacks`** on the reporting peer:
concurrent fan-out to every reachable configured peer's
existing `GET /stacks` (plain HTTP, the ADR 0001 carrier),
plus the reporting peer's own stacks served locally —
self is never probed over HTTP (no recursion, mirrors the
ADR 0020 self rule). Data comes from each producing
peer's own daemon; nothing is synced or stored.

- Shape mirrors `GET /peer/mesh` (ADR 0015): `{self,
  peers[]}` where `self` is `{peer_id, stacks}` and each
  peer row is `{url, reachable, peer_id?, hostname?,
  stacks?, error?, error_kind?, probe_ms?}`. A dead peer
  is a `reachable:false` row with the ADR 0018
  `error_kind` vocabulary — never a 500. A single-peer
  mesh answers `peers: []`.
- Per-peer timeout: the existing meshread budget (3s),
  concurrent probes. Responses are `no-store`.
- **Hostname reuse**: the aggregator already fetches each
  peer's sampler snapshot for `/peer/mesh`; the stacks
  handler reuses the same `Fetcher.GetStats` call to
  label rows by hostname instead of a second probe.
- Dedup is a UI concern: the same stack name can exist on
  several peers (synced compose state) — rows are keyed
  `peer + name`. The server does not merge.
- Reachability is resolved from the live peer list
  (peerconfig Provider, ADR 0016), so a `PUT
  /peer/config` add is reflected on the next request.
  Self-skip via `SelfURL` (stale seed) applies.
- `GET /stacks` itself is unchanged (single-peer list,
  no peer field — backward compatible).

### Wire (additive, backward-compatible)

- `GET /peer/mesh/stacks` → `PeerMeshStacks{self, peers}`.
- Old peers have no `/peer/mesh/stacks` — the aggregator
  treats an unknown-route response as `error_kind: http`
  on that row; the page still renders the other peers.

## Consequences

- The Stacks page lists every mesh peer's stacks with a
  host column; a dead peer degrades to an offline note,
  never the page (mesh independence, ADR 0012/0015).
- The reporting peer gains no stored state and no sync
  traffic; cold add/remove of a peer needs no restart
  (live peer list).
- Any future UI peer reads through the same endpoint —
  zero peer-side work per UI instance.
