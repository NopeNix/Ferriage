---
date: 2026-11-30
session: 098
slug: bootstrap-map-threading
topics: [bootstrap, iroh, migrate, test-fleet]
---

# Session 098 — FERRIAGE_IROH_ADDR threaded to every sidecar

## Approach (operator-confirmed)

The map route (097's shelf alternative) over Direction 2
(relay/pkarr): `peer_id` is already the single unique
identifier (ed25519 pubkey, Go identity == iroh endpoint
id by construction); `FERRIAGE_IROH_ADDR` is its address
half — a static peer_id→socketaddr table the sidecar
feeds into the address cache, gossip seed, and the
endpoint MemoryLookup, which is also what the blobs
Downloader resolves through. So the map fixes carrier,
docs, gossip AND blobs in one move; Direction 2 stays
scoped for production (relay/pkarr) only.

## Changes (scripts/test-peers.sh only)

1. Overlay bakes `FERRIAGE_IROH_ADDR` into every test
   peer at creation, read from `/tmp/bootstrap-map.txt`.
2. Wiring pass computes the map for ALL 18 peers + the
   dev peer (the dev-peer entry was the actual gap —
   dev-peer port is ephemeral, discovered from its UDP
   sockets: the 0.0.0.0-bound entry in /proc/net/udp).
3. Pinned bridge IPs in the overlay (p1=.20 … p18=.37 on
   deploy_default 172.21.0.0/16) in the same overlay
   mechanism — recreate no longer invalidates the map.
4. Apply = regenerate overlay (it must read the NEW map
   file) + force-recreate test peers; dev peer recreated
   with the full standard dev env (the map-only overlay
   dropped the port mapping once — learned live).

## Traps learned

- Recreate changes bridge IPs → one-generation-stale
  map. Fixed by pinning; without pinning the fleet
  never converges in a single pass.
- The overlay must be regenerated after the map write:
  it bakes the map at creation. The first full run
  still migrated-failed with the exact 097 error
  (p15 had p8 at the pre-pin IP) because the recreate
  used the pre-write overlay.
- Dev-peer recreate needs the full standard env
  (FERRIAGE_TAG/PORT/UI_PORT/VERSION/COMMIT) or the
  port mapping disappears.
- Gossip presence lags: meshread 14/18 for ~1min after
  recreate, then 18/18. Don't migrate mid-convergence.

## Live proof

18/18 reachable singleton mesh, then the exact 097
repro: POST /peer/mesh/migrate adopted-demo p8→p15
include_volumes=true → `done`, all 8 steps OK
(snapshot-transfer included). Layer 1 6/0.

## Open

- Dev peer's own map entry goes stale on every recreate
  (ephemeral QUIC port) — self-heals from the first
  successful dial via the address cache. Pinning it
  needs FERRIAGE_IROH_BIND_ADDR on the dev peer — open
  if it ever bites.
- Direction 2 (relay/pkarr) stays scoped for prod.
- #6 Defaults, #6b Notifications, #4, #5 unchanged.
