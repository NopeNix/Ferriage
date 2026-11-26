---
status: accepted
date: 2026-11-25
---

# 0034 — Iroh as substrate: Rust sidecar carrier (not CGo, not Go-native)

## Context

Ferriage's CONCEPT-level mesh choice has always been
Iroh (ADR 0001: "carrier swap to Iroh/QUIC later
changes the carrier, not the protocol"). The carrier
delivers NAT traversal, hole-punching, relay fallback,
key-addressed dialing, and authenticated encryption —
the things HTTP-to-explicit-URLs cannot (CGNAT peers
behind symmetric NAT are permanently unreachable; peer
DNS URLs change on container recreate; there is no
transport-level identity).

Iroh is Rust-native. Options evaluated: (a) Rust sidecar
next to the Go peer, (b) CGo binding of the official
`iroh-ffi` (FFI alone is QUIC-only; the blessed
`iroh-blobs`/`iroh-docs`/`iroh-gossip` are Rust-only),
(c) community Go FFI (`decentral1se/iroh-go`, marked
"Highly Experimental", pinned a full release behind,
musl-only, and ─ per its own README ─ 344 upstream
patches), (d) Go-native libp2p/quic-go (Iroh's
properties without Iroh; breaks the conceptual choice).

The operator chose: **full Iroh, sidecar**. Rust is
the only direction where iroh-docs/blobs/gossip are
available at the latest release. The sidecar also
isolates the Rust runtime from the Go peer (no CGo
cross-compile chain in the Go build, no Rust panic
taking the peer down).

## Decision

- **Architecture**: each host runs the existing Go
  `ferriage-peer` plus a small Rust `ferriage-iroh`
  daemon. The peer talks to it over a **localhost unix
  socket** (no network, no TCP, no auth — same trust
  model as `peer/` on the trusted net).
- **IPC shape (minimal, planned v1)**: JSON lines
  over the unix socket, each request one envelope:
  `{id, op, peer_id?, payload?}` → `{id, ok, error?,
  stream_ticket?}`. Ops: `dial(peer_id)`,
  `serve(stream data)`, `status()`. Streams are
  length-prefixed byte frames proxied verbatim.
- **Protocol stays**: the manifest/blob/sync wire
  (ADR 0001/0012/0016) unchanged, carried over the
  QUIC stream. `peer_id` becomes the iroh endpoint id
  (hex of the existing ed25519 pubkeysemi — stable
  identity is the same keypair whether it came from
  `.ferriage/identity` or as an endpoint key).
- **Wire freeze**: **no new HTTP peer↔peer endpoints**
  after WP-1 (POST hygiene, session 072+.ADR 0033),
  until the Iroh carrier lands. POST-with-body is the
  correct shape for payloads that grow (mesh trees,
  known-sets); any new HTTP endpoint is future
  migration debt.
- **Security**: carrier encrypted by construction
  (QUIC). Operator API (peer HTTP, BFF) stays as is:
  plaintext on the trusted net / behind reverse-proxy
  termination (ADR 0004 unchanged).
- **Test posture**: DinD test peers run both binaries
  the same way Phase N ships them (bind-mount).

## Consequences

- Go binary stays pure-Go static; the image grows by
  one Rust binary and one compose service (the sidecar
  runs next to the peer in the same container, not a
  second container — PID sharing is deliberate to keep
  identity + liveness coupling one unit).
- blobs/docs/gossip available at the latest Iroh
  release from day one; no FFI backports needed.
- All peer↔peer HTTP migration debt stops at WP-1.
- Identity: endpoint id = peer_id; stable across DNS
  churn, container recreation, IP change.
