---
date: 2026-11-27
session: 079
slug: wp4-gossip-discovery
topics: [wp4, gossip, ADR-0036]
---

# Session 079 — WP-4 shipped: gossip discovery (ADR 0036)

Operator-locked design ("one trusted seed, then the roster
spreads itself"): seed at onboarding → gossip presence inside
the doc-namespace room → roster answered only over
authenticated QUIC → `PUT /peer/config` survives as pinning.
ADR 0036 (accepted) + indexed + ROADMAP Phase 6 WP-4 checked.

## What shipped

- **Rust sidecar** (`iroh/src/gossip.rs`): namespace-topic
  room (TopicId = namespace-id bytes), presence JSON
  `{peer_id, addr_hint, version, ts}`, MemoryLookup
  bootstrap for friend hints, `gossip_peers` IPC
  (`{peers, seed}`), re-join after `doc_import`.
- **Go side**: `Provider.Effective()` = (pin-in ∪ gossip)
  − pin-out, capped; `peer.json` gains `exclude_peers` +
  `max_neighbours` (v2, backward-compat); `/peer`, sync
  pull, meshread, migrate dial the effective set;
  `GET /peer/config` reports configured lists only.
- **Carrier**: `GossipPeers` IPC client.
- **Twins**: MCP `set_peer_config` (+exclude/max), CLI
  `peer config set --exclude/--max-neighbours`, UI
  MeshConfig pinning fields (web 169).

## Two real bugs found by the hermetic proof

1. Room topic was `blake3(hex(namespace))` — docs uses
   `namespace.into()` (raw id bytes): two different rooms,
   mesh never met. Fixed to raw bytes.
2. Bare bootstrap ids have no addressing info under
   `RelayMode::disabled`: `dial failed: No addressing
   information available`. Fixed with a MemoryLookup fed
   from the ADDR cache (prod relay/DNS masks this).

## Proof (all hermetic, one friend hint, namespace pin)

- **Self-assembly**: stack on A on B+C in **1s**, zero
  `FERRIAGE_PEER` entries anywhere. `/peer` dial sets form
  the full A↔B↔C triangle.
- **Seed-kill**: A stopped, B→C still syncs.
- **Late joiner**: D (hint: B only) catches up.
- **Stranger (Lock 2)**: E on a different namespace never
  enters any dial set, never imports the mesh namespace.
  Unit-pinned in `peerconfig/stranger_test.go`.
- Layer 1 **6/0**; dev rebuilt (peer+ui) :8435 healthy.
- CDP screenshot of MeshMap saved
  (`tests/baselines/ui-2026-11-27-wp4-mesh-map.png`) —
  note: capture *works* from this shell via the
  `cdp-shot`/`cdp-interact` CDP scripts; the session-060
  "capture fails here" note looks stale (Chrome at
  `/opt/google/chrome/chrome` + `node scripts/cdp-*.mjs`).

## Next

WP-5 (blobs snapshots). Queued: adopt-dialog test vs
`seed-legacy2`; ROADMAP Phase 5.2 #6.
