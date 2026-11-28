---
date: 2026-11-28
session: 84
slug: peer-sock-bootstrap
topics: [mesh, iroh, bootstrap, peer-sock]
---

# Session 084 — HE gap closed: 14 test peers reachable in the mesh

Added 14 DinD test peers via `scripts/test-peers.sh`. Three
gaps, all pre-existing since WP-2/WP-3:

1. **peer.sock default mismatch:** Go peer's mux socket
   default `/tmp/ferriage-peer.sock` ≠ sidecar's
   `/run/ferriage/peer.sock`. Every inbound QUIC stream died
   with "peer.sock connect failed" while the mesh looked
   fine. Dockerfile ENV masked it; DinD raw-binary runs hit
   it. Fixed in `serve.go`: default unified to
   `/run/ferriage/peer.sock` (the iroh.sock history pattern,
   now proven again on the second socket).
2. **URL entries die at manifest probe post-WP-3:**
   `GetManifest` for URLs is a hard error by design ("use
   peer-id + doc"). Aggregator resolves peer_id entries via
   CarrierFetcher. Harness now discovers each peer_id via
   GET /peer and PUTs peer_ids to the dev peer config. The
   entrypoint discovers the deploy peer's peer_id with one
   HTTP GET /peer at boot (trusted-seed moment) and seeds
   `FERRIAGE_PEER` with it.
3. **Hermetic dial substrate:** relay-only fleet cannot
   converge. Harness binds test sidecars 0.0.0.0:1930$i
   (loopback inside a DinD netns is invisible to the peer),
   relay disabled, and builds the `FERRIAGE_IROH_ADDR`
   bootstrap map (peer_id=bridgeIP:port) for the dev peer
   at boot. Gossip converges from there (no relay needed).
   Stale URL-seeded peer.json is purged + container
   restarted by the harness migration block.

Also fixed my session-083 wiring: `meshAgg.Self.Name` was a
boot-time snapshot; replaced with a live `NameGetter` (exact
`SyncStatus` pattern) — `nbg-dev` shows on the mesh self
row live. Named all 14 test peers via their own PUT
(using `nc` — BusyBox wget has no `--method`).

Verified: `GET /peer/mesh` shows self nbg-dev, 14 peers,
14/14 reachable, 14/14 named, hostnames test-p1..p14.
Full routine 68/0 (one mid-session partition-timing flake,
green on re-run).
