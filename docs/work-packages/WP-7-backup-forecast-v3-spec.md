# WP-7 — Backup forecast v3: per-lane simulation with auto-pruning (reality line)

Session 527f planner spec. **Supersedes the primary-line choice** in
522 §B4 (gross as the primary solid line) and 525 §B/§E line roles.
Everything else in 522/525 (placement, palette, table skeleton, sampler
§D, disk §C, by-stack table §A) stands unchanged unless this spec says
so explicitly. Frozen predecessors:
`WP-7-backup-forecast-pruning-spec.md` (522),
`WP-7-backup-forecast-v2-spec.md` (525).

Operator feedback driving v3 (verbatim): *"Gross projection — where each
repository ends up if nothing is ever pruned or deleted"* → *"i dont
like that, it should reflect reality as close as possible, find out a
good way to do predictions about the real growth including auto
pruning"*.

**Read-only planner session:** no product code, no fleet mutation, no
commit. Measured evidence:
`/tmp/wp7-evidence/stackbackup-forecast3-planner/`
(`summary.json`, `mesh-list.json`, `measure.py`, `measured.txt`,
`measured-tables.txt`, `sim.py`…`sim5.py`, `sim-math.txt`,
`trend-slopes.txt`, `restic-stats-p4.txt`, `restic-stats-p2*.txt`,
`p{1..5}-ferriage.txt`, `dev-ferriage.txt`). Code refs are `@f9b8fb4` +
the uncommitted 524/524b/526/527/527d diff as found 2026-12-27.

**527e drift caveat (observed, math-untouched):** designer 527e was
mid-flight on `web/src/nav/Backups.tsx` during this measurement
(file mtime 2026-12-27T18:53Z; `ReferenceLine x={0}` "now" anchor at
`:969`, `trendSeriesPoints`/`grossSeriesPoints` gap-anchor helpers at
`:503`/`:516` present). Those are graph-rendering only. This spec's
math references the 527d semantics (`forecastWindow` `[minX..0
measured] + [0,30,90,180,365]`, `trendForRow`, `plateauForHost`) and
**does not depend on 527e pixels**; the v3 designer slice (§7) must
re-base on whatever 527e lands, keeping its anchor fixes.

---

## 0. Measured live state (planner re-measure, 2026-12-27T~18:40Z)

Commands (auth-off dev BFF `:8435`, every command timeout-wrapped):

```sh
curl -sS http://127.0.0.1:8435/api/peer/mesh/backups/summary   # 19,073 B, 1.55s
curl -sS http://127.0.0.1:8435/api/peer/mesh/backups/list       # 24,202 B, 1.50s
curl -sS http://127.0.0.1:8435/api/backup/defaults              # 0.003s
curl -sS http://127.0.0.1:8435/api/stacks
```

Hosts (peer ids shortened; full ids in evidence `summary.json`):

| host | snaps | repo_bytes | history points | mode today (527) |
|---|---|---|---|---|
| dev `c3e30701…` (17ba74eeba88) | 49 | 32,901,103 | 1 | gross + plateau |
| test-p1 `13258f4b…` | 6 | 7,865,591 | 90 (seeded 89 + real today) | trend |
| test-p2 `d062bf92…` | 7 | 42,587,150 | 90 seeded | trend |
| test-p3 `88f168a8…` | 6 | 1,059,098 | 90 seeded | trend |
| test-p4 `f0c8841d…` | 7 | 17,532,449 | 90 seeded | trend (negative slope) |
| test-p5 `3d95d98a…` | 6 | 106,704,663 | 90 seeded | trend |
| snake-a | 0 | absent (pw off) | 0 | no-line |

Dev lanes unchanged from 525 §0.2 (20 lanes; 11 with known rows,
Σ known = 44,822 B over span 1 day; 9 zero-known lanes, 26 snaps).
Test peers: one lane each (`wp7dum1..5`), all snapshots on
2026-12-27 (span-all = 1 day), all rows known.

**Load-bearing code fact, re-verified this session:** auto-pruning is
not a hypothetical — every backup run already prunes its own lane.
`Run` calls `forgetLane(ctx, stack)` best-effort after a successful
run (`internal/backup/backup.go:1190`), which runs
`restic forget --keep-last <effectiveKeep(stack)> --prune --tag
stack=<name> --group-by ""` (`backup.go:2641`, keep resolution
`:2634` via `forgetLaneKeep` → `effectiveKeep`). The p4 run-9 prune
(§3) is this call firing. A forecast that ignores pruning therefore
models behaviour the system does not have; v3 models the behaviour
above. (Destination receive lanes prune dest-env-only,
`destination.go:933` — out of scope here; the forecast reads source
repos.)

---

## 1. Per-lane simulation (the v3 reality line)

### 1.1 Lane inputs (exact definitions)

Per host, lanes = groups of mesh-list rows by `snap.stack`
(empty → `node`), identical grouping to 525 §A1. Safety
(`pre-restore`) rows stay in their stack lane and count toward that
lane's count, span and keep — matching `forgetLane`'s tag filter
(a safety snapshot is pruned by the same `--tag stack=` sweep once
it is no longer among the newest K).

For each lane, from its rows (all rows, known or not):

| symbol | definition |
|---|---|
| `n` | row count (snapshotsTotal) |
| `knownCount` | rows with `data_added_bytes` present, finite, ≥ 0 (522 §B2.1 rule; wire-absent = unknown) |
| `knownTotal` | Σ `data_added_bytes` over known rows |
| `a` | avg added per snap = `knownTotal / knownCount` (known rows only; `null` when `knownCount = 0`) |
| `aHost` | host avg = Σ knownTotal over all lanes / Σ knownCount over all lanes (`null` when host knownCount = 0) |
| `spanDays` | **all-rows** inclusive local-day span: `(lastLocalDay − firstLocalDay).days + 1` over **all** rows' `snap.time` (known or not); 0 when lane has no parseable times |
| `f` | snapshots/day = `n / spanDays` (`0` when `spanDays = 0`) |
| `K` | keep-last for the lane — §2 decision |

Span definition notes (measured justification):

- **All rows, not known-only.** Frequency is a property of how often
  the lane backs up; pre-sidecar rows are real backups. On dev the
  known-only span is 1 day for every modelled lane while the
  all-rows span is also 1 day for most lanes (all dev snaps fall on
  2026-12-25/26) — but a lane whose known era is young and whose
  backup habit is old would get an inflated `f` from a known-only
  span. All-rows is the honest habit measure available today.
- **Inclusive calendar days, not elapsed hours.** The alternative
  `f = n / elapsedDays` was measured and rejected: dev lanes were
  created in bursts minutes apart (`spanHours ≈ 0.0001 d` for e.g.
  `s511bk` → `f ≈ 30,000/day`, absurd). Inclusive-day span gives
  `f = n` on today's 1-day test lanes — still a burst artefact
  (§5.3), but bounded and labelled by the thin-history basis. This
  matches the 524b host-span convention (§B2.3 there), so host and
  lane spans stay consistent.
- **Fractional counts are intended.** `f` and the simulated count
  `n(t)` are real-valued; no rounding anywhere inside the model
  (display rounding only, `fmtBytes` precedent). A weekly lane
  (`n=4`, span 28d) has `f=1/7 ≈ 0.142857/day` and fills one
  keep-slot every 7 days — the fractional model handles this
  exactly, an integer-step model would need a 365-step loop for
  the same answer.
- **First-snapshot fraction.** When `n < K`, the lane reaches cap
  at `tCap = (K − n) / f` days (real-valued; e.g. `n=1, f=1, K=7`
  → cap at day 6). No "+1 snap at t=0" fudge: the current
  inventory `n` is the state at day 0, and `f·a` accrues from
  day 0. Chart points are evaluated at integer days, so a cap
  crossing mid-day is captured by the analytic form below, not by
  stepping.

### 1.2 Lane dynamics (analytic, no day-stepping needed)

```
fillBytes   = max(0, K − n) · a                      # bytes to reach keep cap
tCap        = (K − n) / f          if n < K and f > 0
            = 0                    if n ≥ K
net(D)      = f·a·D                                  if D ≤ tCap
            = fillBytes + f·a·(1 − α)·(D − tCap)     if D > tCap
```

- Before cap: every new snapshot's added bytes stay (net `f·a`/day)
  — same as gross for that lane.
- After cap: each new snapshot adds `a` and prunes the oldest,
  freeing `α·aOldest ≈ α·a` (α = §3). Net creep `f·a·(1−α)`/day.
  The "oldest ≈ average" substitution is the model's main
  approximation and is stated in basis copy (§6); with `a` from
  known rows it is the only estimator today's payloads support.
- `f = 0` (span 0 / no parseable times): lane contributes 0 and is
  counted unmodelled (§1.4).
- Over-cap lanes (`n > K`, legacy or keep lowered): `fillBytes = 0`,
  `tCap = 0`, net(D) = creep only. **No instantaneous shed is
  modelled** (the projection never dips below `repoNow`): the
  one-off freeing of `n−K` snapshots happens spread over the next
  `ceil((n−K)/f)` backup runs as real `forgetLane` sweeps fire, and
  crediting it up-front would draw a dip-then-refill the operator
  cannot act on. Basis names over-cap lanes when present (§6).
  No live host has `n > K` today (max dev lane `n=7=K`); the unit
  fixture (§7) covers it.
- Safety rows: counted in `n` and `K` exactly as the server counts
  them (§1.1). A lane mounting frequent restores therefore fills
  its keep faster — which is real.

### 1.3 Host projection

```
simInc(D)   = Σ_lanes net_lane(D)
simAt(D)    = repoNow + simInc(D)
plateauInc  = Σ_lanes fillBytes          # simAt(∞) iff α = 1
```

Evaluated at the chart days of 527d: measured points for
`x ∈ [minX, 0]` (trend hosts, §4) plus projection points at
`x ∈ {0, 30, 90, 180, 365}`. The curve is piecewise linear per
lane with one kink at `tCap`; summing lanes gives ≤1 kink per
lane — the emergent multi-kink shape replaces 525 §B's single
aggregate `min(gross, plateau)` kink (which assumed every lane
fills at the host gross rate simultaneously — measured false:
dev lanes cap at different `tCap` from 0d (`zzz510prune`, already
at 7) to 6d (`n=1, f=1` lanes)).

### 1.4 Zero-known lanes (estimated, labelled — never silent)

Lanes with `knownCount = 0` have no `a`. Decision: **include them
in the simulation at `a = aHost`, flagged `estimated`**, because
excluding them silently drops real growth: on dev they are
9 of 20 lanes / 26 of 49 snapshots — half the host's backup
habit. Measured impact (§5.2): including them at `aHost` moves
dev's +365d simulation from 33,019,066 B to 33,091,171 B
(+72,105 B, +0.2% of repo) — small in bytes, but the honest line
must not pretend those lanes don't exist. Rules:

- `aHost` exists (host knownCount > 0) → zero-known lane modelled
  with `a = aHost`, `estimated = true`, counted separately in
  basis (`<E> stack(s) estimated at the host average`).
- `aHost` absent (no known rows host-wide) → host has no line at
  all (existing 524b no-line ladder unchanged).
- The 525 §B plateau's "contribute 0" rule is **superseded** for
  the simulation line; the old plateau line itself is retired
  (§4.3).

### 1.5 Worked fixture (unit-test hand-check; §7 repeats it as the gate)

Two lanes, `repoNow = 10,000,000`, explicit `α = 0.9`, `K = 7`:

- Lane A: `n=2, a=100,000, f=2/day` → `fill=500,000`, `tCap=2.5d`,
  post-cap creep `2·100000·0.1 = 20,000/day`.
- Lane B: `n=7, a=50,000, f=1/day` → already capped, creep
  `1·50000·0.1 = 5,000/day`.

| D | simInc | simAt | grossAt | old-plateau (525) |
|---|---|---|---|---|
| 30 | 500,000 + 27.5·20,000 + 30·5,000 = **1,200,000** | **11,200,000** | 17,500,000 | 10,500,000 |
| 90 | 500,000 + 87.5·20,000 + 90·5,000 = **2,700,000** | **12,700,000** | 32,500,000 | 10,500,000 |
| 180 | **4,950,000** | **14,950,000** | 55,000,000 | 10,500,000 |
| 365 | 500,000 + 362.5·20,000 + 365·5,000 = **9,575,000** | **19,575,000** | 101,250,000 | 10,500,000 |

The simulation differs from **both** predecessors materially:
vs gross it is 5.2× lower at +365d; vs the old plateau it keeps
creeping (+9,075,000 above plateau at +365d) instead of flattening
at the kink. With `α = 1` the same fixture gives inc 510,000 at
both 30d and 365d (plateau total 10,510,000) — the fixture pins
both regimes.

---

## 2. K per lane — backend field decided (option a)

### 2.1 Cost evidence (code-read + live timing, this session)

`effectiveKeep(stack)` (`internal/backup/config.go:312-320`) is two
file reads and nothing else:

```go
if stack != "" {
    if cfg := m.loadBackupConfig(stack); cfg.RetentionKeep > 0 { return cfg.RetentionKeep }
}
return m.peerEffectiveKeep()   // loadBackupDefaults() + envKeep()
```

- `loadBackupConfig` (`config.go:109`ff): one `os.ReadFile` of
  `.ferriage/backup-config-<stack>.json` + `json.Unmarshal`;
  absent file → defaults (the overwhelmingly common case — the
  all-defaults config **removes the file**, `config.go:133`ff).
- `loadBackupDefaults` (`config.go:229`ff): one `os.ReadFile` +
  unmarshal. `envKeep` is an in-memory field (`backup.go:537`,
  `FERRIAGE_BACKUP_KEEP` env > 7).
- **No `docker compose config` anywhere on this path.** The
  measured 8.728s / 0.436s-mean cost of the per-lane settings
  endpoint (525 §0.3) is `knownServices` →
  `composeModelServiceNames` (`handler.go:687-731`) inside
  `settingsResponse` — a subprocess exec per call. `effectiveKeep`
  alone avoids it entirely. Live corroboration: `GET
  /backup/defaults` (same two file reads, no exec) answers in
  **0.003s**; `GET /backup` (full `List`: `restic snapshots --json`
  + sidecar merge + cached stats) answers in 0.74s. Per-lane
  `effectiveKeep` inside `List` adds ≤20 small file reads to a
  call already dominated by a restic exec — below measurement
  noise. **Option (a) is cheap; the 525 §0.3 rejection was of the
  settings endpoint, not of keep resolution.**

### 2.2 Decision: per-snapshot `effective_keep` field (additive)

The backend slice adds ONE additive field, computed in-process per
distinct lane, carried on every snapshot row of the mesh list:

```go
// internal/api/types.go, BackupSnapshot (after Stack :550)
EffectiveKeep int `json:"effective_keep,omitempty"` // server-resolved keep-last for this row's lane
```

Fill rules (exact):

1. **Owner `List`** (`internal/backup/backup.go:3364`): after the
   sidecar merge, group snapshot indices by `stackTagValue(tags)`
   (existing helper `:3354-3361`); per distinct lane call
   `m.effectiveKeep(lane)` **once**; stamp every row of that lane.
   Node lane (`""`) stamps `peerEffectiveKeep` via the same call.
   Internal `Snapshot` (`backup.go:63`) gains
   `EffectiveKeep int \`json:"effective_keep,omitempty"\``.
2. **Owner wire** `toList` (`internal/backup/handler.go:1265`ff)
   copies it through (one line, next to `Stack:`).
3. **Mesh list**: self section needs **no** `summary.go` change —
   `snapshotsToAPI` (`summary.go:430`) already converts the same
   `List` the owner serves; add `EffectiveKeep: s.EffectiveKeep`
   there. Remote sections passthrough `list.Snapshots` verbatim
   (`summary.go:475`) — field rides free, zero new dials.
   An older peer that doesn't send the field ⇒ frontend falls
   back per §2.3.
4. **No new endpoint, no new fetch, no audit change** (rides
   existing GET reads — ADR 0033 untouched; this is payload data
   on rows already returned, not a query string). OpenAPI schema
   gains the field; web types regen (`gen:check` gate).
5. `0`/absent = unknown (omitempty precedent, `types.go:537`ff
   comment): a real keep is always ≥1 (`effectiveKeep` floors at
   env 7 via `envKeep`, caller `forgetLane` additionally floors
   `keep <= 0 → 7`), so 0 unambiguously means "old peer".

Frontend consumption: lane `K` = the rows' `effective_keep`
(all rows in a lane share it by construction; the frontend takes
the first present value in the lane, defensively). This replaces
525 §B1's peer-default assumption ("assumes keep-last <K> on
every stack") with measured per-lane truth.

### 2.3 Fallback (older peers / field absent)

If a host's rows carry no `effective_keep` (pre-v3 peer), the
simulation uses the 525 §B1 fallback: peer `effective_keep` from
`defaultsByPeer` (already loaded for the Defaults tab), labelled
`assumes keep-last <K> on every stack` in basis. If defaults also
haven't loaded: **no simulation line** for that host
(`—` + basis `keep-last unknown — expected size not estimated`),
never a silent 7. Mixed hosts (some lanes stamped, defaults
missing) use stamped lanes and the fallback for unstamped ones,
basis naming both. This keeps v3 honest on a mixed-version fleet
during rollout.

### 2.4 Why not a lanes-summary endpoint

A dedicated lanes summary would duplicate grouping the frontend
already does from rows, add a route + audit surface, and still
need the same per-lane `effectiveKeep` calls. The row field is
strictly less wire surface for the same truth. Rejected.

---

## 3. α calibration — measured, with the estimator's failure stated

α = fraction of a pruned snapshot's added bytes actually freed
when it leaves the repo (`freed = α · aOldest`, §1.2). Dedup means
`α < 1` whenever surviving snapshots share chunks with the pruned
one; `α = 1` means the pruned snapshot's bytes were entirely its
own. Three measurements were taken.

### 3.1 The p4 prune event (n=1, exact arithmetic)

Evidence: `/tmp/wp7-evidence/stackbackup-dummy527c/` (operator-run
dummy stacks) + this session's in-container read of p4's
`backup-sizes.jsonl` (9 lines, `p4-ferriage.txt`).

Lane `wp7dum4` (test-p4), keep-last 7 (no config files on p4 →
peer-effective = env 7; verified: no `backup-config-*.json`, no
`backup-defaults.json` in-container). Runs (from sidecar):

| run | snap (short) | added | fate |
|---|---|---|---|
| 1 | `0ff804e6` | 15,732,379 | pruned at run 8 |
| 2 | `278a172f` | 1,529,448 | **pruned at extra run 9** |
| 3 | `f3bbb4d6` | 1,594,984 | retained |
| 4 | `8b720b04` | 3,564 | retained |
| 5 | `58e74ad3` | 3,573 | retained |
| 6 | `98f23822` | 1,660,520 | retained |
| 7 | `6fc629d3` | 3,572 | retained |
| 8 | `a966e97d` | 3,570 | retained |
| 9 (extra) | `4d3a16c1` | 3,573 | retained |

Repo sizes (API/`restic stats --mode raw-data`, cross-checked
this session: raw-all total_size = 17,532,449 = API repo_bytes):
post-run8 **19,058,460** → post-run9 **17,532,449**.

```
freed = repo_post8 + added_run9 − repo_post9
      = 19,058,460 + 3,573 − 17,532,449 = 1,529,584 B
net   = −1,526,011 B          (repo shrank despite a new snapshot)
α_event (vs pruned run2's own added) = 1,529,584 / 1,529,448 = 1.00009
```

Interpretation, stated honestly:

- **Denominator choice matters more than the event.** Against the
  pruned snapshot's *own* added bytes (the definition §1.2 needs:
  what fraction of *that snapshot's* new bytes die with it),
  α ≈ **1.00009 → capped 1.0**. The +136 B overage is pack/tree
  metadata noise (~0.01%).
- Against the lane's all-9 average (2,281,687, dominated by run 1's
  15.7 MB first snapshot) α = 0.670; against the retained-7 average
  (467,622, diluted by four ~3.5 KB quiet runs) α = 3.27 —
  impossible values that indict those denominators, not the event.
  The simulation's `α·a` with `a` = lane average inherits exactly
  this denominator risk on bursty lanes (§5.3); on steady lanes
  (production schedules) average ≈ oldest ≈ own-added and the
  risk collapses.
- **Mechanism caveat (n=1):** run 2's blob was a 65 KiB append over
  run 1's, and run 3 appended again — much of run 2's file is a
  prefix of run 3's, so naive dedup reasoning predicts freed ≪
  added. Measured freed ≈ added instead (the staging-copy path
  rewrites the file per run; chunk boundaries and tree blobs
  evidently left ~1.53 MB unique to run 2). One event, one lane,
  one workload shape: **α ≈ 1 is the measured point estimate; the
  uncertainty band is wide and asymmetric** — real production
  lanes with slowly-changing data will sit below 1, which is why
  §3.3 does not simply hard-code 1.
- Backtest use (§5.1): replaying this event with pre-run-8 lane
  state (`n=7` saturated, `a` from runs 2–8 known rows) predicts
  net(step) = `a·(1−α)`; at α=1 predicted Δ = 0 vs actual
  −1,526,011 for the *step* — the step also shed run 2's entire
  added because the pruned snap was a mutation snapshot, not an
  average one. Labelled n=1 calibration, never a validation claim.

### 3.2 Host estimator candidate — measured and REJECTED as an α estimator

Candidate: `αHost = clamp(repoBytes / Σ data_added over RETAINED
known rows, 0, 1)`. Measured live (§0 hosts):

| host | repo | Σ retained added | ratio | clamped |
|---|---|---|---|---|
| dev | 32,901,103 | 44,822 | **734.04** | 1 |
| test-p1 | 7,865,591 | 7,872,423 | 0.99913 | 0.99913 |
| test-p2 | 42,587,150 | 42,599,369 | 0.99971 | 0.99971 |
| test-p3 | 1,059,098 | 1,066,140 | 0.99339 | 0.99339 |
| test-p4 | 17,532,449 | 3,273,356 | **5.356** | 1 |
| test-p5 | 106,704,663 | 106,718,000 | 0.99988 | 0.99988 |

Why it saturates and why the concept is wrong: the ratio compares
*everything ever stored* (including pre-sidecar mass — 26 of dev's
49 snaps predate size recording, and that mass is the bulk of the
32.9 MB repo) against *retained snapshots' recorded adds* (which
excludes pruned snapshots whose shared blobs survive in the repo —
exactly p4's run-1/run-2 bytes). On sidecar-born single-lane
dummies it lands ≈1 by construction (nothing pruned yet or
pruned bytes fully dead); on any real mixed-age host it pins at
the cap. It measures repo archaeology, not the freed fraction.
**Rejected as the α rule.** (Its near-1 values on p1/p2/p3/p5 are
still useful evidence: on those lanes almost every recorded added
byte is still in the repo, i.e. dedup sharing is ~0 in the dummy
workloads — consistent with random-blob seeds.)

### 3.3 Decided α rule for v3

**`α = 1` for the simulation's pruning term, with the dedup-creep
honestly carried by the trend line (§4), not by α.** Reasoning:

1. The only direct measurement (p4, §3.1) says α ≈ 1.00009 against
   the correct denominator. Inventing 0.9 or 0.5 would contradict
   the sole datapoint we have.
2. Sensitivity is asymmetric and dangerous below 1: at α=0.99 the
   p2 dummy simulation creeps +155 MB/yr (burst `f·a` = 42.6 MB/day
   × 1%); at α=0.9, +1.55 GB/yr. Those aren't forecasts, they're
   the burst artefact amplified. α=1 makes the simulation's
   post-cap behaviour *flat* — the conservative, operator-actionable
   claim ("levels off here") — and any real dedup creep is then
   measured, not guessed, by the sampler trend on hosts with
   history (§4.2 cap interaction is one-sided for this reason).
3. The rejected estimator (§3.2) is reported in evidence only;
   it must not enter the UI math.

Bounds/labels: basis copy states the assumption verbatim (§6):
pruning frees about as much as a new snapshot adds (one measured
event, n=1). If a future sidecar records per-snapshot retained
bytes (§3.4), α becomes per-lane measured and this section is
superseded by amendment — v3 must not depend on it.

**Known limitation, stated in-spec:** on a mature production host
backing up slowly-changing data daily, true α < 1 and the
simulation understates creep above the plateau. The trend line
(measured slope, §4) is the corrective surface for such hosts
once the sampler has history; on gross hosts the understatement
is bounded by the dotted never-pruned ceiling (§4.3), so the
operator always sees the bracket [expected … ceiling].

### 3.4 Restic stats probe (in-container, 2026-12-27; pw via env file inside each container only, never printed)

`restic stats` 0.16.4 modes (help verified in p4): `restore-size`,
`files-by-contents`, `raw-data`, `blobs-per-file`. There is **no
"unique-bytes-retained-per-snapshot" mode**: `--mode raw-data
<one-snap>` counts blobs *referenced by that snapshot alone*
(standalone size), not the bytes that would be freed by deleting
it while others survive. Measured:

| probe | result |
|---|---|
| p4 `raw-data` all 7 | total_size 17,532,449 (= API repo_bytes ✓), 58 blobs |
| p4 `raw-data` per retained snap | 15,862,885 / 15,862,887 / 15,862,899 / 15,928,437 … (each ≈ full repo — shared blobs double-counted) |
| p2 `raw-data` all 7 | 42,587,150 (= API ✓) |
| p2 `raw-data` per snap | 41,948,383 … 42,145,005 (again ≈ repo each) |
| dev `raw-data` all 49 | 32,901,103 (= API ✓), compression_ratio 3.27 (69% saving — real dedup on dev, unlike random-blob dummies) |
| cost per call | ~0.95–1.28 s (p2 single-snap, 3 runs) — same class as the cached 30s-TTL `RepoBytes` stats |

Verdict: per-snapshot raw-data is **not** a retained-bytes figure
and cannot calibrate α from today's repos. A true per-snapshot
unique figure would require set-difference over blob lists
(`stats` doesn't expose it; `ls`-level blob enumeration per snap
pair is O(snaps²) execs). **v3.1 candidate (backend follow-up, not
a v3 dependency):** at backup time, after the run's own
`forgetLane` prune, record in the size sidecar the repo delta
attributable to the run (repo_bytes before via cache vs after) —
one extra cached stats read per backup, giving future α
calibration an event stream like p4's without operator heroics.
Recorded as OPEN (§8); v3 ships on today's payloads only.

---

## 4. Host projection rules (one primary reality line per host type)

### 4.1 Gross hosts (no trend eligibility — 525 §E1 unchanged)

- **Primary (solid, host colour): the simulation** `simAt(D)` of
  §1. Points at `x ∈ {0,30,90,180,365}`. This is the line the
  operator asked for: expected size if backups keep arriving at
  the current per-lane rate and keep-last pruning keeps deleting
  the oldest.
- **Ceiling (dotted, thin, grey):** the 524b gross line
  `repoNow + ratePerDay·D`, renamed/labeled "upper bound (never
  pruned)" (§6). Rendered `strokeWidth={1}`, `strokeDasharray="2 3"`,
  `stroke="var(--muted-foreground)"` — visually subordinate, same
  data as today's solid gross line (no math change to
  `forecastForHost`/`forecastAt`).
- The 525 dashed plateau line is **retired** (its information —
  fill-to-cap total — is now the simulation's α=1 asymptote,
  labelled in the table's Plateau column replacement, §4.4).
  No `min()` kink anywhere in gross mode.

### 4.2 Trend hosts (≥7 daily sampler points in trailing-30d, 525 §E1)

- Measured past: solid series `[minX..0]` as 527d (527e anchor
  fixes kept).
- **Projection: `min(trendLinear(d), simCap(d))`**, where
  `trendLinear` is 525 §E1 unchanged (negative slope ⇒ flat floor)
  and `simCap(d) = repoNow + simInc(d)` with the §1 simulation
  (α=1). Anchors: trend is anchored at `lastBytes`/`lastDay`;
  the cap is anchored at `repoNow` (today) — the cap is evaluated
  at graph offset `x` as `repoNow + simInc(x)` for `x ≥ 0` and
  does not apply before the last measured point. Guard so the
  projection never cuts below the anchor:
  `proj(x) = min(trendLinear(x), max(simCap(x), trendAnchorBytes))`
  for `x` beyond the anchor offset. (If `lastBytes > repoNow`
  because the repo shrank after the last sample, the cap must not
  saw the line down at the seam.)
- **Negative slope:** trendLinear is already flat at `lastBytes`;
  the cap is upward-only and `simCap ≥ repoNow`, so the flat
  floor wins by construction. Measured decline beats modelled
  fill — decided: while the sampler says the repo is shrinking,
  the UI does not show it refilling. (A lane below cap with a
  negative measured slope means pruning of older-than-K or
  forget-all activity dominates; projecting refill would
  contradict measurement.)
- Why cap at all: the unbounded linear extrapolation overshoots
  once lanes saturate (525 §E known flaw; p2 seeded slope →
  153.7 MB at +365d vs simulation cap 42.6 MB — §5.3). The cap is
  the simulation's plateau+fill ceiling. Basis explains when the
  cap binds (§6).
- Slope seeding honesty: on the dummy peers the trailing-30d
  histories are **operator-requested synthetic seeds** (527c),
  so capped-vs-uncapped disagreement there is expected UI
  behaviour, not a bug: the cap says "even if this steep slope
  were real, keep-last saturation stops it here". Production
  sampler-real slopes already net pruning; the cap binds only
  while `slope·d > fill + 0` (α=1 creep is 0), i.e. it asserts
  growth cannot outrun keep-fill forever. Basis copy (§6) names
  the cap when binding so the operator can reproduce both numbers.

### 4.3 Visual hierarchy (designer contract)

| series | hosts | style | legend name |
|---|---|---|---|
| measured history | trend | solid 2px, host colour | `<label>` |
| simulation (gross primary / trend cap reference) | gross: drawn; trend: drawn only where it binds? **No** — see below | solid 2px host colour (gross) | `<label>` (gross) |
| trend projection (capped) | trend | dashed 6 4, 2px, host colour | `<label> · trend` |
| upper bound (never pruned) | gross only | dotted 2 3, 1px, muted grey | `<label> · upper bound` |

Decided for trend hosts: the cap is **not drawn as its own line**
(card already carries measured + trend per trend host; a third
line per host plus gross hosts' pairs overloads the chart).
The capped trend *is* the drawn reality; when the cap binds the
dashed line visibly bends flat at the plateau — the kink is the
message. The uncapped trend value remains reproducible from
basis/table (§6) and test fixtures (§7). Gross hosts draw
simulation (solid) + upper bound (dotted grey): two lines, roles
unambiguous by weight and colour.

Colours: host palette unchanged (524b `FORECAST_COLORS` cycle
among line hosts). Legend suffixes: `· trend` (existing),
`· upper bound` (new), simulation takes the bare host label
(gross) — the bare label now means "expected", which is the
point of v3.

### 4.4 Table changes

Columns today: `Host | Avg/day | Now | +30d | +90d | +1y | Plateau |
Free disk | Backups alone fill… | Basis` (525 §B3/§C2).

- `+30d/+90d/+1y`: gross hosts → `simAt(30/90/365)`; trend hosts →
  capped projection (§4.2) anchored per 525 §E2 semantics.
- `Avg/day`: gross hosts keep the 524b gross rate (it feeds the
  upper-bound line and disk-fill math — renaming its meaning
  would silently change §C2 columns); header unchanged.
- `Plateau` column → **renamed `Levels off at`** (gross hosts:
  `simAt(∞)` at α=1 = `repoNow + plateauInc` incl. estimated
  lanes; trend hosts: `—` as today, the cap value appears in
  basis when binding). Testid `backup-forecast-plateau-<slug>`
  kept (id stability beats rename churn) — decided.
- Disk/fill columns (§C2): `fill-in` math unchanged (uses gross
  rate — labelled "backups alone fill free space in" is a
  ceiling-flavoured number; with v3 copy §6 clarifies it uses
  the never-pruned rate). No — decided: keep §C2 formulas
  byte-identical to avoid re-litigating 525 sign-off; the column
  header gains `(never pruned)` in v3 (§6).

---

## 5. Backtest / sanity (measured, no vibes)

All numbers from `sim-math.txt` / `trend-slopes.txt` (evidence).

### 5.1 p4 event replay (n=1 calibration)

Pre-extra-run state: `n=7` (runs 2–8), `K=7`, retained known Σ =
3,273,356 − (run8 3,570 already in)… precisely: runs 2–8 added =
1,529,448+1,594,984+3,564+3,573+1,660,520+3,572+3,570 =
5,299,231; `a = 757,033`/snap. Extra run: `aNew = 3,573`, prunes
run 2.

- Simulation step prediction (α=1, `aOldest ≈ a`): Δ = `aNew − a`
  using the *incoming* snap's actual added and the lane average
  for the pruned one: 3,573 − 757,033 = **−753,460**.
- Actual: **−1,526,011**. Freed actual 1,529,584 vs predicted
  757,033 — factor 2.02 off, because the pruned snapshot (run 2,
  a mutation run) carried 2.02× the lane average added. The
  model's `aOldest ≈ a` substitution is the error source,
  measured: on bursty lanes oldest≠average by 2×.
- With `aOldest` = run 2's own added (knowable only in
  hindsight): predicted freed 1,529,448 vs actual 1,529,584 —
  exact to 136 B. **Verdict:** the α=1 pruning term is correct;
  the average-oldest approximation is the weak joint, bounded
  and labelled (§6 basis: "assumes the oldest snapshot frees
  about what a new one adds"). Tester arm (§7) replays these
  exact integers.

### 5.2 Dev forward simulation (+365d from today)

Inputs: §0 lanes, `K=7` everywhere (dev has no per-stack config
files and no defaults file in-container → peer-effective 7;
§2 field would return 7 per lane). `f = n/spanAll` (all dev lanes
spanAll=1 → `f=n`). `α=1` per §3.3.

| lane group | n | a | contribution to plateauInc |
|---|---|---|---|
| 11 modelled lanes (525 §0.5) | 23 | per-lane | 117,962.5 |
| 9 zero-known lanes at `aHost`=1,948.78 (est.) | 26 | 1,948.78 | Σ max(0,7−n)·a = 72,105.0 |
| **simInc(+365d) = plateauInc (α=1)** | | | **190,067.5** |

Dev curve (α=1, incl. estimated lanes):
`simAt(0)=32,901,103 · simAt(30)=simAt(90)=simAt(180)=simAt(365)=
33,091,171` (all lanes cap within ≤6 days at `f=n`; `zzz510prune`
and est. `wp7ui2fx` already at cap). Excluding estimated lanes
(the 525 basis): 33,019,066 — the old plateau, now reached as the
simulation's asymptote rather than asserted as a `min()` kink.

vs gross: `grossAt(365) = 49,261,133` (524b). Simulation increment
is **1.16%** of gross increment. Both numbers shown to the
operator (solid vs dotted) — the bracket is the honest answer on
one-day-old test data, and the basis (§6) says the history is thin.

Sensitivity (for the record, not shipped): α=0.99 → +365d
33,654,377 (incl. est.); α=0.9 → 36,557,561. The α=1 choice is
the floor of the bracket; §3.3 owns the justification.

### 5.3 Dummy peers — trend vs simulation disagreement (by construction)

Single-lane hosts, `spanAll=1` ⇒ `f=n` (6–7/day burst artefact),
`a` first-snapshot-polluted (p2: `a=6,085,624` incl. a 41.9 MB
first snap; steady-state excl-first `a=108,542` — 56× smaller).
Simulation caps (α=1): p1 7,865,591+1,312,071=9,177,662;
p2 42,587,150 (already at K); p3 1,059,098+177,690=1,236,788;
p4 17,532,449 (at K); p5 106,704,663+17,786,333=124,490,996.
Trend projections (§0 slopes, exact integers in
`trend-slopes.txt`): p1 +365d 22,173,990; p2 153,653,751;
p3 1,312,499; p4 flat 17,532,449 (negative); p5 312,336,361.

Capped (§4.2) v3 table values at +365d: p1 **9,177,662** (cap
binds), p2 **42,587,150** (cap binds hard — flat), p3 **1,312,499**
(trend below cap, uncapped — cap does not bind), p4 **17,532,449**
(flat floor), p5 **124,490,996** (cap binds). Basis names the cap
when binding (§6). These histories are seeded synthetics; the
spec's claim is narrower: *if* a slope like p2's were sampler-real
on a saturated lane, v3 correctly refuses to extrapolate it
forever. Tester arms (§7) assert the capped values from the
seeded inputs exactly.

### 5.4 Edge cases (decided)

- **Lane `n > K`:** §1.2 (saturated from day 0, no modelled shed dip;
  basis notes over-cap lanes). Fixture in §7.
- **New stacks appearing later:** not modelled, no invented
  allowance percentage. Basis lists unmodelled/estimated counts;
  the line is explicitly "current stacks at current rates".
- **Schedules off / host idle since:** `f` from historical span
  still projects forward (assumes current backup frequency
  continues) — basis clause (§6). A lane whose last snap is old
  is indistinguishable today from a sparse-schedule lane; v3.1
  could decay `f` by recency — recorded OPEN, not shipped.
- **Lane with `spanDays=0`** (unparseable times): contributes 0,
  counted unmodelled.
- **`repoNow` null/0, `knownCount=0` host-wide:** existing 524b
  no-line ladder unchanged; simulation only computed for line
  hosts (gross: `hasLine`; trend: §E1 eligibility).

---

## 6. Copy (frozen-ish; designer may polish wording, numbers/templates fixed)

Card caveat (`backup-forecast-caveat`) — **replaces** the 524b gross
headline and the 525 dashed-plateau clause:

> **Expected size if backups keep arriving at the current rate and
> keep-last pruning keeps deleting the oldest snapshots.** Dotted
> lines are an upper bound (never pruned). Dashed trend lines use
> measured daily repository sizes and level off where keep-last
> pruning saturates. Pruning frees about as much as a new snapshot
> adds, so repositories with heavily shared data can creep above
> the solid line.

Templates (per host type; `<…>` = rendered values):

- Gross basis: `avg/day over <spanDays> day(s)
  <firstDay>..<lastDay> · <knownCount> of <snapshotsTotal>
  snapshots have recorded sizes[ · thin history][ · assumes
  keep-last <K> on every stack][ · <E> stack(s) estimated at the
  host average][ · <U> stack(s) unmodelled][ · <O> stack(s) over
  keep-last]`
  (bracketed clauses conditional, in this order; the
  `assumes keep-last…` clause appears **only** under the §2.3
  fallback — with per-lane K stamped the basis instead ends
  `· keep-last per stack`.)
- Trend basis (uncapped): 525 §E2 template unchanged.
- Trend basis (cap binding at +365d): `trend over <N>d measured
  <firstDay>..<lastDay> · <W> daily repo sizes · levels off at
  <fmtBytes(cap365)> (keep-last saturation)` (+ ` · shrinking`
  never co-occurs — negative slope never binds upward).
- Upper-bound legend: `<label> · upper bound`; aria-label appends
  `upper bound <fmtBytes(gross365)> never pruned` (gross hosts)
  / `capped at <fmtBytes(cap365)> by keep-last` (trend, when
  binding).
- Disk fill column header: `Backups alone fill free space in
  (never pruned)`; footnote (525 §C2) unchanged otherwise.
- `Levels off at` column header (§4.4).

Reproducibility requirement: from basis + table alone the operator
can recompute every plotted number (rate, span, counts, α=1
assumption, cap). No hidden constants.

---

## 7. Slice split (exact fences)

### Slice 0 — backend per-lane keep (session 528; fence: `internal/**`, generated web types)

| file | change |
|---|---|
| `internal/api/types.go` | `BackupSnapshot.EffectiveKeep int` (§2.2) |
| `internal/api/openapi.go` | field on `BackupSnapshot` schema |
| `internal/backup/backup.go` | internal `Snapshot.EffectiveKeep`; `List` stamps per distinct lane via one `effectiveKeep(lane)` call per lane (§2.2.1) |
| `internal/backup/handler.go` | `toList` copies field (1 line) |
| `internal/backup/summary.go` | `snapshotsToAPI` copies field (1 line); remote passthrough untouched |
| `internal/backup/*_test.go` | new tests (§8 arm B1) |
| `web/src/api/types.ts` | **generated only** |

Explicitly not touched: restic formats, sidecar format, scheduler,
audit middleware, any `.tsx`. Acceptance: §8 B-arms green;
`scripts/test.sh --fast` incl. `gen:check`; Tier-1 refresh; live
proof — mesh list rows carry `effective_keep:7` on dev/p2/p4
(measured defaults), and a per-stack `retention_keep` override
set via existing settings UI/API on one dev lane round-trips to
that lane's rows only (tester drives via API, never prints pw).

### Slice 1 — designer v3 (session 529; fence: `web/src/nav/Backups.tsx` + `Backups.test.tsx` + baselines)

On top of the landed 527e state (re-base; keep 527e anchor fixes).

- Pure model (exported): `simLanesForHost(snaps, keepByLane|fallbackK)
  → SimLane[] {lane, n, knownCount, a, aEstimated, f, K, fillBytes,
  tCap}`; `simIncAt(lanes, alphaDays…)`, concretely
  `simulationForHost(f: ForecastHost, lanes, keeps) →
  {incAt(day), plateauBytes, estimatedLanes, unmodelledLanes,
  overCapLanes, keepSource: "per-lane"|"peer-default"|null}`;
  `cappedTrendProj(t, off0, sim, repoNow)` per §4.2 guard.
  `plateauForHost`/`plateauAt` deleted (model + tests replaced).
- Graph: gross solid = simulation; gross dotted grey = existing
  gross series (`grossSeriesPoints` values unchanged, restyle
  only); trend = measured (solid) + capped projection (dashed);
  527e `ReferenceLine` "now" kept. Legend names per §4.3.
- Table: §4.4 column/copy changes; testids kept
  (`backup-forecast-plateau-<slug>` now under "Levels off at"
  header — id unchanged, decided §4.4); new testid
  `backup-forecast-upper-<slug>`? **No new testid** — upper-bound
  value lives in basis/aria; table +365d column is the expected
  value. (Avoid testid sprawl; designer may add only if a gate
  needs it, recorded in handover.)
- Unit fixtures (must reproduce exactly):
  1. §1.5 two-lane fixture at α=0.9 (explicit α param in pure fn
     for testability; production calls α=1) **and** α=1 regime
     (inc 510,000 @30d and @365d).
  2. Over-cap lane: `n=10,K=7,a=10,000,f=2` → inc(D)=0 ∀D at α=1;
     basis over-cap count 1.
  3. Zero-known lane at `aHost` (dev-shaped mini-fixture:
     labelled estimated, plateauInc includes it).
  4. Dev live replay (§5.2): plateauBytes incl-estimated =
     33,091,170.5; excl-estimated variant 33,019,065.5 (pins both
     the §1.4 inclusion and the 525 number).
  5. p4 backtest integers (§5.1): freed 1,529,584, α_event
     1.00009 (fixture as documented constants, not UI math).
  6. Trend cap: p2-shaped fixture (saturated lane, steep slope)
     → +365d = cap value; p3-shaped (trend < cap) → uncapped
     trend value; negative-slope fixture (525 §E4) unchanged flat.
- Screenshot gates 1920/1280/412/869 (Stats surface; wide rail +
  narrow tab): before/after PNGs in-session; baselines
  `backups-forecast-stats-*.png` superseded; list every regenerated
  PNG + sha256. Live expectations: dev solid simulation flat at
  33.1 MB-scale with dotted upper bound to 49,261,133; p2 dashed
  trend bending flat at 42,587,150 with cap basis; p4 unchanged
  flat. Phone: no horizontal page scrollbar (table wrapper only).

### Tester (530) + scribe (531)

§8 arms. Scribe commits slices 0+1 (+524b/526/527 base) locally;
**no push/tag/release without operator word** (§6 contract).

---

## 8. Tester arms + OPEN

**Backend arms (slice 0):**
B1. Per-stack override: set lane retention_keep=3 on a dev test
lane via API → that lane's mesh rows `effective_keep:3`, sibling
lanes 7, node lane 7; unset → back to 7. B2. Timing: mesh list
≤ summary-class latency (no compose exec added — assert by
wall-clock on dev 20-lane list, expect <1.2× pre-field time).
B3. Old-peer shape: fixture rows without the field → frontend
fallback path (§2.3) exercised in web tests.

**Designer/model arms (slice 1):** all §7 fixtures exact;
§5.2 dev numbers from live payloads (re-measure same day, quote
drift); §5.3 capped values p1–p5 from live summary+list;
negative-slope flat; no-line hosts byte-identical to 527 output;
page screenshots 4 widths.

**OPEN / carried:**
1. Per-snapshot retained-bytes recording (§3.4 v3.1) — backend
   follow-up; α per-lane measured when it lands.
2. `aOldest ≈ a` error on bursty lanes (§5.1, factor 2 measured);
   a recency-weighted or oldest-known-rows estimator is a v3.1
   candidate once sidecar history deepens.
3. `f` recency decay for idle lanes (§5.4) — not shipped.
4. First-snapshot pollution of `a` on young lanes (§5.3);
   excluding each lane's first known row from `a` is a candidate
   refinement — rejected for v3 (changes 524b/525 pinned numbers;
   needs its own measured justification).
5. `snake-b/c/d` uneumerated; seeded-history honesty (§5.3) —
   production histories are sampler-real; dummy seeds remain
   operator-eyeball fixtures.
6. Push of `f9b8fb4` + all uncommitted slices pending operator
   word; planner made no commits.

---

*Evidence: `/tmp/wp7-evidence/stackbackup-forecast3-planner/` —
measurements §0/§5 (`measured*.txt`, `sim*.py`, `sim-math.txt`,
`trend-slopes.txt`), α §3 (`p4-ferriage.txt`, `restic-stats-*.txt`),
keep cost §2.1 (code refs + live timings). Planner ran read-only
probes only (GETs + in-container file reads/`restic stats`;
passwords never printed, files never modified); no fleet mutation,
no product-code changes; this file is the sole deliverable.*
