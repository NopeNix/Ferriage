# WP-7 — snake-d routed timeout hunt — session-proof spec (session 332 planner)

> Planner 332, read-only. Only write: this spec. Evidence:
> `/tmp/wp7-evidence/snaked-planner/` (`series.log`, `series.py`,
> `fleet.txt`, `devcheck.txt`, `devcheck-end.txt`, `mesh0.json`,
> `mesh-end.json`, `stacks0.json`, `end-snapshot.txt`, `logs-err.txt`,
> `logs-post.txt`, `status-grep` via STATUS rows cited below).
> No containers restarted, no config written, nothing pushed/tagged.
> HEAD at hunt start and end: `1faae81` (session 331), ahead 13.

## 0. Operator Packet (plain)

- **Outcome you'll see:** When you open the screens that list every
  host's stacks, the far end of the long snake chain (the last host,
  snake-d, three hand-offs away from the main screen) will stop
  occasionally showing as "can't reach" even though the host itself
  is fine and answers when asked directly. Once in a while, under
  load, the wait given to that longest trip runs out before the
  answer gets back — so the screen honestly reports a timeout for a
  host that was actually there. After this slice, the longest trips
  get a wait sized for how many hand-offs they really make, the same
  way the behind-the-scenes host-discovery trip already does.
- **Demo proof:** No new screen and no visible change on a quiet day
  — said honestly, because today nothing is failing. Proof is the
  tester's timed re-run of the exact same probe series I ran here
  (36 polls from the main screen plus the side arms, timestamps and
  latencies pasted verbatim), showing snake-d reachable every time,
  plus the automated checks staying green. If a failure does occur
  during the re-run, its exact wording and timing are pasted too —
  no claim without the numbers.
- **If it breaks:** The worst case is a slower screens-filling wait
  when a far host is truly dead: instead of giving up after about
  10 seconds, the far-host check may wait up to about 45 seconds
  before showing it as unreachable. Nothing else changes — no data
  moves differently, no host is contacted that wasn't already, and
  a dead host still shows as dead, just later. Direct (nearby)
  hosts keep their current fast timeout untouched.
- **Tradeoff:** A small, careful change now (one helper, one file,
  plus its tests) versus leaving a known-too-small wait in place
  and re-investigating the same "snake-d unreachable" report the
  next time the home box is busy. The wait only grows for the
  rarer multi-hop trips; the everyday nearby-host checks are
  unchanged. Quality over speed, per the usual defaults.
- **My call:** Fix the wait arithmetic for routed (multi-hop) trips
  only, reusing the exact budget the host-discovery trip already
  proved for the same job. Do not raise the global timeout, do not
  add retries, do not touch the connection layer. Details and
  rejected alternatives in §3.
- **Reversible?** Yes, cheaply — the change is one small helper and
  its call sites in one file; undoing it is a single revert, cost
  near zero. No format, no stored state, nothing irreversible.

Gates: no operator gate is triggered. This is not irreversible, not
painful, and needs no demo judgement beyond the proof numbers above.
Fleet restart in the test environment is standing-approved and is
only needed by the tester to load rebuilt binaries (Tier-1 loop).
No wire/format change and no pre-login security change is specced;
if evidence later demanded one, that would stop for an ADR packet
first (§3.4) — it does not, on today's evidence.

## 1. Why (measured series — no guess-fix)

### 1.1 Where the symptom is recorded

- **Session 281 (STATUS row 281, C4 tester):** the one recorded hit.
  Verbatim sense: *"live entries==direct 9/10 incl self (snake-d
  reachable:false carrier i/o timeout honest row, no substitution —
  spec 5.1 correct behavior, direct serves 5 names quoted)"*. So the
  row was **honest** (no fabricated stacks), direct service from
  snake-d worked, and the routed arm timed out. That is the whole
  of the historical evidence: one honest row, wording "carrier i/o
  timeout".
- **Every tester since has missed it:** STATUS rows 299/307/311/315/
  319/321 each record snake-d routed timeout as **NOT hit** and
  carried OPEN (rows 300, 304, 308, 312, 316, 322 say so explicitly).
  Rows 327/331 carry it as the next hunt (this session, 332).
- **Timeline mattering:** at session 281 the snake fleet still ran
  the frozen rollback binaries (`680a0092…`; row 290: *"still 680a
  frozen"*). The fleet upgrade to current binaries landed at
  sessions 297–300 (row 300, `cca911a`). Every not-hit tester
  (299 onward) ran **after** that upgrade. The single recorded hit
  is therefore pre-upgrade evidence; it cannot be assumed to
  reproduce on the current tree — which is why this hunt measures
  first instead of fixing blind.

### 1.2 This session's reproduction series (verbatim shape)

One background loop, UTC timestamps on every line, ~14s cycle,
**2026-12-20T17:39:03Z → 17:47:27Z (8m24s)**, full log in
`series.log`. Arms:

| Source arm | Target / path | N | Failures | Latency (ms) |
|---|---|---|---|---|
| deploy peer (`:18080`) | `GET /peer/mesh/stacks`, snake-d row (`62da33ad…`) | 36 | **0** | http: min 343 / p50 397 / p95 703 / max 959; snake-d `probe_ms`: min 116 / p50 138 / p95 243 / max 332 |
| deploy peer | single-stack proxy `GET /peer/mesh/stacks/donly/compose?peer=<snake-d>` (routed, 3 carrier hops) | 12 | **0** (all HTTP 200) | min 27 / p50 28 / p95 51 / max 51 |
| snake-b (in-container `wget` to its own `:8080/peer/mesh/stacks`) | snake-d row in snake-b's aggregate | 12 | **0** (d reachable, 5 stacks, every poll; parsed at series end) | 254–334 (whole-response) |
| snake-d direct control (in-container `wget http://127.0.0.1:8080/stacks`) | own stacks | 6 | **0** | min 84 / p50 91 / p95 131 / max 131 |
| test-p1 (in-container) | own `/peer/mesh/stacks` | 6 attempted | **limitation, not a failure** — see §1.3 | 106–182 (self-only response) |

Every deploy-stacks poll returned HTTP 200 with the snake-d row
`reachable:true`, empty `error_kind`, 5 stacks. Sample verbatim
lines from `series.log`:

```
2026-12-20T17:39:03Z deploy-stacks target=62da33ad http=200 ms=458 reach=True kind= probe_ms=116 n=5 err=
2026-12-20T17:39:31Z deploy-proxy-donly http=200 ms=27 body=b'{"name":"donly","file":"compose.yaml","content":"services:\\n  webd:\\n    image: nginx:alpine\\n    command: [\\"nginx\\", \\"-g\\", \\"daemon off;\\"]\\n","co'
2026-12-20T17:46:59Z deploy-stacks target=62da33ad http=200 ms=703 reach=True kind= probe_ms=243 n=5 err=
2026-12-20T17:47:13Z testp1-stacks container=ferriage-test-p1 path=/peer/mesh/stacks rc=0 ms=106 ok=True outlen=1138 err=
```

No line in the 110-line log contains `reach=False`, `EXC`, or
`ok=False`. Worst observed routed probe: 332ms against a 10,000ms
budget (3.3% of budget) — see §2.3 for why the budget is still
wrong on paper.

### 1.3 Honest limitations of the series

- **test-p1 perspective did not yield a snake-d row.** In-container
  polls returned a self-only aggregate (`peers:[]`, 1138 bytes;
  re-checked 17:47:52Z–17:48:00Z, `testp1-mesh.json`). test-p1's
  dial set is the test fleet + deploy (`13258f4b` sync_peers are
  p2/p3/p4/p5/deploy ids); snake-a is not in it, so it has no
  routed path to snake-d to probe. Recorded as **N=6 polls, snake-d
  row absent by topology**, not as timeout evidence either way.
  The valid second perspective is snake-b (N=12, §1.2), whose dial
  set includes snake-a/c and which learns snake-d routed.
- Series ran on an idle-to-moderately-loaded home box (host load1
  sampled 6.9–12 in peer stats during the window) with the current
  fleet left untouched — the shape the 299–321 testers also used.
  A reproduction under deliberate load/CPU pressure was **not**
  attempted (read-only planner; no load injection).
- The `?peer=` single-stack arm used a read-only GET compose fetch
  (`donly` on snake-d). No mutating proxy calls were made.

### 1.4 History in logs (bounded reads, 2026-12-20T17:39:30Z and 17:48:02Z)

`docker logs --since 48h --tail 8000` (and `--since 2h` post-series)
for deploy-peer-1, snake-a/b/c/d, grepped for `TimeoutError`,
`i/o timeout`, `err_kind=timeout`, `dial-op-failed`,
`carrier: acquire`, and walk-deadline causes
(`logs-err.txt`, `logs-post.txt`):

- Timeout-class error lines: **0 in every container**, both windows.
- `dial-op-failed` (Rust sidecar dial failures): **0 everywhere**.
- `carrier: acquire` semaphore waits ≥100ms: **0** (no slot queueing).
- `cause=total-walk-deadline|caller-deadline|walk-deadline`: **0**.

Caveat stated plainly: container logs only reach back to each
container's start (snake-d `StartedAt=2026-12-20T15:12:25Z`, §2.1),
so this proves *no timeout errors since the current fleet started*
(~2.5h at hunt time), not the whole 48h. The session-281 hit
predates this fleet entirely.

### 1.5 Classification (evidence per class)

| Class | Verdict | Evidence |
|---|---|---|
| (a) Budget-vs-chain-depth arithmetic | **CONFIRMED latent defect** (not reproduced as a failure today) | §2.3: stacks/proxy-GET routed arms grant a flat 10s *origin* budget to a 3-hop nested relay, while one Rust dial alone may legitimately take up to its 15s cap (+15s stream-accept cap). 10s < one slow hop's worst case ⇒ failure is arithmetically guaranteed whenever a single hop stalls past ~10s, however healthy the hops are. The mesh-expand arm already fixed exactly this shape (`fetchTimeout` 45s, ADR 0046/0049); the stacks arm never got the same treatment. |
| (b) Addressing/gossip staleness | **No evidence** | Series-end mesh row for snake-d: `via=0a5525bd…` (snake-a), `last_seen`/`generated_at` fresh to the poll second, `probe_ms=81` (end snapshot 17:47:46Z). Deploy `sync_status`: all 6 direct peers `consecutive_failures=0`, kinds empty, rounds 312/312 ok. Snake-d's own row: cf=0 vs snake-c, rounds 311/311. No stale-address signature in any captured row. |
| (c) snake-d load/RSS/fd distress | **No evidence** | docker stats: snake-d 124.3MiB → 130.6MiB / 1.5GiB, CPU 0.25–0.26%, PIDs 79, fds ~76 across processes (end snapshot) — flat series-start→end, no correlation with failures (there were none). Host load was elevated (load1 ≈7–12 in stats samples) yet routed p95 stayed 243ms. |
| (d) Transient network | **No evidence on current fleet** | 0 `dial-op-failed`, 0 timeout lines in bounded log reads (§1.4); direct control 6/6 at ≤131ms interleaved with routed arms. Cannot speak to the pre-upgrade 281 moment — no logs from that fleet survive in these containers. |
| (e) Not reproduced | **YES on current tree** | 0 failures in 36 deploy-stacks + 12 routed proxy + 12 snake-b-perspective polls (66 routed polls to snake-d), 6/6 direct controls fine, 17:39:03Z–17:47:27Z. Combined with 299/307/311/315/319/321 not-hit records, the post-upgrade tree has now been polled by testers across 6 sessions plus this dedicated series with zero hits. |

The 281 hit is best explained as pre-upgrade frozen-binary behaviour
(§1.1 timeline) — stated as inference from the record, not proven:
the frozen binary's exact budget constants were not measured here.
What *is* proven on the current tree is the arithmetic in §2.3.
That distinction drives §3: fix the proven arithmetic, re-prove by
series, claim nothing about 281 beyond "not reproduced since the
upgrade; arithmetic defect that would produce exactly that symptom
under load is removed".

## 2. Read first — Input snapshot

### 2.1 Fleet ground truth (2026-12-20T17:37:55Z, re-run 17:48:02Z identical)

```
== dev freshness ==
  bindir:      peer=c0be4253922f05fe9b26bb2559a29532 iroh=d47a05341e8ee0d3f9ad00b53e186ee9
  peers: 10 checked, 10 fresh, 0 stale, 0 unknown
  dev healthz: OK
  mesh self: c3e30701 None
  mesh: 9/9 reachable          EXIT:0
```

Head `1faae81`, branch `orchestrator-work` ahead 13 (matches the
331 handover). Container starts (inspect): snake-a
`cc80f018…` 15:11:56Z, snake-b `d7d55011…` 15:12:06Z, snake-c
`c4c065c2…` 15:12:15Z, snake-d `27d31e72…92e113ededebaf0220142c1190e9912290b05432bba04805aed4`
15:12:25Z. Chain topology from live `/peer` reads: deploy syncs
directly to snake-a (`0a5525bd…`); snake-a syncs to snake-b
(`dfeba97c…`) + deploy; snake-b → snake-c (`2f0f9b5d…`) + a;
snake-c → snake-d (`62da33ad…`) + b; snake-d → snake-c only.
Deploy learns b/c/d routed **via snake-a** (mesh rows §1.5b), so a
deploy→snake-d stacks read is deploy→a→b→c→d: 3 carrier hops out,
3 back, nested (each hop's handler waits for the next).

docker stats (series start → end): snake-a 359.8→380.8MiB/1.5GiB,
snake-b 177.1→184.5, snake-c 162.1→170.2, snake-d 124.3→130.6;
deploy-peer-1 221.3→235.9MiB/2GiB. No RSS growth signature, no
restarts during the hunt (StartedAts unchanged at end snapshot).

### 2.2 Budget table on the routed path (every constant, file:line)

| # | Budget | Value | Where |
|---|---|---|---|
| B1 | Per-peer probe timeout (the stacks arm's flat budget) | **10s** | `internal/meshread/meshread.go:47` `const Timeout = 10 * time.Second` (raised 3s→10s session 134) |
| B2 | Stacks aggregate per-peer context | **= B1 (10s), shared across the row's sequential GetStacks→GetPeer→GetStats** | `meshread.go:2525` `pctx, cancel := context.WithTimeout(ctx, timeout)` in `StacksHandler.serve` (`:2435`); routed rows ride `nextHopFetcher` (`:1800`, `:1821`) → `fetchRouted` (`:1806`) → `peerCall(..., f.timeout)` |
| B3 | RouteViaGate re-route leg (each intermediate hop) | **fresh B1 (10s) per hop** | `meshread.go:1967-1969` ctx `WithTimeout(r.Context(), timeout)` + `peerCall(..., timeout)` |
| B4 | Single-stack proxy GET origin budget | **= B1 (10s)** (mutations: 180s) | `meshread.go:3205` `StackProxyHandler.serve`; `:3234` non-GET floor 180s; `:3238` ctx |
| B5 | Carrier IPC dial budget clamp (implicit calls only) | 3s | `internal/carrier/carrier.go:251` `DialBudget`; explicit budgets honored, crushed only to ctx remaining (`:542` `RoundTripBudget`, `:570-581`) |
| B6 | Carrier default call timeout (no-deadline ctx fallback) | 2s | `internal/carrier/carrier.go:608` `defaultCallTimeout` |
| B7 | Rust sidecar connect cap per hop | **15s** | `iroh/src/main.rs:204` `DIAL_TIMEOUT = Duration::from_secs(15)`; error text `connect: TimeoutError { timeout: 15s }` (`:1081`) |
| B8 | Rust sidecar response-stream-accept cap per hop | **15s** | `iroh/src/main.rs:220` `STREAM_TIMEOUT`; text at `:1131` |
| B9 | Mesh-expand per-hop budget (the already-fixed arm) | **45s** = Timeout + 30s level + 5s acquire slack | `meshread.go:2704` `fetchLevelHeadroom`, `:2708` `fetchAcquireSlack`, `:2711` `fetchTimeoutFloor`, `:2718` `fetchTimeout` |
| B10 | Whole mesh-walk budget | 90s pinned | `meshread.go:1033` `totalWalkBudget` |
| B11 | Routed-stream idle watchdog / head cap | 150s idle; 10min head | `meshread.go:1542` `streamIdleTimeout`; `internal/carrier/stream.go:43` `streamHeadTimeout` |
| B12 | Sync manifest dial budget | 30s | `internal/sync/carrier_fetch.go:52` `RoundTripBudget(..., 30*time.Second)` |
| B13 | Hop limit | 16 | `meshread.go:92` `MaxRouteHops` — not a factor at depth 3 |

Error classification on failure: `meshread.go:2574` `errorKind` —
typed `carrier.DialError` with timeout text → `"timeout"` (B7/B8
texts match `isTimeoutText`), ctx deadline → `"timeout"`. The
session-281 wording "carrier i/o timeout" is consistent with a Go
ctx/IPC deadline firing while the Rust dial (15s cap) was still
legitimately in flight under B1 — i.e. class (a), not a Rust error.

### 2.3 Worst-case arithmetic (deploy → a → b → c → d, stacks arm)

- Origin (deploy) budget for the snake-d stacks row: **10s total**
  (B2), covering 3 nested routed GETs on the row path
  (GetStacks, then GetPeer/GetStats identity, all under one pctx).
- Each of the 3 hops is one Rust dial op: connect cap **15s** (B7)
  + stream-accept cap **15s** (B8) ⇒ a single hop behaving exactly
  as designed may take up to ~30s before the sidecar itself errors.
- **10s (origin) < 15s (one connect cap).** Therefore one slow-but-
  legitimate dial anywhere in the chain guarantees the origin
  deadline fires first and the row flips to
  `reachable:false, error_kind:timeout` — the exact 281 symptom —
  even with zero faults. Healthy today (per-hop ~10–40ms in logs,
  row p95 243ms) only because nothing stalls; under the host-load
  conditions session 134 documented (DinD round trips needing ~10s
  for *one* hop), the stacks routed arm has no headroom at all,
  while the expand arm (B9, 45s/hop-level, 90s walk) was explicitly
  sized for probe+level sums in WP-6/ADR 0049.
- The proxy GET arm (B4) has the identical shape at origin (10s),
  with B3 re-arming 10s fresh per intermediate hop — nesting means
  the origin budget still binds the total.

### 2.4 Files to read before coding (verified this session)

`internal/meshread/meshread.go` (B1–B4, B9–B10, B13; `peerCall`
`:2169`, `carrierCall` `:2278`, `RouteViaGate` `:1874`,
`StacksHandler.serve` `:2435`, `StackProxyHandler.serve` `:3205`),
`internal/carrier/carrier.go` (`RoundTripBudget` `:542`,
`DialBudget` `:251`), `iroh/src/main.rs` (`:204`, `:220`),
`internal/sync/carrier_fetch.go:52`. ADRs: 0015 (probe budget),
0033 (payload-in-body), 0046 (next-hop routing), 0049 (WP-6 budget
accounting — the precedent §3 follows).

## 3. Decision

### 3.1 The fix (smallest sustainable, for the measured class)

**Give routed arms the expand arm's budget.** One helper in
`internal/meshread/meshread.go`, alongside `fetchTimeoutFloor`:

```go
// routedCallBudget is the budget for a call whose target
// resolves via a next hop (ADR 0046): the origin wait must
// cover the nested relay legs, the same arithmetic that
// sized fetchTimeoutFloor for expand (probe + level +
// acquire slack). Direct targets keep Timeout (B1)
// byte-identically — ADR 0015 dead-peer cost is unchanged
// for every nearby host.
func routedCallBudget(timeout time.Duration) time.Duration {
    return fetchTimeoutFloor(timeout) // Timeout + 30s + 5s at default
}
```

Call sites (the only changes, all in `meshread.go`):

1. **`StacksHandler.serve` per-peer pctx (`:2525`)** — when the
   row's target resolves routed (`ResolveTarget` via ≠ "", the
   existing `nextHopFetcher.routed` test at `:1792`), the pctx
   budget is `routedCallBudget(timeout)` instead of `timeout`.
   Direct rows unchanged. This covers the row's sequential
   GetStacks/GetPeer/GetStats under one deadline.
2. **`nextHopFetcher.fetchRouted` (`:1806`)** — pass
   `routedCallBudget(f.timeout)` to `peerCall` when `f.routed(base)`
   (it already branches on exactly that). Keeps the carrier
   budget param consistent with the ctx deadline from (1).
3. **`RouteViaGate` re-route leg (`:1967-1969`)** — when the gate
   re-routes to a routed target, its fresh ctx + `peerCall`
   timeout use `routedCallBudget(timeout)` instead of flat
   `timeout`, so an intermediate leg is not capped below what
   the origin granted. (The gate-refresh walk budget at
   `:1912` stays `totalWalkBudget` — untouched.)
4. **`StackProxyHandler.serve` GET arm (`:3238` ctx + peerCall
   timeout)** — when `peer` resolves routed, budget is
   `routedCallBudget(timeout)`; direct GETs keep B1; non-GET
   mutation floor (180s, `:3234`) unchanged and still dominates.

Plus one log line (no wire change): in `StacksHandler.serve`'s
existing failure branch (`:2530`-ish, where `row.Error`/
`row.ErrorKind` are set), emit the existing `walkLog` helper with
peer, budget, elapsed, err_kind — the same log-only telemetry
ADR 0049 established for walks. This is the instrumentation that
makes any future recurrence diagnosable from logs alone (today a
stacks-arm timeout leaves no log line; only the mesh-walk arm
logs). No new fields, no new metrics.

Why this is the measured-class fix and not a guess: §2.3 proves
the failure mode arithmetically (10s < 15s single-hop cap) even
though §1.2 could not reproduce it live on an unloaded fleet.
The fix makes the routed origin budget ≥ one full expand-style
leg (`fetchTimeoutFloor` was derived in WP-6 exactly as
probe + one level + acquire slack, ADR 0049) while leaving every
direct-path budget byte-identical.

### 3.2 Alternatives considered and rejected

- **Close as unreproducible, no code change.** Rejected: it would
  close the OPEN on the strength of quiet-day polls while §2.3's
  arithmetic defect remains provable in the constants — the next
  loaded-host stall reopens it with the same honest timeout row.
  PRODUCT.md defaults (quality > speed, sustainable) favour the
  one-helper fix now that its shape is measured. The series *is*
  reused as the acceptance re-proof (§5), so nothing is wasted.
- **Raise global `Timeout` 10s → 45s.** Rejected: punishes every
  direct dead-peer probe (ADR 0015: a dead peer costs at most
  this much, never the whole response), inflates mesh-walk
  behaviour everywhere, and still isn't depth-derived — it just
  moves the cliff. Session 134 sized 10s for direct hops
  deliberately; §3.1 leaves that untouched.
- **Bounded retry (one retry on timeout in the stacks probe).**
  Rejected: no measured failure exists to justify it; a retry
  doubles worst-case latency for genuinely dead routed peers,
  adds load exactly when the fleet is already struggling (the
  WP-6 pile-up history, 32-slot semaphore at
  `internal/carrier/carrier.go:165`), and masks the budget bug
  instead of fixing it. If a future reproduced failure survives
  §3.1, retry is a separate, evidence-led decision.
- **Raise/lower the Rust caps (B7/B8).** Rejected: the caps are
  per-hop fault bounds working as designed; the defect is the
  Go origin budget being smaller than one hop's legitimate
  worst case. Touching `iroh/src/main.rs` would also force a
  sidecar rebuild/release train for a Go-side accounting fix.
- **Depth-proportional budget (per-hop-count × X).** Rejected as
  over-engineering for a chain of diameter ≤3 in every observed
  fleet: the origin knows only the next hop (`ResolveTarget`
  returns one hop, `:1644`), not the remaining chain length, so
  an honest per-depth budget would need new routing-table state.
  The flat routed budget mirrors the expand precedent (one
  level's worth of headroom per fetch) and `MaxRouteHops=16`
  remains the recursion bound. Revisit only if a reproduced
  failure at depth >3 ever appears.

### 3.3 Tradeoff accepted (recorded, not hidden)

A genuinely dead *routed* peer now costs up to ~45s of stacks-row
wait instead of ~10s (rows are concurrent goroutines; the page
waits for the slowest row, as today). Direct peers unchanged.
The UI safety-net poll (60s, `meshFlapGrace` precedent) and the
90s walk budget already tolerate this envelope. The §3.1 log
line makes the slow-row cause visible in logs either way.

### 3.4 ADR verdict

**No ADR. No wire change.** §3.1 changes only internal budget
arithmetic and a log line: `PeerMeshStacksResponse` shape,
`reachable`/`error_kind`/`probe_ms` semantics, the expand/mesh
wire bytes, and snapshot/sync formats are all byte-identical.
`fetchTimeoutFloor` precedent (WP-6, ADR 0049) already decided
that budget derivation is planner/coder territory, not an
operator gate. If the coder's implementation finds it needs any
wire/addressing-format change, **stop**: that needs an ADR +
operator packet per AGENTS.md §7 and is explicitly out of this
slice (§4).

## 4. Scope fence

**In (coder may touch, exactly):**

- `internal/meshread/meshread.go` — `routedCallBudget` helper,
  the four call sites in §3.1, the one `walkLog` line.
- `internal/meshread/meshread_test.go` (and/or existing meshread
  test files if that is where stacks/proxy tests live — coder
  verifies) — new tests per §5.2 only.

**OUT (pins — must remain byte-identical; tester diffs them):**

- `internal/carrier/carrier.go`, `internal/carrier/stream.go`,
  `internal/carrier/serve.go`, `internal/carrier/available.go`
  (B5/B6/B11 untouched).
- `iroh/src/main.rs` and all Rust (B7/B8 untouched).
- `internal/sync/carrier_fetch.go` (B12 untouched), all of
  `internal/sync/` health/sync_status logic.
- `internal/api/types.go`, `internal/api/openapi.go` — no wire
  shape change (ADR 0018 kinds, ADR 0021 stacks response).
- `fetchTimeoutFloor`/`fetchTimeout`/`totalWalkBudget` values
  and the expand/mesh-walk arms (B9/B10) — §3.1 *reuses* the
  helper, it does not retune it.
- `cmd/peer/main.go` NextHop transport (`:289`) — timeout is
  already plumbed through `peerCall`; no wiring change needed.
- All web/UI code, `scripts/dev`, docs other than this spec's
  STATUS citation (scribe's job at close, not the coder's).
- No fleet/config changes beyond the tester's standing-approved
  Tier-1 rebuild-and-redeploy of the dev stack.

## 5. Acceptance proof

### 5.1 Coder gates

1. `scripts/test.sh --fast` → Layer 1 `== Summary: 6 passed, 0 failed ==`.
2. New unit tests (§5.2) pass under `go test ./internal/meshread/`
   and the full package `go test ./internal/meshread/ -race` stays
   at its pre-slice baseline (no new warnings).
3. `git diff --stat` shows only the §4 IN files; OUT pins diff-empty.

### 5.2 Unit proof (discriminating, not tautological)

- **Budget shape:** `routedCallBudget(Timeout) == fetchTimeoutFloor(Timeout)`
  (45s at default) and `routedCallBudget` scales with a small
  test timeout exactly as `fetchTimeoutFloor` does — direct
  targets still resolve to plain `Timeout` at every call site
  (assert the direct-row budget value in the stacks test below).
- **Slow routed hop survives, slow direct hop does not:** with a
  fake fetcher/peerCall that delays ~150ms (test-scale Timeout
  100ms), a *routed* stacks row (Routes table seeded, via ≠ "")
  returns `reachable:true` with stacks, while the same delay on
  a *direct* row returns the honest `reachable:false` +
  `error_kind:timeout` — proving the budget branch, not a
  global raise. (Design note for the coder: delay must exceed
  the direct budget but stay far below the routed budget at
  test scale; routed budget at test Timeout follows
  `fetchTimeoutFloor` semantics — verify the arithmetic in-test
  rather than assuming, per the B9 comment block at `:2679+`.)
- **Proxy GET routed arm:** same slow-fake pattern through
  `StackProxyHandler.serve` with `?peer=<routed id>` succeeds;
  mutation (non-GET) 180s floor behaviour unchanged (existing
  tests stay green byte-identically).

### 5.3 Tester live proof (the §1.2 series, same shape, rerun)

Rebuild/redeploy via the Tier-1 fast loop only
(`scripts/dev refresh-go` last, per the 286 lesson), then rerun
the planner's series verbatim (script shape in §1.2; tester may
reuse `/tmp/wp7-evidence/snaked-planner/series.py` if still
present, else re-derive from §1.2):

- 36× deploy `GET /peer/mesh/stacks` snake-d rows over ≥8 minutes:
  **0 failures**, every row `reachable:true`, snake-d `probe_ms`
  p95 reported and < 45s routed budget (expect ≈243ms as measured).
- 12× routed proxy GET compose (`donly`): 0 failures.
- 12× snake-b-perspective polls: snake-d reachable every time.
- ≥5× snake-d direct controls: 0 failures.
- Post-series bounded log grep (same commands as §1.4): 0
  timeout-class errors; any stacks-arm failure line carries the
  new `walkLog` budget/elapsed/kind fields.
- `scripts/dev check` → `10 fresh/0 stale/0 unknown`, mesh 9/9,
  **EXIT:0** (quote verbatim; exit code is the gate per 316).
- Fence: `git diff` limited to §4 IN files; OUT pins identical;
  estate `.test-peers-bin/*.rollback` untouched.
- test-p1 arm: tester records the same honest limitation as
  §1.3 (no snake-d row by topology) — do not report it as a
  pass or a failure for snake-d.

If the rerun *does* reproduce a timeout (`reachable:false`,
`error_kind:timeout`, verbatim error + timestamp required), the
slice does **not** pass on arithmetic alone: tester stops,
quotes the row and the new log line, and PM re-plans from that
evidence (retry/depth-proportional/ADR territory is §3.2/§3.4,
not coder improvisation).

## 6. Contract + OPENs carried

**What the next slice may assume after this one (on tester PASS):**

- Routed stacks/proxy-GET calls are budgeted by
  `routedCallBudget` (= `fetchTimeoutFloor`); direct calls by
  `Timeout` — both derivations live in `meshread.go` and are
  unit-pinned (§5.2).
- A stacks-arm peer failure leaves a `walkLog` line with
  budget/elapsed/err_kind in the reporting peer's logs.
- The snake-d routed-timeout OPEN is **CLOSED-BY-SNAKED-HUNT**,
  defined exactly as: §5.3 series rerun shows 0 failures in
  ≥66 routed polls to snake-d on the post-fix tree **and** the
  §2.3 arithmetic defect (10s origin < 15s one-hop cap) no
  longer exists on any routed arm. Neither half alone closes it.

**Carried OPENs (unchanged by this spec):**

- join-race: **CLOSED 331, stays closed** — this slice must not
  reopen it; full-package `-race` baseline in meshread/sync is
  cited as-is (§5.1.2), not re-litigated.
- preserved-old-mtime by design; D6 skew; merged-row damping;
  roster wording; walk-semaphore; UI version-skew; Save&Deploy
  accepted-as-is; dev-check frozen-annotation cleanup;
  mesh-gating candidate; `handler.go:228` comment; generator-
  comment + gen-wiring candidates.
- New note for a future slice (not this one): the test-p1
  in-container self-only aggregate (§1.3) — a reporting peer
  with no snake path returns `peers:[]` rather than rows for
  its direct peers in that probe shape. Recorded as observed,
  unroot-caused, topology-limited; whether it is a real defect
  needs its own measurement before any fix is specced.
- Push: still **pending operator decision** (ahead 13 at hunt
  start; this spec adds one untracked file, no commit by the
  planner). No tag/release/image action in this slice.

**Next:** coder session 333 per §5 (one file + tests), tester
334 reruns §5.3, scribe 335 cites STATUS rows 332–335 and closes
the OPEN per the definition above.
