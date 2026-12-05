---
date: 2026-12-05
session: 142
slug: doc-mutex-rebase-converged
topics: [mesh, namespace, carrier, sidecar, doc-lock, rebase, emfile]
---

# Session 142 — S3 closed: all snake peers rebased to 60697fd5

## Done
1. Clone-before-await in 6 doc ops (`iroh/src/doc.rs`); sidecar rebuilt
   `f7791757`; snake B/C/D restarted.
2. Go budgets, each proven by a live failure: sync tick publish/join gets
   `tickCtx` 90s (was 2s fallback); `fetchDocTicket` 120s; rebase handler
   ctx 150s; `/peer/doc` handler 60s (fresh-rebase `doc_share` = 1ms→9s
   fluctuation under catch-up sync).
3. **Rebase done** (all at `60697fd5`): B via A, C via B, D via C.
   A is not directly dialable from C/D (no direct address) — cascade
   neighbor-to-neighbor. A's doc + fleet were already 60697fd5.
4. Sidecar **EMFILE** root-caused for the long-running B wedge: fds pile to
   ~843/25min under dial churn; at 1024 the accept loop's `?` exited the
   sidecar entirely. `ulimit -n 65536` in both entrypoints + accept loop
   now logs-and-continues. B/C/D sidecars healthy (616/392/175 fds at check).

## Gate state
- `/peer/doc` 5/5 on B/C/D (post-restart); publish clean on all three.
- Dev depth-16 walk reaches A→B intermittently (B row "use of closed
  network connection" some runs; 6–7 peers). Chain traversal demonstrated,
  not stable.

## Open / next
- fd growth unbounded (~75/min on B) — 64k ceiling buys ~1.5 days. Real fix:
  bound dial-stream sessions / retire idle QUIC conns faster. Follow-up task.
- `doc_share` slow under sync: consider ticket caching in the handler.
- Then S2 (proxy to D), S4 last.

Layer 1 6/0 throughout; committed locally, not pushed.
