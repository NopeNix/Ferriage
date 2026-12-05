# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-05, session 143 (**fd leak closed — sidecar
fds flat at 16**): root cause was the IPC semaphore acquired
*inside* the `tokio::spawn` — the accept loop raced ahead of
128 permits held by slow dials and piled 472 iroh.sock + 140
peer.sock unconnected sockets. Fix: acquire **before** accept
(true listener backpressure; leaked `Semaphore` as `&'static`
for the permit borrow). Also: `conn.close()` at end of
`dial`/`serve_stream` + QUIC `max_idle_timeout(30s)`; hot-path
INFO→DEBUG; `CappedLog` caps the log at 50MB (was 1.6GB on B).
Gate `/peer/doc` 4/4, depth-16 walk 7 peers. Layer 1 6/0.
Committed, not pushed. Detail:
`handover/2026-12-05-143-fd-leak-fixed.md`. Then S2 (proxy to
D), S4 (partition/heal).

**Previous:** session 142 (**S3 closed — whole snake
at 60697fd5; sidecar EMFILE found + hardened**): clone-before-await
in all six doc ops, sidecar `f7791757`; Go budgets proven by live
failures (tick publish/join 90s `tickCtx`, fetchDocTicket 120s,
rebase 150s, `/peer/doc` 60s — `doc_share` 1ms→9s under catch-up).
Rebase cascaded B→A, C→B, D→C (A not directly dialable from C/D).
B wedge root-caused: sidecar fd pile-up → EMFILE → accept `?` exited
the process; `ulimit -n 65536` in both entrypoints + accept loop
logs-and-continues. Gate 5/5, publish clean. Detail:
`handover/2026-12-05-142-doc-mutex-rebase-converged.md`.

**Previous:** session 141 (**sidecar rebuilt, storm narrowed to
doc-mutex fencing — gate still red**): `cf48a6a8`, gate B-mostly-502,
doc mutex per 140/141 notes in git log.
Detail: `handover/2026-12-05-141-sidecar-rebuilt-doc-lock-handoff.md`.

**Previous:** session 140 (**ADR 0048 membership + rebase in the
tree; S3 proof blocked by carrier storm**): `namespace` in
`peer.json` + `POST /peer/namespace/rebase` + join honors intended
ns; ADR 0047 guard stays. Carrier-storm fixes in tree (roster-
gated `start_sync`, 30s ticket budget, Rust mutex drop before
`start_sync` await) but sidecar not rebuilt then. Rebase 502s.
Detail: `handover/2026-12-05-140-membership-rebase-handoff.md`.

**Previous:** session 139 (**ADR 0047 guard live**): `joinMeshDoc`
refuses cross-ns switch with head content (predicate = head, not
ledger) + periodic re-check. Live-caught A REFUSED B's `1c6e3436`.
Layer 1 6/0, refresh-go deployed. Storm root-cause left open.
Detail: `handover/2026-12-05-139-ns-guard-implemented.md`.

**Previous:** session 138 (**S3 root-caused, read-only**):
B/C/D=`1c6e3436`, A+fleet=`60697fd5`; `joinOnce` first-reachable-
wins + silent switch on A's 11:44 restart; A carrier flap blocked
even same-doc pull. Probes left live. No code touched.
Detail: `handover/2026-12-05-138-s3-ns-investigation.md`.

**Previous:** session 137 (**/peer wedge fixed**): `carrier.call()`
deadline-less ctx parked `ReadBytes` forever (SetDeadline error
swallowed); now 2s fallback + checked error + AfterFunc close;
silent-sidecar regression test. Layer 1 6/0, 100x hammer ~1-2ms,
depth-16 2s. Not pushed.
Detail: `handover/2026-12-05-137-peer-wedge-fix.md`.

**Previous:** session 136 (**Union bootstrap map +
snake-head re-attach**): test-peers.sh discovers A and unions its
hint into the map + dev pin list (dedup), corrupt dev entry was fixed
via network-scoped inspect; `snake-lib.sh` extracts phase-5 wiring,
keeps fast overlay; `scripts/dev` re-attaches after refresh-go/refresh
recreates; entry seed wget time-boxed `-T 10`. Verified: 3x refresh-go,
A reachable each time, depth-16 = fleet+A (B via A, C via B); layer 1 6/0.
Not pushed.
Detail: `handover/2026-12-05-136-union-map-reattach.md`.
