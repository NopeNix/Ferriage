---
date: 2026-12-05
session: 139
slug: ns-guard-implemented
topics: [mesh, snake, namespace, guard, ADR-0047, carrier]
---

# Session 139 — ADR 0047 namespace-join guard implemented (option A)

## Landed

- ADR 0047 `docs/decisions/0047-namespace-join-guard.md` + index row.
  Operator picked option A (ledger/origin guard + periodic convergence)
  over fixture-only.
- `internal/sync/publish.go`: `joinOnce` replaced by `joinMeshDoc()` +
  periodic re-check (tick 1 + every 3rd). Guard: before `ImportTicket`
  to a *different* ns, doc-head content rows (any author, `!IsEmpty`)
  = lineage → **refuse the switch**, loud `REFUSED` log, keep current
  doc. Empty/tombstone-only head may switch freely (fresh bootstrap
  unchanged). Same-ns upgrade path unchanged.
- Key correction discovered during implementation: lineage is the
  **doc head**, not the ledger — the ledger only records *pulled*
  lineage; an origin peer that only ever *wrote* has an empty ledger
  but its content in the head. `Ledger.HasSynced()` was the wrong
  predicate and is unused.
- `internal/sync/join_test.go` (new): fake unix-socket sidecar drives
  the real `joinMeshDoc` (fetch → guard → import) — refuses with
  content, switches when empty, tombstones don't count, same-ns
  upgrades, periodic re-join from `PublishWithTracker`.
- Layer 1: 6/0. `scripts/dev refresh-go` deployed (bindir `59527f6d`).

## Verified live (the guard doing its job)

- Post-refresh, A fetched B's ticket and **REFUSED** the switch:
  `sync: REFUSED namespace switch to 1c6e3436… via c765debf…: local
  doc holds content (lineage)`. Old code would have silently re-switched
  A back to the snake doc — the exact 138 fork, now prevented. The
  refusal also re-fires periodically (convergence check works).
- **As designed, the guard does not heal the existing split.** B/C/D
  were wiped off `1c6e3436`, then minted a *third* doc `4bccddb0` at
  first boot (their ticket fetches timed out during sidecar cold-start)
  and published into it. A now refuses *their* `4bccddb0` too. A
  converged snake requires the explicit rebase (wipe pins — documented
  escape hatch) — **not yet done, awaiting operator go** (destructive,
  pins backed up as `.bak-138` already, dockers state preserved).

## Open: the carrier dial storm (blocks S3 proof)

- 12:10–12:24 the snake sidecars ran a finite ~151k-dial burst
  (B: 87k to C, 75k to A; logs 350–620 MB) at ~94 dials/sec, load 10+.
  The burst ended on its own ~12:24. **Root cause not fully identified** —
  profile says `dial op` (carrier `RoundTrip`) + `doc_entries` through the
  sidecar, but `fetchDocTicket` only runs tick 1 + every 3rd tick (never
  reconstructs 94/s) and `SyncOnce` peers are 2 per tick. The `Substrate.doc`
  global mutex (`Mutex<Doc>` held across awaits in `entries`/`start_sync`)
  is a contention suspect: when one op stalls (cold sidecar, first QUIC
  dial), every doc op queues behind it and Go's 2s `defaultCallTimeout`
  fallback starts failing reads with `use of closed network connection`
  — matching B's 12:14–12:22 symptoms (publish/start_sync/fetch all at
  2–3s). Isolated repro (fake unix sidecar, concurrent `RoundTrip`s)
  **passes** — client logic itself is clean; the fault needs the real
  sidecar under load. Candidate next probe: `FERRIAGE_IROH_MAX_CONNECTIONS`
  (default 128) vs Go-side `UnixListener` accept queue, and whether
  `connect_to()`'s QUIC dial at cold-start exceeds `DialBudget` (3s) so
  the fetch fails *forever* for the first ticks. Candidate fix shapes:
  sidecar-side per-op timeouts instead of blocking on the mutex;
  `Doc::start_sync` outside the doc lock; longer `DialBudget` for the
  ticket path only.
- Until the storm + dial-budget shape is understood, S3 *convergence
  proof* (B/C/D joining the fleet doc) would run through the same
  transport that just refused them for 60s — so the rebase proof is
  deferred until the operator picks: (a) rebase now through the storm,
  or (b) storm root-cause next session.

## Carry-over

- S2 (proxy to D) still blocked on a converged single ns.
- S4 (partition/heal) not yet exercised.
- `s3probe` (D), `s3probe-a` (A) still live as proof assets.
