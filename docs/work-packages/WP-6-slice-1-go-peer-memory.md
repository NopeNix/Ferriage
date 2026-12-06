# WP-6 Slice 1 — Go peer memory accumulation (session-proof spec)

> Parent: `docs/work-packages/WP-6-mesh-resource-storm.md` Slice 1.
> Branch: `orchestrator-work` (HEAD `ba91bb8`). Status: **planned,
> uncommitted, for operator review**. Next free session: **144**
> (`docs/work-packages/STATUS.md`).
> Planner: read-only. This file is the planner's only write;
> coder implements, tester verifies, scribe records.

## Why (measured symptoms, not guesses)

The Go peer accumulates memory without bound under sync churn;
restart clears it. Source: WP-6 input snapshot (measured
2026-12-06 07:26, dev host; see
`docs/work-packages/WP-6-mesh-resource-storm.md` § Read first):

- Dev peer RSS **9.9GB**; snake peers **2.9–4.5GB** each.
- Snake B grew **+470MB in 5s** under churn (~94MB/s — this is
  not a slow leak, it is a churn-driven blow-up).
- **Restart clears any peer to ~30MB** — accumulation is runtime
  heap, not on-disk state.
- Host at storm peak: load **106**, RAM **30/31GB**, swap
  **32/39GB**.
- Sync convergence failure is the churn source: `s3probe`
  published every 30s into a closed channel; dev peer NET IO
  **60GB in / 202GB out** (gigabytes re-transferred for already-
  converged content). Slice 1 fixes the memory consequence;
  Slice 2 fixes the re-transfer cause. Do not conflate them.
- The fd leak is **closed** (session 143, `f82791d` + `848a6a4`):
  sidecar fds flat at 16, peer at 11. This slice is Go peer
  memory only. Do not re-investigate fds (see Scope fence).

## Read first — Input snapshot (frozen at slice start)

Frozen numbers (do not re-derive; fresh measurement wins if it
disagrees — record both):

- Storm peak 2026-12-06 07:26: load **106**, RAM **30/31GB**,
  swap **32/39GB**; dev peer **9.9GB RSS**; snake **2.9–4.5GB**;
  snake B **+470MB/5s**; restart → **~30MB**.
- Post-stop baseline: load **~3**, RAM **4.5GB**, dev peer
  **30MB idle**. **Fleet is currently STOPPED** (snake A–D +
  test p1–p5 down; dev peer + UI idle healthy). The storm does
  not reproduce until the fleet is deliberately re-started per
  the fleet-restart procedure below (operator-gated).
- Repo: `orchestrator-work` @ `ba91bb8`, `git status` clean at
  spec time. No `GOMEMLIMIT` / `GOGC` / container `mem_limit`
  anywhere (grep-verified) — Go heap has no ceiling; RSS is the
  heap high-water mark.

Files/ADRs to read first (coder + tester):

- `AGENTS.md` (operating contract — §5 dev host only, §6 no
  push/tag/release, §7 ask before wire/Zone-1 changes, §9
  Layer 1 every change).
- `HANDOVER.md` (top) + `handover/2026-12-05-143-fd-leak-fixed.md`
  (fd fix DONE — read to know what not to touch).
- `docs/work-packages/WP-6-mesh-resource-storm.md` (parent WP),
  `docs/work-packages/STATUS.md` (gates, session numbering).
- ADRs: **0035** (docs store — doc head is the manifest; blob
  content via `import_file`, never fully in memory on the
  sidecar side), **0046** (multi-hop — mesh cache + routing
  table context), **0012** (tombstone rule — ledger policy is
  frozen; see Scope fence).

## Code-inspection findings (planner verified by reading code)

Grep/read over `internal/sync`, `internal/carrier`,
`internal/statsdb`, `internal/meshread`, `cmd/peer` at
`ba91bb8`. Exact lines below; coder must re-verify before
editing (if lines moved, the finding still stands — cite the
new location in the session log).

| # | File (line) | Finding | Verdict |
|---|---|---|---|
| F1 | `internal/meshread/meshread.go:595, 648–663` (`Aggregator.cache`, `Aggregate`) | `map[cacheKey]*cachedResult` holds full `api.PeerMeshResponse` per entry. **Zero `delete()` calls in the package** (grep-verified): TTL (`meshCacheTTL` 30s) gates *reuse* only; expired entries are retained forever. Keys are `(MaxDepth, joined Known)`; `Known` varies per expand caller/hop, so distinct keys accumulate. Clones share the map (struct copy in `serve`/`serveExpand`), so one long-lived map per process (wired once in `cmd/peer/main.go` `meshAgg`). | **PRIMARY retained-growth suspect** |
| F2 | `internal/meshread/meshread.go` (`Aggregator.Routes`, merge loop) | Routing table is add-only, never pruned. | Secondary; bounded by `MaxPeers` 64 in practice. Note, do not fix first. |
| F3 | `internal/sync/publish.go:158–165` (`PublishOnce`) | `os.ReadFile(abs)` buffers the **whole file** per entry per tick just to blake3-hash it. `BuildManifest` re-hashes the whole state tree (sha256 via `WriteTo`, streaming) on every `Apply` + every `PublishOnce`. | **Transient churn engine** (per-tick full-file buffering × all entries) |
| F4 | `internal/sync/carrier_fetch.go:60–91` (`GetBlob`) + `internal/sync/pull.go:231+` (`pullOne`) | `GetBlob` returns the whole blob as `[]byte` (up to `MaxBlobBytes` 64MB, `sync.go:23`); `pullOne` hashes it twice (sha256 + blake3 full passes) then `AtomicWrite` hashes again + copies. | **Transient peak driver** under GB re-transfer churn |
| F5 | `internal/carrier/carrier.go:572` (`call`), `598–630` (`WriteHTTPRequest`) | `br.ReadBytes('\n')` reads the **unbounded** IPC JSON line (no `LimitReader`); dial responses are base64 (+33%) and fully buffered. | Unbounded *per call* (transient, but no ceiling) |
| F6 | `internal/statsdb/statsdb.go` | SQLite on disk; `Retention` 2y, tiered hourly `Compact`, `Query` capped at 10k/50k. | **Exonerated** (transient `[]Sample` only) — do not touch |
| F7 | `internal/sync/health.go` (`Tracker`) | `peers` map bounded by configured peers; removed peers dropped in `RecordRound`. | **Exonerated** |
| F8 | `internal/peerstats/peerstats.go` (`RingSize` 60), `internal/events/events.go` (drops slow subs), `internal/audit/audit.go` (10k-line cap) | All bounded. (Outside the named packages; verified because `cmd/peer/main.go` wires them.) | **Exonerated** |
| F9 | `internal/sync/sync.go` (`Ledger.Entries`) | Grows per path ever synced; tombstones retained forever **by design** (ADR 0012). Bounded by path count, not time. `Save` marshals the whole ledger per `Apply`. | **Frozen by ADR 0012** — do not change (Scope fence) |

Mechanism (consistent with all measurements): F1 retains
responses forever **plus** F3–F5 drive the heap to a huge
high-water mark under churn; Go returns heap lazily and there
is no `GOMEMLIMIT`, so RSS stays at peak until restart
(30MB). Coder must **instrument first and confirm** which
contributor dominates before fixing — do not fix by preference.

## Decision (target shape)

**Instrument first, then the smallest fix for the confirmed
cause.** The planner has narrowed the owning packages; the
coder must not guess beyond them.

1. **Instrument (mandatory first step, no behavior change):**
   capture a heap profile + goroutine count + RSS series under
   churn (dev peer and snake B) before any fix. Confirm/deny
   F1 (cache entry count/size) vs F3–F5 (peak transient).
   Record the numbers in the session log; they become the
   before/after evidence.
2. **Fix the confirmed dominant cause with the matching shape:**
   - If F1 dominates → evict in `Aggregate`: delete expired
     entries on access and cap retained entries (small LRU or
     single-current-key; preserve the single-flight join
     semantics and the TTL reuse contract).
   - If F3–F5 dominate → stream instead of buffer: hash files
     via streaming hasher (no `ReadFile` in `PublishOnce`);
     pull blobs via temp file + hash-from-file (no whole-blob
     `[]byte` round-trip in `GetBlob`/`pullOne`); cap the IPC
     line read in `carrier.go` `call()` with a `LimitReader`
     sized above the legitimate max (precedent:
     `MeshExpandDecodeLimit` 16MB) or stream the decode.
     **Do not change IPC framing** (see ADR note below).
   - Either way, keep the fix minimal: no sync-engine rewrite,
     no new mesh protocol, no new endpoint.
3. **Guardrail (with the fleet restart, operator-gated):** set
   a container `mem_limit` and/or `GOMEMLIMIT` for the
   restarted fleet so a regression OOMs the container, never
   the dev host. The orchestrator may stop a runaway peer to
   protect the host (kill authority, `STATUS.md`) — that is
   stop-only, never a fix.

**Wire / Zone-1 ADR: NONE needed.** All scoped fixes are
internal (cache eviction, streaming hash, IPC read cap,
runtime limit). None changes the state-sync / snapshot format,
peer identity, or any pre-login surface. If instrumentation
suggests a wire or Zone-1 change, the coder must **stop and
escalate for an operator-approved ADR** (`AGENTS.md` §7) —
this spec does not approve it.

## Scope fence (must NOT touch)

- **Fd leak is DONE (session 143).** Semaphore-before-accept,
  `conn.close()` + `max_idle_timeout(30s)`, fds flat at 16.
  No sidecar fd work; a fd regression is a regression against
  `f82791d`, not a new investigation.
- **Ledger / tombstone policy frozen (ADR 0012).** No change to
  LWW, origin gating, tombstone retention, or `Ledger` shape.
  F9 stays as-is.
- **No wire / state-sync / snapshot format change** without an
  operator-approved ADR first (`AGENTS.md` §7). If the slice
  appears to need one, stop and ask.
- **No Zone-1 (pre-login) security changes** without operator
  sign-off (§7). None are in scope.
- **No push / tag / release / image push** (`AGENTS.md` §6).
  Commit locally only; push stays operator-gated.
- **Dev host only** (`AGENTS.md` §5). No PROD/VPS/LAN testing,
  no SSH onboarding against non-dev hosts.
- **Exonerated packages** (F6–F8: `statsdb`, `peerstats`,
  `events`, `audit`, `sync` Tracker): do not touch unless
  instrumentation proves otherwise — then stop and re-plan.
- **Rust sidecar** (`iroh/`) out of scope. Go side only
  (`internal/carrier/carrier.go` read path).
- **UI surface:** none in this slice. No visual sign-off
  required (Slice 3 owns the Mesh Map sign-off).

## Exact file targets for coder (confirmed)

| File | Change (only if confirmed by instrumentation) |
|---|---|
| `internal/meshread/meshread.go` | F1: cache eviction/cap in `Aggregate` (+ regression test) |
| `internal/sync/publish.go` | F3: streaming hash in `PublishOnce` (no `ReadFile`) |
| `internal/sync/carrier_fetch.go` | F4: streaming blob pull (no whole-blob `[]byte`) |
| `internal/sync/pull.go` | F4: hash-from-file in `pullOne` |
| `internal/carrier/carrier.go` | F5: capped IPC line read in `call()` |
| `deploy/docker-compose.yml` (or `deploy/dev/docker-compose.fast.yml`) | Guardrail: `mem_limit` / `GOMEMLIMIT` for the restarted fleet (operator-gated) |

Tests may be added alongside the touched files
(`internal/meshread/meshread_test.go`, `internal/sync/*_test.go`,
`internal/carrier/*_test.go`). No other product files.

## Acceptance proof

Every close needs tester PASS (+ operator approval where
gated). All measurements on the **dev host only**.

1. **Layer 1 6/0:** `scripts/test.sh --fast` before close
   (`AGENTS.md` §9). Pre-commit hook runs it; do not bypass.
2. **RSS plateau over 30 min churn (the slice proof):**
   - Before/after RSS series attached (per-peer, sampled at
     least every 60s for the full 30 min, churn = live sync
     rounds + mesh aggregates + probe publishes). Source:
     `docker stats` / `ps` RSS, recorded by tester.
   - **Pass bar:** no linear growth — linear-fit slope
     < 1MB/min over 30 min **and** final RSS < 1GB per peer
     (vs 9.9GB storm / 30MB idle). A plateau that merely slows
     the climb still fails.
   - Heap profile before vs after attached; the confirmed
     contributor (F1 entry count or F3–F5 peak) must show the
     fix's effect.
3. **Fleet restart procedure (operator-gated, in this order):**
   1. Operator confirms the fleet restart (`STATUS.md` gate;
      snake + test fleet are STOPPED).
   2. Set resource limits first (container `mem_limit` /
      `GOMEMLIMIT` per Decision §3) — never restart unlimited.
   3. Rebuild/redeploy Go via the fast loop:
      `scripts/dev refresh-go` (Tier 1; check
      `scripts/dev check` hashes — a stale binary has faked
      "bugs" before, `AGENTS.md` §5).
   4. Start the snake: `scripts/snake-peers.sh` (see
      `scripts/snake-peers.yml`); start the test fleet:
      `scripts/test-peers.sh` (see `scripts/test-peers.yml`).
      Dev peer + UI via `deploy/dev/dev-up.sh`.
   5. Run the 30-min churn proof; tester records RSS series,
      load, RAM/swap, goroutine count, and (if instrumented)
      cache entry count. Orchestrator may stop a runaway peer
      to protect the host at any time (kill authority).
4. **No regressions:** sync still converges (existing
   `internal/sync` mesh tests + Layer 1); `/peer/mesh`
   still answers; fds still flat (session 143 check — if fds
   regress, stop, that is a separate regression).

## Contract with next WP (what Slice 2 may assume)

After Slice 1, Slice 2 (sync convergence / delta-only
transfer) may assume:

- RSS is **plateaued under churn** (proven above), so NET IO
  deltas in Slice 2 are measured without heap confounding.
- Sync **policy is unchanged**: LWW, tombstones, origin gating
  (ADR 0012), docs store (ADR 0035), multi-hop (ADR 0046) all
  hold. Slice 2 changes transfer efficiency only.
- **Wire format unchanged**; no ADR debt from Slice 1.
- **Fd fix still holds** (session 143); fleet restart
  procedure + resource limits from this slice are the
  template for Slices 2–5.
- Slice 2's input snapshot is **this slice's before/after RSS
  series + heap profiles** — do not re-measure from scratch;
  cite the slice evidence instead.

## Operator gates

| Gate | Needed before | Status |
|---|---|---|
| **Fleet restart** (snake + test fleet STOPPED) | Slice 1 live proof | **Required — awaiting operator confirmation** |
| Operator ADR for any wire/format change (`AGENTS.md` §7) | Implementation starts | Not anticipated; if needed, stop + escalate |
| Operator ADR for any Zone-1 change (§7) | Implementation starts | Not anticipated; none in scope |
| Explicit confirmation for push / tag / release (§6) | The release side | Not in this slice |
| CDP visual sign-off | Slice 3 only | Not in this slice |

## Rollback note

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**.
- Tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**.
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code)
  or restore the tarball. Slice 1 changes are additive and
  uncommitted until scribe records them, so
  `git checkout -- .` / `git clean` on touched files reverts.
