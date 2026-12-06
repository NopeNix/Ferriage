# WP-6 — Mesh resource storm + snake closeout (session-proof)

> First orchestrated work package. Named **WP-6** to avoid clashing
> with the Phase-6 Iroh-substrate WP-1..WP-5 above; it is
> **WP-1 in orchestrator terms**. Strictly sequential slices 1→5.
> One slice per orchestrated session; planner specs, coder builds,
> tester verifies, scribe records.

## Why this exists (context any future session must have)

The snake topology (dev peer → A → B → C → D) plus the test fleet
(p1–p5) is in a **resource storm**: the Go peer accumulates memory
without bound and the sync loop re-transfers gigabytes. The fd leak
that starved the sidecar is **closed** (session 143) — the storm that
remains is memory + sync convergence + multi-hop reachability. This
WP closes those, in the order that unblocks the next proof.

The fd fix (session 143, `f82791d` + `848a6a4`): IPC semaphore
acquired **before** `accept()` (true listener backpressure), QUIC
`conn.close()` at end-of-op + `max_idle_timeout(30s)`, hot-path
INFO→DEBUG, `CappedLog` 50MB cap. Sidecar fds flat at 16, peer at 11.
Do not re-investigate this — it is done (see scope fence).

## Read first — Input snapshot (measured, do not re-derive)

Fleet state at WP start (2026-12-06, dev host):

- **Storm peak (2026-12-06 07:26):** load **106**, RAM **30/31GB**,
  swap **32/39GB**. Dev peer RSS **9.9GB**. Snake peers RSS
  **2.9–4.5GB** each. Snake B grew **+470MB in 5s** under churn.
  Restart clears any peer to **~30MB** — accumulation is runtime,
  not state.
- **Sync convergence failure:** `s3probe` published every **30s**
  into a closed channel; dev peer NET IO **60GB in / 202GB out**;
  gigabytes re-transferred for content that was already converged.
- **Mesh walk:** 45s timeout occasionally **past A→B** (pre-existing
  per session 142; fds stay flat through it — not the fd leak).
- **After orchestrator stopped snake + test fleet and restarted the
  dev peer:** load falling to **37**, RAM **3.9GB used**, dev peer
  **0.77% CPU / 30MB RSS**. Fleet is currently **STOPPED** (snake
  A–D + test p1–p5 down; dev peer + UI running idle). Do **not**
  assume the storm reproduces until the fleet is deliberately
  re-started per slice.

Frozen context files (read before any slice):

- `AGENTS.md` (operating contract — §5 dev host only, §6 no
  push/tag/release, §7 ask before wire/Zone-1 changes, §2 visual-first)
- `CONCEPT.md` (product spec: state is files, peers are peers)
- `HANDOVER.md` + `handover/2026-12-05-143-fd-leak-fixed.md`
- `.openhands/memory/log/2026-12-05-143-fd-leak-fixed.md`
- ADRs: **0034** (sidecar carrier), **0035** (docs store),
  **0046** (multi-hop routing), **0047** (namespace join guard),
  **0048** (membership + rebase)

## Slices (strictly sequential)

### Slice 1 — Go peer memory accumulation

Symptom: unbounded RSS growth (dev 9.9GB, snake 2.9–4.5GB,
+470MB/5s on B); restart → 30MB. Suspect: retained buffers,
unbounded caches, or goroutine/conn accumulation in the Go peer
under sync churn — **not** the sidecar fds (flat at 16, session 143).
Planner to narrow the owning package before coder starts.

### Slice 2 — Sync convergence (delta-only transfer)

Symptom: 30s probe publishes re-transfer GBs; dev peer 60GB in /
202GB out. A converged doc must not re-send content. Delta-only
transfer: NET IO measured before/after; only the changed blob set
crosses the wire.

### Slice 3 — Mesh walk 45s timeout + Mesh Map visual sign-off

Symptom: depth-16 walk occasionally times out past A→B. **Human in
the loop required**: CDP screenshot **before/after**, baseline PNG
under `tests/baselines/`, operator approval before the slice closes.
No coder-only sign-off.

### Slice 4 — S2 proxy to D

Multi-hop proxy to the far end of the snake (per ADR 0046 next-hop
proxy). Prove a request from the UI/dev peer reaches D through the
chain, not by direct dial.

### Slice 5 — S4 partition/heal

Partition the snake, heal it, prove convergence without heal-back
(ADR 0012 tombstones + ADR 0047/0048 lineage still hold).

## Decision (target shape)

- Fix **root cause per slice**, smallest change that solves it
  (`AGENTS.md` contract). No rewrite of the sync engine, no new
  mesh protocol, no wire-format change inside a slice.
- Each slice lands with its own Layer-1 gate and live proof before
  the next slice starts (sequential, not parallel).
- UI surface (slice 3) follows the visual-first contract: baseline
  PNG first, re-screenshot after, PNG-vs-PNG diff.

## Scope fence (must NOT touch)

- **Fd leak is DONE (session 143).** Semaphore-before-accept,
  fds flat at 16. Do not re-investigate sidecar fd pile-up;
  if fds regress, that is a regression against `f82791d`,
  not a new investigation.
- **No wire/state-sync/snapshot format changes** without an
  operator-approved ADR first (`AGENTS.md` §7). If a slice
  appears to need one, stop and ask.
- **No push / tag / release / image push** (`AGENTS.md` §6).
  Commit locally only; push stays operator-gated.
- **Dev host only** (`AGENTS.md` §5). No PROD/VPS/LAN testing,
  no SSH onboarding against non-dev hosts.
- **No Zone-1 (pre-login) security changes** without operator
  sign-off (§7).
- UI slices: **no sign-off without operator visual approval**
  (CDP before/after + baseline PNG).

## Acceptance proof (per slice)

Every slice: **`scripts/test.sh --fast` Layer 1 6/0** before close.

| Slice | Proof |
|---|---|
| 1 | RSS **plateau over 30 min churn** (no linear growth; before/after RSS series attached). |
| 2 | NET IO **delta-only** (bytes transferred < full re-send; publish same probe twice, second transfer ≈ 0). |
| 3 | **Depth-16 walk reaches 9 peers** (full snake + fleet) + **CDP visual sign-off** for Mesh Map (before/after PNGs + operator approval). |
| 4 | Proxy request dev→D succeeds through the chain (log + response proof). |
| 5 | Partition/heal converges; origin-gated deletes do not heal back. |

## Contract with next WP

After slice 5 the snake is stable: memory-bounded, delta-only sync,
full multi-hop walk, proxy to D, partition/heal safe. The next WP
starts from **this file's slice proofs as its input snapshot** —
do not re-measure from scratch; cite the slice evidence instead.
WP-6 close-out requires all five slice proofs + operator sign-off
on slice 3.

## Operator gates (human must approve)

1. **Slice 3 visual sign-off** — CDP before/after PNGs, operator
   approval required before slice 3 closes.
2. **Any wire-format / Zone-1 change** — operator ADR required
   before implementation (§7).
3. **Any push / tag / release** — explicit operator confirmation
   (§6). Orchestrator never pushes.
4. **Fleet restart** — snake + test fleet are STOPPED; restarting
   them for a slice needs orchestrator confirmation (kill authority
   is stop-only, never start-without-gate).

## Rollback note

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**
  (session 143 pre-orchestrator snapshot).
- Tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**
  (verified present).
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code) or
  restore the tarball (full tree). Orchestrator slices are
  additive and uncommitted until scribe records them, so
  `git checkout -- .` / `git clean` on setup files also reverts.
