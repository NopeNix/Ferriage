# WP-7 — Graph time-range control: combined graph shows a chosen window, default last 24h (planner spec, session 368)

> Planner, read-only. Evidence: `/tmp/wp7-evidence/timerange-planner/`
> (`01-code-grep.txt`, `02-meshread-proxy.txt`, `03-sampler-range.txt`,
> `04-statsdb.txt`, `05-presets.txt`, `06-detail-presets.txt`,
> `07-client-bff.txt`, `08-bff.txt`, `09-combined.tsx`,
> `10-peerlist-wiring.txt`, `11-ux-url.txt`, `12-persist-meshhist.txt`,
> `13-ux-peerurls.txt`, `14-live-probes.txt`, `15-resolve.txt`,
> `16-routes.txt`, `17-prior-snaked.txt`, `18-probes2.txt`,
> `19-routes-assign.txt`, `20-aggregate-cache.txt`, `21-timeout-err.txt`,
> `22-final-state.txt`, `23-input-tests.txt`, `24-probe-counts.txt`,
> plus the two probe scripts). Measurements 2026-12-21T15:33:12Z–15:34:45Z
> at HEAD `d671070`. No product edits, no fleet changes, no screenshots
> (planner measurement only). Live probes: **16 range POSTs + 1 mesh GET**
> total (quoted per-probe in §1.3) — self received extra isolation probes
> in batch 2 to classify the truncation mechanism (§1.4); all probes are
> read-only POSTs the UI itself uses, each ≤137 ms except routed 404s.

Prior slices this spec builds on: WP-7 UI version-skew (342–367, CLOSED,
operator sign-off "that looks good!"), combined graph lineage
359–366 (intersection window, bounded self source, LOAD panel).
Carried OPENs relevant here: "snake-d stats/range 502 hunt candidate"
(STATUS 348/367) — **absorbed/reframed by §1.4 + §3.5 G2** (measured
2026-12-21 as 404-no-route at the reporting peer, not a routed 502;
the 502 form reproduced in tester-348 evidence is the same failure
class one hop further on). Everything else carried stays carried (§6).

---

## 0. Operator Packet (plain language — first, per PM v2)

**What you'll see:** Above the all-hosts graph, a small row of time
buttons — **15m · 1h · 6h · 24h · 7d · Custom** — and the graph now
opens showing the **last 24 hours** instead of the last few minutes.
One click changes every panel (CPU, memory, disk IO, network, and
the load panel's trailing minutes) to that window for every host at
once. **Custom** lets you type a start and an end date/time and see
exactly that slice. The graph's caption always states the window
it is actually showing.

**How you'll judge it (demo proof):** Real-browser pictures at full
size (1920px): (1) the page as it opens — caption and axis spanning
about 24 hours, all ten hosts present including this peer; (2) after
one click on 1h — axis visibly ~1 hour; (3) a custom window (about
6 hours ending earlier) — axis matches what was typed. Your eyes-on
approval is required before this counts as done. Nobody marks it
finished on code alone.

**If it breaks:** Choosing a window that can't be loaded keeps the
graph exactly as it was and says so in plain words ("couldn't load
that window — still showing the previous one"); it never blanks the
graph or invents older history. If one host (today: the far snake
hosts) can't serve a long window, its line shows only its short
recent window at the right edge and the caption names it (e.g.
"snake-d: short history only") — the other hosts' 24h lines are
unaffected. Nothing about stacks, syncing, or the per-host detail
view changes.

**Tradeoff:** Longer windows necessarily show fewer points per line
(the graph caps each host at ~160 points, so 7 days is a coarse
trend line, not minute detail — the per-host detail view keeps its
fine-grained ranges). One host at a time loads its window only when
you change it — the page does not re-fetch ten long windows every
poll tick. Fixing the two underlying faults this measurement found
(history service returning the wrong end of a long window, and far
hosts being refused) is included below; the alternative of papering
over them in the screen would multiply requests and still show
wrong-end data.

**My call:** Default last 24h for the combined graph only; presets
15m/1h/6h/24h/7d reused from the detail view's existing set; Custom
with two date/time boxes, honest validation, and a 7-day maximum;
per-host fallback to short recent history with a named label.
Sustainable default per PRODUCT.md (quality > speed, reversible).

**Reversible?** Yes, cheaply: the control is presentation state;
reverting the screen change restores today's last-minutes graph.
The two small service-side fixes (§3.5) only make the existing
history answers match their documented window — reverting them
restores today's truncation/refusal behaviour, nothing stored on
disk changes format.

---

## 1. Why — measured inventory

### 1.1 Endpoint anatomy (code, verbatim file:line)

| Layer | Fact | Source |
|---|---|---|
| Request type | `PeerStatsRangeRequest{Since, Until string; Step int64}` — filter rides in the POST **body** (ADR 0033); empty = unbounded; step = minimum resolution seconds | `internal/api/types.go:642-654`; mirror `web/src/api/types.ts:640` |
| Sample fields | `ts, cpu_percent, mem_used_bytes, mem_total_bytes, disk_used_bytes, disk_total_bytes, net_rx_bytes, net_tx_bytes, disk_read_bytes, disk_write_bytes, containers, load1, uptime_sec, docker_ok, hostname?` — cumulative counters for net/disk (rates derived client-side) | `internal/api/types.go:606-631` (`PeerStatsSample`); `web/src/api/types.ts:577` |
| Response | `PeerStatsResponse{Latest, History[]}` (no truncation flag, no total count) | `internal/api/types.go:633-639`; `web/src/api/types.ts:635` |
| Self handler | POST decodes body ≤1 MiB → `parseUnix` (RFC3339 or unix seconds, invalid → 0/open) → `writeRange(since, until, step)` → `Sampler.Range(..., limit=0)` | `internal/peerstats/peerstats.go:505-527, 493-503, 544-557`; route owner note `:469-473` |
| Store query | `Sampler.Range` delegates to `Store.Query` when a store exists, else filters the 60-entry ring (step ignored on ring path) | `internal/peerstats/peerstats.go:184-186, 111-118` |
| **Store semantics (fault F1)** | `Query`: `limit≤0 → DefaultLimit=10_000`; `queryRaw` = `ORDER BY ts ASC LIMIT ?` then `thin(rows, stepSec)` **after** the limit. Wide windows therefore return the **oldest** 10 000 raw rows thinned — the tail of the window is silently dropped. `MaxLimit=50_000` | `internal/statsdb/statsdb.go:188-210, 211-213, 216-235` (measured live §1.3) |
| Store tiers | Raw 5 s <24 h; then 10 s (<2 d), 20 s (<7 d), 60 s (<14 d), 5 m (<30 d), 30 m (<6 mo), 60 m; retention 2 y. Thinning = gauge mean / counter last-in-bucket / containers max; buckets epoch-aligned to `step` | `internal/statsdb/statsdb.go:40-72, 181-187, 275-310` (`thin`) |
| Sampling cadence | 5 s ticks; ring 60 ≈ 5 min | `internal/peerstats/peerstats.go:5-16, 35-44` |
| Mesh proxy (remote) | `RangeHandler.servePost`: `?peer=` routing key only; self (URL or PeerID match, or no key) served locally; configured-peers-only SSRF guard, else `ResolveTarget`; `proxyStatsRangePost` forwards POST to owner, 404/405 → legacy GET `/peer/stats?...`; proxy errors are **502** `{error,error_kind}` via `writeRangeErr` | `internal/meshread/meshread.go:3107-3168, 3169-3221, 3278-3282` |
| **Proxy guard (fault F2)** | `servePost`'s guard does `PeerListURLs` → `ResolveTarget` → **404 `peer not in this peer's mesh config` with no route refresh**. The routed gate (`RouteViaGate`, ~2135-2156) and `peerCall` (~2455-2485) both call `refreshRoutesForTarget` (full walk, total-walk budget) before refusing — RangeHandler is the odd one out. Proxy timeouts use bare `agg.Timeout` (10 s), not `routedCallBudget` (the 332-hunt fix wired at 4 other sites) | `internal/meshread/meshread.go:3148-3166` vs `2135-2156, 2455-2485, 2969-2980, 47` |
| Routes | `ResolveTarget`: direct list first, else `Routes[peer]` (learned during Aggregate BFS; snake-b/c/d learn `via=snake-a` on the dev peer). Aggregate cache TTL 30 s. Routes are learned, never cleared wholesale in the paths read | `internal/meshread/meshread.go:1882-1908, 1589-1600, 999-1005` |
| BFF | Auth-off dev BFF blind-proxies `/api/*` → peer (`proxyApi`, body streamed for POST-reads); no range-specific code. UI client: `peerStatsRange(since,until,step)` self, `peerStatsRangeProxy(peer,...)` remote — both POST JSON body + `?peer=` key, throw `"/peer/stats/range: <status> <error>"` | `web/bff/index.mjs:182-205, 285-291`; `web/src/api/client.ts:158-192` |
| Audit | `/peer/stats/range` is audit-exempt (read-only POST precedent, ADR 0033) — no new exemption needed | `internal/audit/middleware.go:161` |

### 1.2 Detail-view presets (the precedent to mirror, quoted)

`web/src/nav/statsCharts.tsx:135-151`:

```ts
export const RANGE_PRESETS = [
  { id: "15m", label: "15m", spanSec: 15*60,        stepSec: 5 },
  { id: "1h",  label: "1h",  spanSec: 60*60,        stepSec: 10 },
  { id: "6h",  label: "6h",  spanSec: 6*60*60,      stepSec: 60 },
  { id: "24h", label: "24h", spanSec: 24*60*60,     stepSec: 300 },
  { id: "7d",  label: "7d",  spanSec: 7*24*60*60,   stepSec: 900 },
  { id: "30d", label: "30d", spanSec: 30*24*60*60,  stepSec: 3600 },
  { id: "90d", label: "90d", spanSec: 90*24*60*60,  stepSec: 3600 },
  { id: "1y",  label: "1y",  spanSec: 365*24*60*60, stepSec: 86400 },
];
export function presetArgs(id) { // since = now − spanSec (ISO), step = stepSec
```

Detail fetch (`PeerDetail`, `web/src/nav/PeerList.tsx:573, 581-597`):
`useState("1h")` (default **1h** in detail), `api.peerStatsRange(since, undefined, step)`
for self / `peerStatsRangeProxy(raw.url, ...)` remote, on error
`rangeError` shown + `rangeHistory=[]` → charts fall back to
`row.history` (mesh `stats_history`). Preset buttons:
`PeerList.tsx:656-672` — `inline-flex h-9 … rounded-lg bg-muted p-1`
group, buttons `h-7 px-2.5 text-xs`, active
`bg-background text-foreground shadow`. **Note:** detail steps target
≤~600 points — the combined graph's ≤160/host cap wants its own step
math (§3.3), reusing the preset *spans* read-only.

### 1.3 Live probes (2026-12-21T15:34:06Z–15:34:29Z, read-only POSTs)

Fleet context (one mesh GET): self `c3e30701…`; direct peers
test-p1..p5 + snake-a carry 60-sample `stats_history`
(15:28:53–15:33:51Z); snake-b/c/d are **transitive** (`via=snake-a`,
depth 1) with 12 samples (15:32:53–15:33:50Z). All reachable.

| # | Probe | Result (verbatim shape) |
|---|---|---|
| 1 | self direct `:18080` 24h, `step=540` | **200, 133 ms, 39 308 B, n=95, span 2026-12-20T15:27:00Z..2026-12-21T**05:33:00Z** — ends ~10 h ago, not now** |
| 2 | self direct 24h, detail step `300` | 200, 101 ms, 69 412 B, n=169, ends 2026-12-21T05:40:00Z (same truncated tail) |
| 3 | test-p1 via BFF `:8435` UI path, 24h step540 | 200, 116 ms, 39 541 B, n=95, same 05:33Z end |
| 4 | snake-a via BFF, 24h step540 | 200, 137 ms, 39 652 B, n=95, same 05:33Z end |
| 5 | snake-d via BFF, 24h step540 ×2 | **404, 3 ms / 4 ms, 48 B, `{"error":"peer not in this peer's mesh config"}`** — attempts 1 and 2 identical |
| 6 | self direct 7d, `step=3780` (to-160) | 200, 104 ms, 22 512 B, n=54, span 2026-12-14T15:18Z..2026-12-16T22:57Z — **ends 4.7 d before now** |
| 7 | self direct unbounded `{}` (363 re-verify) | 200, 137 ms, 4 017 864 B, n=10000, 2026-11-29T19:25Z..2026-12-13T00:00Z — 363's claim re-verified (363 measured end 2026-12-12T22:24Z; same oldest-10000 truncation, end moved with the day boundary) |
| 8 | snake-b via BFF 24h step540 | 404, 10 ms, `peer not in this peer's mesh config` |
| 9 | snake-c via BFF 24h step540 | 404, 4 ms, same |
| 10 | snake-d via BFF 24h step540 (batch 2) | 404, 2 ms, same |
| 11 | snake-d via BFF **1h** step10 | 404, 3 ms, same — **window size irrelevant; it is routing, not range** |
| 12 | self direct 2h step5 (tail-fresh control) | 200, 21 ms, 561 641 B, n=1440, ends **2026-12-21T15:34:25Z (fresh)** — windows ≤10 000 raw rows return the true tail |
| 13 | self direct 24h step540 + `until=now` | 200, 102 ms, identical n=95 / 05:33Z end — `until` does not rescue the truncation |
| 14 | self direct custom past (now−90m .. now−30m) step60 | 200, 7 ms, 25 320 B, n=61, exact requested span — custom windows inside the raw-cap work today |
| 15 | self direct 7d detail step900 | 200, 82 ms, 91 436 B, n=223, ends 2026-12-16T23:00Z — same truncation at finer step |

Probe count honesty: batches 1–2 = 15 range POSTs + 1 mesh GET
(this table) + unbounded re-verify inside batch 1 = **16 range POSTs**.
Batch 2 (rows 8–15) exists because batch 1's shape (200-but-stale +
snake-d 404) contradicted the brief's assumptions and needed
isolation (tail-fresh control row 12, until-control row 13,
transitive-scope rows 8–10). No other live calls were made.

### 1.4 Classification (the three questions)

**(a) Is a 24h default feasible from the existing endpoint today?
No — not honestly.** The endpoint *shape* is sufficient (since/until/step
in body, per-peer store, routed proxy), but fault **F1** (`ORDER BY ts ASC
LIMIT 10000` applied **before** thinning, `statsdb.go:198+211`) makes
any window with >10 000 raw rows return its **oldest** slice: a 24h
request at 5 s cadence (17 280 raw rows) ends ~10 h ago (rows 1–4, 13)
and a 7d request ends days ago (rows 6, 15). The detail view's own
24h/7d presets are silently wrong the same way today — the combined
graph would surface it immediately (axis ending yesterday-morning).
Windows ≤ ~13.9 h at raw cadence (rows 12, 14) are unaffected.
**Fix is internal to `Store.Query` (§3.5 G1): thin-cover the whole
window, then cap.** No wire, param, or response change.

**(b) snake-d scope: all windows, all transitive peers — and 404, not 502.**
Via the BFF/UI path, range for **snake-b, snake-c and snake-d all fail
404 `peer not in this peer's mesh config`** at every window tried
(24h and 1h, rows 5, 8–11). Cause (code): the dev peer's direct list
holds only test-p1..p5 + snake-a (`mesh.self.sync_peers`, 6 ids);
b/c/d arrive transitively via snake-a. `RangeHandler.servePost`
refuses them because `ResolveTarget` found no route **at that instant**
and — unlike `RouteViaGate`/`peerCall` — it never refreshes routes
before refusing (`meshread.go:3148-3166` vs `2135-2156`). Whether the
route table was cold or the learned route was dropped between polls,
the handler's missing-refresh is the defect class; the 502 form in
tester-348 (`/peer/stats/range: 502 stats proxy 62da33ad…: 502 Bad
Gateway`, detail view on snake-d) is what happens when the guard
*does* pass and the routed leg then dies under the bare 10 s timeout
(`proxyStatsRangePost` never got the 332 `routedCallBudget` wiring).
Detail fallback today: range error → `row.history` (12 samples ≈ 1 min
for snake-d) — charts render a right-edge tick, honestly labelled only
by the red error line. **Graph fallback design (§3.4) therefore treats
range-failure as a per-host condition with a named label, and §3.5 G2
fixes guard-refresh + routed budget so transitive hosts serve ranges
like direct ones.** Post-G2 expectation: b/c/d range via snake-a;
tester must quote whatever actually happens (§5.2).

**(c) Perf / request policy.** Direct-peer 24h range ≈ **100–140 ms,
≈40 KB** at to-160 step (rows 1–4); 7d self ≈ 82–104 ms. A full-graph
range change = **≤10 concurrent POSTs** (1 self + 9 peers; routed hops
add snake-a relay latency, budgeted by G2). Today the graph fetches
**zero** range requests (mesh `stats_history` only: direct 60 pts ≈
5 min, transitive 12 pts ≈ 1 min — `HistoryCap=60`/`nestedHistoryCap=12`,
`meshread.go:111-121, 2634-2637`). Policy (§3.4): fetch ranges **only**
on mount-with-default and on explicit range change (plus once for a
newly-appeared peer); **never on poll ticks** — the existing mesh/self
polls (SSE `peerstats` + 15 s safety net for self,
`PeerList.tsx:819-820`; mesh via `stacks` topic, 60 s default safety
net `useLiveTopic.ts:33,62`) keep refreshing per-host *rows/sparklines*
exactly as today, while range series stay frozen at fetch time under
an honest "window … · fetched …" caption. Expected steady-state range
traffic: **0 requests/poll**, vs today's 0 — range cost is paid only
per operator action plus once per page load.

### 1.5 Current graph path (where range state must live)

- `PeerList` owns everything today: mesh query (`api.peerMesh()` via
  `useLiveTopic("stacks", load)`, `:819`), self stats poll
  (`loadSelfStats` → bounded `presetArgs("15m")` since/step, `:801-818`,
  session 363), `buildRows` maps mesh rows → `history` (selfHist /
  `p.stats_history ?? []`, `:71-110`), and
  `combinedPeers = rows.map(...)` (`:837-840`) feeds
  `<CombinedHostsGraph peers={combinedPeers}/>` (`:900`). The graph
  component is pure prep + render: intersection window
  `[maxFirst, maxLast]` + disjoint fallback, rates on own series,
  carry-in anchor, decimation ≤160/host, in-window carry-forward
  (`CombinedHostsGraph.tsx:138-211`); header span from computed
  bounds (`:285-296, 317-325`); LOAD panel trailing sub-window
  1m/5m/10m (`:86-98, 349-372`, default 5m).
- **Consequence:** range *fetching* cannot live inside
  `CombinedHostsGraph` without a second data source; it belongs in
  `PeerList` beside `loadSelfStats` (api client, rows, urls all there),
  passing series + frame + fallback meta down. The selector UI can
  render inside the graph block header (top of `CombinedHostsGraph`)
  as a controlled component (`value`/`onChange` props) — presentation
  in the graph file, state/fetches in `PeerList`.
- **Intersection warning:** today's intersection window collapses to
  the shortest host's span (363's fix for 12-pt snakes). With a
  selected 24h frame, a fallback host carrying only ~1 min would
  re-collapse the axis if intersection included it. §3.4 therefore
  frames the axis by the **selected window**, with per-host lines
  confined to their served spans (existing carry semantics).

### 1.6 UX inventory

- Preset buttons: detail group (`PeerList.tsx:656-672`, quoted §1.2)
  and LOAD mini-buttons (`CombinedHostsGraph.tsx:352-356`,
  `rounded px-2 py-0.5 text-xs`, active `bg-accent font-medium`) —
  two precedents; the graph selector mirrors the **detail** style
  (it's the same control semantics: time range).
- **No datetime input exists anywhere in `web/src`** (grep
  `datetime-local|type="date"|datetime` = zero hits). No date-picker
  component in the app. Honest default: native
  `<input type="datetime-local">` (shadcn `Input` exists at
  `web/src/components/ui/input.tsx`), values interpreted as local
  time, converted to ISO UTC for the API.
- URL state: hash routing is page-level only (`web/src/nav/
  persistence.ts:38,74-78`: `#/<leaf>`, localStorage leaf/sections).
  Detail preset is ephemeral `useState` (`PeerList.tsx:573`). No
  query-param UI state anywhere (ADR 0033: query = routing only).
- Layout space: graph header line (`CombinedHostsGraph.tsx:317-325`)
  is a single `<p>` — selector row sits directly under it, above the
  panels/legend flex row; nothing else on the page moves.

---

## 2. Input snapshot (measured 2026-12-21T15:33Z–15:34Z)

- **HEAD** `d671070` (session 367 close), branch `orchestrator-work`,
  ahead 23, clean tree. Expected per brief ✓.
- **Dev check** (run at close, `22-final-state.txt`): `peers: 10 checked,
  10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / **EXIT:0**,
  bindir `9615cbdf3fd7b5ef743262e6bec01ef2`. Host load at 15:34Z:
  5.83/6.79/9.67 falling post-15:13Z remediation (367 fan note).
- **Types pin:** `web/src/api/types.ts` md5 `9f4f00a5c3241b694fbfc5af09bb3944`
  (324–327 settlement; must stay byte-identical — §3.5 needs no regen).
- **Fleet shape for range calls:** self direct list = test-p1..p5 +
  snake-a (6); snake-b/c/d transitive via snake-a (12-pt mesh history).
  UI labels: name-first (hostname today), self = `ai` (this peer).
- **Graph today:** mesh `stats_history` (60 direct / 12 transitive) +
  self bounded-15m poll (~180 pts); intersection window ≈ last
  57–63 s live (tester-364); LOAD panel default last-5m trailing.
- **363 re-verification:** unbounded `peerStatsRange()` = 10 000 pts
  ending 2026-12-13T00:00Z (stale) ✓ root cause stands; bounded
  detail params fresh ✓ (row 12: latest 15:34:25Z at probe time).
- **Files read for this spec:** §1.1/§1.2/§1.5/§1.6 sources above;
  `docs/work-packages/WP-7-ui-version-skew-spec.md` §§3–6 (accepted
  baseline: no-wire-change taxonomy §3.4, fence style §4, acceptance
  shape §5, close criteria §6); STATUS rows 342–367 + OPENs (367 row:
  UI version-skew CLOSED, snake-d range-502 candidate),
  `HANDOVER.md` top, `PRODUCT.md`, `.agents/planner.md`, `AGENTS.md`.
- **Not measured:** routed snake-d range latency (fails at guard
  before dialing — no number exists until G2); browser behaviour
  (planner takes no screenshots; tester §5.2 owns pixels).

**Fence deviation, stated up front (AGENTS.md: surface, don't smuggle):**
the brief's expected fence was UI-only ("Go untouched"). Measurement
rows 1–15 prove the existing endpoint **cannot** serve a trailing-24h
query honestly (F1) and refuses transitive peers (F2). Specing a
UI-only 24h default would ship a graph whose axis ends ~10 h ago.
§3.5 therefore includes two minimal, internal-only Go correctness
fixes (statsdb query coverage; meshread range-guard refresh + routed
budget) — **no wire/snapshot/sync/response-shape change, no ADR**
(verdict §3.5). If PM rejects the Go widening, the fallback is *not*
silent UI chunking (rejected §3.6): it is a STOP — see §3.5 gate line.

---

## 3. Decision

### 3.1 Selector UX (placement + styling)

Inside `CombinedHostsGraph`, directly under the "All hosts" header
line, a control row mirroring the detail preset group verbatim in
style (`inline-flex h-9 items-center gap-1 rounded-lg bg-muted p-1`,
buttons `h-7 px-2.5 text-xs`, active `bg-background shadow`), with
`data-testid="combined-range-presets"` / `combined-range-preset-<id>`
and `aria-pressed`. Order: **15m · 1h · 6h · 24h · 7d · Custom**.
The active preset is highlighted; choosing Custom reveals (below the
row) two native `datetime-local` inputs (`combined-range-start`,
`combined-range-end`) + Apply/Cancel buttons
(`combined-range-apply`/`combined-range-cancel`). While a fetch is
in flight: the detail view's loading affordance pattern (spinner +
"loading…" text, `PeerList.tsx:671-675`) beside the row. A caption
line (`combined-range-label`) always states the **actual served
span** (first/last bucket of the rendered rows) + selected preset
name + fetch time — never just the requested span.

### 3.2 Presets + DEFAULT (justified from detail precedent)

Combined presets = the **first five** `RANGE_PRESETS` spans
(15m/1h/6h/24h/7d), imported read-only from `statsCharts.tsx`
(no edit to that file; `presetArgs` stays detail-only). 30d/90d/1y
stay detail-only (10-host × long-window fan-out is the detail
view's one-host job; also past the F1-safe store-tier comfort zone).
**DEFAULT = `24h` on every page mount** (operator request; ephemeral
component state, not persisted — §3.4 state choice). Detail keeps
its own `1h` default untouched.

### 3.3 Step computation (decimation, span-aware, ≤160/host)

Server-side thinning does the heavy lifting; the client decimator
(≤160, `decimateSeries`) remains as defence. For a window of
`spanSec` seconds the combined graph requests:

```
step = max(5, ceil(spanSec / 160))
15m → 6s · 1h → 23s · 6h → 135s · 24h → 540s · 7d → 3780s · custom → same formula
```

(900/160=5.6→6; 3600/160=22.5→23; 21600/160=135; 86400/160=540;
604800/160=3780.) Expected server points ≤161/host before client
decimation; payload ≈40 KB/host at 24h (measured row 1). Detail
steps (≤600 pts) are *not* reused — different cap, quoted in §1.2.

### 3.4 State, fetching, fallback, window semantics

- **State lives in `PeerList`** (`useState`): selected preset id
  (default `"24h"`) or custom `{sinceISO, untilISO}`, a
  `{key, since, until, step}` fetch cache (Map, component lifetime),
  per-host series + per-host outcome (`range-ok | fallback | empty`).
  `CombinedHostsGraph` receives controlled selector props +
  `peers` series + optional frame `{startISO, endISO}` +
  fallback-host labels. **No URL/localStorage state** — precedent:
  detail preset is ephemeral `useState` (`PeerList.tsx:573`); hash
  persistence is page-level only (`persistence.ts`); query strings
  are routing-only (ADR 0033).
- **Fetch policy (exact):** (1) on mount, fetch the default 24h for
  self (`peerStatsRange`) + every reachable peer row
  (`peerStatsRangeProxy(row.raw.url, …)`) concurrently
  (`Promise.allSettled`); (2) on preset change / Custom Apply, fetch
  all hosts for the new window (cache hits = 0 requests);
  (3) a peer newly appearing in mesh rows fetches once for the
  current window; disappeared peers drop out; (4) **poll ticks never
  refetch ranges** — mesh/self polls keep rows/sparklines live, range
  series freeze at fetch time under the "fetched HH:MM:SS" caption.
  Expected: 10 requests per range change (≤9 remote + self at today's
  fleet size), 0 between changes.
- **Window frame:** when a range selection is active (always, post-
  mount default), `buildPerHostGraph` takes the frame
  `[selSince, selUntil]` (trailing presets: `until` = fetch instant)
  as axis bounds instead of the intersection; each host's points are
  filtered to the frame with the existing carry-in anchor + in-window
  carry-forward; hosts with no in-frame points are omitted. If **all**
  hosts are fallback/empty (or frame absent during first load), the
  existing intersection/most-recent logic runs unchanged (today's
  behaviour, incl. the 363 self-freshness path via `loadSelfStats`).
  Caption span = rendered rows' actual first/last (existing
  `fmtSpan` + absolute labels in tester proof).
- **Per-host fallback (never fabricated):** range fetch error
  (404/502/timeout, incl. today's transitive 404) **or** empty history
  → that host's series = its mesh `stats_history` (direct 60 ≈ 5 min /
  transitive 12 ≈ 1 min) filtered to the frame; host is marked
  fallback: legend label suffix `· short history` and one caption
  clause naming fallback hosts (e.g. `snake-d: short history only`).
  If **every** host's fresh fetch fails/empties on a range *change*,
  keep the previous series on screen + plain error text
  (`combined-range-error`: "Couldn't load that window — still showing
  the previous one.") per the §0 packet promise; per-host failures
  alone never blank the graph.
- **Custom validation + clamping (honest, client-side):** both
  inputs must parse (`datetime-local` local time → ISO UTC);
  require `start < end`; span ≤ **7 days** (reject with inline text
  "Custom windows can span at most 7 days" — keeps the post-G1 raw
  fetch bounded, §3.5); clamp `end` to now (future end shown clamped
  in the caption's actual span); no min-span besides start<end.
  Step from §3.3 formula. Invalid input never fetches and never
  disturbs the current graph.
- **LOAD panel relationship (decided: nested trailing zoom, unchanged
  controls):** the 4 metric panels show the selected frame; LOAD
  keeps its 1m/5m/10m buttons (default 5m, session 365) showing the
  trailing minutes **of the selected frame's end** via the existing
  `filterRowsByWindow` (span < button → all rows + "available …"
  label, already honest). Unifying LOAD to the full selected range
  was rejected: it deletes an operator-approved zoom (365) and at
  24h/7d frames the load line is unreadable anyway.
- **Self source:** combined-graph self series comes from the range
  fetch (24h etc.); `loadSelfStats` 15m poll continues unchanged for
  the table/sparklines (363 settlement undisturbed).

### 3.5 ADR verdict — explicit: **NO ADR; two internal Go correctness fixes, zero wire change**

Wire taxonomy per the accepted WP-7 baseline (§3.4 there): snapshot
wire, sync wire, response-shape fields — **all untouched**. `since/
until/step` body params, `PeerStatsResponse` shape, proxy paths and
error shapes already exist and are what the detail view uses today.
What changes is only whether existing answers honour their
documented windows/routing:

- **G1 — `internal/statsdb/statsdb.go` `Query` (fault F1):** when
  `stepSec > 0`, return thinned rows covering the **entire**
  `[since, until]` window (page internally through `queryRaw` or
  equivalent; cap applied **after** thinning at the caller's
  `limit`/`DefaultLimit`). Contract test: 24h window step540 returns
  rows ending within one step of `until`; 7d window covers its tail.
  `stepSec ≤ 0` behaviour unchanged. (Detail 30d/90d/1y raw volumes
  stay as-is — pre-existing, §6.)
- **G2 — `internal/meshread/meshread.go` RangeHandler (fault F2):**
  in `servePost` (and `serve` GET for parity), when the peer is
  neither direct-configured nor resolvable, call
  `refreshRoutesForTarget` once (total-walk budget, mirroring
  `RouteViaGate` ~2135-2156) and re-resolve before the honest 404;
  and in `proxyStatsRangePost`/`proxyStatsRange` use
  `routedCallBudget(timeout)` when the resolved target is routed
  (via ≠ "") — the exact 332-hunt pattern at the 4 sites it fixed,
  applied to the site it missed. SSRF guard intact: still unknown
  after refresh → 404, never an arbitrary dial.

**STOP gate:** if implementation finds it needs any new
endpoint/param/field or snapshot/sync change, STOP — that is an
operator-gated ADR packet (AGENTS.md §7), out of this slice. If PM
rejects the Go fence widening entirely, STOP likewise (a UI-only
24h default is measured-wrong, §1.4a) and re-plan — do not ship
chunked-request papering (§3.6).

### 3.6 Alternatives considered

- **UI-only chunked requests** (split 24h into ≤10 000-row subwindows,
  stitch client-side): rejected — 2× requests at 24h, 5× at 7d, ×10
  hosts per change; seam/duplication honesty burden; perpetuates a
  wrong-end bug the detail view also suffers. G1 is ~one function.
- **Persist range in URL hash/localStorage:** rejected — §3.4
  precedent (detail preset ephemeral; hash is page-level; ADR 0033).
  "Default 24h" reads as *on page load*.
- **Full detail preset set (incl. 30d/90d/1y) on the combined graph:**
  rejected — 10-host fan-out payload/latency for trend lines nobody
  asked for; detail view owns long ranges.
- **Intersection window extended to range series (no frame):**
  rejected — any fallback host re-collapses the axis to ~1 min
  (the 362 failure mode).
- **Remove/nest LOAD buttons into the selector:** rejected §3.4 —
  365 feature, still coherent as trailing zoom.
- **Server-side step→160s as new param meaning:** rejected — `step`
  already means minimum resolution; combined step math is
  client-chosen (§3.3), no contract change.

---

## 4. Scope fence

**Deviation from the brief's UI-only fence is deliberate and measured**
(§2, §3.5): IN includes exactly two named Go files for G1/G2. Everything
else below stands as briefed.

**IN (exact files):**

- `web/src/nav/CombinedHostsGraph.tsx` — selector row + custom form
  (controlled props), frame-window support in `buildPerHostGraph`
  (optional opts, default = today's behaviour), fallback-host legend
  suffix/caption rendering, fetched-at + actual-span caption. LOAD
  panel logic otherwise unchanged.
- `web/src/nav/CombinedHostsGraph.test.tsx` — §5.1 unit coverage.
- `web/src/nav/PeerList.tsx` — range state/fetch/cache/fallback merge
  **only** (justification §1.5: rows/api/self-poll live here; the
  graph must stay fetch-free). `PeerDetail`, detail presets fetch,
  `loadSelfStats`, `buildRows` semantics unchanged.
- `web/src/nav/PeerList.test.tsx` — fetch-count/fallback wiring tests
  (existing `peerStatsRange(Proxy)Mock` harness, `:8-18`).
- `internal/statsdb/statsdb.go` — `Query` G1 only (+ its tests).
- `internal/statsdb/statsdb_test.go` — window-tail coverage.
- `internal/meshread/meshread.go` — RangeHandler G2 only
  (`servePost`/`serve` refresh + routed budget in the two range
  proxies) (+ its tests).
- `internal/meshread/meshread_test.go` — transitive-range coverage
  beside the existing range-handler tests (~721-930).

`statsCharts.tsx` is **import-only** (`RANGE_PRESETS` spans read-only;
`presetArgs` untouched) — no edit, no copy of the table.
`web/src/api/client.ts` needs **no** change (`peerStatsRange`/
`peerStatsRangeProxy` already carry since/until/step).

**OUT (must not be touched):**

- `web/bff/**`, `web/src/nav/statsCharts.tsx`, `web/src/nav/
  PeerList.tsx` detail view (`PeerDetail` body), `web/src/App.tsx`,
  `web/src/nav/AboutPage.tsx`, `web/src/api/types.ts` (**no regen**;
  md5 `9f4f00a5…` pinned), `web/scripts/gen-*.mjs`, `package.json`.
- Go beyond the two named G1/G2 functions: `internal/api/**`
  (types/openapi), `internal/peerstats/**` sampler/handler,
  `internal/snapshot/**`, carrier/stream, `cmd/**`. No schema change
  in statsdb (G1 is query-side only); no compaction/tier changes.
- `scripts/**`, compose files, `tests/baselines/**` (tester writes
  hers per §5.2), nav model/persistence (`persistence.ts` untouched).
- Any fleet container/image during coding (Tier-1 refresh is the
  tester's, §5.2; the G1/G2 Go changes *do* need a peer rebuild at
  Tier 1 — that's the tester's refresh-go, same as every Go slice).

Smallest-change guard: if a landing spot above turns out to need a
file outside IN, stop and escalate to PM rather than widening scope.

---

## 5. Acceptance proof

Coder (369) proves in code; tester (370) proves live. Slice closes
only on tester PASS + operator visual sign-off (§0 demo proof).

### 5.1 Unit proof (coder, Layer 1 must be 6/0)

- **Param builder per preset (quoted math §3.3):** for each of
  15m/1h/6h/24h/7d assert `{since≈now−span, until≈now, step}` =
  6/23/135/540/3780 (fake-timer `now`); custom span → same formula.
- **Custom validation/clamp:** start≥end rejected (no fetch);
  span >7d rejected with the stated message; unparseable input
  rejected; future `end` clamped to now in the effective window.
- **Fallback selector:** peer whose range mock rejects (404-shape and
  502-shape) renders its mesh-history series + `short history` legend
  suffix + caption names it; range-empty peer likewise; all-hosts-fail
  on change keeps previous series + `combined-range-error` text.
- **Window/frame honesty:** with frame=24h and one 1-min fallback
  host, `buildPerHostGraph` axis spans the frame (windowStart/End =
  frame), fallback host confined to its own tail, other hosts span
  the axis; caption span = actual first/last bucket, not the request.
  No-frame call (existing tests) byte-equivalent behaviour kept.
- **Decimation at 7d:** synthetic 7d series through the builder →
  ≤160 buckets/host; LOAD `filterRowsByWindow` trailing behaviour
  unchanged (existing 365 tests stay green).
- **Fetch policy:** mount = exactly 1 range request/host (default
  24h); preset click = 1/host again; re-click same preset = **0**
  (cache); mesh poll tick = **0** range requests; newly-appeared peer
  = 1 request for that peer only.
- **G1 (statsdb):** insert >10 000 raw rows across a 24h window;
  `Query(since,until,540,0)` returns rows ending ≥ until−step
  (today's ASC-LIMIT shape fails this); 7d step900 covers its tail;
  `step=0` path unchanged.
- **G2 (meshread):** range POST for a transitive peer (known only via
  Routes after refresh) proxies instead of 404; still-unknown peer
  still 404s (SSRF guard test stays); routed proxy uses
  routedCallBudget (slow-hop survives at Timeout-scale, mirroring
  the 333 tests).
- Existing suites green: `CombinedHostsGraph.test.tsx`,
  `PeerList.test.tsx` (+ `.name.`), statsdb, meshread (full-package
  `-race` sole known carrierproxy waiver precedent — quote honestly
  if it fires; do not claim clean if not).

### 5.2 Tester live proof (Tier 1, dev host only)

`scripts/dev refresh-go` (G1/G2 rebuild) + `refresh-ui`; verify
`scripts/dev check` EXIT:0 (10 fresh) before screenshots.
CDP browser at 1920px, Peers page:

1. **Default (before any click):** screenshot; quote axis first/last
   labels (≈24h span — drift-tolerant: ≥23h with fresh tail ending
   ≈now) + header caption verbatim. All 10 hosts in legend incl.
   `ai · this peer`; pixel check ≥2 distinct line colours/panel
   (365/366 method). Confirm **no** host collapsed to a right-edge
   tick *unless* it is labelled fallback per (4).
2. **1h preset click:** screenshot; quote new axis first/last
   (≈1h span) + caption.
3. **Custom:** enter start/end = a ~6h window ending ≥30 min ago
   (both `datetime-local` inputs), Apply; screenshot; quote axis
   first/last vs typed values (±1 step bucket).
4. **snake-b/c/d behaviour, verbatim whatever it is:** either full
   24h lines (G2 works live — quote axis/tooltip values for snake-d)
   or `short history` fallback labelling (quote the exact caption/
   legend text) — honest either way; an *unlabelled* absence or tick
   = FAIL.
5. **Request counts (CDP network):** quote range-POST count per
   range change (expect ≤10: 1 self + 9 peers, `?peer=` keys listed)
   and **zero** additional range POSTs across ≥2 poll cycles
   (≥30 s) with no clicks. Mesh/self poll traffic unchanged in shape.
6. **LOAD panel:** at 24h frame, click 1m and 10m; quote header
   span text each way (`last 1m` / `last 10m`, honest-available if
   shorter) — 365 behaviour intact.
7. **Snapshot-parity spot:** detail view for test-p1 at 24h now ends
   ≈now (G1 benefit, read-only check — detail code untouched);
   snake-d detail range quoted verbatim (200 with span, or error
   text — G2 evidence, not a gate for detail itself).

Before/after PNGs under `/tmp/wp7-evidence/` (tester dir); **operator
visual sign-off required** (present 24h-default + 1h + custom set).
Baselines only on sign-off (scribe step, per 367 precedent).

### 5.3 Gates (every run quoted)

`scripts/test.sh --fast` Layer 1 **6/0**; `gen:check` clean with
`types.ts` md5 `9f4f00a5…` unchanged; `scripts/dev check` EXIT:0;
fence = §4 IN files only (`git diff --stat` quoted); no push/tag/
release (push stays operator-gated, ahead-23 lineage undisturbed
beyond this slice's own commit).

---

## 6. Contract with the next slice + OPENs carried

After this slice, the next worker may assume:

- Combined graph = selected-window view (default trailing 24h,
  presets 15m/1h/6h/24h/7d + custom ≤7d), fetched per-host via the
  existing range endpoint, cached per (host, window), never
  poll-refetched; caption states actual served span + fetch time.
- `Store.Query(step>0)` honours the full `[since,until]` window
  (G1) — the detail view's 24h/7d presets are correct as a side
  effect, with **no detail-code change**.
- Range proxy serves transitive peers (refresh-before-404 +
  routed budget, G2) — the carried **"snake-d stats/range 502 hunt
  candidate" is ABSORBED by this slice's G2 + fallback design**:
  measured form was guard-404 (all transitive hosts, all windows)
  with a 502 routed-leg variant; both arms are in §5.1/§5.2 proof.
  If tester-370 live proof shows G2 insufficient (warmup/route-loss
  flake), the fallback labelling keeps the UI honest and the hunt
  reopens as its own slice with this spec's §1.4 as its inventory —
  recorded, not silently dropped.
- UI version-skew display (342–367) stays **CLOSED**; sidebar/row/
  About stamps, 367 baselines untouched by this slice.

**OPENs carried (unchanged unless noted):** synthesised-offline
amendment candidate (341); ls-cap margin watch (341); warmup watch
(335 — post-refresh first-poll timeout lines; applies to tester-370's
Tier-1 warmup too, discard warmup window honestly); buildPerHostGraph
unused-by-component cleanup candidate (357 note — buildPerHostGraph
*is* used by `CombinedHostsGraph`; the candidate refers to the
leftover helper noted at 357, still cosmetic); roster wording;
walk-semaphore; dev-check frozen-annotation cleanup; mesh-gating
candidate; `handler.go:228` comment; generator-comment + gen-wiring
candidates; detail-view 30d/90d/1y raw-volume truncation (pre-existing
past G1's ≤7d guarantee — follow-up candidate, not this slice);
preserved-old-mtime (by design); D6 skew (by design/unmeasured);
Save&Deploy accepted-as-is. **Removed:** snake-d stats/range 502 hunt
candidate (absorbed above, pending 370 live confirmation).

Next: coder session 369 per §5.1 (unit-first: G1/G2 Go tests RED→GREEN,
then web param-builder/fallback tests, then wiring), tester 370 per
§5.2. Push/tag/release remain operator-gated.
