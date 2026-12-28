# WP-7 — snake-d routed loop hunt (planner 566)

> Planner session 566, read-only. No product code changed. One new spec file.
> Evidence: `/tmp/wp7-evidence/snakedrouteloop-planner/` (numbered + `SUMMARY.txt`).
> Fleet at probe time: bindir `peer=cf0d4a13c39d31118423786d56360103` (coder-560,
> commit `ab1e9b4`), `scripts/dev check` EXIT:0, 10 fresh, mesh 9/9 reachable
> (planner-measured 2026-12-28T22:16Z and again 22:25:56Z).

## 0. Operator Packet

- **What you'll see:** Nothing new on screen. snake-d (the far end of the
  snake chain a→b→c→d) keeps showing as an honest error row ("unreachable:
  mesh route loop") on the Backups page and in its stacks list, while the
  mesh map still shows snake-d green/reachable. This was already true when
  session 565 closed — this hunt explains it; it does not change anything
  you have to click.
- **Demo proof:** After the fix in §3/§6, the tester will show snake-d's
  row flipping to reachable (password_set false, 0 snapshots, like
  snake-b/c) on the Backups page, and its stacks appearing in the stacks
  list — or, if the honest-error close is chosen instead, the same error
  row with a written reason why it is accepted.
- **If it breaks:** Worst case is status quo: snake-d stays an error row
  (no data loss, no wrong data shown — the row is present and labelled,
  never silently missing; that was the 565 fix). Rollback is one
  `scripts/dev refresh-go` back to bindir `cf0d4a13…` (the rollback
  artefacts are already on disk; §5).
- **Tradeoff:** Fixing the loop properly means teaching the routing code
  to re-learn a bad route when it detects a loop (small, contained) —
  versus accepting the error row forever and moving on (zero code risk,
  but snake-d's backups/stacks stay invisible through the mesh, which
  contradicts "see every peer" and will recur for any chain tail).
- **PM call (already taken, recorded here):** quality > speed,
  future-proof, reversible (`PRODUCT.md`). The loop is a real
  route-learning defect in the walk code (§2 Q3), not a 560 regression
  (§3 verdict), so the cure path is a small code fix in coder 567 — not
  an ops restart (a restart was *disproven* as a cure: see Q1, the fleet
  was already freshly restarted at 21:36Z and the loop persisted).
- **Reversible?** Yes. The fix is one function in `internal/meshread/`
  (§4 fence); rollback = previous bindir via refresh-go. No wire format,
  no on-disk format, no config changes.

## 1. Why — timeline (each rung planner-verified)

| When (2026-12-28Z) | What | Evidence |
|---|---|---|
| 21:18:26–27 | Planner 559 routed probe to snake-d: `HTTP:200`, times 0.0075–0.024s. Code then: pre-560 (bindir `cac9860c`, 556 refresh). | `/tmp/wp7-evidence/snakebackupenum-planner/routed-backup-probe.txt` (re-read by 566) |
| 21:33–21:37 | Coder 560 `refresh-go` deploys `ab1e9b4` (bindir `cf0d4a13`). All containers restart: snake-a 21:35:53Z, deploy-peer-1 21:36:01Z, snake-b 21:36:10Z, snake-c 21:36:20Z, snake-d 21:36:29Z. | `docker inspect` StartedAt, evidence `03-container-starts.txt` |
| 21:36:42–43 | snake-a's own first walks: expand-to-d fails three ways in 1s — `404 Not Found`, `carrier: dial … No addressing information available`, `502 Bad Gateway`. snake-c→d expand succeeds same second (`peers=1`). | snake-a / snake-c logs, evidence `12-expand-logs.txt`, §2 Q4 |
| 21:37:33 | **First** `mesh-walk: stacks peer=62da33ad… 502 Bad Gateway` on deploy-peer-1 — ~90s after boot, before any backup-summary call is needed to explain it. Repeats every ~2 min (the UI stacks poll) for the entire window: 13× in hour 21, 14×+ in hour 22 (planner count 22:23Z; continuing). b/c never log this line. | deploy-peer-1 logs, §2 Q4 |
| 21:37–22:25 | Every routed data call to d = 502 `mesh route loop at 62da33ad… (via 0a5525bd…)` — coder 560 ×2, PM 21:56 + 22:13, tester 564 ×3 polls, planner 566 ×9 (§2). Backup summary/list AND untouched stacks path identical. Mesh expand still reaches d 9/9 throughout. | STATUS 560/564/565; evidence `07/08/09/10/11/13` |
| 22:18:15–22:23:35 | Planner 566 quiet window: ≥3 min with **no** backup-summary calls from this planner (in fact none at all — deploy-peer-1 logs zero `backups/summary` hits in the whole post-21:36 window; the peer does not log request paths, and deploy-ui-1 logs only its startup line, so UI polling in-window cannot be ruled out from logs — stated honestly in §2 Q1). Stacks-only probes to d ×5 spaced ~30s: **5/5 loop 502**. | evidence `08-q1quiet-probe1.txt` |
| 22:23:37 | ONE backup-summary fan-out (planner's own): HTTP 200, 10 rows, d row = loop error (verbatim §2 Q2). Immediately after: stacks-to-d ×3 = **3/3 loop**. After ≥2 min no-summary wait (22:25:56Z): **1/1 loop** (no recovery). | evidence `10/11/13` |

Historical class (context, STATUS 394–397): snake-d routed calls were
intermittent in session 394 (run-1 502s, run-2 all 200s at 95–173ms);
395 fixed the depth-≥2 frontier fetch (Fix A) and 396 passed ≥3 rounds
all-200 — but 394 already recorded "failure intermittent not
deterministic (walk ordering decides)". The post-21:37 regime is the
same class with the dice landing the same way every time since the
21:36 cold boot, because the bad route is now *stable* (who reports
first at boot decides it, and the boot order is fixed).

## 2. Input snapshot — Q1–Q5 measured

Probe incantation (existing patterns, no new tooling): stacks proxy
`GET http://127.0.0.1:18080/peer/mesh/stacks/x/stats?peer=<62da33ad…>`
(StackProxyHandler, `meshread.go:3746/3689`; b/c answer 404
`stack "x" not found` = reached owner, routed OK) and range proxy
`POST /peer/stats/range?peer=<id>` (RangeHandler, `meshread.go:3384`).
Driver: evidence `probe.py`.

### Q1 — Quiet window: loop persists without any backup-summary calls

Quiet start 22:18:15Z (baseline mesh pull: d row `via=0a5525bd…`
reachable True, evidence `04/05`). No backup-summary/list calls by this
planner until 22:23:37Z. Deploy logs show **zero** `backups/summary`
hits since 21:36Z — but the peer logs no request paths at all (verified:
startup + sync + mesh-walk lines only), and deploy-ui-1 logs only
`ferriage-web listening on :5173`, so *operator UI polling cannot be
excluded from logs*; what is excluded is this planner's probes plus any
summary-driven route learning (none occurs on the stacks path anyway —
§2 Q3).

| # | Time (Z) | snake-d | snake-b (control) | snake-c (control) |
|---|---|---|---|---|
| 0 (incantation test) | 22:18:45 | 502 loop, 0.023s | 404 stack-not-found (reached) | 404 (reached) |
| 1 | 22:21:23 | 502 loop, 0.020s | 404 | 404 |
| 2 | 22:21:56 | 502 loop, 0.023s | 404 | 404 |
| 2b range POST | 22:21:56–57 | 502 `stats proxy …: 502 Bad Gateway` 0.024s | **200** 0.060s (live stats body) | — |
| 3 | 22:22:29 | 502 loop, 0.022s | 404 | 404 |
| 4 | 22:23:02 | 502 loop, 0.019s | 404 | 404 |
| 5 | 22:23:35 | 502 loop, 0.018s | 404 | 404 |

**Q1 answer: yes — loop persists quiet.** 5/5 stacks probes + range
probe all loop; b/c routed fine in the same seconds. The 21:36Z cold
restart (coder-560 refresh) had already happened ~45 min before this
window, so "restart and see" is *already measured* and does not cure.

### Q2 — Sequence: one fan-out changes nothing; no recovery after wait

- 22:23:37Z one `GET /peer/mesh/backups/summary` → HTTP 200, 1.67s,
  10 rows; row 8 verbatim:
  `peer unreachable: status 502: {"error":"mesh route to 62da33ad…: mesh route loop at 62da33ad… (via 0a5525bd…)"}` (evidence `10-q2-summary.json`).
- Immediately after ×3 (22:23:39.71 / .94 / 40.15Z): 3/3 identical loop 502.
- ≥2 min no-summary wait → 22:25:56Z probe: 1/1 loop 502 (evidence `13`).
  `scripts/dev check` same minute: EXIT:0, mesh 9/9, `62da33ad reachable`.

**Q2 answer: fan-out neither causes nor cures.** d's routed outcome is
identical before, immediately after, and 2 min after a summary fan-out.
This kills "560's fanOutPeers/EnsureRoutes poisoned the table" as a
live mechanism (see Q3 for why it cannot be one anyway).

### Q3 — Code: who can create/persist/heal a d loop entry

All citations `internal/meshread/meshread.go` unless noted.

**Loop detection (exact origin).** Four sites emit
`mesh route loop at %s (via %s)` as `&loopError{…}`:
`peerCall` routed arm **:2655** (the data path — backup PeerCall,
stacks/range proxy all funnel here), `PeerStreamBody` :2507,
`relayedMeshFetcher.GetMesh` :2297, `serveWSVia` :3986. Condition
(identical at all sites): the incoming Via trail already contains the
*resolved next hop* **or** the target:
`t == via || t == peer` (:2653–2655). `loopError` (:106–110) maps via
`errorKind` to `error_kind:"loop"` → 502. `MaxRouteHops=16` (:102) is a
separate guard. **No relearn is triggered on a loop error anywhere** —
refresh happens only on *unknown* target (`RouteViaGate` :2367–2388,
`peerCall` unknown arm :2690–2710). A known-but-looping route is
returned as an error and the table entry is left untouched. **This is
the persistence mechanism: once a cyclic entry is learned, nothing in
the data path ever evicts or refreshes it.**

**Routes learning (the BFS merge).** `aggregate()` merges each
frontier's expand rows and writes `Routes[rp.PeerID] = viaDial`
(:1664–1677) where `viaDial` is the *dial hop* used to reach the
frontier (395 Fix-A lineage, :1500–1508) — "a depth-2 route names the
dialable relay (B), never the undialable frontier (C)". Guards:
- skip-route (:1633): a row whose own `Via` == caller is still merged
  as a peer but **no route is written** (cross-edge cycle, F3/187);
- reporter-self / frontier-self rows dropped (:1597–1625);
- **already-discovered re-report arm (:1558–1583): if the peer was
  already discovered by an earlier frontier, a later frontier's row
  writes `Routes[rp.PeerID] = viaDial` of that later frontier** —
  guarded only by `if _, ok := Routes[peerID]; !ok` (:1574), i.e.
  first writer wins for the *value*, but note the asymmetry: the
  re-report arm writes the route even when the row's `Via` names the
  caller (the `skipRoute` check at :1633 is *not* applied on this arm —
  only `rp.Via == a.Self.PeerID → continue` at :1570). This is the
  one arm that can write a route through a frontier whose own upstream
  trail already contains the hop — the cyclic entry. (Planner
  determination, from code read; the deterministic fixture in §5 arm 4
  exists to prove/repair exactly this arm.)
- Depth-≥2 frontier fetch itself rides `relayedMeshFetcher` (:2292–2297
  loop check) since 395 — so during a *correct* walk, a frontier fetch
  via a cyclic hop fails fast and degrades to nil, but the *row* was
  already merged by an earlier frontier with a route written by the
  re-report arm.

**Topology consequence (measured, evidence `05`).** Chain is
deploy→a→b→c→d (sync_peers: a:[b,deploy] b:[a,c] c:[b,d] d:[c]). The
good route deploy→d is `via a` **only if a knows d via b**. But a's log
at boot shows a could not even fetch d directly (carrier: no addressing
info, :21:36:42) and — decisive — **a never expands d successfully in
the whole window** (only 4 expand-to-d attempts, all 21:36:42–43Z, all
failed; §2 Q4). So a's `Routes[d]` is either absent (then deploy's
relayed fetch via a → gate refresh → a learns d *through deploy's own
walk attribution*, the cyclic write) or cyclic. Either way the data
call dies at the first hop whose Via trail contains its recorded hop:
error string says `loop at d (via a)` — the hop that trips is one whose
trail is `[deploy, a, …]` and whose `Routes[d]=a`. b/c work because
their recorded hops are their real neighbors.

**EnsureRoutes (560 addition, :2053–2072).** Refreshes **only when the
table is empty** (`len(Routes)==0` → `refreshRoutesForTarget(wctx,"")`).
On a live fleet the table is non-empty after the first walk, so
EnsureRoutes is a no-op in steady state — and even when it fires,
it runs the *same* `aggregate()` BFS whose learning is described
above; it cannot write anything the stacks path couldn't already
write. **It cannot create a loop entry that pre-560 code couldn't.**
**RoutedPeers (:2013–2040)** is read-only: `RLock`, builds a sorted
copy, filters self/self-routes/directs — zero assignment to `Routes`
(verified by read; `routedpeers_test.go` incl. the concurrent-read
arm). **RoutedCallBudget** is a pure function. 560 also did not touch
`aggregate`, `peerCall`, `RouteViaGate`, `ResolveTarget`, or any
learning code (STATUS 560 fence; `git show ab1e9b4 --stat` agrees:
`summary.go`, `meshread.go` accessors only, tests, openapi/types
comments).

**Can current code self-heal?** Only on *unknown* (gate refresh), never
on *loop*. And a refresh re-runs the same first-writer-wins BFS, so on
this topology it can deterministically re-learn the same cyclic entry.
**Verdict Q3: the loop entry is created by walk data (reporter Via
chains + the re-report arm), persisted by the absence of loop-triggered
relearn/eviction. 560's additions are read-only or empty-table-only
and cannot create it.**

### Q4 — Logs: first occurrence, buckets, correlation

Containers restarted 21:35:53–21:36:29Z (coder-560 refresh-go;
`StartedAt`, evidence `03`). Pre-restart logs are gone with the old
containers — the 21:18Z 200-era cannot be re-grepped; stated honestly.

deploy-peer-1, `mesh-walk: stacks peer=62da33ad… 502 Bad Gateway`:
- **First:** `2026/12/28 21:37:33 … elapsed=25.032591ms err_kind=http`
- verbatim second: `21:37:41 … elapsed=46.863642ms`
- Buckets (planner count 22:23Z): hour 21 = **13**, hour 22 = **14** and
  counting (lines at :41 every 2 min = UI stacks poll cadence; plus
  burst lines 22:08:17 / 22:12:05 = tester/PM probes). Last at count
  time: `22:17:41`.
- snake-b/c: **zero** such lines in window (success logs nothing —
  stacks success path is silent, STATUS 396 lineage).
- `route loop` literal: **0 hits** in every container log — loop errors
  surface only inside response bodies / the wrapped `502 Bad Gateway`,
  never as a log line. (grep `route loop` = 0/0/0/0 for deploy/a/b/c/d.)

snake-a expand-to-d (whole window, verbatim):
```
21:36:42 mesh-walk: expand peer=62da33ad… elapsed=111.54376ms err=mesh 62da33ad…: 404 Not Found err_kind=http
21:36:42 mesh-walk: expand peer=62da33ad… elapsed=1.307046ms err=carrier: dial 62da33ad…: No addressing information available err_kind=refused
21:36:43 mesh-walk: expand peer=62da33ad… elapsed=716.639233ms err=mesh 62da33ad…: 502 Bad Gateway err_kind=http
21:36:43 mesh-walk: expand peer=62da33ad… elapsed=736.001µs err=carrier: dial … No addressing information available err_kind=refused
```
snake-c→d expand same second succeeds: `21:36:40 … peers=1` (×3 at boot).

**Correlation:** first loop-502 at 21:37:33Z is ~90s after deploy boot
and ~60s after a's failed d-expands — i.e. the bad state exists from
the first walks of the new fleet instance, **before** any evidence of a
backup-summary call (none logged anywhere; first *known* summary call
is coder-560's own post-refresh check ~21:37Z which *observed*, not
caused, the loop). Correlation with a's cold-boot route learning, not
with summary fan-out.

### Q5 — Expand reaches d, data loops: two different paths (proven)

- **Expand/walk path:** `aggregate()` BFS — direct probes to configured
  peers, then frontier `GetMesh` fetches; depth-≥2 frontiers relay via
  recorded hop (`relayedMeshFetcher`, :1450–1480). Rows merge verbatim
  (`reachable`/hostname/stats ride the reporter's own probe); a failed
  relayed fetch degrades to nil and the row stays as first merged
  (:1483–1490). Hence d shows reachable with `via=0a5525bd` in
  `/peer/mesh` (evidence `04`: peers[8]) and snake-c's log proves
  c→d expand works (`peers=1`). The walk needs only *gossip about* d,
  not a routed data call *to* d.
- **Data path:** `peerCall` (:2643+) → `ResolveTarget` gives
  `(direct="", via=hop)` → Via-trail loop check (:2653) → `NextHop`
  relay → far hop's `RouteViaGate` (:2343) → its `peerCall`… The loop
  trips at the first hop whose recorded `Routes[d]` hop already
  appears in the trail the request carries. That hop is **a** (or a hop
  downstream of a): a's `Routes[d]` cannot be the genuine `via b`
  because a never successfully expanded d in-window (Q4) — a knows d
  only transitively through deploy's walk, attributed `via=deploy`-
  side first-writer. Deploy→a direct carrier dial works (a is
  configured; deploy logs `expand peer=0a5525bd … peers=4` at boot).
  a→b, b→c, c→d direct carrier dials all work (sync rounds healthy,
  c→d expand peers=1, d sync_status last_success current in 559 probe).
  **Every physical hop works; only the *recorded route* deploy/a→d is
  cyclic.** b/c data calls work because their recorded hops (deploy→a
  direct; a→b direct-configured on a) are real neighbors.

## 3. Decision

**Hypothesis verdicts:**
1. *Code-caused by 560 (fanOutPeers/EnsureRoutes/RoutedPeers)* —
   **DISPROVEN.** Q2 (fan-out changes nothing, measured both ways),
   Q3 (accessors read-only / empty-table-only; learning code untouched
   by 560), Q4 (loop present from first post-boot walks, before any
   summary need). Coincidence explained: 560's refresh-go *restarted
   the fleet*, and cold-boot walk ordering deterministically produced
   the bad entry this instance. The trigger was the restart, not the
   diff.
2. *Rebuild-state coincidence (restart exposed latent learning bug)* —
   **CONFIRMED as proximate cause.** Pre-560 fleet instance had learned
   a good route (21:18Z 200s); the 21:36Z cold boot learned the cyclic
   one and (per Q3) nothing evicts it.
3. *Pre-existing intermittent class resurfaced (394 lineage)* —
   **CONFIRMED as root-cause class.** Same snake-d, same depth-≥2
   attribution machinery; 395 Fix-A made the *fetch* relayed but the
   *learning* (re-report arm + no loop-relearn) still admits a cyclic
   entry, and walk ordering decides — exactly 394's recorded datum.
4. *Indeterminate* — rejected; Q1+Q2+Q4 discriminate fully. One
   residual uncertainty is named honestly: which exact hop trips the
   guard (a vs downstream) is inferred from the error string + a's
   logs, not directly instrumented. The §5 fixture (arm 4) pins it
   deterministically before the fix ships.

**Chosen cure path — code fix (coder 567), mechanism:**
Loop-triggered route relearn in `peerCall`'s routed arm: when the loop
guard trips (`t == via || t == peer`), delete the offending
`Routes[peer]` entry (locked) and run **one** bounded
`refreshRoutesForTarget` (existing walk machinery, `meshread.go:2111`),
then re-resolve; if still looping/unknown, return the original honest
`loopError` (never dial unknown — SSRF guard intact). Bounded: at most
one relearn per call (no recursion loop — second trip returns error).
Secondary, same function family, only if the §5 fixture proves the
re-report arm (:1558–1583) writes the cyclic entry: apply the
`skipRoute` predicate there too (a re-report whose `Via` names the
caller must not write a route). Implementer picks based on the RED
fixture, per 395 precedent (Fix A only, B conditional).

**ADR verdict: NO new ADR.** No wire change (POST /peer/mesh/expand
shape untouched), no response-shape change, no new endpoint/field, no
state-format change. Routes-learning *semantics* change is an internal
correction within ADR 0046's already-decided next-hop routing pattern
(394 §3.4 precedent: "NO ADR (wire/response shapes untouched, ADR-0046
honoured)"; 559/560 same verdict, operator-visible via STATUS). If the
fixture instead showed Via-header semantics must change, stop and
escalate — that would be an ADR case and is explicitly out of fence.

**Why not ops-only:** a restart already happened (21:36Z) and produced
this state; another restart is a coin flip on boot ordering (394 run-2
200s prove it *can* land good — and then silently re-break next boot).
**Why not accept-honest-error-close:** the error row is honest, but
snake-d data is permanently invisible via mesh (backups + stacks +
stats-range), contradicting the fleet-visibility contract; 565 closed
*enumeration* honestly, this defect is *routing* — different layer,
still open. Accept-close remains the fallback only if the fixture
proves the fix unbounded (see §5 rollback).

## 4. Scope fence (coder 567)

**In:**
- `internal/meshread/meshread.go` — `peerCall` routed arm loop-relearn
  (+ eviction helper if needed); re-report arm `skipRoute` parity
  **only if** the RED fixture proves it (§3). Nothing else in the file.
- `internal/meshread/meshread_test.go` (or a new
  `internal/meshread/routeloop_test.go` following `routedpeers_test.go`
  precedent) — deterministic fixture(s), §5 arm 4.
- Evidence dir `/tmp/wp7-evidence/snakedrouteloop-coder/`.

**Out (explicit):**
- No timeout/budget changes (`routedCallBudget`, `totalWalkBudget`,
  `Timeout` constants untouched).
- No `sync_peers` edits (any peer config), no deploy/compose changes.
- No changes to `internal/backup/`, `internal/api/`, `web/`, `cmd/`,
  carrier, snapshot, or RouteViaGate's unknown-target arm.
- No wire/format/response-shape changes; no new endpoints.
- Fleet surgery beyond the standing-approved test-env
  `refresh-go`/restart in the coder session is out. No commits by
  planner; coder commits per §10 checklist only if the session grants it
  (PM decides spawn wording).

## 5. Acceptance proof (tester, after coder 567)

1. **RED first:** new deterministic unit fixture reproducing a cyclic
   `Routes[d]` (construct the cross-edge topology of §2 Q3 in-process:
   4 peers, chain a-b-c-d, walk where d is first reported via a
   frontier whose trail already contains a) — fixture must show the
   loop error pre-fix, 200/post-fix relearn post-fix. Single lucky
   live 200 proves nothing (394 lesson).
2. **Routed d data calls:** stacks-proxy probe to d (incantation §2)
   ×5 spaced ≥30s **and** range POST to d ×3 → all HTTP 200 (range:
   live stats body; stacks-proxy: owner answer, 404-stack-not-found
   acceptable for the synthetic name, loop-502 never). Backup summary
   → d row `reachable:true`, `password_set:false`, hostname snake-d.
   Controls b/c unchanged (200 / reachable pw=false).
3. **Regression rows:** `scripts/dev check` EXIT:0, 10 fresh, mesh 9/9;
   `/peer/mesh` d row reachable; summary/list row count 10/10.
4. **Layer 1:** `scripts/test.sh --fast` → `== Summary: 7 passed, 0 failed ==`
   (hook-run). Targeted: `go test ./internal/meshread/ ./internal/backup/`
   ok, `-race` ok on meshread.
5. **Logs:** zero new `mesh-walk: stacks peer=62da33ad… 502` lines in a
   ≥10-min post-refresh window (the 2-min UI poll gives ≥5 chances);
   first-occurrence line quoted if any (must be pre-refresh-boot only).
6. **Rollback:** `scripts/dev refresh-go` with bindir reverted to
   `cf0d4a13c39d31118423786d56360103` (rollback artefact on disk);
   verify loop returns / fleet healthy; record honestly. If rollback
   triggers, verdict falls back to accept-honest-error-close with this
   spec as the record — PM decides, not coder.

## 6. Contract for coder 567

- Read AGENTS.md §2/§5/§9/§10, HANDOVER, this spec, STATUS 394–397 +
  559–565. Tier-1 loop only (`refresh-go`, ≥180s timeout — never wrap
  in 60s, 556 lesson); `scripts/dev check` hashes before doubting code.
- Write the RED fixture **before** the fix; quote RED verbatim in
  evidence. If the fixture cannot reproduce a cyclic entry, STOP and
  report indeterminate-with-fixture-attempt — do not widen scope.
- Fix only per §3 mechanism; §4 fence is hard. If the re-report-arm
  parity change is needed, prove it with the fixture arm toggling it.
- Live proof per §5 arms 2–3,5 (planner probe incantations verbatim);
  Layer1 7/0 quoted; evidence SUMMARY.txt mandatory (five-section
  shape per prior coders). No push/tag/release. Commit only if PM
  spawn wording grants it; then §10 checklist incl. memory/handover.
- Honesty rules: quote loop-error strings verbatim; never claim
  "fixed" from one 200; if d flips between polls, report the series
  as-is (intermittence is data, cf. 394).
