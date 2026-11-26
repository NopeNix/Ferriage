---
date: 2026-11-26
session: 075
slug: wp2-sidecar-carrier
topics: [wp2, iroh, sidecar, carrier, quic]
---
# Session 075 — WP-2 sidecar carrier (ADR 0034): QUIC dial-by-id live

`ferriage-iroh` Rust sidecar (`iroh/`, iroh 1.0.0, rust:1.91-alpine):
Unix-socket JSON-lines IPC (`dial`/`status`), endpoint id = the
peer's `.ferriage/identity` ed25519 keypair (seed = first 32 of the
Go 64-byte private key), QUIC dial by peer_id, streams are raw
HTTP/1.1 proxied verbatim. Go side: `internal/carrier` (classify
URL vs 64-hex peer_id, IPC client, mux on a Unix socket), sync +
meshread route per entry (HTTP fetcher for URLs, carrier for
peer_ids), peerconfig Validate accepts peer_ids, migrate
CarrierPeerClient via a `PeerOps` router (buffered transfers —
chunked-stream relay is the named next step), Dockerfile rust
stage (image 209→240MB), entrypoint (sidecar + peer, PID 1 = peer).

**Three bugs, all expensive to re-derive:** (1) Ed25519: Go
`PrivateKey` is 64 bytes (seed‖pub); `SecretKey::from_bytes`
wants the 32-byte seed — a 64-byte input fails `bad key length`,
and the endpoint id must equal peer_id. (2) Preset: with
`IROH_RELAY_MODE=Disabled` the N0/N0DisableRelay pkarr/DNS
lookups stall dials — `Minimal` (no lookups) connects loopback
direct. Verified by a minimal pair-probe binary, not by reading
docs. (3) HTTP framing into the peer mux: json.Encoder over
http.Server uses Content-Length, so read-to-EOF hangs on
keep-alive — the sidecar reads exactly one Content-Length body.

**Hermetic dialing:** `EndpointAddr::new(id)` carries no direct
address → hermetic tests need `FERRIAGE_IROH_ADDR=peer_id=host:port`
+ `FERRIAGE_IROH_BIND_ADDR` (BindOpts with prefix 0 + default
route — bare `bind_addr` makes a /32 and cannot send out; hostnames
are invalid socket addrs, use IPs). Production (no env) = N0 preset
+ public relays + DNS/pkarr; dev sidecar landed on
`euc1-1.relay.n0.iroh.link`.

**Proofs:** host E2E (two peer binaries + two sidecars on host,
peer_id-only) both directions; DinD two `ferriage:wp2` containers
on wp2net — A→B: 1, B→A: 1, dead peer → reachable:false, A keeps
serving. Layer 1 6/0 throughout. Dev rebuilt `a36e2f7-wp2`
:18080/:8435; test peers still ride HTTP (operator override —
WP-2 contract).

**Not done (named, not hidden):** self-skip when a peer lists its
own peer_id; meshread range-proxy + stack-proxy over carrier
peers (only the probe path rides carrier today); migrate
chunked-stream relay (buffered 64MB cap over carrier);
WebSocket console over QUIC (needs a stream-WS relay — WP later).
Cargo.lock intentionally committed (reproducible builds);
`iroh/target/` ignored.
