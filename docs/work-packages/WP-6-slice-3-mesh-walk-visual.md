# WP-6 Slice 3 — Mesh walk 45s timeout + Mesh Map visual sign-off (session-proof spec)

> Parent: `docs/work-packages/WP-6-mesh-resource-storm.md` Slice 3.
> Branch: `orchestrator-work` (HEAD `51a254a`, tree clean at spec
> time — planner-verified). Status: **spec v1, uncommitted, for
> operator review**. Next free session: **146**
> (`docs/work-packages/STATUS.md`). Planner: read-only. This file
> is the planner's only write; coder implements, tester verifies,
> scribe records.

## Why (measured symptoms, not guesses)

The depth-16 mesh walk occasionally times out **past A→B** on
the snake (dev → A → B → C → D). Pre-existing per sessions
142–143, **not a regression**: fds stay flat through it
(session 143: sidecar fds flat at 16, peer at 11). Session 142:
"Dev depth-16 walk reaches A→B intermittently (B row 'use of
closed network connection' some runs; 6–7 peers). Chain
traversal demonstrated, not stable." Session 143: "Mesh-walk
45s timeout still occurs occasionally past A→B (pre-existing,
session 142 noted; not a regression — fds stay flat through
it)."

Slices 1–2 changed the walk's surroundings but not its
budgets: Slice 1 bounded concurrency (carrier semaphore 32,
mesh walks 4, fan-out 16, IPC cap 22MB, cache cap 16) and
added the total-walk deadline (90s); Slice 2 made converged
sync transfer ~0 bytes. Neither touched the per-level expand
budget, the probe budget, or the carrier dial budget. The
walk symptom therefore survives both slices — this slice owns
it.

**There is no 45s constant in the code.** Grep over
`internal/`, `cmd/`, `iroh/src/`, `web/src/`, `web/bff/`
finds no 45s timeout. "45s" is the observed wall time of a
stalled walk, not a configured deadline. The configured
deadlines around it are (planner-verified by reading code at
`51a254a`):

| Budget | Value | Where |
|---|---|---|
| Per-peer probe (`Timeout`) | **10s**, shared across 3 sequential calls | `internal/meshread/meshread.go` const `Timeout` |
| Expand fetch (`fetchTimeoutFloor`) | **30s** per BFS level | `meshread.go` `fetchTimeout()` |
| Total-walk deadline | **90s** (`3 × fetchTimeout`) | `meshread.go` `Aggregate()` (Slice 1) |
| Carrier dial budget (`DialBudget`) | **3s** (implicit probes only; explicit budgets honored) | `internal/carrier/carrier.go` `roundTripEx()` |
| Sidecar QUIC dial (`DIAL_TIMEOUT`) | **15s** | `iroh/src/main.rs` |
| HTTP mesh client | **30s** | `cmd/peer/main.go` `meshClient` |
| Gossip read (`GossipDirect`) | **2s** | `cmd/peer/main.go` `effectivePeers` |

A snake walk is sequential BFS levels: direct probes (10s
window) → expand A (30s) → expand B (30s) → expand C (30s).
Four levels × 30s = 120s worst case, cut by the 90s
total-walk deadline. The symptom window (~45s) sits exactly
where level 1–2 expands stall under host load.

**Residual NetIO overhead (~24MB/5min)** is Slice 2's
finding, handed to this slice by STATUS: Slice 2 Windows
A/B read sync **0/0/0** with fleet NetIO **24.272MB / 24.1MB
per 5 min** — symmetric QUIC/gossip chatter with zero sync
payload. Planner inspection shows the chatter source is
**not** the walk: gossip announces every **5s** per peer
(`iroh/src/gossip.rs` `ANNOUNCE_INTERVAL_SECS`) plus HyParView
neighbour maintenance, and the walk code has **no retries**
(`fetchMesh` returns nil on error; `probe` never retries) —
so walk timeouts cannot generate NetIO. NetIO reduction is
therefore **fenced out** of this slice (see Decision §4):
it does not fall out of the walk fix, and gossip tuning
without evidence would be scope expansion. Tester records
NetIO during walks only as a no-regression check.

## Read first — Input snapshot (frozen at slice start)

Frozen numbers (do not re-derive; fresh measurement wins if
it disagrees — record both):

- **Slice 2 PASS** (handover `2026-12-07-145-sync-convergence.md`,
  HEAD `51a254a`): converged sync **0 files / 0 bytes /
  0 upgraded** (Window A); identical re-publish **0/0**
  (Window B); genuine delta **exactly 1 file / 8194B per
  receiver** (Window C, 18.71MB/218s, 8.7× below the 163MB
  blobs store); mesh walk **9 peers in 2.28s** (tester) /
  **15.6s** (Slice 1 baseline); fds flat **11**; RSS plateau
  holding; Layer 1 **6/0**, cargo **8/8**. Committed locally
  at `51a254a`, not pushed.
- **Residual NetIO:** ~**24MB/5min** fleet-wide symmetric
  QUIC/gossip chatter, zero sync payload (Slice 2 Windows
  A/B). Gossip announce interval **5s** (`gossip.rs`).
  **Slice 3 scope per STATUS, fenced out by this spec**
  (Decision §4) — recorded here so Slice 4 does not assume
  gossip is cheap.
- **Mesh walk symptom:** occasional **45s timeout past
  A→B**, pre-existing (sessions 142–143), fds flat through
  it. Walk variance is the tell: **2.28s vs 15.6s** for the
  same 9-peer walk across slices — load-dependent, not
  deterministic. Tester must reproduce the stall rate
  before fixing (Acceptance §3).
- **Fleet:** **UP, fresh `b5ff1f89` / `ee615035`** on all
  10 peers (dev + snake a–d + test p1–p5). Guardrails live
  (dev 2GB/1536MiB, snake/test 1536m/1152MiB — Slice 1).
  System calm (load **~4–5**). Fleet left UP by Slice 2 —
  no restart needed unless the coder's change requires a
  Tier 2 rebuild (see Operator gates).
- **Mesh Map UI:** live at **:8435** (`deploy-ui-1`, commit
  **`8df656b`** — UI code **unchanged by Slices 1–2**).
  This slice is expected to be **Go-only**; the visual
  proof exists to show the full 9-peer snake drawn
  correctly, not to approve a pixel change (see Acceptance
  §5). Existing Mesh Map baselines:
  `tests/baselines/ui-2026-11-23-mesh-map.png`,
  `ui-2026-11-27-wp4-mesh-map.png`,
  `ui-2026-12-04-mesh-map-viewport-panned.png` (all
  pre-slice; new Slice 3 baselines are named in
  Acceptance §5).
- **Repo:** `orchestrator-work` @ `51a254a`, `git status`
  clean at spec time (planner-verified). **Planner touched
  no product code** — this spec is the only write.

Files/ADRs to read first (coder + tester):

- `AGENTS.md` (§2 visual-first contract — read fully; §5 dev
  host only; §6 no push/tag/release; §7 ask before
  wire/Zone-1 changes; §9 Layer 1 every change; §10
  after-action checklist incl. UI baseline procedure).
- `HANDOVER.md` (top) + `handover/2026-12-07-145-sync-convergence.md`
  (Slice 2 PASS evidence + NetIO handoff) +
  `handover/2026-12-05-143-fd-leak-fixed.md` (45s symptom
  origin + fd fix DONE) + `handover/2026-12-05-142-doc-mutex-rebase-converged.md`
  (A→B intermittency note).
- `docs/work-packages/WP-6-mesh-resource-storm.md` (parent WP),
  `docs/work-packages/WP-6-slice-1-go-peer-memory.md` v2
  (F1/F10 context — concurrency bounds DONE, total-walk
  deadline origin, "do not blindly cut fetchTimeoutFloor"
  rule this slice must now satisfy with evidence),
  `docs/work-packages/WP-6-slice-2-sync-convergence.md`
  (sync-delta context + NetIO overhead finding),
  `docs/work-packages/STATUS.md` (gates, session numbering).
- ADRs: **0015** (multi-peer read — bounded semaphore
  intent, per-peer 3s→10s budget history), **0017**
  (transitive discovery — BFS + `sync_peers` merge),
  **0033** (mesh expand POST — known-set in body, parallel
  frontier, early exit), **0046** (multi-hop routing —
  verbatim merge, `MaxDepth` 16, next-hop proxy). Also
  **0034** (sidecar carrier — IPC framing, untouched) and
  **0012** (tombstone rule — ledger frozen).

## Code-inspection findings (planner verified by reading code)

Grep/read over `internal/meshread`, `internal/carrier`,
`cmd/peer`, `web/src`, `web/bff`, `iroh/src` at `51a254a`.
Exact functions below; coder must re-verify before editing
(if lines moved, the finding still stands — cite the new
location in the session log).

| # | File (function) | Finding | Verdict |
|---|---|---|---|
| W1 | `internal/meshread/meshread.go` `Aggregate()` (~695): total-walk deadline `3*fetchTimeout(timeout)` = **90s**; walk semaphore 4 (`meshWalkSem`); cache single-flight + TTL 30s, cap 16 | Total-walk deadline is Slice 1's. It bounds the *whole* walk, but BFS levels are sequential — 4 snake levels × 30s = 120s > 90s, so deep walks are deadline-starved by design. Excess walks degrade to self-only (not a timeout, but an incomplete map that looks like one). | **In scope: per-level vs total budget accounting.** |
| W2 | `internal/meshread/meshread.go` `aggregate()` (~805): direct probes bounded by `maxMeshFanout=16`; BFS frontier parallel per level via `fetchMesh(..., depth=1, ...)`; early exit when a level discovers nothing | Frontier is parallel (ADR 0033) — good. But each level waits for the *slowest* frontier expand (30s each). One slow expand stalls the whole level. `fetchMesh` returns nil on any error → caller keeps the row, BFS breaks on `!newInLevel`. A single timed-out expand amputates C/D silently (no error surfaced except a missing row). | **In scope: level-stall visibility + budget.** |
| W3 | `internal/meshread/meshread.go` `fetchMesh()` (~1567) + `fetchTimeout()`/`fetchTimeoutFloor` (~1588): **30s** per expand | **Structural mismatch:** the remote peer's depth=1 expand walk itself costs probe (10s) + one BFS level (30s) = **40s worst**, exceeding the caller's 30s budget. Session 135 raised the floor 15s→30s because remotes needed >15s; the same arithmetic now says 30s is still short under load. This is the prime suspect for "past A→B": B's expand (which carries C) times out at the caller. | **PRIMARY target: budget mismatch (evidence-gated tuning).** |
| W4 | `internal/meshread/meshread.go` `probe()` (~1305): one `pctx` (**10s**) shared across `GetPeer` → `GetManifest` → `GetStats`, sequential | `GetPeer` is a QUIC dial (sidecar 15s cap); `GetManifest` for carrier peers is **local** `DocEntries` (no dial); `GetStats` is another dial. A slow `GetPeer` (9s) starves `GetStats` (best-effort, harmless) but also eats the window `GetManifest` needs. Stats failure degrades gracefully; peer failure does not. The shared window conflates three costs with different failure semantics. | **In scope: probe budget split.** |
| W5 | `internal/carrier/carrier.go` `roundTripEx()` (~525): `DialBudget` **3s** clamps only *implicit* budgets; explicit `RoundTripBudget` (expand, proxy) honored up to ctx remaining; `call()` (~598) semaphore **32**, acquire respects ctx, `defaultCallTimeout` 2s fallback | Slice 1 bounds are live and correct. But every probe = 2 dials, every expand = 1 dial + remote's probes, all sharing 32 slots with sync (30s tick) + gossip (`GossipDirect` 2s per `effectivePeers` call, itself called per sync tick *and* per Aggregate peer-list resolution). Acquire queueing eats into the 10s/30s budgets — a walk under sync churn times out without any peer being dead. No acquire-wait metric exists to prove/disprove this. | **In scope as measured contention (instrument first).** |
| W6 | `cmd/peer/main.go`: `meshClient` **30s** (~239); `meshAgg := meshread.New(...)` (~246, `Timeout=10s`); `effectivePeers` → `GossipDirect` **2s** (~106–113); `meshAgg.SetCarrier(quic)` (~252, shared client) | Wiring is as Slice 1 left it. HTTP client (30s) is wider than probe ctx (10s) — probe ctx wins for direct probes; expand HTTP path aligns at 30s by accident. `effectivePeers` re-reads gossip per call (carrier call each time) — Aggregate resolves the peer list once, but sync ticks + other handlers call it concurrently. | **Verify-only.** Touch only if instrumentation implicates wiring. |
| W7 | `web/src/nav/MeshMap.tsx` `load()`: sequential `api.peerMesh(0)` (direct) → `api.peerMesh()` (full); phase indicator + delivered/pending tally; no fetch timeout | UI is honest about progress (direct/full phases, tally) and never blocks on a dead peer (per-peer rows). `request()` (`web/src/api/client.ts` ~75) has **no AbortSignal/timeout**; BFF `proxyApi` (`web/bff/index.mjs` ~182) `fetch` has **no timeout** — a hung walk hangs the spinner until the peer's 90s deadline answers. With a reliable walk this is moot. | **Verify-only.** No UI change expected (see Decision §3). |
| W8 | `iroh/src/main.rs` `DIAL_TIMEOUT` **15s** (~204); `iroh/src/gossip.rs` `ANNOUNCE_INTERVAL_SECS` **5s** | Sidecar dial cap (15s) exceeds Go probe window (10s) — Go ctx cancels first, sidecar work is wasted but bounded. Gossip announce (5s × 10 peers, flooded) is the ~24MB/5min chatter source. Neither is on the walk's critical path except via carrier-slot contention (W5). | **Fenced out** (Rust untouched; gossip tuning needs separate evidence + operator gate). |

Mechanism (hypothesis for coder to confirm with
instrumentation, not a proven root cause): the walk's
per-level budget (30s) is smaller than the remote depth=1
walk's worst case (40s), so under host load (DinD QUIC
dials, carrier-slot queueing behind sync/gossip) an expand
past A→B exceeds its budget, `fetchMesh` returns nil, the
BFS breaks, and C/D vanish from the response — the UI
shows a partial map after ~30–45s wall time. Slice 1
bounded *concurrency* (the pile-up), which is why the
walk is usually 2–15s; the *budget arithmetic* (W3) is
what still fails occasionally. Fds are flat through it
because the failure is deadline expiry, not resource
exhaustion — consistent with sessions 142–143.

## Decision (target shape)

**Instrument first, then fix the budget arithmetic with
evidence. No wire change, no retry loops, no gossip
tuning, no UI redesign.** Smallest change that makes the
depth-16 walk reliably reach 9 peers.

1. **Instrument (logs only, no wire change).**
   `Aggregate()`/`aggregate()` log per-walk duration,
   peers delivered, depth reached, and deadline cause
   (total-walk expiry vs per-level expiry vs walk-semaphore
   degrade). Per-probe `ProbeMs` and `error_kind` already
   exist in the payload — tester uses them, coder does not
   add wire fields. Run ≥10 walks on the live fleet;
   record which level/probe times out and the
   `error_kind` distribution. **No timeout number changes
   until this data exists** (Slice 1 rule: "bound
   concurrency first, measure, then tune only with
   before/after walk reachability attached" — concurrency
   is now bounded, so tuning is allowed, but only with
   the walk data attached).
2. **Fix the budget mismatch (ONE knob, evidence-chosen).**
   Candidates, in preference order — coder picks ONE,
   justifies with the instrumentation data, and proves
   with Acceptance §3:
   - **(a) Probe budget split** (`probe()`): give
     `GetPeer` its own budget; `GetStats` (best-effort)
     gets a separate short budget so it cannot starve
     `GetManifest`. Internal only; preserves the
     ADR 0046 "manifest last, stats best-effort" order.
   - **(b) `fetchTimeoutFloor` / total-walk multiplier
     retune:** only if instrumentation shows remote
     depth=1 walks routinely exceeding 30s. The new
     floor must cover the *measured* remote walk (probe +
     level), not a guess — and must not re-admit the
     session-134 blowup (180s floor saturated the host).
     Record the measured remote-expand duration that
     sized it. `DialBudget` (3s) stays unless the data
     implicates implicit-probe clamping specifically.
   - **(c) Carrier contention:** only if acquire-wait
     instrumentation shows sync/gossip queueing eating
     walk budgets. Fix must be internal (e.g. budget
     accounting) — **not** a sync-policy change and
     **not** a gossip change.
   **Forbidden:** blind timeout raises without walk
   data; retry loops (none exist — adding them multiplies
   carrier load and NetIO and needs explicit justification
   in the session log); raising `maxConcurrentWalks` /
   carrier semaphore (Slice 1 sizes stand).
3. **UI / BFF — verify-only, no change expected.**
   `MeshMap.tsx`, `meshGraph.ts`, `client.ts`,
   `web/bff/index.mjs`, `web/vite.config.ts` are named
   targets for *inspection*, not editing. The UI already
   shows phase + tally honestly; with a reliable walk
   (<30s p95) the missing client/BFF timeout is moot.
   Touch web code **only** if instrumentation shows the
   UI hanging beyond the peer's 90s deadline (it cannot
   by construction — the walk deadline bounds the
   response). If web code is touched, the full visual
   procedure (Acceptance §5) becomes a *change* proof
   (before/after diff + baseline regeneration), not just
   a *draws-correctly* proof.
4. **NetIO — explicitly out of scope.** Gossip announce
   (5s, `gossip.rs`) is the chatter source; the walk has
   no retries, so the walk fix cannot reduce NetIO.
   Coder does **not** tune gossip, HyParView, or announce
   intervals. Tester records fleet NetIO during the walk
   proof as a **no-regression check only** (must not
   exceed the Slice 2 ~24MB/5min band by a material
   margin); reduction is **not** an acceptance criterion.
   Gossip/NetIO tuning, if ever wanted, is a separate WP
   with its own evidence (per-peer QUIC byte attribution,
   not fleet `docker stats` aggregates).

**Wire / Zone-1 ADR: NONE needed** (see Scope fence for
the full assessment). All scoped fixes are internal
budget/logging changes. If implementation suggests a
wire or Zone-1 change, the coder must **stop and
escalate for an operator-approved ADR** (`AGENTS.md`
§7) — this spec does not approve it.

## Scope fence (must NOT touch)

- **Slices 1–2 are DONE — do not re-fix.** Carrier
  semaphore 32, mesh walks 4, fan-out 16, IPC cap 22MB,
  meshread cache cap 16 + TTL 30s, total-walk deadline
  90s, guardrails (dev 2GB/1536MiB, snake/test
  1536m/1152MiB), sync join-skip (`hasPublished`/`wrote`),
  BlobHash short-circuit — all stay as-is. Do not re-tune
  Slice 1 numbers or Slice 2 sync logic.
- **Fd leak is DONE (session 143).** Semaphore-before-accept,
  `conn.close()` + `max_idle_timeout(30s)`, fds flat at
  16/11. No sidecar fd work; a fd regression is a
  regression against `f82791d`, not a new investigation.
- **Ledger frozen (ADR 0012).** No `LedgerEntry`/`Ledger`
  shape change, no LWW/tombstone/origin-gating policy
  change. The tombstone SHA tie-break wart (named in
  Slice 2) stays fenced — Slice 5 owns it.
- **No wire / state-sync / snapshot format change**
  without an operator-approved ADR first (`AGENTS.md`
  §7). The `PeerMeshResponse` shape (ADR 0015/0017),
  expand POST body (ADR 0033), `Via` routing (ADR 0046),
  and IPC framing (ADR 0034) all stay byte-identical. No
  new payload fields (walk duration rides logs +
  existing `probe_ms`/`load_status`, not the wire).
- **No Zone-1 (pre-login) security changes** without
  operator sign-off (§7). None are in scope. BFF auth
  (`web/bff/auth.mjs`, `index.mjs` gate) untouched.
- **No push / tag / release / image push** (`AGENTS.md`
  §6). Commit locally only; push stays operator-gated.
- **Dev host only** (`AGENTS.md` §5). No PROD/VPS/LAN
  testing, no SSH onboarding against non-dev hosts.
- **Rust sidecar out of scope.** `iroh/` untouched —
  including `DIAL_TIMEOUT` (15s), gossip announce (5s),
  HyParView params. If instrumentation implicates the
  sidecar, stop and re-plan (Tier 2 rebuild + gossip
  tuning are separate operator-gated decisions).
- **No gossip / NetIO tuning** (Decision §4). The
  ~24MB/5min chatter is recorded as a residual, not a
  target.
- **No UI redesign.** If web code is touched at all, it
  is the minimal timeout/visibility fix Decision §3
  allows — and the visual proof becomes a change proof.

### ADR assessment: budget/logging fix needs NO ADR

The scoped changes are **internal-only** and need **no
ADR**. Reasoning:

- **No wire format change:** ADR 0015/0017 response
  shape, ADR 0033 expand POST body, ADR 0046 routing/`Via`
  semantics, ADR 0034 IPC framing all stay byte-identical.
  Timeout/budget values (`Timeout`, `fetchTimeoutFloor`,
  total-walk multiplier, `DialBudget`) are internal
  tuning knobs, not wire contracts (Slice 1 precedent).
- **No sync policy change:** LWW, tombstones, origin
  gating (ADR 0012), docs store (ADR 0035), join
  semantics (ADR 0047/0048) untouched. Slice 2's
  converged-0 contract must still hold after this slice
  (Acceptance §6).
- **Restores documented intent:** ADR 0015 specifies
  bounded per-peer timeouts with per-peer degradation;
  ADR 0033 specifies parallel frontier + early exit.
  Fixing budget arithmetic so those semantics actually
  hold under load is compliance, not a new decision.
- **No Zone-1 surface touched.** BFF auth gate, OIDC,
  CSRF, cookies untouched.

**Boundary:** if implementation suggests changing the
`PeerMeshResponse`/expand/IPC shapes, sync policy,
`Via`/routing semantics, gossip protocol behavior, or
any pre-login behavior, that **does** need an
operator-approved ADR first (§7) — stop and escalate.
This spec approves only the internal budget/logging
fixes above.

## Exact file targets for coder (confirmed by reading code)

| File | Change |
|---|---|
| `internal/meshread/meshread.go` | **PRIMARY.** `Aggregate()` (walk logging + total-walk budget accounting, W1); `aggregate()` (per-level logging, W2); `probe()` (budget split, W4 — candidate (a)); `fetchMesh()`/`fetchTimeout()` (floor retune, W3 — candidate (b), evidence-gated only). No shape change. |
| `internal/carrier/carrier.go` | **Candidate (c) only.** `roundTripEx()`/`call()` acquire-wait instrumentation (internal logging). `DialBudget`, semaphore 32, IPC cap stay unless data implicates them specifically. No framing change. |
| `cmd/peer/main.go` | **Verify-only.** `meshClient` (30s), `meshAgg` wiring, `effectivePeers` (2s gossip read). Touch only if instrumentation implicates wiring — then say so in the log. |
| `internal/api/types.go` | **Verified — no change.** `PeerMeshResponse`/`PeerMeshPeer`/`PeerLoadStatus` shapes frozen (ADR assessment). Walk duration rides logs, not the wire. |
| `web/src/nav/MeshMap.tsx` | **Verify-only.** `load()` sequential depth0→full, phase/tally. Touch only per Decision §3. |
| `web/src/nav/meshGraph.ts` | **Verify-only.** `buildMeshGraph` pure derivation. No change expected. |
| `web/src/api/client.ts` | **Verify-only.** `peerMesh()` (~102), `request()` no-timeout (~75). Touch only per Decision §3. |
| `web/bff/index.mjs` | **Verify-only.** `proxyApi()` (~182, no fetch timeout). Touch only per Decision §3. Auth gate untouched. |
| `web/vite.config.ts` | **Verify-only.** Dev `/api` proxy. No change expected. |
| `iroh/src/main.rs`, `iroh/src/gossip.rs` | **Fenced out.** `DIAL_TIMEOUT` 15s, announce 5s untouched (Scope fence). |

Tests may be added alongside the touched files
(`internal/meshread/*_test.go`, `internal/carrier/*_test.go`).
Existing suites that must stay green:
`TestAggregatePerPeerTimeout`, `TestAggregateWalkLimitDegrades`,
`TestAggregateFanoutBounded`, `TestTransitive*`,
`TestExpandHandler*`, `TestCall_*` (bounds). **No other
product files.**

## Acceptance proof

Every close needs tester PASS (+ operator visual sign-off,
§5 — **the slice does not close without it**). All
measurements on the **dev host only**.

1. **Layer 1 6/0:** `scripts/test.sh --fast` before close
   (`AGENTS.md` §9). Pre-commit hook runs it; do not
   bypass. Coder records the run; tester re-runs.
2. **Unit proofs (coder, before any live run):**
   - Probe budget split (if candidate (a)): a fake
     fetcher with slow `GetPeer` + fast `GetManifest` →
     row still reachable with entries (manifest not
     starved by peer latency); slow `GetStats` → row
     reachable, stats absent (best-effort preserved).
   - Budget retune (if candidate (b)): fake remote
     expand that takes longer than the old floor →
     caller now merges its rows (no amputation); fake
     remote that hangs past the new floor → caller
     degrades per-peer (nil, row kept), never hangs
     past the total-walk deadline.
   - Walk logging: one Aggregate emits duration +
     delivered count + depth reached (assert log shape
     in test or record a live sample in the session log).
3. **Walk reliability (the slice proof, tester):**
   - **10 consecutive depth-16 walks** against the live
     fleet (`GET /peer/mesh?depth=16` on the dev peer —
     exact endpoint/port recorded in the session log;
     UI-driven walks via Mesh Map Refresh count if the
     tester prefers, recorded either way).
   - **Pass bar:** **all 10 walks reach 9 peers** (self +
     8: snake a–d + test p1–p5 — record the live peer
     list; if the fleet differs, record actual count and
     require *every* known peer reachable, zero
     `reachable:false` rows, zero `error_kind:"timeout"`
     rows). **p95 walk duration recorded; bar: p95 < 30s
     and no single walk ≥ 45s** (the symptom threshold;
     Slice 1/2 baselines were 15.6s / 2.28s). Attach the
     10 durations (not just p95) + per-walk peer counts.
   - **Pre-fix stall rate (tester, before the coder's
     change is deployed — passive measurement only):**
     run the same 10 walks on the current binary first
     and record how many stall/time out. If the stall
     does not reproduce in 10 walks, run 20 and record
     the rate — a fix without a reproduced failure is
     unproven. (Fleet is UP and calm; if the stall is
     load-dependent, the tester notes host load per walk
     so the coder's instrumentation can be correlated.)
   - **Instrumentation correlation:** coder's per-walk
     logs (Decision §1) attached for the same walks —
     which level/probe timed out, deadline cause. The
     chosen knob must match the observed failure point.
4. **Fleet / rebuild procedure (operator-gated, in this
   order):**
   1. Operator confirms any rebuild/restart (see
      Operator gates — Go-only Tier 1 refresh is the
      expected path; Tier 2 only if Rust is touched,
      which this spec fences out).
   2. Tier 1: `scripts/dev refresh-go` (Go changed) /
      `scripts/dev refresh-ui` (web changed, if at all).
      Check `scripts/dev check` hashes on the dev peer
      (a stale binary has faked "bugs" before,
      `AGENTS.md` §5). Snake/test peers: rebuild/redeploy
      per their scripts **only if** their binaries change
      (the walk runs on the dev peer + each snake peer's
      expand handler — all 10 peers run the same image,
      so a Go change means all 10 get the new binary
      before the proof).
   3. Verify freshness on **all 10 peers** before the
      10-walk proof. Orchestrator may stop a runaway peer
      at any time (kill authority).
5. **Visual sign-off — OPERATOR VISUAL SIGN-OFF REQUIRED
   (THE gate; `AGENTS.md` §2 + §10, planner §"Visual
   sign-off required for UI slices").** The slice does
   **not** close without it. No coder-only sign-off.
   Procedure (tester executes, operator judges):
   1. **Before shot (pre-fix binary):** CDP screenshot
      of Mesh Map at **1920px** wide against the live
      UI at **:8435**:
      - Chrome headless with `--window-size=1920,1080`
        (Layer 3 precedent in `scripts/test.sh` uses
        `--window-size=1280,900` + `scripts/cdp-shot.mjs`;
        same harness, wider window — tester records the
        exact flags).
      - URL: `http://127.0.0.1:8435/#/mesh-map`
        (deep link via `web/src/nav/persistence.ts`
        hash `#/leaf-id` — no sidebar click needed).
      - `node scripts/cdp-shot.mjs <dbg-port>
        http://127.0.0.1:8435/#/mesh-map <out.png>
        "delivered"` — wait text **`delivered`**
        (the `mesh-load-status` tally, `MeshMap.tsx`:
        "9/9 delivered · complete" when the full walk
        lands; the default `Live` wait text is for the
        Stacks page, not Mesh Map).
      - **Clear presentation localStorage first**
        (`ferriage:mesh:layout:v1`,
        `ferriage:mesh:viewport:v1`,
        `ferriage:mesh:refresh:v1`, `ferriage:nav:leaf`)
        in a fresh Chrome profile — Mesh Map layout is
        force-directed + saved positions, so a dirty
        profile makes before/after incomparable. Record
        that the profile was fresh.
      - Output:
        `tests/baselines/ui-2026-12-07-wp6-slice3-mesh-map-before-1920.png`
        (tester captures to a temp path first; the
        baseline copy lands only after operator sign-off
        per §10 step 2 — "regenerate after sign-off").
   2. **After shot (post-fix binary):** identical
      procedure, fresh profile, same window, same URL,
      same wait text → temp `after.png`.
   3. **PNG diff:** `node scripts/png-diff.mjs
      <before.png> <after.png> 2` (2% threshold, Layer 3
      precedent in `scripts/test.sh` `check_shot`).
      Record the differing-pixel %. **Expected result
      for a Go-only fix: ~0%** (UI code unchanged —
      pixels should match except node positions if the
      walk now delivers peers the before shot missed).
      A large diff with no web change means the walk
      data changed (more peers reachable) — the operator
      judges whether the *new* drawing is correct, not
      whether it matches.
   4. **Operator judgment (in chat, per §10 step 2 —
      paste both PNGs, describe the diff):** the
      operator confirms the after shot shows the full
      snake (dev + A + B + C + D chain drawn, 9 nodes,
      no greyed offline stubs for live peers, edges
      directed/mutual per `meshGraph.ts` semantics) and
      approves. **"Looks good to me" from the coder is
      not sign-off** (§10 step 6).
   5. **Baseline commit:** after sign-off, the after
      PNG becomes the baseline:
      `tests/baselines/ui-2026-12-07-wp6-slice3-mesh-map-after-1920.png`
      (and the before PNG is kept alongside for the
      record — both committed in the slice commit).
      Existing baselines (`ui-2026-11-23-mesh-map.png`
      etc.) are **not** overwritten; Layer 3's
      app-shell checks are unaffected.
   6. **If web code was touched** (Decision §3 escape
      hatch): the diff is a *change* proof — the
      operator approves the *difference*, and the after
      PNG replaces the baseline per §10 ("If a baseline
      disagrees with your screenshot, the screenshot
      wins — regenerate after sign-off").
6. **No regressions:**
   - Sync still converged: `sync_status`
     FilesPulled/BytesPulled delta **== 0** on a
     converged 5-min idle window (Slice 2 Window A
     contract — cite the numbers, do not re-derive the
     full Window A/B/C suite unless sync numbers move).
   - `/peer/mesh` still answers 200 with dead-peer
     tolerance (existing `meshread` tests + Layer 1).
   - Fds still flat (session 143 check — if fds regress,
     stop, that is a separate regression).
   - RSS spot-check across the walk proof (no growth
     beyond Slice 1's plateau band; final < 1GB bar
     still holds).
   - Fleet NetIO during the walk proof recorded
     (no-regression band only — Decision §4; reduction
     is not required).

## Contract with next WP (what Slice 4 may assume)

After Slice 3, Slice 4 (S2 proxy to D) may assume:

- **Depth-16 mesh walk reliably reaches all 9 peers**
  (10/10 proof, p95 < 30s) — the routing table
  (`Routes`, ADR 0046) is populated from complete
  walks, so next-hop proxy targets resolve.
- **Mesh Map draws the full snake correctly**
  (operator-signed baseline at 1920px) — Slice 4's
  proxy proof can be shown in the UI, not just logs.
- **Converged sync traffic ≈ 0** (Slice 2 contract
  still holds — re-verified in Acceptance §6).
- **Wire format unchanged**; no ADR debt from this slice
  (internal budget/logging only, per ADR assessment).
- **Gossip NetIO is still ~24MB/5min** — Slice 4 must
  NOT assume gossip is cheap, and must not attribute
  NetIO to the proxy path without per-peer attribution.
- **Blobs store does not GC** (163MB residual, Slice 2)
  — Slice 4 must not assume a small store.
- Slice 4's input snapshot is **this slice's 10-walk
  series + per-walk logs + before/after PNGs + operator
  sign-off record** — do not re-measure from scratch;
  cite the slice evidence instead.

## Operator gates

| Gate | Needed before | Status |
|---|---|---|
| **Fleet rebuild/redeploy (all 10 peers)** — new Go binary on dev + snake + test for the walk proof | Slice 3 live proof | **Required — operator confirms the window.** Tier 1 refresh-go is the expected path; Tier 2 (Rust) is fenced out and would need its own confirmation. |
| **OPERATOR VISUAL SIGN-OFF** — CDP before/after PNGs at 1920px + PNG diff + operator approval in chat (Acceptance §5) | **Slice 3 closes** | **Required — THE gate. Slice does not close without it. No coder-only sign-off.** |
| Operator ADR for any wire/format change (`AGENTS.md` §7) | Implementation starts | **Not needed for the scoped internal budget/logging fix** (see ADR assessment). If needed, stop + escalate. |
| Operator ADR for any Zone-1 change (§7) | Implementation starts | Not anticipated; none in scope |
| Operator confirmation for any gossip/NetIO tuning (Rust `gossip.rs`) | n/a | **Not in this slice** — separate WP + gate if ever wanted |
| Explicit confirmation for push / tag / release (§6) | The release side | Not in this slice |

## Rollback note

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**.
- Tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**.
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code)
  or restore the tarball. Slice 3 changes are additive and
  uncommitted until scribe records them, so
  `git checkout -- .` / `git clean` on touched files reverts.
  Baseline PNGs under `tests/baselines/` are new files —
  `git clean` removes them; the pre-slice baselines
  (`ui-2026-11-23-mesh-map.png` etc.) are untouched, so
  Layer 3 still passes after a revert.
