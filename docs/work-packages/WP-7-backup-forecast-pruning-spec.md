# WP-7 — Backup page amendment round 2: Pruning-tab redesign + storage forecast

**Session:** 522 (planner). **Status: FROZEN spec** for the designer slice that
follows. **Fence: web only** (`web/src/nav/Backups.tsx`, `web/src/nav/Backups.test.tsx`,
baselines). No backend, no new endpoint, no wire/restic-format change, no fleet
mutation in this planner session.

**Supersedes (UI shape only):** the 519 prune-card layout in
`WP-7-stack-backup-dashboard-spec.md` §3.5 as built (session 519, tested 520).
Proven behaviour is preserved verbatim: same endpoints, same confirm modals,
same disabled rules, same result banners. Only the per-host presentation and
the addition of the forecast card change.

Operator ask (2026-12-27, verbatim-sense): the Pruning tab "feels like a record
on repeat"; buttons must all be in the same row (not three rows); add future
numbers — "we know how much backup space we roughly consume each day, add it
up so I can foresee how much I'm gonna consume in X" — as a nice line graph,
one line per host.

---

## 0. Measured live state (planner re-measure, 2026-12-27T12:01Z)

Commands (auth-off dev BFF on `:8435`):

```sh
curl -sS http://127.0.0.1:8435/api/peer/mesh/backups/summary
curl -sS http://127.0.0.1:8435/api/peer/mesh/backups/list
```

Evidence: `/tmp/wp7-evidence/stackbackup-forecast-planner/`
(`summary.json`, `mesh-list.json`, `measure.py`, `measured.txt`,
`measured-tables.md`). Reproduced below; the designer/tester must re-measure
before coding and note any drift in their handover (data changes daily).

### 0.1 Per-host table (own measurement)

| host | reachable | pw | snapshots (summary) | repo_bytes | mesh-list rows | rows with `data_added_bytes` present |
|---|---|---|---|---|---|---|
| `3774307a9ed5` (dev / self) | true | true | 49 | 32,901,103 (31.38 MiB) | 49 | **23** (min 1,431 · max 3,482 · no zeros) |
| `test-p1` | true | true | 0 | 0 | 0 | 0 |
| `test-p2` | true | false | 0 | — (absent) | 0 | 0 |
| `test-p3` | true | false | 0 | — | 0 | 0 |
| `test-p4` | true | false | 0 | — | 0 | 0 |
| `test-p5` | true | false | 0 | — | 0 | 0 |
| `snake-a` | true | false | 0 | — | 0 | 0 |

`snake-b/c/d` are not enumerated in summary/list (known OPEN from 520/521,
unchanged by this spec). `test-p1` empty is consistent with the p1 audit
`backup.forget target=backup 2026-12-26T20:30:18Z 200` (forget-all invoked on
the test peer after close).

Shape note: the live list payload is `{peers:[{peer, hostname, reachable,
password_set, snapshots:[…]}]}` (`BackupListPeer.snapshots`, types.ts:358) —
the task brief's `backups:[rows]` was a paraphrase. Row keys measured:
`id, short_id, stack, tags, paths, time, data_added_bytes,
total_bytes_processed` (`data_added_bytes` absent on pre-sidecar rows).

### 0.2 Dev per-day sums (UTC date of `snap.time`; all 23 known rows fall mid-day, so local-day bucketing gives the same split on this box)

| day | rows | known | Σ data_added_bytes |
|---|---|---|---|
| 2026-12-25 | 26 | 0 | — (absent; pre-sidecar era) |
| 2026-12-26 | 23 | 23 | **44,822 B (43.8 KiB)** |

Dev spans 20 stack lanes (`zzz510prune` 7, `wp7ui2fx` 7, `donly` 4,
`skip501b` 4, …). Forecast sums **all** known rows per host-repo regardless of
lane, safety (`pre-restore`) tags included — this is the gross-added model
(§B4), so lane split is deliberately not modelled in v1.

### 0.3 Worked forecast arithmetic for dev (hand-checkable; see §B6 for why dev renders **no line today**)

Known total added = 44,822 B over 1 distinct known day, span (first..last
known day, inclusive) = 1 day.

- Would-be rate = 44,822 / 1 = **44,822 B/day (43.8 KiB/day)**
- +30d  = 32,901,103 + 44,822×30  = **34,245,763 B (32.66 MiB)**
- +90d  = 32,901,103 + 44,822×90  = **36,935,083 B (35.22 MiB)**
- +365d = 32,901,103 + 44,822×365 = **49,261,133 B (46.98 MiB)**

Rejected denominators measured on the same data (evidence `measured.txt`):
trailing-7 (`total/7` = 6,403 B/day) and trailing-30 (`total/30` = 1,494 B/day)
punish a young/test-burst history with arbitrary window denominators; they
say nothing about the host. §B2 decides the primary model.

### 0.4 Current pruning code refs (`Backups.tsx` @ `f9b8fb4`)

- Helpers: `pruneTitle` L61-65, `pruneTestId` L67-69, `pruneConsequences`
  L71-77, `forgetTestId` L79-81, `forgetConsequences` L83-90.
- Actions: `doPrune` L302-317 (self → `api.forgetBackups()`, peer →
  `api.prunePeerBackups(peer)`), `doForgetAll` L319-… (self →
  `api.forgetAllBackups()`, peer → `api.forgetAllPeerBackups(peer)`).
- `pruningPanel` L611-673: explainer L613-620; per-peer `Card` L638-669 with
  header host+badge L640-646, prune row (button+caption) L649-657, delete row
  (button+caption) L658-666, error L667. **This repetition is what the
  operator rejected.**
- Confirm modals L932-950 — unchanged by this spec.
- Data already loaded on the page: `load()` L244-257 fetches summary + mesh
  list in parallel; `peers` L261-268 (summary, else derived from list);
  `allRows`/`flattenMeshList` L156-174,271. Forecast needs nothing new (§B7).

---

## A. Pruning tab redesign — one row per host

### A1. Layout (decided: row list with column header, not per-host cards)

Replace the per-peer `Card` map (L633-671) with **one compact row per host**
inside a single bordered container (`data-testid="backup-pruning"` stays on
the panel). Rows in the existing `peers` order (self first); no sorting
change. Structure per row, left→right on one line:

```
Host (truncate, title=full)  (this peer)  [state badge]
meta: 49 snapshots · 31 MiB stored · last backup Dec 26, 11:25
                                    [✂ Prune now] [🗑 Delete every backup]
```

- **≥md columns:** a header row (`Host | Snapshots | Stored | Last backup |
  State | Actions`, `Actions` sr-only text is *not* required — header cell may
  be empty) is shown, and the numeric fields render as their own right-aligned
  tabular columns instead of the meta line:
  `Host | 49 | 31 MiB | Dec 26, 11:25 | [backups on] | [Prune now] [Delete every backup]`.
  Implement as CSS-grid rows (`grid-cols-[minmax(0,1fr)_5rem_6rem_9rem_7rem_auto]`
  at `md:` and up, `items-center`, `gap-x-3`, rows separated by `border-b`,
  last row no border). The designer owns exact track sizing but must keep:
  host `min-w-0 truncate`, numbers `tabular-nums whitespace-nowrap`, actions
  `shrink-0 flex-nowrap` right-aligned.
- **<md (phone, incl. 412px and 869px-landscape below the `md` cutoff in
  portrait):** header row hidden (`hidden md:grid`). Host cell becomes a
  two-line block: line 1 = host name (truncate, `title` = full label) + state
  badge; line 2 = meta text `N snapshots · <stored> · last <short date>`
  (`last never` when absent), `truncate` with `title` = full meta string.
  The two buttons stay **on the same horizontal row as line 1, right-aligned,
  `flex-nowrap`, never wrapping to a second row**. Buttons shrink, host/meta
  truncates — never the reverse.
- **Button labels on phone:** visible text shortens below `sm:` — Prune shows
  `Prune`, Delete shows `Delete all` (icon always visible; full wording stays
  in `title`/`aria-label` and in the confirm modal). At ≥`sm` the full labels
  `Prune now` / `Delete every backup on this host` show. Touch targets keep
  the existing classes: `min-h-10 px-3 text-xs [@media(pointer:coarse)]:min-h-11`
  (phone: `px-2`).

Width budget at 412px (designer must verify by screenshot, §C3): page padding
leaves ~388px; short buttons ≈ 150px combined, leaving ≈220px for
host+badge+meta. Hostnames in the fleet are short (`test-p2`, `snake-a`, dev
hex id) so truncation is a safety path, not the expected render.

### A2. Explainer — once, short, covering both actions

Keep `data-testid="backup-pruning-explainer"`, title `How pruning works`,
**two bullets exactly** (copy frozen; replaces the current three bullets):

1. `Prune now` applies this host's keep-last setting **per stack** — the
   newest snapshots stay, older ones in that lane are deleted. Safety copies
   made before a restore count toward keep-last like any snapshot. Snapshots
   stored on a host are pruned by **that host's** setting — including ones
   that arrived from other hosts. Copies stored elsewhere keep their own
   host's setting.
2. `Delete every backup on this host` is the real wipe: every snapshot stored
   on that host is deleted, then the repository is pruned. There is no undo.

**No per-host captions.** The current per-row caption spans ("Keep-last per
stack; older snapshots deleted." / "Wipes all N… Irreversible.") are deleted.
Blocked reasons live where they already live: `pruneTitle()` +
button `title` + the state badge. Per-host `p.error` still renders (one
`text-destructive` line under the row, inside the row container — the only
allowed second line, and only when an error exists).

Result banners stay **once above the list**, unchanged testids/copy:
`backup-prune-done`, `backup-prune-error`, `backup-forgetall-done`,
`backup-forgetall-error` (L621-632).

### A3. State, disabled, busy — identical to 519/520-proven behaviour

- State badge per row: `backups on` / `no password` / `offline` from
  `p.reachable`/`p.password_set` (same derivation as L642), keeping
  `data-testid="backup-pruning-state-<pslug>"`.
- Both buttons: `disabled={blocked !== null || pruneBusyPeer !== null ||
  forgetBusyPeer !== null}`, `blocked = pruneTitle(p)` (L61-65, unchanged).
  Greyed pw-unset/offline rows are therefore just disabled rows — no special
  card styling, no extra copy.
- Busy: spinner (`Loader2`) replaces the icon on the busy peer's respective
  button (unchanged).
- Click handlers, `setPruneTarget`/`setForgetTarget`, and the two
  `ConfirmDestructive` modals (L932-950) are **byte-identical in copy and
  flow**: title host, consequences via `pruneConsequences` /
  `forgetConsequences` (host + count + stored size, irreversible line,
  acknowledge checkbox). Designer does not touch L71-90 semantics or the
  modal JSX.

### A4. Both mounts

`pruningPanel` is reused by wide (≥1536px, right pane, L892) and narrow
(L907) modes — one tree, responsive `md:` classes only (no JS breakpoint, no
second copy). The ≥1536px right pane is ~2/3 width (≈850px at 1280-equivalent
content… designer verifies at 1920: pane ≈1280px), where the ≥md column grid
applies. At 1280 viewport the page is in narrow mode (panel ≈ full width) —
column grid also applies. At 869/412 the phone layout applies. No horizontal
scrolling of the pruning list at any gate width (the forecast numbers table
in §B5 is the single allowed `overflow-x-auto` exception).

---

## B. Storage forecast — one line per host, frontend-only

### B1. Placement (decided: Pruning tab, one card below the host rows)

One forecast `Card` at the bottom of `pruningPanel`, below the host-row list,
titled **Storage forecast**. Rationale, measured against the 519 layout:

- The wide Stats rail is 1/3 width (≈610px at 1920, ≈500px at 1536) and
  already carries storage total + per-host bars + two chart cards
  (L518-605); a multi-host line graph with legend there would be unreadable
  and would deepen the density the operator just complained about.
- The Pruning tab's right pane (wide) / full-width tab (narrow) is the widest
  canvas on the page, and the forecast's caveat ("if nothing is pruned…") is
  literally the Pruning explainer's subject — graph and caveat sit together.
- Discoverability: the Stats retention block (L545-548) copy gains one clause
  (designer updates the string + its test): "…or delete every backup on a
  host — **and the storage forecast if nothing is pruned**." No graph
  duplication in Stats; **one graph, one home**.

### B2. Rate model (decided: mean over the observed known span, calendar days)

Pure functions in `Backups.tsx` (exported for tests), computed per host from
the already-loaded summary + mesh-list payloads:

```ts
export interface ForecastHost {
  peer: string; label: string; isSelf: boolean;
  repoBytes: number | null;          // summary repo_bytes (reachable only)
  snapshotsTotal: number;            // mesh-list rows for this host (0 if none)
  knownCount: number;                // rows with finite data_added_bytes >= 0
  knownTotalBytes: number;           // Σ data_added_bytes over known rows
  firstDay: string | null;           // local YYYY-MM-DD of earliest known row
  lastDay: string | null;            // local YYYY-MM-DD of latest known row
  spanDays: number;                  // (lastDay - firstDay) calendar days + 1; 0 if no known rows
  ratePerDay: number | null;         // knownTotalBytes / spanDays (unrounded)
  hasLine: boolean;
  noLineReason: string | null;       // exact copy rule in B5
}
export function forecastForHost(row: BackupRow, snaps: BackupSnapshot[]): ForecastHost
export function forecastHosts(peers: BackupRow[], list: BackupMeshListResponse | null): ForecastHost[]
export function forecastAt(repoBytes: number, ratePerDay: number, days: number): number
  // = repoBytes + ratePerDay * days   (rate unrounded; fmtBytes rounds for display)
```

Rules, in order:

1. **Known row:** `typeof snap.data_added_bytes === "number" &&
   Number.isFinite(v) && v >= 0`. Zero is a real measurement (fully
   deduplicated snapshot) and counts. Absent/`null`/negative/NaN = unknown,
   excluded from the sum, counted in basis copy. (`data_added_bytes` is
   `omitempty` on the Go side — absent, never fake-zero.)
2. **Day bucket:** local calendar day of `snap.time`, key
   `YYYY-MM-DD` built from `getFullYear/getMonth/getDate` — the exact
   pattern of `perDayBuckets` (L187-198). The designer extracts a shared
   `dayKeyLocal(d: Date)` helper used by both (behaviour of `perDayBuckets`
   unchanged); unparseable times are skipped (no known day).
3. **Span:** `spanDays = dayDiff(firstDay, lastDay) + 1` over distinct local
   days present in known rows (first/last are min/max day keys).
4. **Rate:** `ratePerDay = knownTotalBytes / spanDays`. Calendar-span
   denominator (not distinct-known-days, not trailing windows): gaps inside
   the observed history count against the rate, so a weekly-backup host is
   not flattered 7×; a young host is not punished by window padding
   (the rejected trailing-7/30 models measured in §0.3). Display via
   `fmtBytes(ratePerDay)` (`/day` suffix in the table).
5. **Minimum basis for a line:** `hasLine` requires **all of**:
   `row.reachable && row.password_set` is *not* required — what is required
   is `repoBytes !== null && repoBytes > 0`, `snapshotsTotal > 0`,
   `knownCount >= 2`, `spanDays >= 2`, `knownTotalBytes > 0`.
   (`spanDays >= 2` implies ≥2 distinct known days.) Everything else gets
   `hasLine=false` + a `noLineReason` from the B5 ladder. **Hosts are never
   zero-faked**: unknown stays `—`, never a flat 0 line.

Join rule: `forecastHosts` joins summary `peers` to mesh-list sections by
`peer` id; a peer missing from the list (or list null — the L264-268 fallback
where summary itself was derived from the list) gets `snapshotsTotal` from
summary count / 0 known rows respectively, i.e. no line with the ladder
reason. Unreachable list sections contribute no rows (flattenMeshList
precedent L159) but unreachable summary rows still appear in the no-line list.

### B3. Projection, axes, legend (decided: fixed +365d gross line; table carries 30/90/365)

- Per line-host: straight segment `(day 0, repoBytes)` → `(day 365,
  forecastAt(repoBytes, ratePerDay, 365))`. No selector in v1 (the numbers
  table answers 30/90/365 precisely; a selector would triple the test
  surface for no extra honesty).
- Chart: `recharts` `LineChart` (already a dependency;
  `statsCharts.tsx`/`CombinedHostsGraph.tsx` precedent), `dot={false}`,
  `strokeWidth={2}`, `isAnimationActive={false}` (screenshot determinism),
  in `ResponsiveContainer width="100%" height="100%"` inside a fixed-height
  (`h-64`) box. Data rows at days `[0, 30, 90, 180, 365]`, keyed by host
  `peer` id, `name` = host label.
- X axis: `type="number" domain={[0,365]} ticks={[0,30,90,180,365]}`,
  tick formatter `0 → "now"`, else `+${v}d`. Tooltip title = calendar date
  (`today + day`, local `toLocaleDateString`), values `fmtBytes`.
- Y axis: `domain={[0, "dataMax"]}`, `tickFormatter={(v) => fmtBytes(v)}`,
  `width` sized so `31 MiB`-class ticks don't clip (designer picks ≥52).
- Colours: cycle a fixed palette by index **among line-hosts only**
  (no-line hosts consume no colour): exported const in `Backups.tsx`
  `FORECAST_COLORS = ["#6366f1","#0ea5e9","#f59e0b","#10b981","#8b5cf6",
  "#ec4899","#14b8a6","#f97316"]` (the existing chart palette,
  statsCharts.tsx:92-143), assigned in `peers` order.
- Legend: recharts `<Legend>` (host labels). Container also carries
  `role="img"` + `aria-label` summarising each line-host's +365d value
  (per-day-graph precedent L562) so the graph is not screen-reader-blind;
  the numbers table below is the fully readable equivalent.

### B4. The one primary model, honestly labelled (no capped variant in v1)

Card title: `Storage forecast`. Directly under it, caveat copy
(`data-testid="backup-forecast-caveat"`, frozen):

> Gross projection — where each repository ends up **if nothing is ever
> pruned or deleted**, adding up the average daily growth. Real
> repositories with keep-last pruning grow slower and can plateau.

A capped/retention-aware variant is **rejected for v1**: keep-last varies
per host/lane, safety copies join lanes unpredictably, and
`data_added_bytes` does not say how many retained bytes a prune would
reclaim after dedup — any plateau curve would invent precision. Recorded as
OPEN (§D). The gross line is an upper bound and is labelled as one everywhere
it appears (title block, table header note, aria-label).

Basis copy per line-host (in the table, B5): template
`avg/day over <spanDays> day(s) <firstDay>..<lastDay> · <knownCount> of
<snapshotsTotal> snapshots have recorded sizes` — e.g. designer/tester
fixture: `avg/day over 3 days 2026-12-26..2026-12-28 · 9 of 12 snapshots
have recorded sizes`.

### B5. Numbers table (always rendered, even with zero lines)

Directly under the graph (or under the empty state), an `overflow-x-auto`
wrapper containing a `text-xs tabular-nums` table. Columns:
`Host | Avg/day | Now | +30d | +90d | +1y | Basis`.

- Line-host row: `fmtBytes(ratePerDay)+"/day"`, `fmtBytes(repoBytes)`,
  `fmtBytes(forecastAt(…,30/90/365))`, basis template (B4, `title` = same).
- No-line row: `—` for Avg/day…+1y, Basis = reason from this ladder
  (first match wins):
  1. `!reachable` → `offline — no data right now`
  2. `!password_set` → `backups off (no password) — no stored size`
  3. `repoBytes === null` → `stored size unknown`
  4. `snapshotsTotal === 0` → `no snapshots yet`
  5. `knownCount === 0` → `0 of <N> snapshots have recorded sizes yet`
  6. `spanDays < 2` → `only 1 day with recorded sizes (<knownCount> of <N>
     snapshots) — needs 2+ days`
  7. `knownTotalBytes === 0` → `recorded sizes add up to 0 — nothing to project`
  8. `repoBytes === 0` → `stored size is 0 — nothing to project from`
- Row order = `peers` order (self first). Host cell = `peerName(row)`
  (truncate + `title`).

### B6. Empty state on today's live data (expected, not a failure)

With the §0 measurements, **no host qualifies for a line today**: dev has
`spanDays=1` (ladder rule 6); test-p1 has 0 snapshots (rule 4); p2–p5/snake-a
are pw-off (rule 2). The designer must therefore ship the graph card in its
empty state on live data:

- Graph box replaced by dashed-border box (`data-testid="backup-forecast-empty"`):
  `Not enough history yet — a line appears for a host once recorded backup
  sizes span at least 2 different days. Newer backups carry recorded sizes;
  older snapshots don't.`
- The numbers table still renders with all 7 hosts as no-line rows.
- The first live line appears on its own after backups with recorded sizes
  land on a second calendar day (e.g. any sidecar-era backup on 2026-12-27
  gives dev `spanDays=2`) — no code change, no flag.

Line *rendering* (not just empty state) is proven in unit tests with
synthetic multi-day fixtures (§C2) and must not be screenshot-gated on live
data until a second known day exists.

### B7. Frontend-only verification (no backend work in this slice)

- `GET /peer/mesh/backups/summary` already returns `repo_bytes`
  (`*int64`, null = unknown), `snapshots`, `password_set`, `reachable`,
  `last_backup_at` per peer (§0.1 measured live).
- `GET /peer/mesh/backups/list` already returns per-host rows with `time` +
  `data_added_bytes` (omitted when unknown — handled by rule B2.1).
- Prune/forget-all reporting routes already exist and are unchanged:
  self `POST /backup/forget` + `/backup/forget-all` (via
  `api.forgetBackups`/`forgetAllBackups`), mesh
  `POST /peer/mesh/backups/forget` + `/forget-all` (`prunePeerBackups`/
  `forgetAllPeerBackups`, client.ts:160-190). **No new endpoint. No changes
  to `web/src/api/*`, `internal/**`, openapi, or restic formats.**
- The forecast derives only from payloads `Backups.tsx` already fetches
  (L244-257). No extra fetch, no polling change.

---

## C. Designer slice (524) — exact targets, testids, gates

### C1. File targets (complete list)

| file | change |
|---|---|
| `web/src/nav/Backups.tsx` | Replace pruning cards (L633-671 map) with row list (§A); shorten explainer (§A2); Stats retention copy clause (L547, §B1); add forecast card + pure helpers `dayKeyLocal` (shared with `perDayBuckets`), `forecastForHost`, `forecastHosts`, `forecastAt`, `FORECAST_COLORS` (§B) |
| `web/src/nav/Backups.test.tsx` | Update 519 pruning assertions (C2); add forecast unit tests (C2) |
| `tests/baselines/*.png` | Superseded/new per C3 |

Explicitly **not** touched: `web/src/api/client.ts`, `web/src/api/types.ts`,
`ConfirmDestructive`, `StackBackups.tsx`, defaults panel, Backups list panel,
any Go code. If the designer believes a touch outside this table is required,
stop and escalate to PM — do not widen the fence silently (AGENTS.md §1).

### C2. Testids

**Kept (must not rename):** `backup-pruning`, `backup-pruning-explainer`,
`backup-pruning-state-<slug>`, `backup-prune-<slug>`, `backup-forgetall-<slug>`,
`backup-prune-done`, `backup-prune-error`, `backup-forgetall-done`,
`backup-forgetall-error`, and all confirm-modal testids
(`backup-prune-confirm*`, `backup-forgetall-confirm*`).

**Renamed (one):** `backup-pruning-card-<slug>` → **`backup-pruning-row-<slug>`**
(rows, not cards). Update Backups.test.tsx:443-447 accordingly
(`getAllByTestId(/backup-pruning-row-/)`, first row = self slug, row text
assertions: `49 snapshot…`-style count text moves into the meta/column —
assert on the row's `toHaveTextContent` for count + stored + state, keeping
the state-badge assertions).

**New:** `backup-forecast` (card), `backup-forecast-graph` (chart container),
`backup-forecast-empty`, `backup-forecast-caveat`, `backup-forecast-table`,
`backup-forecast-row-<slug>` (one per host incl. no-line hosts),
`backup-forecast-basis-<slug>` (basis cell). Button accessible names on phone
stay full via `aria-label` (`Prune backups on <host>` /
`Delete every backup stored on <host>` — existing `title` values become the
`aria-label` source; visible short text must not shrink the accessible name).

**Unit tests to add/update (Backups.test.tsx):**

1. 519 pruning test rewired to rows: explainer contains both new bullets'
   key phrases (`Safety copies made before a restore count toward
   keep-last`, `including ones that arrived from other hosts`, `There is no
   undo`); **no** per-host caption strings anywhere in `backup-pruning`;
   both buttons present per row with kept testids; prune + forget-all flows
   still drive the same modals/results (existing assertions L450-500 ports
   unchanged apart from selectors).
2. Forecast pure-function tests (hand-checkable, no live data):
   - dev-shaped arithmetic: `repoBytes=32_901_103`, known rows summing
     44,822 on each of two days → `ratePerDay=44_822`, `forecastAt(…,30) =
     34_245_763`, `(…,90) = 36_935_083`, `(…,365) = 49_261_133`; span = 2.
   - gap honesty: known days Mon + Fri only (span 5) → rate = total/5.
   - unknown rows: rows without `data_added_bytes` excluded from sum,
     counted in `snapshotsTotal`/`knownCount` basis; a `0`-byte known row
     counts as known.
   - ladder: pw-off host, offline host, 0-snapshot host, knownCount=0 host,
     span=1 host (dev today: 23 of 49 known, 1 day) each yield the exact
     B5 reason string and `hasLine=false`.
3. Render test (recharts harness precedent `CombinedHostsGraph.test.tsx:16-36`
   — mock only `ResponsiveContainer` sizing): fixture with one 2-day host +
   one pw-off host → graph container present, one `Line` named for the
   line-host, numbers table shows `43.8 KiB/day` rate (via
   `fmtBytes(44822)`) and the §0.3 projections; empty-state test with dev-today
   fixture (span=1) → `backup-forecast-empty` present, **no** `Line`, table
   row shows ladder rule 6.

### C3. Screenshot gates (designer, before sign-off)

Live dev instance (`:8435`, Tier-1 fast loop per AGENTS.md §5), Pruning tab
active, at **1920 / 1280 / 412 / 869**. Capture before/after PNGs; diff
against baselines; paste both into the session chat (AGENTS.md §10.2).

- **New baselines:** `tests/baselines/backups-forecast-pruning-{1920,1280,412,869}.png`
  (pruning rows + forecast card in its live empty/no-line state, §B6).
- **Superseded (regenerate):**
  `backups-dashboard-tabs-pruning-1920.png`,
  `backups-dashboard-tabs-pruning-1280.png`,
  `dashlayout-pruneconfirm-1920.png` (page behind the unchanged modal
  changes shape).
- **Regenerate only if the diff moves them:** baselines showing the Stats
  retention block (`backups-dashboard-layout-{1920,1280,412,869}.png`,
  `backups-dashboard-tabs-{412,869}.png`) — the L547 copy clause lands there.
  Designer lists every regenerated PNG with before/after sha256 in the
  handover; a baseline whose pixels did not change is not touched.
- Phone gates (412 and 869) must visually prove: both buttons on **one row**
  per host (same baseline line as the host name), short labels, state badge
  legible, meta truncated-not-crushed, no horizontal scrollbar on the
  pruning rows. (Supplementary Playwright bounding-box y-alignment check is
  acceptable tester evidence; the PNG diff remains the gate, per AGENTS.md §2.)

### C4. Acceptance (designer's own layer-1 + proof)

`scripts/test.sh --fast` green (incl. updated pruning test + new forecast
tests); Tier-1 refresh + the four screenshot gates; hand-check §0.3 numbers
reproduced from the designer's fixture test (C2.2); modals exercised once
each in the browser (screenshot of prune-confirm over the new rows).
No push/tag (AGENTS.md §6) — scribe commits after tester PASS.

---

## D. OPEN / out of scope (carried, not this slice)

1. **Retention-capped forecast variant** — rejected v1 (§B4); revisit only
   with a data source that knows retained bytes post-prune.
2. **Live line rendering** — appears automatically once a host's recorded
   sizes span 2+ days (dev expected 2026-12-27/28); until then the live
   graph is the honest empty state (§B6). Tester owns the fixture-proof.
3. `snake-b/c/d` not enumerated in backups summary/list (520/521 OPEN,
   unchanged). Mesh denominator 6/6 + snake-a expand carrier TimeoutError
   (520 F deviation) unchanged by this web-only slice.
4. Sidecar coverage: pre-2026-12-26 snapshots carry no `data_added_bytes`
   (26 of dev's 49 today) — basis copy counts them; backfilling history is
   a backend question for a future session, not a wire change smuggled here.
5. Push of `f9b8fb4` + this slice's commits remains pending the operator's
   word (AGENTS.md §6); planner session made no commits.

## E. Tester slice (525) — gates in one paragraph

Re-measure §0 live tables (quote own numbers); reproduce §0.3 arithmetic
independently; run layer-1; verify kept/renamed testids, phone-row geometry
at 412/869 (PNGs + supplementary y-alignment), both confirm flows, the
no-line ladder against live dev (7 hosts, exact reasons), and the fixture
line-render test; confirm the diff touches only the C1 fence. PASS requires
every §C gate; any deviation is ruled by PM before scribe.

---

*Evidence: `/tmp/wp7-evidence/stackbackup-forecast-planner/` — this spec's
§0 numbers are quoted from `measured.txt` / `measured-tables.md` there.
Planner made no product-code changes; this file is the sole deliverable.*
