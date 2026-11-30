---
date: 2026-11-30
session: 098
slug: bootstrap-map-threading
topics: [bootstrap, iroh, migrate, test-fleet]
---

# Session 098 — FERRIAGE_IROH_ADDR threaded to every sidecar

## Did

Operator confirmed the map route. `scripts/test-peers.sh`
only: overlay bakes `FERRIAGE_IROH_ADDR` (read from
`/tmp/bootstrap-map.txt`) into every test peer; wiring
pass computes a 19-entry map (18 peers + dev peer, dev
port discovered from its UDP sockets); pinned bridge
IPs p1=.20…p18=.37 so recreates don't invalidate the
map; apply = regenerate overlay after the map write +
force-recreate; dev peer recreated with the full
standard dev env. Layer 1 6/0.

## Proved

18/18 mesh, then the exact 097 repro — POST
/peer/mesh/migrate adopted-demo p8→p15
include_volumes=true → `done`, all 8 steps OK
(snapshot-transfer included). The map fixes carrier,
docs, gossip and the blobs Downloader in one move (the
Downloader resolves through the endpoint's address
lookup, which the map feeds via MemoryLookup).

## Open

- Dev peer's own map entry goes stale per recreate
  (ephemeral QUIC port); self-heals via address cache.
- Direction 2 (relay/pkarr, prod discovery) stays
  scoped. Next: #6 Defaults (needs operator decisions),
  #6b Notifications, #4, #5.
- Carry-overs: scripts/dev refresh build-lock hang,
  restic pw / Hub rate limit / stale UI image.
