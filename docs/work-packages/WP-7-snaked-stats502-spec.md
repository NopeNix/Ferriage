# WP-7 — snake-d stats/range 502 hunt: routed leg 404s at the first relay hop (planner spec, session 394)

> Planner, read-only. Evidence: `/tmp/wp7-evidence/snaked502-planner/`
> (`devcheck.txt`, `fleet.txt`, `mesh.json` + `meshs-summary` via
> `summesh.py` → `mesh-views.txt`, `probe.py` → `direct-vs-routed.txt` /
> `.json`, `probe2.py` → `probe2-snakea.txt`, `code-routes-grep.txt`,
> `code-rangehandler.txt`, `code-peercall-gate.txt`, `code-aggregate-routes.txt`,
> `code-bfs.txt`, `code-bfs2.txt`, `code-expand.txt`, `code-clone.txt`,
> `code-aggregate-cache.txt`, `code-main-nexthop.txt`,
> `code-peerstats-register.txt`, `code-final-checks.txt`, `code-fakefetcher.txt`,
> `log-greps.txt`, `log-greps-targeted.txt`, `direct-vs-routed.md` summary).
> Measurements 2026-12-22T16:37:44Z–16:40Z at HEAD `f541efb` (session 393
> close). No product edits, no fleet restarts, no commits. Live probes:
> 55 host-side range/stats requests (`probe.py`, of which 20 are
> probe-artifact DNS failures on multi-network IPs — superseded by the
> in-container arms) + 7 in-container `docker exec` wget arms
> (`probe2.py`) + 10 hop-isolation arms (`probe3-hops.txt`: RouteVia vs
> guard form on snake-a/b/c) + 2 expand POSTs (`probe4-expand.txt`) +
> 3 mesh GETs. All read-only GETs / read-only POSTs the UI itself uses.

Prior slices this spec builds on: snake-d routed timeout hunt 332–335
(`WP-7-snaked-hunt-spec.md`, budget fix `b93cdf4`); graph time-range
368–379 (`WP-7-graph-time-range-spec.md`, G1 statsdb + G2 range-guard
refresh/budget at `d36e51b`; tester-378 deviation: snake-d routed range
STILL 502, UI honest fallback `snake-d: short history only`); container
stats 380–393 (ADR-0055 additive `containers` field, closed). This hunt
was **reopened** at 379 and carried since — this spec is its
investigate-first slice. It does **not** re-litigate 332 (timeout) or
369 G2 (guard refresh): §1.4 proves both fixes are present and working
for the arms they cover, and isolates the remaining failure to a
different hop of the same request.

---

## 0. Operator Packet (plain language — first, per PM v2)

**Outcome you'll see:** The deepest host in the snake chain (snake-d,
the last one) will stop showing "short history only" on the all-hosts
graphs. Its line will draw the full chosen window (24h by default)
like every other host's. Today the screen is *honest* about the
missing line — it labels snake-d as short-history — but the long
history never actually arrives, even though snake-d itself is fine
and answers instantly when asked directly.

**Demo proof:** After the fix, the tester re-runs the exact same
requests this spec measured (quoted in §1.3): snake-d's history,
asked for *through* the main peer, returns the full window with real
rows spanning it — for the 15-minute, 1-hour and 24-hour windows —
plus a picture of the all-hosts graph with snake-d's line drawn
across the full axis (no "short history only" label for snake-d).
Numbers quoted, never prose claims.

**If it breaks:** Worst case is today's behaviour stays: the graph
keeps showing the honest "short history only" fallback for snake-d
and nothing else changes — no stack is touched, no data moves. The
fix only changes how the *asking* finds its way to the far host;
nothing stored anywhere changes shape.

**Tradeoff:** One extra piece of routing knowledge has to be carried
hop by hop (each host along the chain learns the way to the hosts
beyond it). The alternative — special-casing snake-d in the screen —
was already rejected in the time-range slice (it would paper over a
routing fault that also silently breaks other far-host requests;
§1.3 shows the same 404 hitting the stacks view for snake-d).

**My call:** Teach each relay hop the next step toward far hosts
already visible in its own mesh view, instead of only trusting the
direct walk's narrow report. This is the sustainable fix (quality >
speed): it repairs the whole class (any host two-plus hand-offs away,
any routed request), not just snake-d's graph line. Details and
rejected alternatives in §3.

**Reversible?** Yes, cheaply: the change is internal routing-table
bookkeeping on the peers — no on-disk format, no wire shape a peer
outside this fleet would notice. Reverting the commit restores
today's behaviour exactly (honest fallback label included).

Gates: no operator gate is triggered. Not irreversible, no
Zone-1 (pre-login) surface, no push/tag. **No new ADR** (§3.4):
the wire formats, snapshot format and node identity are untouched —
this repairs internal route learning under ADR-0046's existing
next-hop model. Fleet rebuild on the dev/test fleet only (Tier-1
refresh-go, standing-approved).

---

## 1. Why — measured inventory

### 1.1 Endpoint anatomy (code, verbatim file:line — re-verified this session)

| Layer | Fact | Source |
|---|---|---|
| Routes | `GET /peer/stats` sampler handler; `GET+POST /peer/stats/range` meshread `RangeHandler`, wired on every peer by `RegisterRange(mux, meshAgg, ServeRange, ServeRangePost)` | `internal/peerstats/peerstats.go:635, 650-660, 700-718`; `internal/meshread/meshread.go:3090-3100`; `cmd/peer/main.go:394-400` |
| Request | POST body `PeerStatsRangeRequest{since, until string; step int64; containers []string}` (ADR 0033 body-carried; ADR-0055 `containers` additive); `?peer=` is routing key only | `internal/api/types.go:670-688` |
| Self arm | no `?peer=` (POST) or `?peer=` == own id/URL → `ServeRangePost`/`ServeRange` → `writeRange` → store query. **Never 404s on empty/no-data**: empty window returns 200 with empty `history` | `meshread.go:3133-3183`; `peerstats.go:663-718` (no 404 path in `writeRange`) |
| Guard | `rangePeerResolves`: direct list → `ResolveTarget` (Routes, via≠"") → one `refreshRoutesForTarget` (uncached walk) → re-resolve → else 404 `peer not in this peer's mesh config`. **This is session-369 G2 — present and working** (see §1.3 short-id control) | `meshread.go:3043-3066` |
| Proxy | `proxyStatsRangePost` → `peerCall(POST /peer/stats/range)`; 404/405 → legacy GET fallback (`proxyStatsRange` → `GET /peer/stats?since&until&step`); other non-200 → **502** `{error:"stats proxy <peer>: <status>", error_kind:"http"}` via `writeRangeErr` | `meshread.go:3189-3241, 3247-3302, 3304-3308` |
| `peerCall` | direct → dial/carrier; routed (`via≠""`) → `NextHop(via, …)` with `X-Ferriage-RouteVia: <target>` + Via trail, hop/loop guards; unknown bare peer_id → one refresh walk, else `target unknown` error (→ caller's 502) | `meshread.go:2410-2505` |
| Relay gate | every peer wraps its mux in `RouteViaGate`: header target == self → strip + serve locally; else if unresolvable → refresh walk → else **404 `mesh route target unknown`**; else re-route via own `peerCall` | `meshread.go:2112-2229`; wired `cmd/peer/main.go:477-481` |
| NextHop | `cmd/peer/main.go:289-332`: peer_id hops ride the QUIC carrier (`RoundTripBudget`), URL hops dial HTTP; headers (incl. RouteVia) forwarded verbatim | `cmd/peer/main.go:289-332` |
| Budgets | routed arms use `routedCallBudget` (45s floor) since 369 G2 / 333 | `meshread.go:2969-2980, 3196-3198, 3254-3256` |

### 1.2 Topology (measured, `mesh-views.txt`)

Chain on the test fleet: `deploy (c3e30701) — snake-a (0a5525bd) —
snake-b (dfeba97c) — snake-c (2f0f9b5d) — snake-d (62da33ad)`; test-p1..p5
are direct on deploy. Config (sync_peers): deploy→{test-p1..p5, snake-a};
snake-a→{snake-b, deploy}; snake-b→{snake-a, snake-c}; snake-c→{snake-b,
snake-d}; snake-d→{snake-c}.

- **Deploy view:** snake-b/c/d all `via=snake-a`, reachable, `hist_n=12`.
- **Snake-a view:** direct = {snake-b, deploy}; snake-c and snake-d appear
  **only as `via=c3e30701` (deploy)** — snake-a has *no* direct-config
  edge to snake-c or snake-d (correct per config), and its view shows
  no row reaching snake-d *through snake-c*.
- **Snake-d view:** direct = {snake-c}; everything else `via=snake-c`.

### 1.3 Live measurement (2026-12-22T16:38Z–16:40Z, `direct-vs-routed.md`)

Windows 15m/step6, 1h/step23, 24h/step540. Routed = `POST
/peer/stats/range?peer=<full-64-hex-id>` on deploy `:18080`.

| Arm | snake-a | snake-b | snake-c | snake-d | test-p1 |
|---|---|---|---|---|---|
| Direct (own container / in-container) | 200 (in-cont. via probe2 mesh) | 200 | 200 | **200 all windows** (n=151/157/161; `?peer=<own id>` also 200) | 200 all |
| Routed via deploy | 200 all | **200 all** (44–208ms) | **200 all** (51–235ms) | **502 all windows** (2061/2194/3135ms) | 200 all |
| Routed via snake-a (in-container wget) | — | 200 | 200 | **404** POST + GET | — |
| Hop isolation: RouteVia=snake-d on {a,b,c} (`probe3-hops.txt`) | **404** | 200 | 200 | — | — |
| Hop isolation: guard form ?peer=snake-d on {a,b,c} | **404** | 200 | 200 | — | — |
| Hop isolation: RouteVia=snake-c on snake-a | 200 | — | — | — | — |

Verbatim failures:

```
routed-deploy snake-d POST 15m/1h/24h → 502  {"error":"stats proxy 62da33ad8251e0eeaf0fe2481cdcd0a464328aa8c3d943f79194d83bd995e9f7: 404 Not Found","error_kind":"http"}
routed-deploy snake-d GET legacy      → 502  (same body, 1384ms)
routed-deploy snake-d ?peer=62da33ad (short-id control) → 404 {"error":"peer not in this peer's mesh config"}   ← different error: deploy's own guard. Full-id form PASSES deploy guard, then 502s ⇒ deploy resolved a route and the 404 came from a later hop.
via snake-a (in-container) snake-d POST+GET → HTTP/1.1 404 Not Found   ← failure is AT snake-a, before snake-d
```

Logs (bounded `--since 4h`, `log-greps-targeted.txt`): deploy shows the
*same class on the stacks arm* every poll — `mesh-walk: stacks
peer=62da33ad… budget=45s elapsed=~1.0–1.7s err_kind=http err=stacks
62da33ad…: 404 Not Found` (16:33:14Z–16:39:45Z sample). Snake-a shows
`mesh-walk: expand peer=62da33ad… err=carrier: dial 62da33ad…: No
addressing information available … err_kind=refused` (16:37:44Z) —
snake-a attempting a **direct carrier dial** to snake-d (impossible on
a line topology: no addressing entry). Zero timeout-class lines for
snake-d; probe `err=true` count 0 on deploy/snake-a/snake-d.

### 1.4 Classification — candidates proved / disproved

| Candidate (brief) | Verdict | Evidence |
|---|---|---|
| Route not registered under routed prefix | **DISPROVED as stated** — route IS registered on every peer (`RegisterRange`, `cmd/peer/main.go:400`); snake-d answers its own range handler directly | §1.3 direct arm 200 |
| Query params dropped/rewritten by carrier stream | **DISPROVED** — snake-b/c routed legs carry identical params and return 200 at 44–235ms; failure is a clean 404 status, not a decode/empty-200 | §1.3 |
| Range handler 404s on empty/no-data window | **DISPROVED** — `writeRange` has no 404 path; empty → 200 empty history (`peerstats.go:663-718`); snake-d direct 24h returns n=161 ending now | code + §1.3 |
| Path shape mismatch (peer id vs name) | **DISPROVED for full-id form** — full 64-hex id is what UI/mesh emit and what b/c accept; short-id control fails *differently* (guard 404 at deploy, no refresh) | §1.3 |
| ADR-0055 range params not forwarded | **DISPROVED (not applicable)** — `containers` absent ⇒ field omitted, host arm byte-identical (`types.go:670-688`, `peerstats.go:676-693`); measured direct/routed-b/c bodies align (latest ts identical across arms) | §1.3, code |
| **Next-hop relay has no route to the depth-2 target; mesh view is healthy because rows merge without routes** | **PROVED (root cause, §1.5)** | §1.2 + §1.3 + §1.5 code |

### 1.5 Root cause in code (the exact mechanism)

Request path for snake-d range: deploy `servePost` → guard passes
(Routes[snake-d]=snake-a, learned) → `proxyStatsRangePost` →
`peerCall` routed arm → `NextHop(via=snake-a, RouteVia=snake-d)` →
snake-a's `RouteViaGate` → snake-a must resolve snake-d. **It cannot:**

1. Snake-a's direct config is {snake-b, deploy} — snake-d is neither
   direct nor (per §1.2) present in snake-a's view via snake-c.
2. `RouteViaGate` refreshes routes once (`meshread.go:2136-2163`) —
   but the refresh walk on snake-a produces **no usable
   `Routes[snake-d]` entry**. The walk mechanics, verified in code
   and by the hop-isolation probes (`probe3-hops.txt`,
   `probe4-expand.txt`):
   - **Clone-private Routes (context, sound).** `Handler.serve` /
     `serveExpand` run walks on a `cloneForRequest` clone (fresh
     Routes + cache, `meshread.go:960-989`); the long-lived table is
     repopulated only by `refreshRoutesUncached` →
     `a.aggregate(wctx)` on the long-lived aggregator itself
     (`meshread.go:1927-1975`). That part works — snake-a *does*
     resolve snake-c (via deploy) through it.
   - **Depth-2 frontier fetch fails at the carrier.** The BFS pushes
     merged rows to `nextFrontier` (`meshread.go:1665`) and next
     level calls `fetchMesh(ctx, a.fetcherFor(url, fetch), url, …)`
     (`meshread.go:1404-1420`) where `url` is the merged row's
     **peer_id-only URL** (live fleet reports far peers by peer_id —
     F3-187 comment `meshread.go:1464-1473`). `fetcherFor`
     (`meshread.go:2004-2010`) routes peer_id bases to the
     `CarrierFetcher`, whose `GetMesh` **direct-dials** that peer_id
     (`internal/meshread/meshread.go:449-470`, `carrierRoundTrip` →
     `RoundTripBudget`). Beyond one hop there is no addressing:
     snake-a's log shows it literally — `mesh-walk: expand
     peer=62da33ad… depth=1 … err=carrier: dial 62da33ad…: No
     addressing information available … err_kind=refused`
     (`log-greps-targeted.txt`, 16:37:44Z; the §1.3 expand-peer
     counts show snake-a attempting expands to 54 lines/4h each for
     snake-c, snake-d, test-p1..p5 — all depth-2 identities).
     `fetchMesh` returns nil on error (`meshread.go:2911-2925`), the
     BFS level merges nothing from that frontier, and **`Routes`
     is never written for the depth-2 identity**.
   - **The rows that *do* arrive carry no learnable route either.**
     Snake-b's depth-1 expand (direct frontier, carrier-reachable)
     reports snake-c and snake-d as merged rows with
     `Via=snake-a` (verified live, `probe4-expand.txt`: snake-a's own
     expand view shows `2f0f9b5d 'dfeba97c…'` and
     `62da33ad 'dfeba97c…'` — i.e. through snake-b). On snake-a those
     rows hit `skipRoute := rp.Via == a.Self.PeerID`
     (`meshread.go:1576-1578`): they merge as visible peers via
     deploy's frontier instead, but the `Routes` write is suppressed
     (`meshread.go:1582-1600`, `if !skipRoute`), and the
     already-discovered branch (`meshread.go:1479-1508`) likewise
     `continue`s without writing when `rp.Via` names the caller.
     The comment at `meshread.go:1546-1575` states the intent:
     "Routes stays absent until the caller's own BFS reaches it
     through the correct next hop" — but the BFS reaching it is
     exactly the carrier-dialed frontier fetch above, which cannot
     dial a peer_id two hops away. **The learning half of the
     F3-186/187 bargain never completes.**
   Net effect, measured (`probe3-hops.txt`): snake-a 404s snake-d in
   **both** arms (RouteVia gate form and range-guard form — its
   refresh walk learns nothing), while snake-b (direct-configured
   frontier; snake-c direct on b, snake-d via c resolved through
   b's own walk) and snake-c (snake-d direct) both route snake-d
   fine. Snake-a resolves snake-c only because deploy is a genuine
   frontier whose expand reports snake-c without the skip-route
   suppression (deploy's rows carry `Via=snake-a` ≠ caller). Snake-d
   is the first identity needing a *second* relayed frontier fetch.
3. `RouteViaGate` on snake-a therefore answers honest
   `404 mesh route target unknown` (or the range guard's
   `peer not in this peer's mesh config` on the non-RouteVia arm —
   both are the same "no route" class; the wget arm shows bare
   `404 Not Found` status). Deploy's `proxyStatsRangePost` /**
   `proxyStatsRange` convert any non-200 from the hop into
   `502 stats proxy <id>: 404 Not Found, error_kind:http`
   (`meshread.go:3229-3235, 3290-3296`) — the exact tester-378
   string. The POST→legacy-GET fallback does not help: the GET leg
   404s identically (measured), because the failure is routing, not
   method/shape.
4. **Why mesh `stats_history` is healthy:** rows merge *verbatim*
   from expand responses regardless of route learnability
   (`meshread.go:1443-1448` merge comment; skip-route rows explicitly
   "keep a visible Via … display-only until the BFS below learns a
   real route, or honest 404", `meshread.go:1602-1610`). Display
   health ≠ routability — by design since F3-186/187, but the
   *learning* half of that bargain never completes for depth-2
   targets (the frontier fetch that should teach the route cannot
   dial its peer_id-only URL).
5. **Why snake-b and snake-c work from deploy:** each needs only
   *one* relayed frontier fetch from deploy's walk (deploy → snake-a
   is carrier-reachable; snake-a's depth-1 expand reports b and c
   with learnable attribution). Snake-d needs the *second* relayed
   fetch (deploy → snake-a → snake-c), and from snake-a's seat,
   snake-d needs a frontier fetch to snake-c — a peer_id snake-a
   cannot carrier-dial. The suppression is therefore exactly at
   depth ≥2 identities behind the first relay hop. (Hop isolation,
   `probe3-hops.txt`: snake-b routes snake-d fine — from b, snake-c
   is direct-configured, so b's depth-2 problem is one level shallower
   and its carrier frontier fetch to c succeeds.)

**One-line root cause:** *the BFS's depth-≥2 frontier fetch
carrier-dials peer_id-only URLs it cannot address (and the merged
rows that do arrive carry the reporter's upstream Via, which the
F3 skip-route guard treats as unlearnable) — so `Routes[snake-d]`
is never written on the first relay (snake-a), its gate honestly
404s, and deploy wraps that 404 as the observed 502.*

> **Session-394 healing observation (planner re-measurement, same
> session, after the predecessor draft above was written):** the
> failure is **intermittent, not deterministic**. A later full
> 80-cell matrix rerun (`probe.py` second run, `matrix.tsv` +
> `probe-routed-bff.log` tail) returned snake-d **200 on every
> window** via deploy and via BFF, and 12/12 repeated
> snake-a→snake-d POSTs from inside snake-a returned 200
> (`probe4.log`, 95–173ms). A route entry for snake-d *can*
> therefore be learned on snake-a by some walk ordering; whether
> it survives depends on walk timing/frontier order (the same
> first-report / skip-route machinery — which frontier reports
> snake-d first decides whether `Routes[snake-d]=snake-b` is ever
> written, and nothing re-teaches it once absent except a refresh
> walk that happens to order the frontiers favourably).
> `refreshRoutesUncached` is also best-effort: if all 4
> walk-semaphore slots are busy it returns without walking
> (`meshread.go:1937-1942`), and the gate then honestly 404s.
> Consequences for the coder/tester (do not skip): (a) the §5.1
> unit fixture must be **deterministic** — cold aggregator, the
> adverse frontier order forced — so RED is reproducible, not
> timing-dependent; never assert on live-fleet timing. (b) The
> §5.2 live arms must run **repeatedly** (≥3 full routed rounds
> for snake-d, plus the snake-a in-container arm) and quote every
> round; a single 200 round proves nothing (it is today's
> healed state too). (c) The close criterion (§6) is *no 404 in
> any round*, not *a 200 observed once*. The deterministic code
> defect in §1.5 (skip-route suppression + undialable depth-≥2
> frontier fetch) stands regardless of the ordering that
> sometimes masks it.

### 1.6 Why 369 G2 didn't fix it (guard != route)

369 G2 added refresh-before-404 in `rangePeerResolves`
(`meshread.go:3043-3066`) and `routedCallBudget` in both range
proxies. Both work: deploy's guard now passes for snake-d (proven by
the short-id control differing). But G2 refreshes *deploy's* table —
deploy already knew `Routes[snake-d]=snake-a`. The missing entry is
on **snake-a**, whose own refresh (gate or guard) re-runs the same
walk and re-learns nothing (proved: snake-a 404s snake-d in both
gate and guard form, §1.3 hop isolation). The 369 unit test
(`TestRangeHandlerTransitiveRefreshProxies`, `meshread_test.go:3798`)
models a **depth-1** far peer (one hop beyond a direct head) — it
cannot see a depth-2 suppression. This slice adds the depth-2 case.

---

## 2. Input snapshot (measured 2026-12-22T16:37Z–16:40Z)

- **HEAD** `f541efb` (session 393 close), branch `orchestrator-work`,
  clean tree (planner's only write is this untracked spec).
- **Dev check** (`devcheck.txt`, session start): `peers: 10 checked,
  10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / mesh self
  `c3e30701`, bindir peer `2bc1b56a6bcf6269af5c8884a9fa51d7`
  iroh `d47a05341e8ee0d3f9ad00b53e186ee9`, **EXIT:0**. Snake-d
  `62da33ad reachable` in the 9/9 list.
- **Types pins (must stay byte-identical):** `web/src/api/types.ts`
  md5 `e9bdc75bec2b97b661254d12af33e4f0`; `internal/api/types.go` md5
  `901261d2011c87687f0e257ad7351ec1` (measured this session; note the
  web pin differs from the long-quoted `9f4f00a5…` — container-stats
  381 legitimately regenerated it; coder must quote the *current*
  pin, not the stale one).
- **Fleet shape:** §1.2. Snake-d direct config = {snake-c} only.
- **Failure signature (all windows):** routed snake-d 502
  `stats proxy 62da33ad…: 404 Not Found` / `error_kind:http`,
  1.4–3.1s; direct snake-d 200 in ≤241ms; routed b/c 200.
- **Files read for this spec:** §1.1/§1.5 sources above;
  `WP-7-graph-time-range-spec.md` §§1–6 (G1/G2 definitions, §1.4
  classification superseded by §1.4–1.5 here);
  `WP-7-snaked-hunt-spec.md` (332 budget hunt — distinct defect,
  closed); `WP-7-container-stats-spec.md` + ADR-0055 (additive field,
  unaffected); STATUS rows 332–335, 368–379, 393; `HANDOVER.md`;
  `.agents/orchestrator.md` planner contract; `AGENTS.md`.
- **Not measured (honest):** browser pixels (planner takes none —
  tester owns §5.2 screenshots); whether *stacks* to snake-d also
  404s at snake-a's gate for the same reason is inferred from the
  deploy log lines (`stacks … 404 Not Found`, §1.3) — the fix in §3
  is in the shared route-learning path, so §5.2 measures stacks too;
  multi-relay latency for the repaired path (tester quotes it).

**Fence deviation, stated up front (AGENTS.md: surface, don't
smuggle):** the brief expected a fix "in proxy forwarding, target
handler, or both". Measurement proves **neither**: the target
handler is healthy and the forwarding (NextHop/RouteViaGate/
peerCall) is faithful — the defect is upstream, in **route learning
inside `aggregate()`** (`internal/meshread/meshread.go`). §3
therefore specs internal learning fixes only (~tens of lines, one
file + tests). No wire/snapshot/response change, no ADR (§3.4).

---

## 3. Decision

### 3.1 Fix A (primary) — route depth-≥2 frontier fetches through the next hop instead of direct-dialing

`fetchMesh` for a merged-row frontier (`meshread.go:1404-1420` →
`fetcherFor` → `CarrierFetcher.GetMesh`) direct-dials the row's
peer_id-only URL. For a frontier two genuine hops away there is no
addressing, the dial fails (`No addressing information`, snake-a log),
the level merges nothing, and `Routes` for that identity is never
written (§1.5). The fix: when the frontier URL is a bare peer_id that
is **not direct-configured** on this caller, fetch its expand *via
the recorded next hop* — i.e. through `peerCall`'s existing routed arm
(RouteVia header + NextHop recursion, `meshread.go:2410-2505` /
`cmd/peer/main.go:289-332`) — using the frontier row's own `Via`
(the hop that reported it, stamped at merge time as `rowVia`,
`meshread.go:1576-1610`) as the next hop. The receiving relay's
`RouteViaGate` then expands the genuine frontier and relays the rows
back; the caller's BFS merges them and writes
`Routes[cand]=via` through the existing non-skip path.

Planner pins semantics, coder pins the diff:

- Applies only when `fetchMesh`'s base `IsPeerID` and the base is not
  in `PeerListURLs()` (direct frontiers keep today's direct carrier
  dial byte-for-byte).
- Next hop = the merged row's `Via` at the time it entered
  `nextFrontier`; if that Via is empty/unresolvable, degrade to
  today's behaviour (nil mesh — honest, never an arbitrary dial).
- Loop/hop guards unchanged (`peerCall` Via trail + MaxRouteHops,
  `meshread.go:2419-2431`): a cyclic attribution dies as a loop
  error, never spins. SSRF guard unchanged: unknown after refresh
  still 404s at the gate/guard.
- Budgets: routed frontier fetches ride `fetchTimeout` routing
  (`meshread.go:2926+`) as today — no budget change in this slice.

### 3.2 Fix B (secondary, belt) — learn Routes from skip-route merged rows when the frontier is relay-reachable

Today a `skipRoute` row (`rp.Via == caller`, `meshread.go:1576-1578`)
merges display-only and the already-discovered branch
(`meshread.go:1479-1508`) likewise writes no Routes entry. Even with
Fix A landing, rows arriving *through a relayed frontier fetch* may
still carry the reporter's upstream Via == caller and be suppressed.
Belt fix: when such a row's frontier (`via`) is itself resolved
(direct-configured or in Routes), record `Routes[rp.PeerID]=via` /
`Routes[rp.URL]=via` instead of suppressing — `via` demonstrably just
reported the row, so `via` can reach it. Keep the F3-186 self-route
guard (`rp` is caller, or `via` is caller → never learn) untouched;
keep first-report-wins dedupe, but allow a later frontier to fill an
*absent* Routes entry. If the §5.1 depth-2 RED fixture proves A alone
sufficient on the live-shaped chain, B is **not** implemented
(smallest sustainable change wins) — coder quotes the RED→GREEN
evidence either way. Same file, same function family — no extra fence.

### 3.3 What is explicitly NOT changed

- No target-handler change (`internal/peerstats/**` untouched):
  snake-d's handler is proved healthy (§1.3 direct arm).
- No portfolio change to `proxyStatsRangePost`/`proxyStatsRange`
  fallback semantics, budgets, or error shapes (502-wrap is honest;
  G2 already wired budgets in 369).
- No `RouteViaGate`/`peerCall` guard weakening: loop guards, hop
  cap, SSRF unknown→404 all stay (ADR 0022/0046). A wrongly-learned
  route must still die as loop/unknown, never spin or dial arbitrary.
- No UI change, no BFF change, no types regen (`types.ts` pin above
  must stay byte-identical; `gen:check` clean).
- No `cloneForRequest` cache/Routes privacy change (the F3-187
  fresh-cache lesson stands; Fix A/B work within it by making the
  *long-lived* refresh walk actually learn).

### 3.4 ADR verdict — explicit: **NO ADR**

Wire taxonomy (accepted WP-7 baseline): snapshot wire, sync wire,
response shapes — **all untouched**. No new endpoint/param/field;
`since/until/step/containers` body shape, `PeerStatsResponse`, proxy
paths and error shapes are exactly today's. ADR-0046 already decided
next-hop routing semantics ("merged rows carry Via so data requests
can use the next hop", `meshread.go:1443-1448`); this slice makes
route learning honour that decision at depth ≥2. ADR-0055 is
unaffected (additive field, absent ⇒ byte-identical).

**STOP gate:** if implementation finds it needs any new
endpoint/param/field, snapshot/sync change, or guard weakening,
STOP — that is an operator-gated ADR packet (AGENTS.md §7), out of
this slice, and the hunt reopens with this spec's §1.5 as inventory.

### 3.5 Alternatives considered

- **Target-handler fix (register range under a routed prefix /
  200-on-empty):** rejected — disproved §1.4; handler already
  registered and 200s empty windows. Would not fix the stacks 404s.
- **Proxy-forwarding tweak (e.g. deploy dials snake-d directly /
  retries via another hop):** rejected — deploy has no addressing to
  snake-d either (carrier `No addressing information`, snake-a log
  line); retrying the same hop reproduces the 404. The missing fact
  is a route entry on snake-a, not a forwarding choice on deploy.
- **UI special-case (fetch snake-d range via snake-c's URL / accept
  fallback permanently):** rejected — papers over a routing fault
  that also breaks stacks to snake-d (§1.3 logs); violates mesh-first
  contract (peers are peers; the relay must relay).
- **Config change (add snake-c as direct sync peer of snake-a):**
  rejected — changes fleet topology to hide a learning defect;
  breaks on any other depth-2 chain; config is operator state, not
  a code fix. (Noted for the operator packet: *no* config change is
  needed or proposed.)
- **Remove known-set seeding / disable the skip-route guard
  wholesale:** rejected — known-set is the ADR-0033 payload bound
  (session-134 blowup lesson) and the F3 guards exist to prevent
  2-cycle route learning (`meshread.go:1546-1575`); Fixes A/B keep
  both and repair only the dial/skip suppression proved in §1.5.

---

## 4. Scope fence

**IN (exact files, verified to exist and to own the cited lines):**

- `internal/meshread/meshread.go` — Fix A (depth-≥2 frontier fetch
  via next hop, `fetchMesh`/`fetcherFor` call path ~1404–1420 +
  `CarrierFetcher.GetMesh` ~449–470 region) and, only if the §5.1
  depth-2 test proves it necessary, Fix B (skip-route Routes
  learning, BFS merge ~1479–1610). No other function in the file
  changes semantics.
- `internal/meshread/meshread_test.go` — depth-2 regression tests
  beside `TestRangeHandlerTransitiveRefreshProxies` (:3798):
  (a) RED-first fixture shaped like the live chain
  (head→mid→far→deepest, deepest reachable only through a relayed
  frontier fetch — its peer_id-only URL direct-dials nowhere from
  head) asserting `Routes[deepest]` learned and end-to-end routed
  range POST 200 through two relays;
  (b) still-unknown peer still 404s after refresh (existing SSRF
  assertions at :3848-3855 stay green, unchanged);
  (c) self-route never learned (F3-186 guard test stays green).

**OUT (must not be touched):**

- `internal/peerstats/**`, `internal/statsdb/**`, `internal/api/**`
  (types pin `901261d2…` + openapi unchanged), `internal/snapshot/**`,
  carrier/stream, `cmd/peer/main.go` (wiring proved correct §1.1).
- `web/**` entirely (no UI/BFF/types change; `types.ts` md5
  `e9bdc75b…` pinned), `scripts/**`, compose files,
  `tests/baselines/**` (tester writes hers per §5.2).
- Any fleet container/image during coding (Tier-1 `refresh-go` is
  the tester's, §5.2).
- Fleet *config* (sync_peers) — no topology change (§3.5).

Smallest-change guard: if a landing spot above turns out to need a
file outside IN, stop and escalate to PM rather than widening scope.

---

## 5. Acceptance proof

Coder proves in code; tester proves live. Slice closes only on
tester PASS **and** operator visual sign-off (§0 demo proof — the
graph line must be *seen* whole).

### 5.1 Unit proof (coder, Layer 1 must be 6/0)

- **RED-first depth-2 fixture:** chain A(head, direct) → B → C → D
  mirroring §1.5 exactly: D reported to A only inside C's rows with
  peer_id-only URLs, C not direct-configured on A (so `fetcherFor`
  carrier-dials C's peer_id and fails with no-addressing — fake
  fetcher must reproduce the *failure*, not a canned success).
  Assert today's code fails: `Routes[D]` absent after refresh;
  routed range POST to D via A returns 404/502. Then GREEN with the
  fix: `Routes[D]` learned (via relayed frontier fetch, Fix A; B
  only if the fixture proves it needed), POST 200 with body, GET
  parity 200.
- **Two-relay end-to-end (in-test):** RangeHandler on A → NextHop to
  B → B's RouteViaGate → B's peerCall → C … → D's handler returns the
  body. (Fake-fetcher or httptest chain; offline, no fleet.)
- **Guards intact:** still-unknown peer after refresh → 404, never
  dialed (existing :3848 assertions); self-route (`rp`=caller) never
  learned; loop-trail peerCall still rejects cycles (existing
  carrierproxy/next-hop tests green).
- **No-regression:** existing range suite (:715–930, :1160, :3798,
  :3859), stacks proxy suite, full `internal/meshread` package +
  `-race` clean (sole known carrierproxy waiver precedent — quote
  honestly if it fires; do not claim clean if not).
- **Fence:** `git diff --stat` = §4 IN files only; types md5s above
  unchanged; `gen:check` clean (no web change, so trivially — quote it).

### 5.2 Tester live proof (Tier 1, dev host only)

`scripts/dev refresh-go`; verify `scripts/dev check` EXIT:0 (10 fresh,
bindir hash quoted — must differ from `2bc1b56a…` pre-fix) before probes.
CDP browser at 1920px, Peers page, plus curl arms (quoted verbatim):

1. **Routed curl arms (the §1.3 table, rerun ≥3 rounds):** deploy
   `POST /peer/stats/range?peer=62da33ad…` at 15m/1h/24h → **200 in
   every round** (the §1.5 healing note: a single 200 round is
   today's healthy-looking state too and proves nothing — quote
   every round; any 502 in any round = FAIL),
   quote `history_n` + span first/last (24h must end ≈now, G1 tail);
   GET-legacy parity 200. Controls unchanged: snake-a/b/c/test-p1
   routed 200 all windows. Snake-d-via-snake-a in-container arm →
   200 in every round (≥12 repeats, mirroring planner `probe4`).
2. **Stacks spot-check:** deploy stacks poll for snake-d — quote the
   `mesh-walk: stacks peer=62da33ad…` log line (reachable, no
   `404 Not Found`) over ≥2 polls post-warmup. (Same-class proof;
   stacks UI behaviour itself is not this slice's gate.)
3. **Graph pixels:** Peers page at default 24h — screenshot; quote
   caption verbatim (must **not** name snake-d as short-history;
   absence of the fallback label for snake-d is the PASS condition,
   presence = FAIL with the label quoted). Legend includes snake-d
   with a full-width line (≥2 distinct colours/panel method per
   365/366). Screenshot at 1h preset too.
4. **Request honesty:** range-POST count per preset change ≤10
   (`?peer=` keys listed in CDP network), zero extra range POSTs
   across ≥2 poll cycles with no clicks (timerange §5.2.5 carried).
5. **Logs:** bounded `--since` greps on deploy/snake-a/snake-d —
   zero `stats proxy 62da33ad…: 404` / `stacks 62da33ad…: 404` lines
   in the post-warmup window (warmup window discarded honestly and
   labelled, per 335 precedent).

Before/after PNGs under `/tmp/wp7-evidence/` (tester dir);
**operator visual sign-off required** (present default-24h + 1h set).
Baselines only on sign-off (scribe step, per 367/379 precedent).

### 5.3 Gates (every run quoted)

`scripts/test.sh --fast` Layer 1 **6/0**; `gen:check` clean with
`types.ts` md5 `e9bdc75b…` unchanged; `scripts/dev check` EXIT:0;
fence = §4 IN files only (`git diff --stat` quoted); no push/tag/
release (push stays operator-gated).

---

## 6. Contract with the next slice + OPENs carried

After this slice, the next worker may assume:

- Routed range (and, by the shared learning path, routed stacks)
  reach hosts at any depth the BFS can *see*, because merged rows
  now teach `Routes[cand]=genuine-frontier` at depth ≥2 — mesh-view
  health and routability agree.
- The carried **"snake-d stats/range 502 hunt" (reopened 379) is
  CLOSED** per §5.2 (routed arms 200 all windows **in ≥3 rounds,
  zero 404s in any round** + stacks spot-check + no fallback
  label). Criterion quoted in the close row; neither half alone
  closes it (unit GREEN without live 200s = not closed; live 200s
  without the deterministic depth-2 unit = not closed; one lucky
  healed round = not closed — §1.5 healing note).
- Timerange G2 (369) stands as-is: guard-refresh + routed budgets
  were correct and necessary; this slice repairs the learning half
  G2's refresh depends on. Graph time-range (368–379) stays CLOSED
  PASS-WITH-DEVIATION → deviation resolved here, recorded at close.

**OPENs carried (unchanged unless noted):** synthesised-offline
amendment (341); ls-cap margin watch (341); warmup watch (335);
buildPerHostGraph leftover cleanup (357); roster wording;
walk-semaphore; dev-check frozen-annotation cleanup; mesh-gating
candidate; `handler.go:228` comment; generator-comment +
gen-wiring candidates; detail-view 30d/90d/1y truncation candidate;
perf headless-target deviation watch + hundreds-scale live proof
synthetic-only (393); Layer1-misses-tsc-b gate hole (385/393);
preserved-old-mtime (by design); D6 skew (by design/unmeasured);
Save&Deploy accepted-as-is. **Removed:** snake-d stats/range 502
hunt (closed per above, pending tester live confirmation).

Next: coder per §5.1 (RED depth-2 fixture first, quote it), tester
per §5.2 (Tier-1 routed arms vs controls, verbatim). Push/tag/release
remain operator-gated.
