# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-06, session 144 (**WP-6 Slice 1 PASS — Go peer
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

**Previous:** session 142 (**S3 closed — whole snake at 60697fd5;
sidecar EMFILE found + hardened**): clone-before-await in all six
doc ops, sidecar `f7791757`; Go budgets tick 90s / fetchTicket 120s
/ rebase 150s / `/peer/doc` 60s. Rebase cascaded B→A, C→B, D→C.
`ulimit -n 65536` + accept log-continue. Gate 5/5. Detail:
`handover/2026-12-05-142-doc-mutex-rebase-converged.md`.

**Previous:** session 141 (**sidecar rebuilt, storm narrowed to
doc-mutex fencing — gate still red**): `cf48a6a8`, gate B-mostly-502.
Detail: `handover/2026-12-05-141-sidecar-rebuilt-doc-lock-handoff.md`.
