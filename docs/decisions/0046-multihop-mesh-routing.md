---
status: accepted
date: 2026-12-04
---

# 0046 — Multi-hop mesh routing: discovery merge, next-hop proxy, direct-vs-seen gossip

## Context

The test mesh is deliberately a clique (session 131 pins
every peer to every peer), so two hidden assumptions in the
mesh code never surfaced:

1. **Discovery assumes "discovered = directly dialable."**
   `Aggregator.Aggregate()` learns peers via
   `POST /peer/mesh/expand` (ADR 0033), then *probes every
   discovered candidate directly from the reporting peer*.
   In any partial topology (line, ring, tree) the far peer
   has no route from the reporter and comes back as an
   **offline row** — the transitive data the remote peer
   already computed is discarded and re-probed. Depth is
   also hard-capped at 3, so anything ≥4 hops away can
   never appear regardless of topology.
2. **The mesh proxy assumes "`?peer=` is a direct
   neighbor."** `StackProxyHandler.resolvePeer()` 404s
   anything not in the reporting peer's own list and
   `peerCall()` dials it directly. No forwarding exists
   anywhere in the stack, so a request from the UI to a
   peer two hops away fails even when the relay chain is
   healthy.
3. **Gossip presence conflates "seen" with "dialable."**
   `Presence::record()` lands every flooded announce in
   `gossip_peers`, which `Effective()` unions into the
   dial set. On a line topology every peer learns the
   whole chain and dials non-neighbors (timeouts, no
   route) unless the operator pins `exclude_peers`
   (ADR 0036) for every non-edge — operational tax that
   grows with the mesh.

Session 133 proved all three against a live dev-A-B-C-D
snake (each link its own /24, no route A→C/D): sync rounds
green on every hop, Mesh Map from dev showed only A
(B/C/D offline + one unresolved edge), and proxy to D
would 404. The snake stays as the permanent regression
fixture (`scripts/snake-peers.sh`).

## Decision

Split the planes: **sync stays epidemic** (already
topology-proof — no change), while discovery and data
become routed.

### 1. Discovery: merge expand rows verbatim, never re-probe

`POST /peer/mesh/expand` returns the remote peer's full
`PeerMeshResponse` — reachable rows with hostname, stats
sample, `sync_peers`, and `load_status` for every peer the
remote peer reaches. The aggregator merges those rows
**verbatim** into its own response instead of probing
candidates itself:

- Direct probes remain only for the reporting peer's own
  effective dial set (pin-in ∪ gossip, ADR 0036).
- A row merged from an expand keeps the reporting
  frontier peer as its **route** (`via`): the UI renders
  it as a leaf with the merged edge set; a later data
  request uses that route (see 2).
- `MaxDepth` default rises 3 → 16 (diameter-aware);
  `MaxPeers` (64) and the caller known-set dedupe
  (ADR 0033) are the actual amplification guards —
  depth was never one of them; the known set already
  bounds total discovery.

Wire-compatible: responses keep the exact
`PeerMeshResponse` shape; old peers answer expand the
same way (they already return full rows — the aggregator
just didn't use them). No new endpoint.

### 2. Data: next-hop routing in `peerCall`

One routing layer for the whole peer-to-peer data plane
(stack proxy incl. WS console, stats range, mesh stacks
aggregate, migrate fetch):

```
peerCall(peer):
  peer in effective dial set  -> dial directly (as today)
  else if peer in routing table (via next-hop) -> forward
      the SAME request (method/path/body/headers) with
      ?peer=<target> intact to the next-hop peer;
      the next-hop repeats this rule.
  else -> 404 (unknown peer, as today — SSRF guard)
```

- **Recursive delegation over existing routes.** No new
  public endpoint; the next-hop peer runs the identical
  `StackProxyHandler`/`peerCall` logic against its own
  list. `?peer=` stays a routing key (ADR 0033 honored:
  payload in body, query carries routing only).
- **`Via` header, peer-to-peer only.** Each hop appends
  its peer_id; the last hop (owner) strips it before
  hitting local handlers. Zone 2 is trusted operators
  (AGENTS §4), so `Via` is diagnostic, not auth — the
  auth boundary stays the BFF OIDC gate. The BFF never
  sees `Via` (the reporting peer is the edge).
- **Loop safety:** hop limit 16 (chain diameter) with
  loop detection (target already in `Via` → 502 with
  `error_kind: loop`). A broken mesh fails honestly and
  fast, never loops forever.
- **SSRF guard preserved:** `?peer=` must resolve to a
  known peer_id (peer.json pin, gossip presence, or the
  routing table learned from expand). Anything else is
  404 — never an arbitrary host dial.
- **WS console:** same recursion in `serveWS` /
  `serveWSQuic` — one byte-pipe per hop, upgrade head
  forwarded verbatim (peer.sock carrier unchanged).
- **Why not Iroh relay?** Public relay helps NAT
  traversal but is an external dependency that dies in
  hermetic/air-gapped fleets. Native next-hop routing
  works with relay disabled (the test fleet runs
  `IROH_RELAY_MODE=disabled`). If Go-side routing ever
  proves too slow, the routing table can later feed
  relay hints — the decision here is protocol, not
  transport.

### 3. Gossip: direct vs seen

The sidecar reports two sets over the existing
`gossip_peers` IPC op payload:

- `gossip_direct` — actual HyParView neighbors
  (`NeighborUp`) plus peers with a successful dial in
  the addr cache (a working route exists).
- `gossip_peers` (existing) — all flooded presence
  (seen, may be 2+ hops away).

`Effective()` unions pin-in with **direct** only.
`exclude_peers` remains as the operator override
(ADR 0036 unchanged) but is no longer required to keep
a line/ring topology dialable — the snake script drops
its exclude pins as the proof.

## Consequences

- Mesh Map draws partial topologies (line/ring/tree) —
  B/C/D become reachable rows with real hostnames and
  stats, not offline stubs. The "1 unresolved config
  entry" class of UI noise disappears for routed peers.
- The UI can read/write/exec on any peer reachable
  through the mesh ("meshproxy carries data with no
  direct connection" — the session-133 ask).
- A peer's removal from a link still degrades to
  honest 502/offline for the far side; the near side
  keeps working (mesh independence, CONCEPT req. 9).
- Wire freeze (ADR 0034) survives: no new peer-to-peer
  HTTP endpoints; `Via` is a hop-by-hop header, not a
  wire-visible payload.
