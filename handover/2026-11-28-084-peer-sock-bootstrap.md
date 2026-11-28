---
date: 2026-11-28
session: 84
slug: peer-sock-bootstrap
topics: [mesh, iroh, bootstrap, peer-sock]
---

# Session 084 — HE gap closed: 14 test peers reachable in the mesh

Added 14 DinD test peers via `scripts/test-peers.sh` (the repo's
mesh-UI harness). Three gaps blocked them from the mesh — all
pre-existing since WP-2/WP-3 rather than regressions from the
naming work (session 083):

1. **peer.sock path mismatch** (the discovery-driver): the Go
   peer's default mux socket was `/tmp/ferriage-peer.sock`,
   the sidecar's default `/run/ferriage/peer.sock`. Every
   incoming QUIC stream died with "peer.sock connect failed"
   while looking healthy. Production images mask this because
   the Dockerfile sets the ENV; DinD raw-binary runs do not.
   Fixed by unifying the Go default to `/run/ferriage/peer.sock`
   (serve.go) — same class of bug the `carrier.go` history
   documented for `iroh.sock` during WP-3, now impossible.

2. **URL entries are unsupported post-WP-3**: the dev peer's
   mesh config listed test peers by URL and landed on
   `GetManifest: HTTP /sync/manifest retired` — 14 permanent
   offline rows. The aggregator already resolves peer_id
   entries via CarrierFetcher (QUIC); the harness now discovers
   each peer's peer_id via its own `GET /peer` (the same
   endpoint the aggregator probes) and PUTs peer_ids. Relay-
   only configs still cannot be reached by endpoint id alone
   (no addressing info), so:

3. **Hermetic dial substrate**: each test sidecar now binds
   `0.0.0.0:1930$i` (bridge IP — loopback inside a DinD netns
   is invisible to the peer) with `IROH_RELAY_MODE=disabled`,
   and the harness builds the `FERRIAGE_IROH_ADDR` bootstrap
   map for the dev peer (peer_id=IP:port entries for all 14).
   Entrypoint gets the deploy peer's peer_id via one HTTP
   GET /peer (the WP-4 trusted-seed bootstrap moment) and
   would otherwise leave the list empty for gossip to fill.
   Stale URL-seeded peer.json from older harness runs is
   migrated (deleted + container restart) — file wins over env.

Also fixed:
- `meshAgg.Self.Name` staleness (my session-083 wiring):
  replaced the boot-time snapshot with a live `NameGetter`
  (same SyncStatus pattern) — a rename reflects on the next
  `/peer/mesh` request, proven by `nbg-dev` before/after.
- Named all 14 test peers via their own `PUT /peer/config`
  (PUT done with `nc` — BusyBox wget has no method flags).

## Verified
- `GET /peer/mesh`: self `d565…` name `nbg-dev`; 14 peers,
  14/14 reachable, 14/14 named, hostnames test-p1..test-p14.
- Full routine `scripts/test.sh`: **68/0** layers 1–3 (one
  intermediate mesh partition flake, green on re-run).

## Not yet done
- `IROH_RELAY_MODE` still defaults to N0 on the deploy stack;
  the hermetic map is the intended dial substrate until every
  peer has a public addr (same as ADR 0036's LAN hermetic
  tests).
