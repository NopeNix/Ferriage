# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-07, session 146 (**WP-6 Slice 3
PASS-pending-visual — mesh walk budgets + sidecar STREAM_TIMEOUT**):
ADR 0049 live — per-hop floor 45s (probe 10s + level 30s + acquire
5s), total-walk pinned 90s (not 3x45), HTTP mesh client 45s, carrier
acquire logging, Rust `STREAM_TIMEOUT` 15s caps `accept_uni`,
dial path info-logged with `elapsed_ms`. Tier 2 fresh 8fb6a285 /
d47a0534 all 10 peers: 10 depth-16 walks all 9 peers, 0.019s warm
+ 15.50–15.71s, p95 15.711s < 30s, none >=45s. Layer 1 6/0, cargo
8/8, fds flat 11, RSS max 182.8MiB, guardrails intact. Stalls =
connect timeout to B/C/D (ip_addrs=[], DIAL_TIMEOUT, 66 dev);
STREAM_TIMEOUT never fired; A reachable. Fleet UP. Committed
locally, not pushed. Detail:
`handover/2026-12-07-146-mesh-walk-budgets.md`.
Next: OPERATOR VISUAL SIGN-OFF (Mesh Map 1920px before/after + PNG
diff — OPEN, slice does not close without it); then Slice 4.

**Previous:** session 145 (**WP-6 Slice 2 PASS — sync convergence
delta-only**): join skip (`hasPublished`/`wrote`, no `drop_doc`) +
BlobHash short-circuit. Windows A/B/C PASS: converged sync 0/0/0,
identical re-publish 0/0, genuine delta exactly 1 file/8194B per
receiver. Fresh b5ff1f89/ee615035 all 10 peers, Layer 1 6/0, cargo
8/8, walk 9 peers 2.28s. ~24MB/5min gossip NetIO -> Slice 3 scope
(fenced out). Committed locally, not pushed. Detail:
`handover/2026-12-07-145-sync-convergence.md`.
