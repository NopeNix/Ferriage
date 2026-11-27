---
date: 2026-11-27
session: 079
slug: wp4-gossip-discovery
topics: [wp4, gossip, ADR-0036, iroh]
---

# 079 — WP-4 gossip discovery (ADR 0036)

## Takeaways

- **iirc topic = namespace.id bytes**: iroh-docs subscribes
  `namespace.into()` — hashing the hex string isolates our
  room from docs' room forever. Presence never converged
  until the topic matched docs' byte-for-byte.
- **Bare bootstrap ids need MemoryLookup**: gossip bootstrap
  dials go through endpoint address lookup; with
  `RelayMode::disabled` a bare id fails "No addressing
  information available". Feed FERRIAGE_IROH_ADDR hints
  into a MemoryLookup at sidecar startup; prod relay/DNS
  masks this bug.
- **Cargo registry lives in a docker volume**:
  `ferriage-cargo-reg` at `/usr/local/cargo/registry`
  inside `rust:1.91-alpine` — `cargo fetch` there once;
  later `cargo check` runs mount it read-only-ish.
- **Proof script**: `/tmp/wp4-proof.sh` (kept in /tmp, not
  repo — hermetic 3-peer, friend hint only, seed-kill,
  late joiner, stranger). Leftover wp4-* containers
  squat QUIC ports; randomize the base.
- **CDP capture works from this shell**: Chrome at
  `/opt/google/chrome/chrome` + `node scripts/cdp-shot.mjs`
  / `cdp-interact.mjs` — the session-060 "capture fails"
  note is stale. Hash routes: `/#/mesh-map`, `/#/stacks-list`.

## Result

WP-4 shipped: gossip discovery, pinning (exclude/max),
stranger Lock-2 pinned, event loop proven. Layer 1 6/0,
web 169, dev :8435 rebuilt. Next: WP-5 blobs snapshots.
