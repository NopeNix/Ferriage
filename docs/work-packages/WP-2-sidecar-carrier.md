# WP-2 — Sidecar carrier: Go peer dials peers by endpoint id through a Rust iroh daemon (session-proof)

## Why this exists (context)

Ferriage's CONCEPT mesh choice is Iroh; ADR 0034
decides the *how*: **a small Rust `ferriage-iroh`
daemon on localhost IPC** next to the Go peer per
host. Iroh is Rust-native; `iroh-blobs`/`iroh-docs`/
`iroh-gossip` are Rust-only (the official FFI surface
is endpoints/connections only). The community Go
binding ("Highly Experimental", a release behind,
musl-only) was rejected — the sidecar keeps the Go
binary pure-Go static and isolates the Rust runtime.
This WP's job is the **carrier swap**: same protocol,
new substrate. Docs (WP-3), gossip (WP-4),
blobs-snapshots (WP-5) build on this substrate.

## Read first (input snapshot)

- **ADR 0034** (sidecar shape, IPC, wire freeze).
- ADR 0033 (POST-with-body rule) — the peer↔peer
  surface at this WP's start is POST-only for payload
  endpoints. **WP-1 must be complete first**; the spec
  table below is the contract that WP-2 consumes. If
  `GET-with-data` still exists in the table, WP-1 is
  not done — stop and finish it.
- Full peer↔peer table to be carried (from the wire
  inventory): `/sync/manifest`, `/sync/blob`, `/peer`,
  `/peer/mesh`, `/peer/mesh/expand`, `/stacks/*`,
  `/stacks/*/services/*`, `/console` — every one of
  these is a *streamed* QUIC operation over iroh,
  not an HTTP request.
- ADR 0012 tombstone rule (restated here verbatim —
  WP-3 must not re-derive it): **origin-gated deletes**
  (delete fires only when the *origin* peer drops the
  path; absence elsewhere means "never had it"),
  **local deletes become tombstones** (vanished
  ledger-known path is tombstoned before pulling;
  never re-pulled from mesh holders), **content-aware
  tombstones** (same SHA honored dead forever; a
  different newer write revives the path),
  **per-peer error tolerance** (SyncOnce continues
  past a dead peer; errors only when every source
  failed).

## Decision (target shape)

- Unix-socket JSON-lines IPC (ADR 0034): envelopes
  `{id, op, peer_id?, payload?}`; ops `dial(peer_id)`,
  `serve(data)`; streams are length-prefixed byte
  frames proxied verbatim.
- `FERRIAGE_PEER` (configured URL list) stays as the
  *operator override* for testing/hosts that cannot
  join via gossip — not the discovery mechanism.
  Gossip (WP-4) supplies the default list; this WP
  supplies dial-by-id.
- Identity: `peer_id` = the endpoint id — same stable
  keypair as `.ferriage/identity`.
- WP-2's *transport*: hole-punching + relay fallback
  comes from Iroh itself; peer config does not change
  shape (still a URL-or-id list of *candidates*; the
  dial is by identity).

## Scope fence (must NOT touch)

- The sync *protocol* (manifest entries, blob
  fetch by hash, LWW, tombstones) does not change —
  WP-2 swaps the carrier only. **Docs (WP-3) is where
  the manifest→doc replacement happens** — not here.
- No volume-snapshot-over-blobs (WP-5).
- No peer↔peer HTTP additions after WP-1 — the
  freeze is active.

## Acceptance proof

- DinD test-peer mesh (layer 2): two peers sync a
  compose file through the sidecar with the same
  LWW/tombstone rules; a dead-peer drops to
  "offline", never "management dead".
- iroh dial by endpoint id works across the test
  mesh (containers on `deploy_default`).
- Layer 1 6/0; faster successive sessions run the
  full layer 2 (`scripts/test.sh` without `--fast`
  at WP close).

## Contract with next WP

The carrier is stable: WP-3 (docs) and WP-5 (blobs)
can build directly on the QUIC stream + endpoint-
dial shape without touching the transport.
