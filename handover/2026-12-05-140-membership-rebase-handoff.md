---
date: 2026-12-05
session: 140
slug: membership-rebase-handoff
topics: [mesh, namespace, membership, rebase, carrier, handoff]
---

# Session 140 — ADR 0048 implemented; carrier storm blocks S3 proof

SESSION WAS HALTED BY THE OPERATOR AS BLOATED. This file is the
takeover brief for the next agent. Work is **uncommitted** (main @
6889898 = session 137; everything below sits in the working tree).
Nothing pushed. Layer 1 was **6/0** mid-session but re-verify before
committing — a new `gofmt` pass ran after.

## What shipped in the tree (uncommitted)

- **ADR 0047** doc + `internal/sync/publish.go`: `joinMeshDoc()` —
  lineage guard (refuse cross-ns `ImportTicket` when doc head has
  content rows; predicate = head, NOT `Ledger.HasSynced()` — origin
  peers have empty ledgers) + periodic re-check (tick 1 + every 3rd)
  replacing `joinOnce`. `internal/sync/join_test.go` (fake unix-socket
  sidecar, 7 tests).
- **ADR 0048** doc + membership/rebase:
  - `internal/peerconfig/peerconfig.go`: `namespace` field in
    `.ferriage/peer.json` + provider.
  - `internal/api/types.go` + `openapi.go`: `intended_ns` on
    `GET /peer` (`Peer.intended_ns`), `namespace` on
    `PeerConfig`/`PeerConfigSet`.
  - `internal/peerconfig/handler.go`: namespace pass-through on
    GET/PUT `/peer/config`.
  - `internal/sync/handler.go`: `Handler.IntendedNSGetter` wired in
    `cmd/peer/main.go`.
  - `internal/sync/handlerebase.go`: `POST /peer/namespace/rebase`
    `{"peer_id","confirm":true}` — fetches destination
    `GET /peer/doc` over carrier, logs backup marker, imports ticket.
    Registered in `cmd/peer/main.go`. `internal/sync/rebase_test.go`
    (4 tests).
  - `joinMeshDoc` skips neighbors whose ns != pinned intended ns.
- **Carrier storm fixes (this session, NOT yet live-verified)**:
  - `PublishWithTracker`: `start_sync` gated on roster changes only
    (sorted peer-id key cached; empty roster never clears set).
    Was: every tick — re-dialed QUIC inside the doc mutex.
  - `fetchDocTicket`: `RoundTripBudget(..., 30s)` instead of implicit
    `RoundTrip` (DialBudget 3s + 2s fallback starving cold dials).
  - `iroh/src/doc.rs`: `start_sync` now clones the `Doc` handle and
    drops the mutex guard *before* the `await` — other doc ops
    (entries/set/ticket) keep serving while sync set settles.
    `cargo check` passed in docker `rust:1.91-alpine` (network needed;
    no local cargo). Sidecar binary in `.test-peers-bin/` is NOT yet
    rebuilt from this — old hash `17658b5a` live on snake.

## Live state (DEV host only — never touch PROD)

`:8435` UI, `:18080` dev peer `c3e30701`, `:8436` ui2, snake
`ferriage-snake-{a,b,c,d}`, fleet `test-p1..p5`. Pins/kicks:

- `60697fd5…` intended ns pinned on dev + snake a/b/c/d
  (`GET /peer` `intended_ns` shows it; `sync_peers` preserved).
- B/C/D still on `4bccddb0` (+ own doc content); A on `60697fd5`.
- **Rebase attempts B→A, C→A, D→A all 502** (`fetch ticket … use of
  closed network connection` / `i/o timeout`) — the 139 carrier
  storm is still live. `/peer/doc` on B/C/D 502s even self-side
  (`doc namespace: … use of closed network connection`), while
  sidecar logs show dials completing in ~10–100ms. Do NOT attempt
  the rebase again until the storm root-cause is pinned.

## Root cause status (storm)

Known: `Doc::start_sync` awaits QUIC dials while the Rust-side
code maps it over the whole doc mutex in the OLD binary — queued Go
doc ops hit the 2s `defaultCallTimeout` fallback and fail with
`use of closed network connection`. The fixes in `internal/sync/
publish.go` + `iroh/src/doc.rs` address the two halves (fewer/no
tick-time `start_sync` calls + bigger budget + no lock held across
await) but are **not live until the sidecar is rebuilt and the
snake peers restarted** — and the rebuilt sidecar isn't built yet.
B/C/D instance logs are 350–677 MB; don't grep them unbounded
(`tail` + bounded `grep`). Go isolated `RoundTrip` repro passes
(clean client path) — the fault is sidecar-side under load.

## Next session — in order

1. Rebuild the Rust sidecar (`cargo build` via docker
   `rust:1.91-alpine`, needs network; no local cargo) into
   `.test-peers-bin/ferriage-iroh`; verify `cargo check` clean
   (it was 19s, 5 warnings pre-existing).
2. `scripts/dev refresh-go` + restart snake peers (DinD bindir mount
   at `/opt/ferriage` — restart picks up new binary; sidecar starts
   fresh). Verify `/peer/doc` 200 on B/C/D — **this is the gate.**
3. Only then `POST /peer/namespace/rebase` B/C/D → A (each by peer_id,
   `confirm:true`), verify `namespace_id` converges to `60697fd5` on
   all four + dev, then create a fresh probe file on D and confirm it
   traverses D→C→B→A→dev (old `s3probe` on D is stale — use a new one).
4. `scripts/test.sh --fast` (layer 1) + commit locally (do NOT push —
   operator gates release per AGENTS.md §6), update memory/handover.
5. S2 (proxy to D) once converged; S4 (partition/heal) last.

## Traps

- `joinMeshDoc` runs on tick 1 + every 3rd tick — after any restart,
  wait ~3 ticks before probing.
- Rebase needs the destination peer's `/peer/doc` reachable: A must
  answer. Watch `docker logs ferriage-snake-a` for `REFUSED` — A's
  guard will refuse a switch *to* B's `4bccddb0` (that refusal is
  the 0047 guard working, not a bug).
- Ad-hoc `/tmp/*.log` tail greps against the 677 MB sidecar logs
  will stall — use `tail -n N | grep` inside the container.
- UIs: `:8435` is the dev UI (NetBird forward-auth → `:8435` live);
  `:8444` snake UI is spare. Point users at `:8435`.
