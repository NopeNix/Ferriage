---
date: 2026-12-05
session: 142
slug: doc-mutex-rebase-converged
topics: [mesh, namespace, carrier, sidecar, doc-lock, rebase, emfile]
---

# Session 142 — doc-mutex fix, rebase converged (60697fd5 everywhere), sidecar EMFILE found + hardened

## Done
1. `iroh/src/doc.rs`: clone-before-await in `namespace_id`, `ticket`, `entries`,
   `set_file`, `delete`, `export_entry` (join_ticket's `.id()` guards are
   await-free, left as-is). Sidecar rebuilt `f7791757`, stamp updated.
2. Go budget fixes (all mandatory, in order of discovery):
   - `publish.go`: publish/join half of each tick now runs under a `tickCtx`
     (signal ctx has no deadline → everything fell to the carrier 2s fallback).
     90s after measuring join eating ~19s of 30s.
   - `fetchDocTicket` budget 30s→120s; `handlerebase.go` ctx 30s→150s (cold
     B rebase starved at 30s: "use of closed network connection").
   - `handledoc.go` /peer/doc ctx 10s→60s: `doc_share` on a freshly-rebased
     doc under catch-up sync fluctuated 1ms→9s+ and starved mesh ticket
     fetches into 502s.
3. **Rebase executed**: B→60697fd5 via A direct; C via B; D via C (A is not
   directly dialable from C/D — direct dial resolves no address; the chain
   rebases neighbor-to-neighbor, piling the intended ns down the snake).
   All four snake peers + dev now at `60697fd5`. Dev depth-16 walk reaches
   A→B (intermittent "use of closed network connection" on deeper hops).
4. **Sidecar EMFILE** (the B wedge finally root-caused): sidecar accumulates
   fds (~843 in 25 min under gossip/dial churn) and at 1024 the accept loop's
   `listener.accept().await?` propagated and exited the whole sidecar.
   Fixes: `ulimit -n 65536` in `deploy/entrypoint.sh` + `scripts/test-peers-entry.sh`
   (hard limit 524288 allows it), and the Rust accept loop now logs + backs off
   + continues instead of dying.

## Open (next session)
- fd growth is real (616 fds in ~8 min on B) — the dial-stream/QUIC socket
  churn doesn't retire fast enough. 64k buys ~1.5 days, not a cure. Root fix:
  bound concurrent dial-streams / retire idle sessions / faster QUIC close.
- `doc_share` slowness under catch-up sync (fluctuates to 9s+): consider
  caching the ticket (only changes on header change) so /peer/doc is immune.

`scripts/test.sh --fast` 6/0 each step. Committed locally, not pushed.
