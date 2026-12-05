---
date: 2026-12-05
session: 135
slug: recovered-snake-cache
topics: [mesh, snake, depth1, cache, timeout, gossip]
---

# Session 135 — recovered died session ("Resume Previous Session Whats Next 420")

## What happened

Recovery = `git status`: HEAD `580529e` (134) + uncommitted
meshread diff (depth=1 BFS, fetchTimeout 15s, single-flight
cache). Hardened + shipped it.

## Fixes over the staged diff

- Cache keyed by `(MaxDepth, Known)` — staged single-entry
  cache would serve depth=0 first-paint the full walk.
- Package-level `meshCacheMu` instead of per-instance lazy
  lock (raced under concurrent Aggregate; `-race` caught it).
- Live timeouts: probe 3s→10s, expand floor 15s→30s,
  DialBudget 2s→3s. QUIC to DinD peers needs >3s under load.
- `effectivePeers` used `context.Background()` for
  GossipDirect — SIGQUIT showed handlers stuck 7min in
  `carrier.call`. Bounded to 2s.

## Live

Dev depth-16: 153s → 2–5s (cached). A depth-16: 9 peers
(B/C/D via chain). Dev shows A + B via A; C/D flap at host
load 14–18. Mesh Map :8435 screenshot verified. Layer 1 6/0.

## Scripts fight (still open)

`refresh-go` recreates dev from fleet-only
`/tmp/bootstrap-map.txt` → snake head lost every time.
Manually: `docker network connect --ip 172.31.20.30
snake_snake-ui deploy-peer-1`, union PUT sync_peers, bake
A's `FERRIAGE_IROH_ADDR` with dev's live QUIC port
(`cat /proc/net/udp` hex → int). Union-map fix in the
scripts is the real fix (next session).

## Lessons

- `sort`-free neighbor hints: `{{range}}` IP concat bug (134)
  persists in Go templates — use first-IP-only.
- SIGQUIT dump is the fastest way to find pinning handlers:
  `docker exec <c> kill -QUIT 1` then `docker logs`.
- Cache keys must discriminate every input that changes the
  result (depth, known set).
