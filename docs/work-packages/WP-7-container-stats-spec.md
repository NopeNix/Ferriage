# WP-7 container stats — per-peer container graphs + solo/shift selection + search

> Session 380 planner spec. Written by PM-as-planner takeover in the
> 2026-12-21 recovery chat (old PM chat `9f48985b` context-died post-379;
> recovery chat has no worker-spawn tool, so the read-only planner
> inventory was done by PM directly — no product code touched, per the
> 258/379 takeover precedents). Coder (381) and tester (382) must be
> fresh workers in a tooled PM chat. Next free at spec time: 380.

## 0. Operator packet (approved 2026-12-21, recovery chat)

- **You'll see:** expand a peer → graphs of *that peer's containers*
  (CPU/MEM/IO/NET per container). Everywhere (all-hosts graph and the
  new container view): **click a legend entry = show only that one,
  Shift+click = add/remove more, search box on top filters by name**,
  plus a show-all reset.
- **If it breaks:** worst case the per-peer view falls back to today's
  host graphs with an honest label; fleet/mesh behaviour unchanged.
- **Tradeoff:** each peer collects a little more data (per-container
  stats on the existing 5s tick, same store/retention as host history —
  modest CPU/storage cost) and the stats range format gets a small
  *additive* extension documented in ADR-0055 (old peers ignore it).
- **PM call:** reuse the existing stats store + range endpoint;
  container data fetched only when a peer is expanded, never in the
  background mesh polls.
- **Reversible:** yes, purely additive.
- **Operator amendment (verbatim-sense, 2026-12-21):** "leave load
  completely out" of the container view — LOAD is a host-wide kernel
  metric with no per-container form (see S2.6), so the container view
  has **no LOAD panel at all**. The all-hosts LOAD panel is untouched
  (out of scope).

## 1. Ground truth (measured 2026-12-21, recovery chat)

Backend, today:

- Host sampler: `internal/peerstats/peerstats.go` — `Sampler` reads
  `/proc` host metrics only (cpu/mem/net/disk/load/uptime,
  `readHost` :275), `TickInterval = 5s` (:43, ADR 0014), `Loop` ticker
  :244, `Range()` :184, `ServeRangePost` :505 for
  `POST /peer/stats/range` (ADR 0033; request type
  `internal/api/types.go:648` `PeerStatsRangeRequest`).
- Store: `internal/statsdb/statsdb.go` — `type Sample = api.PeerStatsSample`
  (:137, alias), `Insert` :149, `Query(since,until,step,limit)` :193
  with step-thinning (:335), `Compact` :401 retention, `Loop` :513.
  One series per peer (the host itself); no container dimension.
- Wire sample: `PeerStatsSample` (`internal/api/types.go`, ts/cpu/mem/
  disk/net/io/load1/uptime/docker_ok/hostname) — distributed in mesh
  as bounded `StatsHistory` (`types.go:714`, meshread caps it,
  `internal/meshread/meshread.go:1616`). Mesh range proxy passes the
  range body server-side (ADR 0033 "filter in body").
- Per-container stats exist one-shot only: `internal/stats/stats.go`
  `ContainerStatsOneShot` (:22), cpu% formula (:41), per-container
  failure skip (:99), mapping to `api.ContainerStats`
  (`internal/api/types.go`: container, cpu_percent, memory_bytes,
  memory_limit, memory_percent, net_rx_bytes, net_tx_bytes,
  blkio_read_bytes, blkio_write_bytes) at :206-208. Served live at
  `GET /stacks/{name}/stats` — **never stored, no history**.
- OpenAPI mirrors both (`openapi.go:1699` ContainerStats,
  `:2142` PeerStatsRangeRequest, `:2291` stats_history).

Web, today:

- `web/src/nav/CombinedHostsGraph.tsx` (600 lines): right legend
  entries are buttons (`combined-legend-host` :575), hover isolates
  (strokeOpacity 0.15, :367-368), click toggles a `hidden` set
  (:476 state, :498 toggle, :585 onClick). Presets/custom range from
  the 368-378 slice (:424/:436). **No solo semantics, no search.**
- `web/src/nav/PeerList.tsx` (1188 lines): expanded row renders
  `PeerDetail` inline (:566) with Performance/Connectivity split
  (:746-751); performance data = host `PeerStatsSample[]` fetched via
  `peerStatsRange` / `peerStatsRangeProxy` (:581-596). **Expansion
  today shows the same host series as the overview — the duplication
  the operator flagged.**
- Live fleet shape: dev peer reports 22 containers (peers table,
  tester-378 PNG); all peers on this dev host share the one Docker
  daemon, so "a peer's containers" = the host's container list as
  seen by that peer's sampler (correct-by-construction; a hog
  container is visible from every peer's expansion — tester uses
  this, S5.2).

## 2. Decision

### 2.1 Storage (reuse statsdb, add container dimension)

`internal/statsdb`: add a `container_samples` table in the same
sqlite file — `(container TEXT, ts INTEGER, cpu_percent REAL,
mem_bytes INTEGER, mem_limit INTEGER, net_rx INTEGER, net_tx INTEGER,
blkio_read INTEGER, blkio_write INTEGER)`, index on (container, ts).

- `InsertContainers([]ContainerSample)` batch per tick (one tx).
- `QueryContainers(since, until, stepSec, limit)` returns per-container
  thinned series, reusing the existing thinning shape (:335 logic
  applied per container; coder extracts/shares, does not fork a
  second thinning algorithm).
- Retention: same `Compact()` policy path as host samples (coder
  verifies Compact semantics and extends it to the new table; no new
  retention policy invented here).
- Container churn: dead containers' series age out naturally; query
  returns only containers with samples in-window. No tombstones.

### 2.2 Collection (peerstats tick, existing 5s cadence)

`Sampler.tick` additionally, after the host reading:

- Lists containers via the existing docker client seam (extend the
  `dockerClient` interface :74 with list + one-shot stats; the
  `internal/stats` client already implements one-shot — reuse its
  response mapping/formulas, exporting a minimal helper from
  `internal/stats` only if needed; fence conditional, S4).
- Per container: one-shot stats -> `ContainerSample` (cumulative
  counters stored raw; rates derived display-side exactly like the
  host IO/NET panels). A failing container is skipped, others still
  stored (existing `internal/stats` semantics :99). Docker down:
  host sample still records exactly as today; container batch empty.
- No faster cadence than the tick. No collection when sampler loop
  is not running (unchanged lifecycle).

### 2.3 ADR-0055 — additive range extension (BEFORE backend code)

New ADR (locate the ADR directory by the ADR-0054 precedent; coder
verifies path) accepting this additive change to the ADR-0033 range
surface:

- `PeerStatsRangeRequest` gains optional `containers?: string[]`
  (absent/empty = host-only response, **byte-identical to today**).
- Range response gains optional
  `container_series?: [{container, samples:[{ts, cpu_percent,
  memory_bytes, memory_limit, net_rx_bytes, net_tx_bytes,
  blkio_read_bytes, blkio_write_bytes}]}]` (omitted entirely when
  not requested).
- Old peers ignore the field -> response without series -> UI
  fallback label (S2.6). No other wire/snapshot/identity change.
- OpenAPI (`openapi.go`) + `types.go` updated in the same commit;
  web types regenerated (`gen:check` md5 changes are *expected*
  this slice — record the new md5, do not force the old pin).

Commit order in the coder report must show ADR-0055 accepted
**before** the backend commits that use it.

### 2.4 Distribution (on-demand only)

- Container series are **never** added to `/peer/mesh`
  `StatsHistory` (payload/CPU guard — the fan-incident lesson).
  Mesh polls stay byte-shape-identical.
- Fetched only when a peer is expanded, through the existing range
  proxy (`peerStatsRangeProxy`, ADR 0033 body filter). Tester
  verifies pass-through; if the proxy strips unknown fields, a
  minimal pass-through fix is conditionally in fence (S4) with an
  ablation note.
- Snake-d caveat stands (379 row): if the routed range leg 502s,
  expansion falls back to host graphs + honest label. Not a gate
  for the dev/self peer arms.

### 2.5 Selection semantics (identical in both graphs)

Pure, shared logic (hook + pure filter fn — new
`web/src/nav/selection.ts` or inside `CombinedHostsGraph.tsx`;
coder's choice, behaviour pinned here):

- State: `visible: Set<id>` (starts all) + `query: string`.
- **Plain click** a legend entry -> solo: `visible = {id}`.
  Plain-clicking the currently-soloed entry again -> reset to all.
- **Shift+click** -> toggle id in `visible` (add if absent, remove
  if present; removing the last visible entry resets to all —
  never render an empty graph silently).
- **Show all** button (visible whenever `visible != all`) -> reset.
- **Search** input on top: display set = `visible` ∩ case-insensitive
  substring match on label. Search never mutates `visible`;
  clearing restores. Zero matches -> honest line
  "No hosts/containers match '<q>'" (graph area empty, no fake lines).
- Hover-isolate (existing transient opacity) composes *within* the
  display set; mouseleave restores the selection view.
- Keyboard parity: legend entries remain buttons; solo/toggle also
  reachable without mouse-modifier ambiguity is NOT required this
  slice (buttons keep aria-labels incl. solo state,
  `aria-pressed` where the existing pattern uses it).

### 2.6 Views

**All-hosts (`CombinedHostsGraph`):** only S2.5 changes (legend
semantics + search on top + show-all). Panels, presets, LOAD panel,
crosshair sync (375/377) untouched.

**Peer expansion (`PeerList` `PeerDetail`, Performance side):**
- Replaces host-series graphs with **container panels CPU% / MEM /
  IO / NET** (same panel chrome, axis/adaptive-rate formatting,
  crosshair behaviour where the shared renderer provides it) fed by
  per-container series for the selected range — reusing the existing
  detail range state + self/proxy fetch pattern (:581-596) with the
  new `containers` parameter.
- **No LOAD panel** (operator amendment, S0). Connectivity tab and
  the facts/numbers blocks unchanged.
- Container legend with S2.5 semantics (click solo / Shift+click
  multi) + search input at the top of the expansion.
- Series-agnostic rendering: generalize the panel/legend rendering
  over rows `{id,label,color,samples}` (host rows and container
  rows share it) or build a sibling reusing the S2.5 hook + panel
  components — coder's structural choice, behaviour + testids are
  the contract. Existing host testids (`combined-legend-host` etc.)
  keep working for the all-hosts view; container view uses
  `peer-containers-*` testids.
- Honesty lines: containers without in-window samples are omitted
  from lines/legend with a count line ("N containers · M with
  history"); old-peer/no-series and proxy-502 fallbacks show the
  host graphs + a plain label (never an empty panel pretending
  data). Fallback copy is plain words, PM/tpl judgement at review.

## 3. Non-goals

No LOAD-per-container (impossible — host kernel metric; and the
operator removed LOAD from this view entirely). No mesh payload
change. No host-sampler `/proc` change. No new retention policy.
No sync/deploy/migrate/statsdb-host-series behaviour change. No
push/tag/release (operator-gated; spec commit itself is local-only
until the operator says otherwise).

## 4. Fence

**IN:**

- ADR-0055 (new, accepted first)
- `internal/api/types.go`, `internal/api/openapi.go` (additive only)
- `internal/statsdb/statsdb.go` (+ `statsdb_test.go`)
- `internal/peerstats/peerstats.go` (+ `peerstats_test.go`)
- `internal/stats/stats.go` (+ test) — *only* if a minimal helper
  export is needed to reuse the one-shot mapping
- `internal/meshread/*` — *only* a range-proxy pass-through fix if
  ablation proves field-stripping (state it in the coder report)
- `web/src/api/*` range client fn(s) (param + response type; exact
  file verified by coder) and regenerated `web/src/api/types.ts`
- `web/src/nav/CombinedHostsGraph.tsx` (+ test),
  `web/src/nav/PeerList.tsx` (+ test), optional new
  `web/src/nav/selection.ts` (+ test)

**OUT:** `internal/sync/**`, deploy/migrate handlers, `cmd/**`,
compose/scripts, host `PeerStatsSample` shape, `StatsHistory`
mesh shape, 367/379 baselines.

## 5. Acceptance

### 5.1 Unit (RED first, quoted)

- statsdb: container insert/query round-trip; thinning per
  container; retention compaction covers new table; host
  insert/query byte-identical regression.
- peerstats: fake docker (2 containers, 1 failing) -> tick stores
  host sample + 1 container batch, failure skipped; docker-down
  arm -> host-only.
- range: absent `containers` -> host-only golden unchanged;
  present -> `container_series` thinned correctly; unknown name ->
  empty series for it, host series intact.
- web pure logic: solo on plain click; re-click solo resets;
  Shift+click toggles add/remove; last-removal resets to all;
  search ∩ visible; empty-match path. Component tests: legend
  solo state after click, Shift+click two entries both visible,
  search filters entries, Show-all restores; container legend
  testids in expansion.

### 5.2 Live (fresh tester; refresh-go + refresh-ui first)

- Expand the dev (self) peer: container lines render in all 4
  panels; legend count == containers-with-history (+ honest count
  line if any omitted).
- **Hog proof:** start a throwaway CPU-spinner container on the
  host (visible to every peer — same daemon here); within ~2 ticks
  its CPU line visibly separates from idle containers in the
  expanded view; remove it after (series stops, honest gaps).
- **Selection proof (DOM, quoted):** plain-click container A ->
  only A rendered; Shift+click B -> A+B; plain-click C -> only C;
  Show-all -> all restored. Same four steps spot-checked on the
  all-hosts legend (hosts instead of containers).
- **Search proof:** type a substring matching a subset -> legend +
  lines filtered to it; clear -> restored; no-match -> honest line.
- Remote arm: expand test-p1 (proxy) -> container panels populate;
  snake-d expansion quoted verbatim either way (fallback label OK,
  not a gate).
- **Payload guard:** `/peer/mesh` response has no
  `container_series` key anywhere and size within noise of
  pre-slice (quote bytes before/after).
- **Cost spot (recorded, PM judgement):** dev peer CPU% (docker
  stats) before vs ~5 min after refresh; record numbers.

Before/after PNGs 1920 (expansion collapsed/expanded, solo state,
search-filtered state) under `/tmp/wp7-evidence/`; **operator
visual sign-off required**, presented inline (OWUI file-embed
mechanism, HANDOVER PM-CALLBACK section). Baselines only on
sign-off (scribe step, 367/379 precedent).

### 5.3 Gates (every run quoted)

Layer 1 `scripts/test.sh --fast` **6/0** run1 counted; `gen:check`
clean (record the *new* types.ts md5); `scripts/dev check` EXIT:0;
fence = S4 exact (`git diff --stat` quoted); commit order shows
ADR-0055 before backend; no push/tag/release.

Retries bounded: gate failure -> fresh coder with failure log,
max 2, then `needs_operator`.

## 6. Contract with the next slice + OPENs carried

After this slice, the next worker may assume:

- statsdb holds host series + per-container series (same DB, same
  tick, same retention); range endpoint serves containers additively
  (ADR-0055); mesh polls unchanged in shape/size.
- Selection semantics (click=solo, Shift+click=toggle, search
  filter, show-all) are the shared legend contract in both graphs
  (`selection.ts` or equivalent) — new graph views reuse, not reinvent.
- Container view has **no LOAD panel by operator decision**
  (2026-12-21) — do not re-add a host-load context line without a
  new operator word.

**OPENs carried (unchanged from 379 unless noted):** snake-d
stats/range 502 hunt (reopened 379; interacts with S2.4 fallback,
not worsened here); synthesised-offline amendment (341); ls-cap
margin watch (341); warmup watch (335); buildPerHostGraph leftover
cleanup (357); roster wording; walk-semaphore; dev-check
frozen-annotation cleanup; mesh-gating candidate; `handler.go:228`
comment; generator-comment + gen-wiring candidates; detail-view
30d/90d/1y truncation candidate; preserved-old-mtime (by design);
D6 skew (by design/unmeasured); Save&Deploy accepted-as-is.
**New candidates from this spec:** container-series storage growth
watch (containers x 5s samples vs Compact retention — measure at
tester-382 cost spot); ephemeral-container series churn in legend
ordering (stable-sort by name required, S2.6).

Next: coder session 381 (ADR-0055 first, then S2.1->S2.2 backend
unit-first, then web), tester 382 per S5. Push/tag/release remain
operator-gated. Coder/tester dispatch requires a worker-capable PM
chat (spawn tool + PM-CALLBACK bound) — this recovery chat cannot
spawn workers.
