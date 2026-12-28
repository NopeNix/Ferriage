# WP-7 — Backup forecast v2: per-stack breakdown, retention plateau, disk headroom, daily repo-size sampler

**Session:** 525 (planner). **Status: FROZEN spec** for the two slices in §F.
**Planner fence honoured:** this file is the sole planner deliverable — no
product code, no fleet mutation, no commits in session 525.

**Builds on (uncommitted, superseded for sign-off):** 522 spec
(`WP-7-backup-forecast-pruning-spec.md`, frozen) + PM amendment 523
(forecast line from ≥5 known snapshots, thin-history marker) as implemented
by the uncommitted 524/524b diff (`web/src/nav/Backups.tsx` + test +
baselines on HEAD `f9b8fb4`). Per the operator's 2026-12-27 correction the
524b forecast card lives in the **Stats panel** (`statsPanel`,
`Backups.tsx:679`ff, card inserted at `:762` inside it), not the Pruning
tab as 522 §B1 had it. **The 524b basic deliverable gets no separate final
sign-off; the enhanced deliverable in this spec gets the final sign-off.**
The v2 designer slice (§F slice 2) therefore lands **on top of** the
524b working-tree diff; nothing is committed between 524b and v2.

Operator approval (2026-12-27): ALL of — per-stack breakdown, history
shape, retention-aware plateau line, disk-headroom horizon, and a backend
daily repo-size sampler so the forecast eventually runs on **measured**
repo growth including pruning effects.

**One graph, one home (522 rule, still binding):** the forecast graph
stays inside the single `backup-forecast` card in the Stats panel. V2
enriches that card; it adds no second graph anywhere.

---

## 0. Measured live state (planner re-measure, 2026-12-27T17:12Z)

Commands (auth-off dev BFF on `:8435`; every command timeout-wrapped):

```sh
curl -sS http://127.0.0.1:8435/api/peer/mesh/backups/summary
curl -sS http://127.0.0.1:8435/api/peer/mesh/backups/list
curl -sS http://127.0.0.1:8435/api/peer/stats
curl -sS http://127.0.0.1:8435/api/backup/defaults
curl -sS http://127.0.0.1:8435/api/stacks/<each-of-20-dev-lanes>/backup-settings
curl -sS http://127.0.0.1:8435/api/peer/mesh
```

Evidence: `/tmp/wp7-evidence/stackbackup-forecast2-planner/`
(`measure.py`, `measured.txt`, `mesh-list.json`, `plateau-trend-math.txt`).
Reproduced below; slices must re-measure before coding (data changes daily).

### 0.1 Summary + host table (identical to 522 §0.1/§0.3 today)

| host | reachable | pw | snapshots | repo_bytes |
|---|---|---|---|---|
| `3774307a9ed5` (dev/self) | true | true | 49 | 32,901,103 (31.38 MiB) |
| `test-p1` | true | true | 0 | 0 |
| `test-p2`…`test-p5`, `snake-a` | true | false | 0 | absent |

Dev: 23 of 49 rows carry `data_added_bytes` (all 2026-12-26, Σ 44,822,
span 1d). Under the 523 amendment (≥5 known, as built in 524b —
`Backups.tsx:260` `hasLine` needs no `spanDays>=2`) **dev already renders a
gross line today**: rate 44,822 B/day → +30d 34,245,763 · +90d 36,935,083 ·
+365d 49,261,133 (46.98 MiB), basis marked `· thin history` (span < 3,
`forecastBasis` `:276`ff). V2 keeps that behaviour byte-identical for
gross-mode hosts.

### 0.2 Dev per-lane table (costed; counts + known sums only, no payloads)

Lane = `snap.stack` (server-decoded `stack=` tag, `internal/api/types.go`
`BackupSnapshot.Stack`; tags fallback measured identical). Empty stack →
`node` lane (0 such rows on dev today). Safety (`pre-restore` tag) rows
carry their `stack=` tag and count in that lane — measured: e.g.
`wp7ui2fx` has 5 `pre-restore` tags among its 7 rows.

| lane | snaps | known | Σ data_added | spanDays | avg/snap | rate/day |
|---|---|---|---|---|---|---|
| costs | 2 | 0 | — | 0 | — | — |
| donly | 4 | 0 | — | 0 | — | — |
| e2smoke498 | 1 | 0 | — | 0 | — | — |
| s3probe | 2 | 0 | — | 0 | — | — |
| s511bk | 3 | 3 | 5,354 | 1 | 1,784.67 | 5,354 |
| skip501b | 4 | 0 | — | 0 | — | — |
| snake | 1 | 0 | — | 0 | — | — |
| wp7d2fx | 3 | 0 | — | 0 | — | — |
| wp7dash1 | 1 | 1 | 1,512 | 1 | 1,512 | 1,512 |
| wp7dash2 | 1 | 1 | 2,501 | 1 | 2,501 | 2,501 |
| wp7fina | 3 | 3 | 7,450 | 1 | 2,483.33 | 7,450 |
| wp7finb | 1 | 1 | 2,496 | 1 | 2,496 | 2,496 |
| wp7finc | 2 | 2 | 5,269 | 1 | 2,634.50 | 5,269 |
| wp7find | 1 | 1 | 2,489 | 1 | 2,489 | 2,489 |
| wp7finfx | 1 | 1 | 2,626 | 1 | 2,626 | 2,626 |
| wp7s4 | 2 | 2 | 3,580 | 1 | 1,790 | 3,580 |
| wp7sched512 | 1 | 1 | 1,504 | 1 | 1,504 | 1,504 |
| wp7ui2b | 2 | 0 | — | 0 | — | — |
| wp7ui2fx | 7 | 0 | — | 0 | — | — |
| zzz510prune | 7 | 7 | 10,041 | 1 | 1,434.43 | 10,041 |

20 lanes, 0 node rows, 11 lanes modelled-with-known-rows, 9 lanes with
zero known rows. Only `zzz510prune` (7 known) meets the ≥5 modelled bar
per-lane today.

### 0.3 Settings-endpoint cost probe (decides §B keep resolution)

`GET /backup/defaults` (self): `200 in 0.004s`,
`{"retention_keep":0,"destination":"","env_keep":7,"effective_keep":7}`.

`GET /stacks/{lane}/backup-settings` for all 20 dev lanes (sequential,
own probe): **Σ 8.728s, mean 0.436s, max 1.229s** — every lane answered
`retention_keep:0, effective_keep:7`. The cost is `knownServices` inside
`settingsResponse` (`internal/backup/handler.go:640`ff →
`composeModelServiceNames` runs `docker compose config` per call,
`handler.go:680`ff). 20 sequential settings fetches on every Backups page
load (×hosts via mesh proxy on real fleets) is **rejected as impractical**
(§B fallback below). Note `api.backupSettings` (`web/src/api/client.ts:501`)
exists and rides the mesh-stack proxy for remote owners — the rejection
is cost, not plumbing.

Keep ladder (server truth, `internal/backup/config.go:288-324`):
`effectiveKeep(stack)` = per-stack `retention_keep>0` > peer defaults
(`peerEffectiveKeep`: defaults > `envKeep` = `Manager.Keep` > 7);
node lane (`stack==""`) takes peer-effective only. The `/backup/defaults`
echo carries `env_keep` + `effective_keep` (peer level, `handler.go:276`ff).

### 0.4 Disk data (measured)

- `GET /peer/stats` latest (self, 0.005s): `disk_used_bytes
  152,864,100,352`, `disk_total_bytes 208,020,189,184`,
  `hostname "ai"` → free 55,156,088,832 B (51.37 GiB).
- `GET /peer/mesh` (15.275s, 150,626 B): each `peers[]` row carries
  `stats` (`PeerStatsSample`, `disk_used_bytes/disk_total_bytes`,
  `web/src/api/types.ts:834-835,847-870`) for p1–p5/snake-a — all reading
  ≈ the **same host disk** (used ≈152,864,70x,xxx, total identical
  208,020,189,184) because the DinD test peers share the dev host
  filesystem. **`mesh.self` has NO stats field** (keys measured:
  `peer_id, version, commit, sync_peers, sync_status`) — a frontend mesh
  join would still need a separate self-stats fetch, and the full mesh
  fetch costs 15.3s vs summary's 1.5s.
- The summary aggregator **already probes `/peer/stats` per remote peer**
  (`internal/backup/summary.go:618`ff `probePeer`) and reads only
  `Latest.Hostname`, discarding the disk fields. Self stats are in-process
  (`peerstats.Sampler.Snapshot()`, `internal/peerstats/peerstats.go:177`).

### 0.5 Plateau worked example on dev live data (keep = 7, §B assumption)

Assumption stated: keep-last **7 on every lane** = dev's measured peer
`effective_keep` (defaults unset → env 7; §0.3). Formula (§B2):

```
plateau = repo_bytes_now + Σ_lanes max(0, keep − laneCount) × avgAddedPerSnap(lane)
avgAddedPerSnap(lane) = Σ known data_added / knownCount   (known rows only)
lanes with 0 known rows: contribute 0, listed unmodelled
```

| lane | cnt | known | avg/snap | headroom to 7 | contribution |
|---|---|---|---|---|---|
| s511bk | 3 | 3 | 1,784.67 | 4 | 7,138.67 |
| wp7dash1 | 1 | 1 | 1,512.00 | 6 | 9,072.00 |
| wp7dash2 | 1 | 1 | 2,501.00 | 6 | 15,006.00 |
| wp7fina | 3 | 3 | 2,483.33 | 4 | 9,933.33 |
| wp7finb | 1 | 1 | 2,496.00 | 6 | 14,976.00 |
| wp7finc | 2 | 2 | 2,634.50 | 5 | 13,172.50 |
| wp7find | 1 | 1 | 2,489.00 | 6 | 14,934.00 |
| wp7finfx | 1 | 1 | 2,626.00 | 6 | 15,756.00 |
| wp7s4 | 2 | 2 | 1,790.00 | 5 | 8,950.00 |
| wp7sched512 | 1 | 1 | 1,504.00 | 6 | 9,024.00 |
| zzz510prune | 7 | 7 | 1,434.43 | 0 | 0 |
| 9 zero-known lanes (costs, donly, e2smoke498, s3probe, skip501b, snake, wp7d2fx, wp7ui2b, wp7ui2fx) | 24 snaps | 0 | — | — | 0 (unmodelled) |

**Plateau = 32,901,103 + 117,962.50 = 33,019,065.5 B ≈ 31.49 MiB**
(exact fraction `66038131/2`, `plateau-trend-math.txt`). Days to plateau
at the gross rate: 117,962.5 / 44,822 = **2.63 days** — on today's test
data the dashed line flattens almost immediately; that is the honest
model output, not a bug (test lanes are near-empty).

### 0.6 Code refs the spec leans on (all `@f9b8fb4` + 524b diff)

- Forecast (524b): `Backups.tsx:207-280` (`ForecastHost`, `forecastForHost`,
  `forecastHosts`, `forecastBasis`), card `:611-677` in `statsPanel`
  `:679`ff; `dayKeyLocal:188`; defaults-per-peer load `:368`ff
  (`defaultsByPeer`, `api.getBackupDefaults`, loaded-once set — already
  fetched for the Defaults tab, reusable at zero new fetch cost).
- Summary fan-out: `internal/backup/summary.go:65-73` routes,
  `:611-612` remote `repo_bytes` passthrough, `:618-635` stats probe,
  `:635-644` `applyStatus`; self row via `SelfStatus`→`List`
  (`cmd/peer/main.go:432`ff), shared cache `:421`ff.
- Owner list: `internal/backup/backup.go:3195`ff `List` — pw/init gate,
  sidecar merge, `RepoBytes` fill via cached helper `:3233`;
  `RepoBytes` cache `:3044` (30s TTL, 8s sub-budget, `stale` serve);
  size sidecar append/load `:3103-3170` (`backup-sizes.jsonl`, last-wins,
  torn-line skip, 16 MiB cap — the §D storage precedent).
- Scheduler: `internal/backup/scheduler.go:279` `ScheduleLoop` (immediate
  first tick, then 60s), `:306` `scheduleTick` (reads configs only — §4.1
  comment `:16`ff forbids a `List()` per tick), `:50` `scheduleNow` clock
  seam; launched `cmd/peer/main.go:557` unless
  `FERRIAGE_BACKUP_SCHEDULE_DISABLE=1`.
- statsdb: `internal/statsdb/statsdb.go:1-200` — 5s tick, schema has no
  repo-bytes column, tiered *lossy* thinning (gauges → window mean),
  2y retention; `Sample` aliases `api.PeerStatsSample`. Peerstats sampler
  + ring: `internal/peerstats/peerstats.go:177,247,409`.
- Wire types: `internal/api/types.go:761-766` `BackupPeerSummary.RepoBytes
  *int64`, `:570-574` `BackupStatus.RepoBytes`; openapi schemas
  `internal/api/openapi.go:2635,2852`; web types generated
  (`web/package.json:13` `gen`, `scripts/test.sh:174` `gen:check`).

---

## A. Per-stack forecast (frontend, v2)

### A1. Model (pure functions, `Backups.tsx`, exported for tests)

Lane key per snapshot row: `snap.stack` when a non-empty string, else
`"node"` (rows with no stack tag — node-scope backups; safety rows keep
their stack lane, `pre-restore` tag ignored for grouping).

```ts
export interface ForecastLane {
  lane: string;               // stack name or "node"
  snapshotsTotal: number;     // all rows in lane (host repo)
  knownCount: number;         // rows with finite data_added_bytes >= 0 (522 §B2.1 rule)
  knownTotalBytes: number;    // Σ data_added over known rows ("Recorded")
  spanDays: number;           // inclusive local-day span of known rows (0 if none)
  ratePerDay: number | null;  // knownTotalBytes / spanDays (null if spanDays 0)
  modelled: boolean;          // knownCount >= 5
  reason: string | null;      // exact copy when !modelled (A3)
}
export function forecastLanesForHost(snaps: BackupSnapshot[]): ForecastLane[]
export function forecastLanes(peers: BackupRow[], list: BackupMeshListResponse | null): Map<string, ForecastLane[]>
```

Rules: known-row rule, `dayKeyLocal` bucketing and inclusive span are
**identical** to 524b `forecastForHost` (extract shared internals; host
numbers must not drift by one byte). `modelled` = `knownCount >= 5` only
(523 amendment; no span minimum per-lane — a lane with 5 known rows on
one day shows its one-day rate, labelled by its span in the row reason/
basis cell). Host-level `forecastForHost` is unchanged.

**"Now" per lane is deliberately NOT a stored-bytes share.** Dedup means
no per-lane stored size exists in the data. The lane's `knownTotalBytes`
(sum of recorded `data_added_bytes`) is shown as **Recorded** — what the
lane's known snapshots recorded as added. It is labelled as recorded
added, never as stored bytes, and lane `Recorded` values are not
presented as a partition of `repo_bytes` (they sum to the host's
`knownTotalBytes`, which is ≤ the gross-added accounting, not the repo).

Projected per lane (modelled only): `Growth +365d = ratePerDay × 365`
(fmtBytes). It is the lane's own gross growth over a year at its current
rate — additive across lanes only insofar as the host gross line is
(Σ lane rates ≈ host rate when spans coincide). Labelled "at this rate".

### A2. UI structure (decided: table only, no per-stack graph, no toggle)

Inside the existing `backup-forecast` card, **below** the per-host
numbers table, one sub-section:

- Heading (`data-testid="backup-forecast-by-stack"` on the section):
  `By stack` + one-line sub (`text-xs text-muted-foreground`):
  "Recorded sizes are what each stack's backups added when they ran —
  shared (deduplicated) data isn't split between stacks."
- For each host in `peers` order with `snapshotsTotal > 0` (hosts with
  zero snapshots render nothing here): host sub-heading
  (`data-testid="backup-forecast-stack-host-<slug>"`,
  `"<label> — by stack"`), then a `text-xs tabular-nums` table
  (`data-testid="backup-forecast-stack-table-<slug>"`) with columns
  `Stack | Snaps | Known | Avg/day | Recorded | Growth +365d`.
- Row selection (decided, deterministic): sort lanes by
  `(knownTotalBytes desc, snapshotsTotal desc, lane asc)`; render the
  **top 5** lanes as rows; if the `node` lane exists and is not in the
  top 5, render it as an extra row directly after the top 5
  (`data-testid="backup-forecast-stack-<hostSlug>-node"`); all remaining
  lanes collapse into ONE aggregate row
  (`data-testid="backup-forecast-stack-<hostSlug>-other"`):
  `"+N more stacks"` with summed Snaps/Known/Recorded, `—` for
  Avg/day + Growth, and the thin reason (A3). Top-5 rows carry
  `data-testid="backup-forecast-stack-<hostSlug>-<laneSlug>"`
  (`slug()` precedent `:58`).
- Modelled row: Avg/day `fmtBytes(rate)+"/day"`, Growth
  `fmtBytes(rate×365)`. Unmodelled row (known < 5): `—` for both, and the
  Stack cell gains the reason as muted suffix text (A3) — no fake numbers
  anywhere.
- The other-row is omitted when nothing remains. Hosts whose lanes are
  all unmodelled still render their (top-5 + other) table — that is the
  honest current state on dev (only `zzz510prune` modelled today).

**No per-stack lines in the graph.** The graph stays per-host only
(522 one-graph-home rule + top-consumers-as-lines would need a second
chart home). The table is the per-stack surface in v2; a toggle/second
graph is out of scope (§F OPEN).

### A3. Thin-lane copy (frozen templates)

- Lane row reason: `only <knownCount> of <snapshotsTotal> with recorded sizes — needs 5+`
  (knownCount 0 → `no recorded sizes yet`).
- Other-row suffix: `<N> more stacks, <K> with recorded sizes total — each under 5, no per-stack rate`.

Basis `title` attributes carry the same strings (522 precedent).

---

## B. Retention-plateau line (frontend model, gross mode only)

### B1. Keep resolution (decided: peer defaults already on the page)

Per-host keep `K` = **`defaultsByPeer[peer].effective_keep`** — already
fetched once per peer by the 518 defaults load (`Backups.tsx:368`ff,
`GET /backup/defaults` self / `GET /peer/mesh/backups/defaults?peer=`
remote; rides `api.getBackupDefaults`, `web/src/api/client.ts:530`ff).
That value is peer-level truth (`defaults retention_keep > env`, server
`peerEffectiveKeep`) and is correct for the node lane. It does **not**
include per-stack `retention_keep` overrides — fetching those per lane
was measured at **8.728s Σ / 0.436s mean for dev's 20 lanes** (§0.3,
compose-config-bound) and is rejected for page load.

**Honest fallback, labelled on the line:** plateau copy states the
assumption verbatim: `assumes keep-last <K> on every stack`. If a host's
defaults have not loaded (or the fetch failed), that host gets **no
plateau** (`—` + basis `keep-last unknown — plateau not estimated`),
never a silent 7. The shared 7 is only ever used inside the server's
own `effective_keep` echo.

### B2. Plateau math (upper-bound estimate, labelled)

```ts
export interface PlateauHost {
  plateauBytes: number | null;  // repoBytes + Σ modelled contributions (unrounded float)
  keepUsed: number | null;      // K actually used (null = no plateau)
  modelledLanes: number;        // lanes with knownCount > 0 contributing
  unmodelledLanes: number;      // lanes with knownCount === 0 (+ lanes when host has no line)
  daysToPlateau: number | null; // (plateau − repo) / host gross rate
}
export function plateauForHost(f: ForecastHost, lanes: ForecastLane[], keep: number | null): PlateauHost
```

- Per lane with `knownCount > 0`:
  `contribution = max(0, K − lane.snapshotsTotal) × (lane.knownTotalBytes / lane.knownCount)`.
  Lanes with `knownCount === 0`: contribute 0, counted in
  `unmodelledLanes` (listed in basis copy when > 0).
- `plateauBytes = f.repoBytes + Σ contributions` (unrounded; `fmtBytes`
  rounds for display only).
- **Lower-bound plateau by construction:** after a lane reaches K
  retained snapshots, each new snapshot's added bytes are assumed fully
  offset by a pruned snapshot's freed bytes (freed == added). Real dedup
  usually means the pruned snapshot frees *less* than the new one added
  (shared chunks survive), so the total keeps creeping **above** the
  line — the true plateau is at or above this estimate. B3 copy freezes
  exactly this direction: "dedup usually frees less than a new snapshot
  adds, so the real plateau is usually higher than this line".
- Curve: `plateauAt(day) = min(hostGross(day), plateauBytes)` where
  `hostGross(day) = forecastAt(repoBytes, ratePerDay, day)`. One kink per
  host at `daysToPlateau`; beyond it, flat. No per-lane staggered curves
  in v2 (aggregate only).
- **Eligible hosts:** gross-mode line hosts only (`f.hasLine && ratePerDay
  > 0 && K !== null`). Trend-mode hosts (§E) get NO plateau line — the
  measured trend already includes pruning effects; drawing both would
  double-model. No-line hosts: `—`.

### B3. Graph + copy (frozen-ish)

- Second `<Line>` per eligible host: same colour, `strokeDasharray="6 4"`,
  `strokeWidth={2}`, `dot={false}`, `isAnimationActive={false}`,
  `name={\`${label} · plateau\`}`. Data days = sorted union of
  `[0,30,90,180,365]` and `ceil(daysToPlateau)` per eligible host
  (clamped ≤365), every eligible host evaluated via `plateauAt` at every
  union day so segments are exact at the kink (gross hosts likewise
  evaluated at all union days — identical values, straight lines).
- X domain/ticks unchanged (`[0,365]`, or §E's widened domain when a
  trend host is present — union rule there).
- Per-host table gains a `Plateau` column (after `+1y`, before `Basis`):
  value `fmtBytes(plateauBytes)` or `—`; `data-testid="backup-forecast-plateau-<slug>"`.
- Card caveat (`backup-forecast-caveat`) gains this frozen clause after
  the existing gross sentence (existing 524b text kept verbatim, clause
  appended): **"Dashed lines estimate where each repository levels off
  if keep-last pruning keeps up (assumes keep-last \<K\> on every stack);
  real deduplication usually frees less than a new snapshot adds, so the
  real plateau is usually higher than the dashed line."** `\<K\>` is
  per-host — with mixed K values the sentence uses the generic form
  `assumes the per-host keep-last shown in the table` when Ks differ;
  the designer picks per the actual rendered set (single-K hosts show
  that K). Basis cell appends for plateau hosts:
  ` · plateau assumes keep-last <K>/stack` + (unmodelled > 0)
  ` · <N> stack(s) unmodelled`.
- Aria-label (`forecastAria`) appends plateau values for line hosts:
  `…, plateau ≈ <fmtBytes> if keep-last pruning keeps up`.

### B4. Worked example (dev live, §0.5 — the designer's hand-check)

Keep 7 (measured `effective_keep`). Plateau **33,019,065.5 B ≈ 31.49 MiB**,
`daysToPlateau = 2.63` → kink day `ceil = 3`. Graph values:
day 0 → 32,901,103; day 3 → 33,019,065.5 (kink, capped); days 30/90/180/365
→ 33,019,065.5 flat. Gross line at +365: 49,261,133. Basis:
`avg/day over 1 day(s) 2026-12-26..2026-12-26 · 23 of 49 snapshots have recorded sizes · thin history · plateau assumes keep-last 7/stack · 9 stack(s) unmodelled`.
Unit test must reproduce the §0.5 table exactly (fractions above).

---

## C. Disk headroom (backend additive fields — decided over frontend mesh join)

### C1. Decision

**(ii) Backend additive fields on the backups-summary peer rows.**
Chosen over (i) frontend `GET /peer/mesh` join because measured:
mesh.self carries no stats (§0.4) so (i) still needs a self fetch;
full mesh = 15.275s vs summary 1.5s; and the summary aggregator already
probes `/peer/stats` per remote peer and discards exactly the two disk
fields needed (`summary.go:618`ff) — zero new dials, zero new fetches.

New fields on `api.BackupPeerSummary` (`internal/api/types.go:754`ff):

```go
DiskUsedBytes  *int64 `json:"disk_used_bytes,omitempty"`
DiskTotalBytes *int64 `json:"disk_total_bytes,omitempty"`
```

Pointer honesty mirrors `RepoBytes` (absent = unknown; a real 0-total is
not a plausible disk, but the pointer keeps the contract uniform).
OpenAPI `BackupPeerSummary` schema gains both (`format int64`); web
types regen (§F slice 1). `BackupStatus` is **not** extended — disk is a
host fact the reporting peer already probes; the owner `/backup` wire
stays unchanged.

Fill rules:

- **Remote rows:** in `probePeer`'s existing `/peer/stats` probe
  (`summary.go:618`ff), alongside `Latest.Hostname`, copy
  `Latest.DiskUsedBytes/DiskTotalBytes` when `DiskTotalBytes > 0`
  (zero-total sample = unknown/never-sampled ⇒ both absent). Probe
  failure ⇒ absent (row otherwise unchanged).
- **Self row:** new optional `SummaryHandler.SelfStats func() (used,
  total uint64, ok bool)` wired in `cmd/peer/main.go` beside the
  existing `SelfStatus`/`SelfList` wiring (`:432`ff) from
  `sampler.Snapshot().Latest` (`internal/peerstats/peerstats.go:177`):
  `ok = Latest.DiskTotalBytes > 0`. Nil `SelfStats` (tests, unwired) ⇒
  absent. Peerstats-disabled deploys serve an empty ring ⇒ absent —
  honest "disk unknown", never fabricated.
- **Join key:** none needed frontend-side — fields ride the summary row
  whose `peer` id already keys every other forecast join (524b
  `forecastHosts`). This eliminates the hostname-vs-peer-id pitfall
  (summary `hostname` is cosmetic; `peer` is the id — §0.4 mesh peers
  even use the peer_id as `url` on this fleet).

### C2. Frontend consumption (designer slice)

Forecast table gains two columns after `Plateau`, before `Basis`
(`min-w` on the table grows accordingly; wrapper stays the single
allowed `overflow-x-auto`):

- `Free disk`: `fmtBytes(total − used) + " free"` + muted second line
  `+365d growth = <pct>% of disk` when the host has a rate
  (`ratePerDay×365/total×100`, 2 dp under 1%, else 1 dp); disk absent ⇒
  `disk unknown`. `data-testid="backup-forecast-disk-<slug>"`.
- `Backups alone fill free space in`: `free / ratePerDay` days, formatted
  by frozen `fmtFillDays`: `< 548d → ≈<N>d`, else `≈<Y.Y>y` (1 dp,
  trailing `.0` trimmed); only when disk known **and** `ratePerDay > 0`;
  else `—` (no-line hosts keep `—` even with disk known — no rate, no
  claim). `data-testid="backup-forecast-fill-<slug>"`.

Dev hand-check (§0.4): free 55,156,088,832 B · rate 44,822/day → **≈1,230,558d
≈ 3,370.3y** (displayed years form) · +365 growth 16,360,030 B = **0.01%**
of disk. Footnote under the table (`backup-forecast-disk-note`,
`text-xs muted`): "Disk is the host filesystem each peer reports for
itself; test containers share the host disk, so their rows describe the
host, not a container quota." — the DinD caveat, never overclaimed.

---

## D. Daily repo-size sampler (backend — the sustainable core)

### D1. What / when it records

Once per **peer-local calendar day**, one point `{day, repo_bytes}` for
the peer's **own** restic repo. Sampled only when the repo is
initialized **and** a password is set (the exact gate `Manager.List`
already applies, `backup.go:3195`ff) — otherwise **no point** (never a
fabricated 0 series). An initialized-but-empty repo IS a real point
(`repo_bytes: 0`, the existing pointer-honesty precedent).

### D2. Where stored (decided: peer-local append file, sidecar precedent)

**`.ferriage/backup-repo-history.jsonl`** beside the size sidecar
(`backup.go:3103` `sidecarPath()` → `.ferriage/backup-sizes.jsonl`):
append-only JSON lines, best-effort (write failure never fails the
caller), never synced (`.ferriage/` is peer-local derived view —
statsdb package comment, `statsdb.go:22`ff, same placement rule).

Rejected: **statsdb**. Its `samples` schema is the fixed
`PeerStatsSample` shape at 5s cadence (`statsdb.go:130`ff) with tiered
*lossy* thinning (gauges averaged per window) — a daily-gauge column
would be corrupted by the mean-thinning tiers and would need a schema
migration + thinning-rule exemption, all to store 1 row/day. The file
is the size-sidecar pattern applied to a second derived series; cost is
one small append + tail-read.

Line format (frozen):

```json
{"day":"2026-12-27","repo_bytes":32901103,"sampled_at":"2026-12-27T17:12:00Z"}
```

`day` = peer-local `YYYY-MM-DD` of the sample instant (the clock's own
location — `time.Time.Format("2006-01-02")` on the local `time.Now()`
value, mirroring frontend `dayKeyLocal` semantics server-side);
`sampled_at` = UTC RFC3339. Load semantics mirror `loadSizeRecords`:
missing file ⇒ empty; torn/malformed lines skipped; **last line per day
wins** (same-day re-samples overwrite logically); >16 MiB file ⇒
missing-treatment (empty, never error).

**Rotation:** after an append, if the file holds > 182 lines, rewrite it
(tmp + rename, `saveScheduleStateLocked` precedent `scheduler.go:82`ff)
keeping the last 180 lines. 180 daily points ≈ 6 months ≥ the 90-point
API window (§D4) with margin. Rotation is best-effort under the sampler
mutex; a failed rewrite never blocks the append path. (Pre-existing
sidecar rotation for `backup-sizes.jsonl` remains its own OPEN — §F.)

### D3. Trigger (decided: one writer function, two call sites)

```go
// internal/backup/backup.go (new)
func (m *Manager) maybeSampleRepoHistory(ctx context.Context, known *int64)
```

Semantics: if today's `day` already has a point → return **before** any
restic call. Else bytes = `*known` when non-nil, else `m.RepoBytes(ctx)`
(shared 30s cache, `backup.go:3044`); `!ok` → no point. Append one line
(+ rotation check). All errors swallowed (log at most).

- **Primary: scheduler tick.** `ScheduleLoop`'s first tick is immediate
  (`scheduler.go:279`), so boot samples; the 60s tick then samples on
  day rollover. Hook at the top of `scheduleTick` (`scheduler.go:306`):
  `h.maybeSampleRepoHistoryTick(ctx)` → `h.mgr().maybeSampleRepoHistory(ctx, nil)`
  using the `scheduleNow()` clock seam so tests pin day boundaries by
  fake clock. The tick body otherwise stays config-only (§4.1 comment):
  the day-check reads one ≤182-line file, and the only restic cost is
  the cached `RepoBytes` (30s TTL shared cache, `cmd/peer/main.go:421`ff)
  at most once per day.
- **Secondary (opportunistic, same function): `Manager.List`,** after
  the pw/init gate and `RepoBytes` fill (`backup.go:3233`): pass the
  already-computed value (`known`) so summary/list reads create today's
  point with zero extra restic calls, incl. when
  `FERRIAGE_BACKUP_SCHEDULE_DISABLE=1` left the loop unstarted
  (`main.go:557`). Remote peers sample the same way when the reporting
  peer probes their `GET /backup`.

Tester force-surface: restart/refresh the peer (boot tick) or hit
summary once → today's point exists. No waiting a day, no debug endpoint.

### D4. API surface (decided: rides summary + status, no new endpoint)

```go
// internal/api/types.go (new)
type RepoBytesPoint struct {
    Day   string `json:"day"`   // peer-local YYYY-MM-DD
    Bytes int64  `json:"bytes"` // measured raw-data repo size that day
}
```

- `BackupStatus.RepoBytesHistory []RepoBytesPoint \`json:"repo_bytes_history,omitempty"\``
  — filled by `List` (tail ≤90 distinct-day points, ascending; loaded
  from the §D2 file, last-wins dedup). Absent (omitempty) when pw unset /
  uninitialized / no points — never `[]`, never fabricated. A real
  `{"day":…,"bytes":0}` point for an empty initialized repo is data and
  is served.
- `BackupPeerSummary.RepoBytesHistory []RepoBytesPoint` (same json tag)
  — self via `applyStatus` (`summary.go:635`ff extended: Status carries
  the slice; internal `Status` gains the field, `json:"-"` like
  `RepoBytes` at `backup.go:91`); remote via `probePeer` passthrough
  (`summary.go:612` precedent — rides the already-probed `GET /backup`,
  zero new dials).
- OpenAPI: new `RepoBytesPoint` component schema; `repo_bytes_history`
  (array of it) on both `BackupStatus` (`openapi.go:2635`) and
  `BackupPeerSummary` (`:2852`); **regen web types**
  (`cd web && npm run gen`, `gen:check` gate `scripts/test.sh:174`).
- Audit: both surfaces are existing GET reads (`/backup`,
  `/peer/mesh/backups/summary`) — no new route, no middleware change;
  tester verifies no new audit entries appear for either.
- Cost: `restic stats --mode raw-data` ≈0.87s measured (506) — but the
  sampler only ever calls it through the shared 30s cache (§D3
  day-check first), so steady-state cost is one file read per List/tick
  and ≤1 stats exec per day per peer (cache-cold boot excepted).

### D5. Backend tests (slice 1, exact)

New/extended in `internal/backup/` (fake-clock + fake-restic harnesses:
`dashboard_test.go` `dashCount` precedent, `scheduler_test.go` clock seam):

1. Day boundary: fake clock day1 tick → point day1; same-day second tick
   → still 1 point, **no second stats exec** (counted); next-day tick →
   day2 point.
2. pw-unset / uninitialized: List + tick write **no file**; status wire
   omits `repo_bytes_history` entirely.
3. Boot sample: first `scheduleTick` (and separately first `List`)
   writes today's point.
4. Rotation: seed 183 lines → append triggers rewrite to last 180,
   today present, oldest dropped; malformed lines tolerated on load.
5. Empty initialized repo: `bytes:0` point present on wire (distinguishes
   real-zero from absent, pointer-honesty precedent).
6. Summary present/absent: self + ok-peer rows carry ≤90 ascending
   points; nopw peer row omits the field (dashboard-test shape,
   `dashboard_test.go:459`ff extended with the history field).
7. Disk fields (§C): remote row copies probe disk values; zero-total
   stats → absent; self row via injected `SelfStats`; nil `SelfStats`
   → absent.

---

## E. Forecast v2 consumption — measured-trend mode (frontend)

### E1. Eligibility + slope (exact)

Per host, from `row.repo_bytes_history` (new summary field, §D4; absent
on older peers ⇒ gross fallback, no error):

1. Dedup by `day` (last wins — server already dedups; frontend re-dedups
   defensively), sort ascending by day string. Points with non-finite or
   negative `bytes` or unparseable `day` are dropped.
2. Window: points with `day > lastDay − 30d` (i.e. within the 30 calendar
   days ending at the last point). **Trend mode requires ≥7 points in
   the window.** (<7 → gross model 524b, labelled — E3.)
3. `x = (day − firstWindowDay).days` (integer day index from the window's
   first day), `y = bytes`. Least-squares slope
   `s = Σ(x−x̄)(y−ȳ) / Σ(x−x̄)²` (float64, unrounded; `Σ(x−x̄)² = 0`
   impossible for ≥7 distinct days, but guard → gross fallback).
4. Anchor: last point `(lastDay, lastBytes)`. Projection for `d ≥ 0`
   days ahead of lastDay:
   `proj(d) = s < 0 ? lastBytes : lastBytes + s·d`, floored at `lastBytes`
   (negative slope ⇒ flat at last value — never projected below the last
   measured size, and trivially never below 0 since `lastBytes ≥ 0`).
   `s == 0` ⇒ flat (valid trend line).

### E2. Graph in trend mode

Axes widen: X `domain=[-30,365]`, ticks `[-30,0,30,90,180,365]`,
formatter `v<0 → v+"d"`, `0 → "now"`, else `"+<v>d"`. (Gross-only charts
keep 522's `[0,365]` domain exactly.)

Per trend host, **two** series replacing its gross line:

- **Measured (solid):** `<Line dataKey="<peer>#hist" name="<label>">`,
  points only at measured days, x = `(pointDay − todayLocal).days`
  (≤ 0), y = bytes; `connectNulls={false}`.
- **Projection (dashed):** `<Line dataKey="<peer>#proj"
  name="<label> · trend" strokeDasharray="6 4">`, points at
  `x ∈ {lastOffset, 0, 30, 90, 180, 365}` with
  `y = proj(x − lastOffset)` — the segment starts at the last measured
  point and crosses day 0, sharing colour with the measured line.
  Chart data rows = union of all needed x values across hosts; hosts
  contribute via their own keys (null elsewhere, `connectNulls={false}`
  per series).

Gross hosts in a mixed chart keep their single solid line at x ≥ 0 and
their dashed plateau (§B) — plateau remains gross-mode-only. Legend
distinguishes via the `· plateau` / `· trend` suffixes + dash patterns.
Aria-label gains per trend host: `<label> measured <fmtBytes(lastBytes)>
on <lastDay>, trend <signed fmtBytes(slope)>/day → <fmtBytes(proj(365))>
in 365 days`.

Table in trend mode: `Avg/day` header cell value becomes
`trend/day` semantics — cell text
`"${s<0 ? "−" : ""}${fmtBytes(Math.abs(s))}/day"` (minus sign U+2212 when
shrinking); `Now` = `fmtBytes(lastBytes)`; `+30/+90/+1y` from `proj`
(anchored at lastDay; the +Nd columns are days ahead of **lastDay** —
basis copy names lastDay so the anchor is never ambiguous);
`Plateau` = `—`; `Basis` =
`trend over <N>d measured <firstDay>..<lastDay> · <W> daily repo sizes`
(+ ` · shrinking` when `s<0`). `data-testid="backup-forecast-basis-<slug>"`
reused.

### E3. Fallback labelling (gross mode unchanged)

Hosts without trend eligibility render exactly 524b gross + §B plateau +
§C disk. Their basis keeps the 524b template (incl. `· thin history`
when `spanDays < 3`). The card caveat gains one frozen sentence:
**"Solid history and dashed trend lines use measured daily repository
sizes (including pruning effects); hosts without a week of daily sizes
use the gross model above."**

### E4. Hand-checkable trend fixture (unit test must reproduce exactly)

Points (MiB, day 0..9): `101,102,103,104,105,102,103,104,105,106`
(the day-5 dip = a prune). Window = all 10 (≥7 ✓). Least-squares slope
**s = 13,631,488⁄33 = 413,075.3939… B/day (0.393939 MiB/day)**; last =
111,149,056 (106 MiB exactly). Projections (rounded display integers;
compute unrounded, `fmtBytes` at render):

- +30d = 123,541,318 B (117.8182 MiB)
- +90d = 148,325,841 B (141.4545 MiB)
- +365d = 261,921,575 B (249.7879 MiB)

Negative-slope fixture: `y = 5,000,000 − 100,000·x`, x=0..9 → s = −100,000,
last = 4,100,000 → all projections flat **4,100,000** (floor rule).
Dev live today = gross mode (§0.1/§0.5 numbers unchanged); trend mode is
fixture-proven until the sampler (§D) accumulates ≥7 daily points
(≈2027-01-03 on dev if peers stay up — tester re-measures, never assumes).

---

## F. Slice split + acceptance

**Order: backend sampler slice first, designer enrichment second.**
Dependency honesty: §§A/B/E-frontend could be *written* against a
fixture before the backend lands, but §C disk fields and §E history
input only exist once slice 1 ships, and shipping trend UI against a
stub risks a fake-data path reaching users. The designer slice therefore
lands on the real wire fields; its unit fixtures (E4) still prove the
math independent of live accumulation.

### Slice 1 — backend (session 526, fence: `internal/**`, `cmd/peer/main.go` wiring only, generated web types)

| file | change |
|---|---|
| `internal/backup/backup.go` | §D2/D3 sampler: history file consts/load/append/rotation/`maybeSampleRepoHistory`; `List` fills `Status.RepoBytesHistory` + samples (known-value path); internal `Status` history field (`json:"-"`) |
| `internal/backup/scheduler.go` | `scheduleTick` hook → tick sample (nil-known path, `scheduleNow` clock) |
| `internal/backup/summary.go` | `applyStatus` + `probePeer` copy `RepoBytesHistory`; `probePeer` copies disk fields; `SelfStats` hook on `SummaryHandler` |
| `internal/api/types.go` | `RepoBytesPoint`; `RepoBytesHistory` on `BackupStatus` + `BackupPeerSummary`; `DiskUsedBytes/DiskTotalBytes *int64` on `BackupPeerSummary` |
| `internal/api/openapi.go` | `RepoBytesPoint` schema + both fields on both schemas |
| `cmd/peer/main.go` | wire `SelfStats` from `sampler.Snapshot()` beside existing summary wiring (only intentional touch) |
| `internal/backup/*_test.go` | §D5 tests (new `repohistory_test.go` + dashboard-test extensions) |
| `web/src/api/types.ts` | **generated only** (`npm run gen`) — no hand edits |

Explicitly not touched: restic formats, sidecar format, scheduler due
logic, audit middleware, any web `.tsx`. Acceptance: §D5 tests green;
`scripts/test.sh --fast` green incl. `gen:check`; Tier-1 refresh →
live proof: summary shows `repo_bytes_history` with today's point on dev
+ disk fields on all 7 rows (`disk unknown` = absent field, checked not
assumed); point count grows by exactly 1 across a forced day-boundary
test-clock run in unit tests (live day-boundary waits for calendar).

### Slice 2 — designer enrichment (session 527, fence: `web/src/nav/Backups.tsx` + `Backups.test.tsx` + baselines, on top of the uncommitted 524b diff)

| file | change |
|---|---|
| `web/src/nav/Backups.tsx` | §A lanes model + by-stack section; §B plateau model/line/column/copy; §C disk/fill columns + note; §E trend mode/graph widening; shared `dayKeyLocal` internals reused (524b helpers kept/exported) |
| `web/src/nav/Backups.test.tsx` | §A/§B/§C/§E unit + render tests (fixtures §0.5, §E4, negative-slope, mixed-mode chart, thin-lane reasons, disk-unknown, keep-unknown) |
| `tests/baselines/*.png` | supersede `backups-forecast-stats-{1920,1280,412,869}.png` (524b set); regenerate prune-confirm/`backups-dashboard-*` only if pixels move (list every regenerated PNG + before/after sha256) |

New testids (existing `backup-forecast*` kept verbatim): section
`backup-forecast-by-stack`; per-host `backup-forecast-stack-host-<slug>`,
`backup-forecast-stack-table-<slug>`,
`backup-forecast-stack-<hostSlug>-<laneSlug>`, `-node`, `-other`;
columns `backup-forecast-plateau-<slug>`, `backup-forecast-disk-<slug>`,
`backup-forecast-fill-<slug>`; footnote `backup-forecast-disk-note`.
No client change: `api.backupsSummary()` type gains the fields via
generated types (slice 1); `defaultsByPeer` already loaded (§B1).

Acceptance: layer-1 green (`scripts/test.sh --fast`); Tier-1 refresh;
screenshot gates at **1920/1280/412/869** on the Stats surface (wide rail
+ narrow Stats tab), before/after PNGs pasted in-session; hand-checks
§0.5 (plateau 33,019,065.5 B, kink day 3) and §E4 reproduced from
fixtures; live dev shows gross+plateau+disk today (trend stays
fixture-proven until ≥7 daily points exist). Phone gates prove no
horizontal page scrollbar (table wrapper scrolls internally only).

Tester slice (528): re-measure §0; replay §D5 live (force a point via
restart/summary, verify day-uniqueness + ≤90 window + pw-off omission);
verify §C fields present/absent per row incl. DinD footnote; run all
fixture hand-checks; confirm fences (slice 1 touches only its table,
slice 2 only its table); screenshot gates. Scribe (529) commits both
slices + 524b base as the enhanced deliverable for final operator
sign-off — **no push/tag/release without the operator's word (§6).**

### OPEN / carried

1. Per-stack `retention_keep` in plateau — declined on measured cost
   (§0.3); revisit only behind a cheap bulk-settings read (backend
   question, not a frontend N+1).
2. Per-stack graph lines / toggle — table-only v2 (§A2); revisit if the
   operator asks after seeing the table.
3. `snake-b/c/d` still uneumerated in summary/list (520/521 OPEN);
   mesh-read carrier timeouts unchanged by these slices.
4. Peer-local day vs browser-local day can differ by ±1 across timezones
   — history `day` strings are peer-local; frontend offsets parse them
   as calendar labels (§E1). Accepted v2 approximation, basis names the
   day range.
5. Size-sidecar (`backup-sizes.jsonl`) rotation still OPEN from 515 —
   §D2 rotation is specified for the new file only; do not conflate.
6. Push of `f9b8fb4` (ahead 2) + all uncommitted slices remains pending
   the operator's word; planner made no commits.

---

*Evidence: `/tmp/wp7-evidence/stackbackup-forecast2-planner/` —
`measured.txt` (per-lane/settings/mesh/disk numbers quoted in §0),
`measure.py`, `mesh-list.json`, `plateau-trend-math.txt` (exact-fraction
plateau + trend arithmetic). Planner ran read-only probes only; no
fleet mutation, no product-code changes; this file is the sole
deliverable.*
