# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-07, session 145 (**WP-6 Slice 2 PASS —
sync convergence delta-only**): same-ns join skip
(`hasPublished` Go + `wrote` Rust, no `drop_doc`) + BlobHash
short-circuit (dual-hash manifest, `Apply` no-op on equal
blake3). Windows A/B/C PASS: A converged sync 0/0/0 NetIO
24.272MB, B identical re-publish 0/0 NetIO 24.1MB, C genuine
delta s3probe2 4098→8194B exactly 1 file/8194B per receiver
(18.71MB/218s, 8.7x below 163MB store). Freshness
b5ff1f89/ee615035 all 10 peers, Layer 1 6/0, cargo 8/8, mesh
walk 9 peers 2.28s. ~24MB/5min gossip NetIO → Slice 3, not
a regression. Committed locally, not pushed. Detail:
`handover/2026-12-07-145-sync-convergence.md`.
Next: Slice 3 mesh walk timeout + Mesh Map sign-off.

**Previous:** session 144 (**WP-6 Slice 1 PASS — Go peer
memory bounds**): F1 meshread cache cap 16 retained, F10 carrier
semaphore 32 / mesh walks 4 / IPC cap 22MB, guardrails dev
2GB/1536MiB + snake/test 1536m/1152MiB. 30-min churn PASS
09:14:51–09:37 UTC, 31 samples, fresh dc1700e7 all 10 peers:
slopes deploy 0.118, snake 0.134–0.345, test 0.002–0.139 MB/min
(all <1.0 bar), final RSS max snake-a 92.2MB, fds peer flat 11,
mesh walk 9 peers 15.6s. Layer 1 6/0. Fleet UP. Committed locally,
not pushed. Detail: `handover/2026-12-06-144-go-peer-memory.md`.
Next: Slice 2 sync convergence.

**Previous:** session 143 (**fd leak closed — sidecar fds flat at
16**): semaphore acquired before accept (472+140 unconnected
sockets piled inside spawn), `conn.close()` + QUIC
`max_idle_timeout(30s)`, `CappedLog` 50MB. Gate `/peer/doc` 4/4,
depth-16 walk 7 peers. Layer 1 6/0. Detail:
`handover/2026-12-05-143-fd-leak-fixed.md`.
