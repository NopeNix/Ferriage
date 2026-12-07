---
date: 2026-12-07
session: 146
slug: mesh-walk-budgets
topics: [mesh, meshread, carrier, iroh, walk]
---

# Session 146 — mesh walk budgets (WP-6 Slice 3, PASS-pending-visual)

## Root cause (expensive to learn)

The "~45s walk timeout past A→B" was never a 45s constant — no such
constant exists. Stacked budgets were misaligned: the caller's
per-hop expand budget (30s) was smaller than the worst case it waits
on (remote depth=1 walk = probe 10s + BFS level 30s = 40s), so a
slow remote expand got cut off at the caller (`fetchMesh` → nil)
and the BFS amputated C/D even though the remote peer could have
answered. Fix = align budgets (ADR 0049): per-hop floor 45s
(Timeout 10s + 30s level + 5s carrier-acquire slack), total-walk
pinned at 90s (NOT 3×45=135s — that would re-admit the session-134
blowup), HTTP mesh client 30s→45s so it doesn't clamp below the ctx
budget. invariant: per-hop budget must cover the worst case it
waits on; total stays pinned, never derived from the per-hop floor.

## Sidecar stall shape (tester live-catch)

In the fresh Tier 2 proof, all stalls were **connect** timeouts to
B/C/D (`ip_addrs=[]`, 15s DIAL_TIMEOUT, 66× on dev) — NOT post-connect
response-stream stalls. `STREAM_TIMEOUT` (new 15s cap on
`accept_uni` in Rust `dial`/`dial-stream`) never fired. The cap is
still correct defensively: `DIAL_TIMEOUT` only wraps
`endpoint.connect`, and an unbounded `accept_uni` held the IPC
permit + QUIC conn until Go's ctx closed IPC with no trace. But do
not credit STREAM_TIMEOUT for the walk PASS — the walk passed
because A is reachable and expand delivers B/C/D (9/9 peers,
p95 15.711s, 10/10). B/C/D direct-dial reachability (`ip_addrs=[]`)
remains unresolved and carried as a Slice 4 risk.

## Logging as instrumentation

Slice 3's durable artifact is arguably the logging: `mesh-walk:`
lines (walk / level / expand / probe-phase with elapsed+budget+
cause) in Go and `dial-op-*` info lines with `elapsed_ms` per phase
in Rust (was `debug!`, invisible at default level). Budget decisions
must be backed by measured percentiles (p50/p95 in the session log),
never by raising constants until timeouts stop (ADR 0049 §4).
Carrier acquire wait (>=100ms, plus every ctx-cancelled acquire) is
now logged with the op — that is how queueing behind sync/gossip
gets charged to the probe window instead of blamed on peers.

## Visual gate discipline

Tester refused self-approval; no Slice 3 PNG baselines exist yet.
Per AGENTS.md §2/§10 the slice stays PASS-pending-visual until the
operator eyeballs Mesh Map 1920px before/after + PNG diff. A
Go/Rust-only slice still owes the visual proof (show the full
9-peer snake drawn correctly); baseline lands only after sign-off.
