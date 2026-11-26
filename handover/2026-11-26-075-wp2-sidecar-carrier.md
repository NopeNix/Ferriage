---
date: 2026-11-26
session: 075
slug: wp2-sidecar-carrier
topics: [wp2, iroh, sidecar, carrier]
---
# Session 075 — WP-2 sidecar carrier (ADR 0034)

## What shipped

Rust `ferriage-iroh` sidecar (`iroh/`, iroh =1.0.0,
rust:1.91-alpine, musl static ~22MB) + Go carrier seam.
Endpoint id = the peer's `.ferriage/identity` ed25519
keypair (seed = first 32 bytes of the Go 64-byte private
key). Localhost Unix IPC, one JSON line per request:
`dial(peer_id, request_b64)` / `status`. Streams are raw
HTTP/1.1 bytes relayed verbatim. Go peer serves the same
mux on TCP (operator API) and `peer.sock` Unix (carrier).

Go: `internal/carrier` (classify URL vs 64-hex peer_id,
IPC client, WriteHTTPRequest/ParseHTTPResponse,
ServeMuxOnUnix), `internal/sync` CarrierFetcher +
PerPeerFetcher (LWW/tombstone logic untouched), meshread
CarrierFetcher + per-entry routing in Aggregate/probe/
StacksHandler, peerconfig Validate accepts peer_ids,
migrate CarrierPeerClient behind a PeerOps router
(clientFor). Dockerfile: new rustbuild stage; image
209→240MB; `deploy/entrypoint.sh` runs sidecar + peer
(sidecar tolerates a missing identity file on first
boot). Compose: IROH_RELAY_MODE/URLS, FERRIAGE_IROH_ADDR
+ FERRIAGE_IROH_BIND_ADDR env passthrough.

## The three bugs (do not re-derive)

1. **Keypair shape**: Go `ed25519.PrivateKey` is 64 bytes
   (seed‖pub); `iroh::SecretKey::from_bytes` wants the
   32-byte seed. First symptom: `bad key length`.
2. **Preset for Disabled**: with `IROH_RELAY_MODE=Disabled`
   the N0/N0DisableRelay pkarr/DNS lookups stall dials;
   `presets::Minimal` (no lookups) connects loopback
   direct. Proved with a minimal pair-probe binary.
3. **HTTP framing**: json.Encoder over http.Server adds
   Content-Length; read-to-EOF hangs on keep-alive. The
   sidecar reads exactly one Content-Length body.

Hermetic dialing: `EndpointAddr::new(id)` has no direct
address → tests inject `FERRIAGE_IROH_ADDR=peer_id=host:port`
+ `FERRIAGE_IROH_BIND_ADDR` (BindOpts prefix 0 + default
route; bare `bind_addr` makes a /32 that can't send out;
hostnames are not socket addrs — use IPs). Production
default (no env) = N0 preset + public relays + DNS/pkarr;
dev sidecar came up on `euc1-1.relay.n0.iroh.link`.

## Proofs

- Host E2E: two peer binaries + two sidecars on host,
  peer_id-only — sync both directions (37ms rounds).
- DinD: two `ferriage:wp2` containers, A→B: 1, B→A: 1,
  B stopped → A `reachable:false`, A keeps serving healthz.
- Dev stack rebuilt `a36e2f7-wp2` :18080/:8435, sidecar
  ready, `/api/peer/mesh` live (14 test peers on the
  HTTP override). Layer 1 6/0 throughout. Full
  `scripts/test.sh` not run (WP close is the place).

## Named gaps (next session, in order)

1. Self-skip when a peer lists its own peer_id (sync
   loop + meshread drop self by URL today, not by ID).
2. meshread range-proxy (`/peer/stats/range?peer=`) and
   stack-proxy (`/peer/mesh/stacks/...`) over carrier
   peers — only the probe path rides carrier today.
   The WS console proxy over QUIC needs a stream-WS
   relay (deferred below).
3. Migrate chunked-stream relay: CarrierPeerClient
   buffers whole transfers (64MB cap in `do()`); the
   incremental-frame IPC op replaces it when a >64MB
   volume migrate over carrier is actually needed.
4. `scripts/test-peers.sh` still pulls `nopenix/ferriage:skeleton`
   for the bindir — with the new image built it should
   extract from the freshly built tag instead.
