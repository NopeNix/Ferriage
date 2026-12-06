# WP-6 Slice 1 — Go peer memory accumulation (session-proof spec v2)

> Parent: `docs/work-packages/WP-6-mesh-resource-storm.md` Slice 1.
> Branch: `orchestrator-work` (HEAD `0b84927` + uncommitted F1 fix /
> guardrail / scratch — see Input snapshot). Status: **spec v2,
> uncommitted, for operator review**. Supersedes spec v1
> (`ba91bb8`, F1–F9 table) — v1's F1 fix is retained, its
> "fix the confirmed cause" decision is **not** repeated; v2
> targets the in-flight accumulation the FAIL + retry evidence
> isolated. Next free session: **144**
> (`docs/work-packages/STATUS.md`).
> Planner: read-only. This file is the planner's only write;
> coder implements, tester verifies, scribe records.

## Why (measured symptoms, not guesses)

The Go peer accumulates memory without bound under sync churn;
restart clears it. Storm origin (WP-6 input snapshot, measured
2026-12-06 07:26, dev host): dev peer RSS **9.9GB**, snake
**2.9–4.5GB**, snake B **+470MB in 5s**, host load **106**,
RAM **30/31GB**, swap **32/39GB**, restart → **~30MB**.
Sync convergence failure is the churn source (`s3probe` every
30s into a closed channel; dev peer NET IO **60GB in / 202GB
out**). Slice 1 fixes the memory consequence; Slice 2 fixes
the re-transfer cause. Do not conflate them.

**Spec v1 → FAIL → retry (why v2 exists).** Spec v1's F1
(`Aggregator.cache` retained forever) was real and is fixed
(uncommitted, see below) — but the tester FAIL on fresh
`d9515e` proves F1 was **not** the whole story:

- **Tester FAIL** (30-min churn **07:59:55–08:29:55 UTC**,
  31 samples, fresh `d9515e`): final RSS passes all
  (max **229MB**), dev + test slopes pass, **snake A/B/C
  slopes FAIL 1.36 / 1.58 / 1.71 MB/min, no plateau —
  second half worse (2.24–2.75 MB/min)**. Peer VmRSS
  **+24–44MB** on snake. Fds flat on test (11 / 14–16);
  dev/snake fluctuate, **no monotonic fd leak**. Mesh walks
  **6–7 peers in 12–32s**.
- **Coder retry instrumentation** exonerates the retained
  suspects and isolates in-flight accumulation: **F2** Routes
  bounded (`routesLen=4` after 300 churn); **F3/F4/F5**
  transient-only (**~0 post-GC retained**); **F1 cap holds**
  (`cacheLen=16`). Live growth correlates with **~300–500
  in-flight carrier IPC conns on snake peers vs 11 on test**,
  sidecar RSS **139–149MB snake vs 24MB test**, sync
  `ok_rounds` only **5–6/80–83 with carrier i/o timeouts**,
  live mesh response tiny (**2.6KB**). Hypothesis: **in-flight
  accumulation under slow/blocked carrier calls** — each
  blocked call holds a Unix conn + base64/JSON buffers +
  decoded response until the sidecar answers, and slow
  snake carrier calls let hundreds pile up. Go GC cannot
  return that high-water heap, so RSS slope continues.
- The fd leak is **closed** (session 143, `f82791d` +
  `848a6a4`): sidecar fds flat at 16, peer at 11. Tester
  re-confirmed flat fds. This slice is Go peer memory only.
  Do not re-investigate fds (see Scope fence).

## Read first — Input snapshot (frozen at slice start)

Frozen numbers (do not re-derive; fresh measurement wins if
it disagrees — record both):

- Storm peak 2026-12-06 07:26: load **106**, RAM **30/31GB**,
  swap **32/39GB**; dev peer **9.9GB RSS**; snake **2.9–4.5GB**;
  snake B **+470MB/5s**; restart → **~30MB**.
- **Tester FAIL series** (2026-12-06 07:59:55–08:29:55 UTC,
  31 samples, fresh `d9515e`, F1 fix live): final RSS max
  **229MB** (pass); slopes dev + test pass, **snake A/B/C
  1.36 / 1.58 / 1.71 MB/min FAIL**, second-half
  **2.24–2.75 MB/min** (accelerating, no plateau); peer
  VmRSS **+24–44MB** snake; fds test **11 / 14–16 flat**,
  dev/snake fluctuate no monotonic leak; mesh walks
  **6–7 peers, 12–32s**.
- **Coder pass 1 (F1 fix, uncommitted):** `meshread`
  `Aggregator.cache` sweep + cap **16 entries**.
  Instrumentation: **500 distinct keys → 500 entries
  pre-fix, 74KB/entry, ~1MB/entry full mesh**.
- **Coder retry instrumentation (uncommitted scratch):**
  **F2** `routesLen=4` after 300 churn; **F3/F4/F5** ~0
  post-GC retained (transient-only); **F1** `cacheLen=16`
  holds. Live: **~300–500 in-flight carrier IPC conns**
  snake vs **11** test; sidecar RSS **139–149MB** snake vs
  **24MB** test; sync `ok_rounds` **5–6/80–83**, carrier
  i/o timeouts; live mesh resp **2.6KB**.
- **Guardrail gap:** only the dev peer has `mem_limit 2GB` /
  `GOMEMLIMIT 1536MiB` (`deploy/docker-compose.yml`,
  uncommitted). **Snake/test peers are unlimited** — the
  FAIL slopes ran with no cgroup backstop on the peers that
  failed.
- Fleet state delta vs v1: v1 spec'd STOPPED; fleet is now
  **UP (snake + test + dev, fresh `d9515e`)**. Repo:
  `orchestrator-work` @ `0b84927`, `git status` at spec
  time (planner-verified, `GIT_PAGER=cat git status --short`):
  modified `deploy/docker-compose.yml`,
  `internal/meshread/meshread.go`,
  `internal/meshread/meshread_test.go`; untracked scratch
  `internal/carrier/scratch_churn_test.go`,
  `internal/meshread/scratch_churn_test.go`,
  `internal/meshread/scratch_rss_test.go`,
  `internal/sync/scratch_churn_test.go`. **Planner touched
  none of these** — coder owns them (see Scratch cleanup).

Files/ADRs to read first (coder + tester):

- `AGENTS.md` (§5 dev host only, §6 no push/tag/release,
  §7 ask before wire/Zone-1 changes, §9 Layer 1 every change).
- `HANDOVER.md` (top) + `handover/2026-12-05-143-fd-leak-fixed.md`
  (fd fix DONE — read to know what not to touch).
- `docs/work-packages/WP-6-mesh-resource-storm.md` (parent WP),
  `docs/work-packages/STATUS.md` (gates, session numbering),
  this file v1 sections (F1–F9 history — do not re-fix F1).
- ADRs: **0034** (sidecar carrier — IPC framing), **0035**
  (docs store), **0046** (multi-hop — mesh cache + routing
  table context), **0015** (multi-peer read — documents a
  *bounded semaphore* for mesh fan-out; see ADR assessment),
  **0012** (tombstone rule — ledger policy is frozen).

## Code-inspection findings (planner verified by reading code)

Grep/read over `internal/carrier`, `internal/meshread`,
`internal/sync`, `cmd/peer` at `0b84927` + uncommitted F1.
Exact functions below; coder must re-verify before editing
(if lines moved, the finding still stands — cite the new
location in the session log).

| # | File (function) | Finding | Verdict |
|---|---|---|---|
| F1 | `internal/meshread/meshread.go` `Aggregator.Aggregate` (~662), `meshCacheMaxEntries=16` | Cache sweep + cap **already implemented (uncommitted)**. Retry: `cacheLen=16` holds. | **DONE — retain, do not re-fix.** Coder keeps the diff + its `meshread_test.go` regression test. |
| F2 | `internal/meshread/meshread.go` `Aggregator.Routes` (merge loop in `aggregate`) | Add-only routing table. Retry: `routesLen=4` after 300 churn. | **Exonerated** — bounded by `MaxPeers` 64 in practice. Do not touch. |
| F3 | `internal/sync/publish.go` `PublishOnce` (~46, `os.ReadFile` + blake3 per entry) | Whole-file buffering per entry per tick. Retry: transient-only, ~0 post-GC retained. | **Exonerated as retained growth.** Streaming it is optional polish, **not** the v2 fix — do not spend the slice here. |
| F4 | `internal/sync/carrier_fetch.go` `GetBlob` (~69) + `internal/sync/pull.go` `pullOne` (~231) | Whole-blob `[]byte` round-trip, double hash. Retry: transient-only. | **Exonerated as retained growth.** Same as F3 — out of the v2 critical path. |
| F5 | `internal/carrier/carrier.go` `call` (~530, `br.ReadBytes('\n')`) | Unbounded IPC JSON line read; base64 (+33%) fully buffered; `roundTripEx` (~465) `DecodeString` buffers again. Retry: transient-only in isolation — **but** per-call memory × 300–500 in-flight = the live slope. | **In scope as per-call ceiling** (LimitReader cap, see Decision). Framing unchanged. |
| F6–F8 | `internal/statsdb`, `internal/peerstats`, `internal/events`, `internal/audit`, `internal/sync` Tracker | All bounded (v1-verified, unchanged). | **Exonerated** — do not touch. |
| F9 | `internal/sync/sync.go` `Ledger.Entries` | Grows per path ever synced; tombstones retained **by design** (ADR 0012). | **Frozen by ADR 0012** — do not change (Scope fence). |
| **F10** | `internal/carrier/carrier.go` `Client` (~152) + `call` (~530); `internal/meshread/meshread.go` `Aggregate` (~662) + `aggregate` (~750) + `Handler.serve`/`serveExpand` (~1837/1870); `internal/sync/publish.go` `PublishWithTracker` (~285) | **No concurrency bound anywhere on the shared carrier path.** `Client` is stateless — every `call()` dials a new Unix conn; the doc comment ("one in flight per client") is **not enforced**. `Aggregate` single-flights per cache key only; distinct `(MaxDepth, Known)` keys each start a walk, and the F1 cap **exempts in-flight walks**. `aggregate` fans out unbounded: one `WaitGroup` per direct peer (~808) + one per BFS frontier peer (~893), each `probe` doing 3 sequential carrier calls (`GetPeer`/`GetManifest`/`GetStats`) via `carrierRoundTrip` → `RoundTripBudget`. `serve`/`serveExpand` have no concurrency limit and no total-walk deadline beyond `r.Context()`. Sync loop (`PublishWithTracker` round: join → publish → roster-gated `StartSync` → sequential `SyncOnceDetailed`) is **single-goroutine, non-overlapping** — it cannot pile itself, but it **shares the same `carrier.Client`** (`cmd/peer/main.go` `quic`, wired to meshread via `SetCarrier` + sync + `effectivePeers`/`GossipDirect`), so mesh walks + sync + gossip contend for the same unbounded dial path. When carrier calls block (snake i/o timeouts, `ok_rounds` 5–6/80–83), in-flight conns + buffers accumulate (300–500 observed) and heap high-water climbs. | **PRIMARY v2 target: bound concurrent carrier/mesh-walk calls + per-call memory ceiling + total-walk deadline.** |

Mechanism (consistent with all measurements): F1 retained
responses forever (fixed) **plus** F10 lets slow carrier
calls accumulate hundreds of in-flight conns/buffers under
churn; no `GOMEMLIMIT` on snake/test, so RSS stays at peak
until restart (30MB). F3–F5 raise the transient peak but
retain ~0 — they are not the slope.

## Decision (target shape)

**Bound in-flight work on the shared carrier path; do not
rewrite sync, mesh protocol, or IPC framing.** Smallest
change that caps the accumulation the retry evidence isolated.

1. **Bound concurrent carrier calls at the shared client**
   (`internal/carrier/carrier.go`, `Client` + `call`):
   add a semaphore (buffered channel or equivalent) to
   `Client` — one `Client` per process (`cmd/peer` `quic`),
   so this bounds sync + meshread + gossip together.
   Acquire **before** dial, release after the reply line is
   read. Acquisition must respect `ctx` (cancel/timeout →
   per-peer error, never unbounded queueing). Pick the
   limit from measurement (snake needs enough parallelism
   to keep 6–7-peer walks at 12–32s; test needs only 11
   in-flight — the limit must sit well above the healthy
   working set and well below 300). Record the chosen
   number + rationale in the session log. `RoundTripStream`
   (`internal/carrier/stream.go`, migrate/WS path) is
   **not** the churn path — do not re-frame it; if the
   semaphore covers it, say so explicitly, else leave it
   and note why.
2. **Bound concurrent mesh walks + fan-out**
   (`internal/meshread/meshread.go`, `Aggregate` +
   `aggregate`): add a process-level limit on concurrent
   `aggregate()` executions (distinct-key walks included —
   the F1 cap's in-flight exemption must not become the
   new unbounded path). Excess callers **degrade, never
   queue unboundedly**: return the self-only/empty shape
   the existing `ctx.Done()` path already returns, or join
   the in-flight walk for the same key. Bound the inner
   fan-out (`probe` + `fetchMesh` goroutines) with the
   same discipline — ADR 0015 already describes a bounded
   semaphore here; restore it. Preserve single-flight
   join semantics and the TTL reuse contract.
3. **Timeouts — total walk, not just per-hop**
   (`internal/meshread/meshread.go`, `Aggregate`/`fetchMesh`;
   `internal/carrier/carrier.go`, `call`/`roundTripEx`):
   `Aggregate` needs its own total-walk deadline
   independent of `r.Context()` (HTTP handlers pass the
   request ctx; expand chains re-enter per hop at the
   30s `fetchTimeoutFloor`). **Do not blindly cut**
   `fetchTimeoutFloor` (30s, raised session 135 so C/D stay
   reachable) or `DialBudget` (3s) — bound concurrency
   first, measure, then tune only with before/after walk
   reachability (6–7 peers) attached. `call()` already
   enforces deadline-or-2s-fallback + `SetDeadline` +
   cancel-close (sessions 136–137) — keep that; the
   semaphore acquire must join the same deadline.
4. **Per-call memory ceiling**
   (`internal/carrier/carrier.go`, `call`): cap the IPC
   line read with a `LimitReader` sized above the
   legitimate max (precedent: `MeshExpandDecodeLimit`
   16MB → IPC line ~21MB base64). Oversize = per-peer
   error, never unbounded `ReadBytes`. **Do not change
   IPC framing** (one JSON line per op, ADR 0034).
5. **Sync loop — verify, minimal change**
   (`internal/sync/publish.go` `PublishWithTracker`,
   `internal/sync/pull.go` `SyncOnceDetailed`): the round
   is already single-goroutine and non-overlapping
   (blocking `round()` + dropping ticker). Coder must
   **verify and state** this in the log; add an explicit
   skip-if-still-running guard only if inspection finds
   overlap. No sync-policy change (LWW/tombstones/origin
   gating untouched).
6. **Guardrail extension (part of this slice, see Acceptance):**
   extend the dev-peer guardrail (`mem_limit 2GB` /
   `GOMEMLIMIT 1536MiB`) to snake + test peers so the
   proof peers that failed are capped. Exact targets in
   the file-targets table — note the DinD delivery split
   (outer `mem_limit` in the `.yml`, inner `GOMEMLIMIT`
   via the `.sh` overlay generators, because the inner
   peer's env is injected at up-time, not declared in the
   `.yml`).

**Wire / Zone-1 ADR: NONE needed** (see Scope fence for
the full assessment). All v2 fixes are internal resource
management. If implementation suggests a wire or Zone-1
change, the coder must **stop and escalate for an
operator-approved ADR** (`AGENTS.md` §7) — this spec does
not approve it.

## Scope fence (must NOT touch)

- **Fd leak is DONE (session 143).** Semaphore-before-accept,
  `conn.close()` + `max_idle_timeout(30s)`, fds flat at 16.
  No sidecar fd work; a fd regression is a regression
  against `f82791d`, not a new investigation.
- **Ledger / tombstone policy frozen (ADR 0012).** No change
  to LWW, origin gating, tombstone retention, or `Ledger`
  shape. F9 stays as-is.
- **No wire / state-sync / snapshot format change** without
  an operator-approved ADR first (`AGENTS.md` §7). If the
  slice appears to need one, stop and ask.
- **No Zone-1 (pre-login) security changes** without
  operator sign-off (§7). None are in scope.
- **No push / tag / release / image push** (`AGENTS.md` §6).
  Commit locally only; push stays operator-gated.
- **Dev host only** (`AGENTS.md` §5). No PROD/VPS/LAN
  testing, no SSH onboarding against non-dev hosts.
- **Exonerated packages** (F2, F6–F8: `statsdb`,
  `peerstats`, `events`, `audit`, sync Tracker, `Routes`):
  do not touch unless instrumentation proves otherwise —
  then stop and re-plan.
- **F3/F4 streaming rewrites are out of the v2 critical
  path** (transient-only per retry). Do not spend the
  slice there; note as follow-up polish if time remains.
- **Rust sidecar** (`iroh/`) out of scope. Go side only.
  The sidecar's own `max_conns` semaphore (session 143)
  stays as-is.
- **UI surface:** none in this slice. No visual sign-off
  required (Slice 3 owns the Mesh Map sign-off).

### ADR assessment: concurrency bounding needs NO ADR

Concurrency bounding (semaphore, walk limit, total-walk
deadline, `LimitReader` cap) is **internal-only** and needs
**no ADR**. Reasoning:

- It changes **no wire format**: state-sync/snapshot
  formats (ADR 0001/0002), peer identity, IPC framing
  (ADR 0034 — one JSON line per op preserved; the cap is a
  read-side guard), expand request shape (ADR 0033 — body
  payload unchanged), routing/next-hop semantics
  (ADR 0046), docs/blobs store (ADR 0035/0037) all hold.
- It touches **no Zone-1 surface** (pre-login auth/rate-
  limiting/CSRF/cookies untouched).
- It **restores documented intent**: ADR 0015 already
  specifies mesh fan-out as concurrent with a *bounded
  semaphore* — the current unbounded `WaitGroup` fan-out
  drifted from that ADR; bounding it is compliance, not a
  new decision. Timeout/budget values (`DialBudget`,
  `fetchTimeoutFloor`, `defaultCallTimeout`) are internal
  tuning knobs, not wire contracts.
- **Boundary:** if the coder proposes changing IPC framing,
  the expand/mesh request-response shape, sync policy, or
  any pre-login behavior, that **does** need an
  operator-approved ADR first (§7) — stop and escalate.
  This spec approves only the internal bounding above.

## Exact file targets for coder (confirmed by reading code)

| File | Change |
|---|---|
| `internal/carrier/carrier.go` | F10+F5: semaphore on `Client`, acquire in `call()` before dial (ctx-respecting); `LimitReader` cap on the IPC line read in `call()`. No framing change. |
| `internal/meshread/meshread.go` | F10: concurrent-walk limit in `Aggregate()` (degrade, never unbounded queue); bounded fan-out in `aggregate()` (`probe`/`fetchMesh` goroutines); total-walk deadline. **Retain** the uncommitted F1 sweep+cap in the same file. |
| `internal/sync/publish.go` | Verify `PublishWithTracker` round non-overlap; add skip-if-running guard **only if** overlap found. No policy change. |
| `internal/sync/pull.go` | Verify `SyncOnceDetailed` sequential per-peer loop; no change expected. Touch only if overlap found (then stop + re-plan). |
| `deploy/docker-compose.yml` | **Retain** uncommitted dev-peer guardrail (`mem_limit 2GB` + `GOMEMLIMIT 1536MiB`). No further change. |
| `scripts/snake-peers.yml` | Guardrail outer cap: `mem_limit` on DinD services `sa`–`sd`. **Size by measurement** — the outer container also runs `dockerd` + inner test stacks, so do **not** copy the dev 2GB blindly; record idle DinD RSS + chosen cap. |
| `scripts/test-peers.yml` | Guardrail outer cap: `mem_limit` on DinD services `p1`–`p5`. Same sizing warning as snake. |
| `scripts/snake-peers.sh` | Guardrail inner: `GOMEMLIMIT` in the `overlay()` environment for `sa`–`sd` (inner peer env is injected here, not in the `.yml` — verified: `.yml` declares no peer env). |
| `scripts/test-peers.sh` | Guardrail inner: `GOMEMLIMIT` in the `overlay()` environment for `p1`–`p5` (same verified delivery split). |
| `scripts/test-peers-entry.sh` | Fallback delivery only: export `GOMEMLIMIT` before `exec "$PEER_BIN"` **only if** the overlay route proves insufficient. Prefer the overlay (single source). |

Tests may be added alongside the touched files
(`internal/carrier/*_test.go`, `internal/meshread/*_test.go`,
`internal/sync/*_test.go`). **No other product files.**
`cmd/peer/main.go` is read-only wiring context (shared
`quic` client) — touch only if the semaphore needs
construction there, and say so in the log.

## Scratch cleanup requirement (before finish)

Coder must delete the four untracked scratch probes —
they were retry instrumentation, not regression tests:

- `internal/carrier/scratch_churn_test.go`
- `internal/meshread/scratch_churn_test.go`
- `internal/meshread/scratch_rss_test.go`
- `internal/sync/scratch_churn_test.go`

**Keep** the F1 regression test additions in
`internal/meshread/meshread_test.go` (modified, tracked) —
verify they pass Layer 1. Add proper regression tests for
the v2 bounds (semaphore acquire/cancel, walk-limit
degrade, IPC line cap) alongside the touched files. Final
`git status --short` must show **no `scratch_*.go`**
remaining; scribe verifies before recording.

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
   - **Pass bar (unchanged):** no linear growth — linear-fit
     slope **< 1MB/min over 30 min and final RSS < 1GB per
     peer** (vs 9.9GB storm / 30MB idle / 229MB FAIL-run
     max). A plateau that merely slows the climb still fails.
   - **In-flight proof (new):** tester records per-peer
     in-flight carrier IPC conns, goroutine count, cache
     entry count, sidecar RSS, and sync `ok_rounds` at
     start/mid/end. Pass requires in-flight conns bounded
     near the chosen semaphore limit (not 300–500) and
     sidecar RSS no longer climbing with the peer slope.
   - Heap profile before vs after attached; the F10 bound
     must show its effect (in-flight count capped, slope
     flat on **snake A/B/C specifically** — dev/test
     passing alone is not a pass).
3. **Guardrail extension proof (new, part of this slice):**
   snake + test peers run **capped** for the proof run
   (outer `mem_limit` + inner `GOMEMLIMIT` live — verify
   via `docker inspect` / env, not by reading the file).
   Record the caps + idle DinD RSS that sized them.
4. **Fleet restart procedure (operator-gated, in this order):**
   1. Operator confirms the fleet restart (**fresh
      confirmation for the v2 retry** — the prior approval
      covered the F1 proof restart; see Operator gates).
   2. Set resource limits first (guardrail extension
      above) — never restart unlimited.
   3. Rebuild/redeploy Go via the fast loop:
      `scripts/dev refresh-go` (Tier 1; check
      `scripts/dev check` hashes — a stale binary has faked
      "bugs" before, `AGENTS.md` §5).
   4. Start the snake: `scripts/snake-peers.sh` (see
      `scripts/snake-peers.yml`); start the test fleet:
      `scripts/test-peers.sh` (see `scripts/test-peers.yml`).
      Dev peer + UI via `deploy/dev/dev-up.sh`.
   5. Run the 30-min churn proof; tester records RSS series,
      load, RAM/swap, goroutine count, in-flight conns,
      cache entry count, sidecar RSS, `ok_rounds`. Orchestrator
      may stop a runaway peer to protect the host at any
      time (kill authority).
5. **No regressions:** sync still converges (existing
   `internal/sync` mesh tests + Layer 1); `/peer/mesh`
   still answers **and still reaches 6–7 peers** (the
   concurrency bound must not starve C/D — walk
   reachability + duration recorded); fds still flat
   (session 143 check — if fds regress, stop, that is a
   separate regression).

## Contract with next WP (what Slice 2 may assume)

After Slice 1, Slice 2 (sync convergence / delta-only
transfer) may assume:

- RSS is **plateaued under churn** (proven above, snake
  included), so NET IO deltas in Slice 2 are measured
  without heap confounding.
- **In-flight carrier/mesh work is bounded** (semaphore +
  walk limit + per-call cap proven above), so Slice 2's
  transfer measurements are not distorted by conn pile-up.
- Sync **policy is unchanged**: LWW, tombstones, origin
  gating (ADR 0012), docs store (ADR 0035), multi-hop
  (ADR 0046) all hold. Slice 2 changes transfer efficiency
  only.
- **Wire format unchanged**; no ADR debt from Slice 1
  (internal bounding only, per ADR assessment above).
- **Fd fix still holds** (session 143); fleet restart
  procedure + resource limits (dev + snake + test) from
  this slice are the template for Slices 2–5.
- Slice 2's input snapshot is **this slice's before/after
  RSS series + heap profiles + in-flight counts** — do not
  re-measure from scratch; cite the slice evidence instead.

## Operator gates

| Gate | Needed before | Status |
|---|---|---|
| **Fleet restart (v2 retry)** — snake + test + dev recreate with the in-flight fix + guardrail extension | Slice 1 v2 live proof | **Required — fresh confirmation needed.** Prior approval covered the F1 proof restart only; the v2 retry (new code + new DinD caps that could OOM `dockerd`/inner stacks if mis-sized) needs its own operator go-ahead. |
| Operator ADR for any wire/format change (`AGENTS.md` §7) | Implementation starts | **Not needed for the scoped internal bounding** (see ADR assessment). If needed, stop + escalate. |
| Operator ADR for any Zone-1 change (§7) | Implementation starts | Not anticipated; none in scope |
| Explicit confirmation for push / tag / release (§6) | The release side | Not in this slice |
| CDP visual sign-off | Slice 3 only | Not in this slice |

## Rollback note

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**.
- Tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**.
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code)
  or restore the tarball. Slice 1 changes are additive and
  uncommitted until scribe records them, so
  `git checkout -- .` / `git clean` on touched files reverts
  (scratch files are untracked — `git clean` removes them).
