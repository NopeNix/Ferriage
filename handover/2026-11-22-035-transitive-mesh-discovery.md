---
date: 2026-11-22
session: 035
slug: transitive-mesh-discovery
topics: [phase5, mesh-discovery, adr-0017]
---

# Session 035 — Transitive mesh discovery (ADR 0017)

## Why

Mesh Status rendered a star (`self → each configured
peer`) because `/peer/mesh` only returned the reporting
peer's own `sync_peers` and each row carried no topology
of the remote peer. Operator (correctly) objected: a mesh
is not a star.

## Done

- **Wire (additive, backward-compatible):**
  - `GET /peer` gains `sync_peers` (omitted when empty
    via `omitempty`); `cmd/peer` wires
    `NewHandlerWithPeers(..., peerCfg.Get)` (live list,
    ADR 0016).
  - `GET /peer/mesh` peer rows gain `sync_peers`
    (from the remote's `/peer` response; dead rows omit).
  - OpenAPI + `web/src/api/types.ts` regenerated from the
    newly built peer; `gen:check` green.
- **Backend transitive discovery (`internal/meshread`):**
  `Aggregator.Aggregate` BFS-expands through reachable
  peers' `/peer/mesh` views, merging every node's
  `sync_peers`. Bounds: `MaxDepth=3`, `MaxPeers=64`
  (incl. self), per-hop 3s timeout, failure keeps the
  direct row — never a 500.
- **Frontend merge (`web/src/nav/meshGraph.ts`):**
  resolves each `sync_peers` URL (plus `peer_id` alias)
  to a node and merges directed pull relationships into
  canonical lines (`directed` when one side lists the
  other, `count=2` mutual when both do). Unresolved
  URLs stay unresolved (no phantom edges). Edge
  freshness is reachability-based; manifest staleness
  remains a row-level signal.
- **Mesh Status legibility:** directed = solid +
  arrowhead, mutual = dashed no arrow, offline = faint
  dotted, stale = muted. Animation removed (marching
  dashes read as "mutual"). Details panel shows
  "pulls from" per node. Legend updated.
- **Tests:** Go — new `TestTransitiveDiscoversPeersBeyondDirect`
  + `TestTransitiveStopsAtDepthCap` (fakeFetcher gains
  `GetMesh`); web — meshGraph 8→9 (transitive B→C,
  pure transitive, mutual collapse, unresolved URL).
  Layer 1 **6/0**, web **74/74**, `gen:check` green.
- **ADR 0017** (`docs/decisions/0017-transitive-mesh-discovery.md`)
  + index row. Honest UI-peer note inside: v0.1.0 UI is
  a BFF (`is_ui` false); when a UI-participant binary
  lands, its row flows through this path unchanged.

## Live proof (dev stack)

New image (`8d9299d`) on the dev peer + all 4 test peers
(`dc155ea`→ new peer binary rebuilt in the `skeleton`
image). Test peers rewired from hub to peer-to-peer:
p1↔p2, p1↔p3, p3↔p4, p2→dev, p4→p2, p2→p4. `/peer/mesh`
on `:18080` returns each peer's actual `sync_peers`;
Mesh Status shows the merged cross-connected graph
(screenshot verified on `:8435`, light). Dev stack
rebuilt + redeployed.

## Operator asks / notes

- The `p2 → peer:8080` alias (test peers list the hub
  as `http://peer:8080`, but dev's peer_id is its hash)
  does not resolve to the `d565…` node — by design
  (unresolved, no phantom edge). The dev↔p2 pair is
  still shown via dev→p2, just not marked mutual. A
  canonical per-peer URL in the wire would fix this if
  it ever matters.
- Force layout remains somewhat tangled with 10 edges;
  force-directed was operator-confirmed (032) — layout
  tuning is a later polish call.

## Next

- **Session 036: WP 5.2 #3 Peer Performance page** —
  `GET /peer/stats` snapshot + sparkline history, peer
  picker (transitive picker now free via `/peer/mesh`),
  live `peerstats` topic.
