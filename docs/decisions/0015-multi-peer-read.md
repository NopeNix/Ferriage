---
status: accepted
date: 2026-11-22
---

# 0015 — Multi-peer read layer: GET /peer/mesh (WP 5.0.3)

## Context

Phase 5's Peers page (ROADMAP §5.2.2), Mesh Status topology
(§5.2.1), and cross-peer Peer Performance (§5.2.3) all need
one thing: a single UI instance that shows *all* mesh peers —
including UI peers — honestly. Today the UI only talks to the
peer its BFF proxies to. `GET /peer` and `GET /sync/manifest`
return *only the local peer's* data, and mesh configuration is
env-only (`FERRIAGE_PEER`, comma-separated peer URLs the peer
pulls sync from).

ROADMAP 5.0.3 poses one big question: where does fan-out
happen? **Peer-side aggregation** (this peer asks its
configured peers and serves one response) vs **UI-side
fan-out** (the UI asks every peer it knows about). The
operator decided **(a) peer-side aggregation** in session
030.

The mesh-independence principle (ROADMAP §5.2 intro) is the
hard constraint: the mesh must work with no stub dependencies.
Read what the mesh already knows; a dead peer degrades its
row only, never the page. No synchronous fan-out that hangs
on a dead peer.

## Decision

- **New endpoint: `GET /peer/mesh` on the peer.** The peer
  reports *configuration + last-known mesh view* in one
  response. The UI polls this one endpoint; the fan-out
  happens inside the peer, not the browser.
- **Wire shape** (typed in `internal/api`, OpenAPI
  `PeerMesh`/`PeerMeshSelf`/`PeerMeshPeer`):
  ```json
  {
    "self": {
      "peer_id": "…",
      "version": "dev",
      "commit": "2fb942d",
      "sync_peers": ["http://peer-b:8080"]
    },
    "peers": [
      {
        "url": "http://peer-b:8080",
        "reachable": true,
        "peer_id": "…",
        "version": "dev",
        "commit": "2fb942d",
        "entries": 3,
        "entries_total_bytes": 12345,
        "generated_at": "2026-11-22T…Z",
        "last_seen": "2026-11-22T…Z",
        "is_ui": false
      },
      { "url": "http://dead:8080", "reachable": false,
        "error": "Get \"http://dead:8080/peer\": dial tcp …", … }
    ]
  }
  ```
  - `self.sync_peers` = the configured `FERRIAGE_PEER` list
    verbatim (the only mesh topology this peer actually
    knows — there is no discovery protocol yet).
  - Each peer row: the configured `url`, `reachable` bool,
    and — when reachable — `peer_id` (from `GET /peer`),
    `version`, `commit`, `entries` (count from
    `GET /sync/manifest`), `entries_total_bytes` (sum of
    entry sizes), `generated_at` (manifest generation
    time), `last_seen` (when this peer's aggregation
    observed it, RFC 3339).
  - `is_ui` marks UI participants: a peer that serves the
    mesh endpoints but holds no stack state reports as a
    UI participant absence-of-state, not a stack host.
    Today no UI-peer binary exists (the UI is a BFF that
    proxies one peer), so this is **false on every peer
    in v0.1.0**; the field exists so the Peers/Topology
    pages can branch on it without a wire change later.
- **Per-peer fetching, per-peer failure.** For each
  configured peer URL the aggregator fetches `GET /peer`
  and `GET /sync/manifest` with a **bounded per-peer
  timeout (3s)**. Requests run concurrently (bounded
  semaphore, `len(sync_peers)` when small), so a dead peer
  costs at most one timeout — never the whole response.
  A peer that fails either fetch becomes a
  `reachable: false` row carrying a human-readable
  `error`; **the endpoint still answers 200**. A
  single-peer mesh (`sync_peers: []`) answers
  `{self, peers: []}` — the UI renders the empty state
  ("only this peer — add a peer to form a mesh").
- **No new stored state.** The mesh view is derived live
  from configuration + two already-existing endpoints.
  The peer keeps no cache of other peers' manifests;
  `last_seen` is the observation time of *this* request,
  not a persisted heartbeat. A peer restart loses nothing.
- **Not a CLI twin this session** (same rule as ADR
  0014): the typed response lands in `internal/api` +
  OpenAPI so the web types generate; a CLI command is a
  5.2-page scheduling call, not a wire-format issue.
- **Not in this ADR:** the Peers table, topology graph, or
  any new `FERRIAGE_PEER` mutation API. This ADR only
  defines what a peer *reports* about the mesh it already
  participates in. Peer naming (free-form name stored
  where), remove-a-peer, and onboarding progress UX are
  5.2-page decisions for the Peer List session.

## Consequences

- `GET /peer/mesh` is the aggregation point the 5.2 pages
  read: Peers = `peers[]` + `self`; Topology edges =
  `self.sync_peers` (configured pull direction); Peer
  Performance cross-peer picker reads the same rows'
  `peer_id` values (each peer's `/peer/stats` is fetched
  separately by the UI per row — stats stay per-peer,
  never aggregated into this payload).
- The UI stays a mesh participant, not a special node: it
  reads mesh state through the peer it is already
  configured to reach (BFF proxy), exactly like every
  other consumer. Adding a second UI instance pointing
  at another peer works without any change.
- One risk accepted: `GET /peer/mesh` does two HTTP
  round-trips per configured peer on every UI poll. At
  mesh sizes this project targets (<10 peers) and a 3s
  timeout, that is negligible; the endpoint is read-only
  and cacheable by the UI with the `stacks` live topic
  (manifest freshness) once WP 5.1 lands. If a mesh grows
  past that, the peer can cache the aggregation with a
  short TTL — a v0.2.0 tuning call, not a wire change.
