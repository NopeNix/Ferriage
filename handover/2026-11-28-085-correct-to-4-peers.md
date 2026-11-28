---
date: 2026-11-28
session: 85
slug: correct-to-4-peers
topics: [mesh, peer-sock]
---

# Session 085 — 4-node mesh after the dense-15 debugging

State: dev stack at `14ad7c0` on `:8435`. Four test peers
(p1..p4) reachable in the mesh and named; p5..p14 containers
killed (config too — dev peer's sync list now just the 4).
`GET /peer/mesh` self `nbg-dev`, 4/4 reachable, names +
hostnames live through the aggregator.

Why 4 and not 15: the 15-node mesh converged to a complete
graph (all 392 directed edges) under `max_neighbours=64`
(ADR 0036's design default) — the gossip-driven steady state
for a clique-sized fleet, not a bug. Kept the mesh at 4 for
the next debugging work.

Fix: `ServeMuxOnUnix` unlinks stale socket files before
`net.Listen` (Go doesn't). Post-crash restarts used to
leave `peer.sock` unbindable; timed-out, offline rows, and
flaky CI layers traced to this root cause were all the one
bug.

Routine 68/0, baselines regenerated after sign-off (2.2-2.5% →
selected ephemeral-state churn).

Detail: session memory index.
