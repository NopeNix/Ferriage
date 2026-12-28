---
date: 2026-12-28
session: 542
slug: backup-granular
topics: [backup, restore, manifest, selection, schedule, scope]
status: PLANNER — slices 543 backend / 544 designer / 545 tester / 546 scribe (PM renumbers if the pending 541 scribe claims a label first)
supersedes: WP-7-backup-one-word-spec.md §A.7 ("per-volume granularity: v1 = volumes is ONE part … future volumes:<name> part names are the recorded seam — not designed now") — this spec IS that design; §A.1–A.6 semantics otherwise carry unchanged for bare parts
evidence: /tmp/wp7-evidence/stackbackup-granular-planner/ (measured.txt + live-*.txt + code-*.txt)
---

# WP-7 — Granular backup/restore selection (session 542 planner)

> Operator ask (2026-12-28, sense): the restore confirm must say EXACTLY
> what gets replaced — which stack files (compose + add-files), which
> volumes, sizes before/after where available, honest "unknown" where
> not — with checkboxes to select/unselect SINGLE FILES and SINGLE
> VOLUMES. Backup side equally: checkboxes for exactly what to back up.
> Automatic (scheduled) backups need a persistent setting: ALL
> (including future files/volumes) or SELECT (explicit lists), plus
> how FUTURE files/volumes are handled — **default: new files/volumes
> ARE included automatically**. READ-ONLY planner session: no code
> edits, no fleet mutation (GET probes + code reading only), no
> commits. Tree measured: HEAD `f9b8fb4` ahead 2 + uncommitted
> 524–539 stack (538 `restore_parts`, 539 part checkboxes + BBD copy).

**Measured corrections to tasking assumptions** (planner duty):

1. **Don/donly state dirs on dev are 1-file stacks** (`compose.yaml`
   only, live `find` counts §0.4) — per-file UI must still be built for
   real multi-file stacks; tester arms create a 2-file dummy (§7 T1).
2. **`GET /system/df?type=volume` IS available from the peer process**
   (socket inside `deploy-peer-1`, 1.06s for 46 volumes, §0.4) and the
   pinned Docker client (v28.5.2) exposes `DiskUsage` — the earlier
   "volumes not measurable" verdict (`backup.go:3144-3146`) was a
   cost decision (~4s whole-daemon then), not impossibility. This
   spec adopts it for the estimate path only, with the measured cost
   stated (§2).
3. **Destination manifest already carries per-file sizes for every
   staged file** (`destManifest.Files[].Size`, `destination.go:296ff`,
   built by `manifestForStage` walk :352) — destination backups do NOT
   need a new manifest format; only the receiver-side sidecar recording
   is missing (§1). The local (non-destination) path has no manifest
   today: sidecar lines carry only whole-run totals (`backup.go:3357`).
4. **537 §A.7 already recorded the seam this spec builds on**:
   "future `volumes:<name>` part names are the recorded seam". The
   token grammar in §3/§4 is that seam, extended symmetrically to
   files — not a new wire invention.

## 0. Operator packet (plain — the only part the operator must judge)

**What you'll see.** Restore confirm grows per-item checkboxes: every
stack file and every volume in that backup is listed with "now →
in this backup" sizes (or an honest "unknown" per item), ticked by
default; untick to keep that one file/volume exactly as it is.
Backup dialog gains the same per-item choice before a manual backup.
Stack settings gain an "automatic backup includes" choice: **All**
(everything, including files/volumes added later) or **Selected**
(explicit tick-lists, plus two toggles "include new files/volumes
added later" — both ON by default). The pre-deploy backup dialog
keeps its simple three choices (Full / Files only / None) — speed
matters there; see §4 decision.

**If it breaks.** Worst case is a wrong item restored or a backup
capturing less than ticked. Guardrails: safety backup before every
overwrite restore stays FULL and unchanged; a ticked item missing
from the backup refuses the whole restore before anything is
replaced (per-arm timing §3); scheduled selections that resolve to
nothing take NO backup and say so (never a silent empty snapshot);
existing scheduled settings keep behaving byte-identically (§5).

**Tradeoff / reversible.** One new daemon call (`/system/df?type=volume`,
~1s on the dev host) only when a dialog/estimate opens — never during
capture, restore, or listing. A downgrade to an older peer ignores
the new fields and backs up MORE (full), never less — the safe
direction. No format migration: sidecar/config additions are
backward-readable (§1, §5).

## 0.1 Measured machinery (code + live evidence)

Capture staging (all paths materialise the full payload before restic):

| piece | ref | fact |
|---|---|---|
| `captureTree` (managed) | `backup.go:686` | `copyDir(<state>/<stack>)` → `<tmp>/stack` (:699), then `captureVolumes` (:705) |
| `captureAdoptedTree` | `backup.go:716` | stages exactly one file `stack/compose.yaml` (:728) + volumes under real stack name |
| `stageRefs` / `untarVolume` | `backup.go:664` / `:827` | each volume fully untarred to `<tmp>/volumes/<short>/` before restic |
| `captureVolumesFiltered` | `backup.go:750` | existing full-name filter variant — selective volume capture already exists internally |
| `captureVolumesOnly` | `backup.go:770` | service-scoped volumes-only staging (no `stack/`) |
| `RunOpts` capture closure + restic | `backup.go:1120` / `:1188` | `tmp` (`ferriage-backup-*`, :1106) still on disk at restic time; sidecar append at :1221 |
| `captureForDestination` | `backup.go:1241` | same classification/staging, no local restic; dest job builds manifest via `manifestForStage` (`destination.go:124`) |
| dest receive | `destination.go:931` (`backupReceivedTree`), append :968 | extracted tree = `ferriage-backup-*` root; sidecar written dest-side with origin |
| `copyDir` | `backup.go:895` | recursive regular-file copy, symlinks skipped — the discipline every walk in this spec mirrors |

Sidecar today (`backup.go:3350-3426`, live file 44 lines / 7339 B on
dev peer): `sidecarLine{snapshot_id, data_added_bytes,
total_bytes_processed, origin_peer?, run_at}`; `loadSizeRecords`
16 MiB read cap → empty map if exceeded (never error); last line per
id wins; merged into List rows at `:3658-3664`. **No rotation exists**
(append-only; the 16 MiB cliff would silently zero all sizes).

Estimate today (`backup.go:3049-3193`): managed files via
`dirFileBytes` walk (:3263, symlink-skip sum); adopted = one compose
read, `FilesBytes=len(data)` (:3115); volumes always `Bytes:0` +
note (:3144-3156, also scoped arm :3199). Live measured (dev peer
`:18080`, evidence `live-estimate.txt`): donly 1.64s (files 87 B, 0
vols), costs 1.83s (files 1205 B, `costs-db-data` bytes 0,
last_total 168,767,592), wp7dum1 0.92s (`wp7dum1_data` bytes 0).
Estimate cost is dominated by List + one `restic stats` (8s budget,
:3173), not the FS walk (dummy stacks: 1 file each).

Live `/system/df` (evidence `live-systemdf*.txt`): full df 2.5–2.8s;
`?type=volume` **1.06s**, 46 volumes, `UsageData.Size` per volume
(`costs-db-data` 168,766,387; `wp7dum1_data` 7). `VolumeInspect`
carries no UsageData (live-verified). Reachable from inside the peer
container via the daemon socket the peer already uses; pinned client
`github.com/docker/docker v28.5.2` has `Client.DiskUsage`
(`client/disk_usage.go`) with `types.DiskUsageOptions{Types:["volume"]}`.

Restore arms today (538, tokens extend these — §3): managed
`restoreOverwrite` (`backup.go:2238`; safety :2290, stop :2316,
extract :2338, files rename-aside+`copyDir` :2386-2404, volumes loop
:2407ff gated `wantVols`); adopted `restoreAdoptedOverwrite` (:1924;
extract-first :1960, safety :2032, effFiles gate :2008/:2050, volumes
loop :2145ff); cross-host via `payload_dest.go:650` `PrefetchedRoot`
(pre-safety explicit check managed :2262-2289); fresh `installStack`
(:2732, `copyDir` :2741, volumes loop :2757ff, `skipVolumes` variadic).

Payload-shape helpers: `payloadVolumeNames` (:1534, sorted `volumes/`
children), `findStackPayload`/`findVolumesOnlyPayload` (:2668/:2629),
`classifyVolumesOnly` (:2507). There is **no** payload file-listing
helper today — §3 adds one (`payloadFileNames`, walk of `stack/`
regular files, `copyDir` discipline).

Config/scheduler today: `BackupScopeConfig{Mode,Services,
IncludeVolumes,StopDuringBackup}` (`config.go:42`, file v1,
peer-local, §3.1 of schedule spec); scheduler builds `jobRequest`
from cfg only (`scheduler.go:396-413`, mode `services` → Services);
`resolveJobDefaults` (`jobs.go:209`) resolves destination +
include_volumes at job-start; `FromConfig` internal flag exists
(`jobs.go:187`) but the scheduler does not set it (it passes
IncludeVolumes explicitly). Settings GET/POST:
`handler.go:656ff` (`settingsResponse`), save mapping ~:830-924,
validation `validateBackupConfig` (`config.go:399`).

Web today: restore picker `RestorePartsPicker`
(`StackBackups.tsx:273`, part masters :317-326, availability
`restorePartAvailability` :264, before/after lines
`restoreBeforeAfterLines` ~:205, fetch of current sizes via estimate
`currentFilesBytes`); `BackupDialog.tsx` per-row estimate (:238),
include-volumes chip (:553), job body (:349); BBD radios
`ComposeEditor.tsx:562-630` (Full :568 / Files-only :574 / None :580,
job body `include_volumes: choice==="full"` :305).

## 1. Per-item manifest (after-state names + sizes) — backend 543a

### 1.1 DECISION: record at capture into the existing sidecar (Option A)

**Picked: extend `sidecarLine` with additive manifest fields,
recorded by walking the already-staged tree before restic.**
Rejected Option B (derive live via `restic ls/stats` per snapshot at
list time): (a) snapshot paths are unique staged tmpdirs
(`/tmp/ferriage-backup-<random>`, live list payload — 52 rows), so
every derivation must remap tmp-rooted paths to `stack/`/`volumes/`
children; (b) list would pay one repo-opening `restic ls` per row
(52 live) vs zero today (one `snapshots --json`); the estimate
already budgets one stats call at 8s for the newest snapshot only
(`backup.go:3173`) — per-row ls multiplies that by lane size;
(c) ls needs the repo password at list time even for UI display.
The staged walk is stat-only over a tree capture just wrote
(`copyDir` + `untarVolume`); on dev dummies the payload is bytes;
on real stacks it is one `WalkDir` over files already copied —
orders cheaper than the capture copy itself. Coder measures walk
vs capture in 543a tests (fake backend, tmp-tree fixture) and quotes
it; no live timing claim is made here beyond structure.

Exact sidecar v2 line (additive; old readers ignore unknown fields,
new reader treats absent as not-recorded):

```jsonc
{"snapshot_id":"…","data_added_bytes":N,"total_bytes_processed":M,
 "origin_peer":"…","run_at":"…",
 "manifest_v":1,
 "files":[{"name":"compose.yaml","bytes":1205},{"name":"conf/app.ini","bytes":88}],
 "volumes":[{"name":"costs-db-data","bytes":168700000}]}
```

- `name` for files = slash-relative path under staged `stack/`
  (recursive — stacks may carry subdirs; `copyDir` is recursive).
- `name` for volumes = SHORT archive name (`volumes/<short>/` child),
  bytes = sum of regular-file sizes beneath it. This matches
  `payloadVolumeNames` and `EstimateVolume.Name` (short) — one naming
  domain everywhere (§3 tokens use the same short names).
- Symlinks skipped (copyDir discipline); walk errors or >2048 total
  entries ⇒ manifest omitted for that snapshot (nil), backup
  unaffected, one log line. Best-effort exactly like the size fields
  today (`appendSizeRecord` never fails a backup, :3369).
- Node-scope runs record **no** manifest (nil): node restore has no
  per-item selection (OUT §8); recording stack-prefixed names nobody
  consumes is dead weight. Safety backups are stack-scope runs —
  recorded automatically, enabling §6 safety-row display for free.

Recording points (one helper, three callers):

```go
// stageManifest walks a staged ferriage-backup-* root:
//   <root>/stack/**     -> files   (rel slash names, sorted)
//   <root>/volumes/<s>/ -> volumes (per-short byte sums, sorted)
// Scoped roots have no stack/ -> files nil. Missing dirs are empty,
// never an error. Regular files only, symlinks skipped.
func stageManifest(root string) (files, vols []manifestItem)
type manifestItem struct { Name string `json:"name"`; Bytes int64 `json:"bytes"` }
```

1. **Local stack runs** (`RunOpts`, `backup.go:1120-1223`): after
   `capture()` succeeds, before the restic exec at :1188 (tmp alive),
   `man := stageManifest(tmp)`; pass into the existing
   `appendSizeRecord(snapID, …, man)` call at :1221 (signature gains
   the manifest; origin stays `""`). Walk failure ⇒ nil manifest.
2. **Destination receive** (`backupReceivedTree`,
   `destination.go:931`): the extracted root is on disk; call
   `stageManifest(root)` next to the existing append at :968
   (dest owns its repo + sidecar — precedent comment there stands).
   The source side does NOT record dest snapshots (snapshot id is
   minted dest-side after restic; source cannot know it at stream
   time). Cross-host UI reads the DEST peer's list (owner), whose
   sidecar now carries the manifest. The source-built dest manifest
   (`manifestForStage` per-file sizes) is unchanged — it already
   agrees with the staged walk by construction.
3. **Export** (`handler.go:1164ff`): unchanged (tar manifest already
   per-file). No sidecar involvement.

Rotation (closes the 16 MiB cliff the manifest makes reachable
sooner): `appendSizeRecord` after append checks file size > 8 MiB ⇒
rewrite keeping the last 1000 lines, tmp+rename inside `.ferriage/`
(`rotateRepoHistoryLocked` precedent, `backup.go:3558`),
best-effort, never fails the backup. `loadSizeRecords` cap and
last-wins semantics unchanged.

### 1.2 Wire (additive, in-list — no new endpoint)

`internal/backup.Snapshot` (:64) gains `Files []manifestItem`,
`Volumes []manifestItem`, `ManifestRecorded bool` (restic decode
leaves them zero; List's existing sidecar merge at :3658 fills from
`sizeRecord`, extended with the same fields). Mapped at both
existing converters — `toList` (`handler.go:1284`) and
`snapshotsToAPI` (`summary.go:433`) — into `api.BackupSnapshot`
(`types.go:530`) additive fields:

```go
Files            []BackupManifestItem `json:"files,omitempty"`
Volumes          []BackupManifestItem `json:"volumes,omitempty"`
ManifestRecorded bool                 `json:"manifest_recorded,omitempty"`
// BackupManifestItem{Name string `json:"name"`; Bytes int64 `json:"bytes"`}
```

Semantics: `manifest_recorded:false` (or absent) = no line / pre-543
backup ⇒ UI part-level only + honest line (§6). `true` with
`volumes` absent = recorded zero-volume backup (distinguishable —
why the bool exists). OpenAPI `BackupSnapshot` schema + summaries
updated same commit; `npm run gen` regenerates web types (drift
test gates). Payload size: 52 live rows × ~1–5 files — negligible;
the 2048-entry recording cap bounds the pathological case.
Separate per-snapshot endpoint rejected: confirm-open would pay N
POST-reads (ADR 0033 shape) over rows the list already carries.

Old-peer tolerance: unknown JSON fields ignored by Go decode both
directions; a pre-543 peer listing a 543 snapshot simply omits the
fields (UI part-level path). No ADR (additive wire + peer-local
derived file — 537/538 verdict precedent, §5.4).

## 2. Current (before) sizes — estimate extension (543a)

### 2.1 Files: per-file list from the existing walk

Refactor `dirFileBytes` (:3263) into
`listFiles(root) ([]manifestItem, int64, error)` (same symlink-skip
WalkDir; returns sorted entries + total). Estimate managed arm
(:3136) populates new `Estimate.Files []manifestItem` and
`FilesBytes` = total (byte-identical total; walk error ⇒ Files nil +
existing note, :3139). Adopted arm: `Files=[{name:"compose.yaml",
bytes:len(data)}]` when the classified read succeeds and not scoped
(:3114-3116; name is the PAYLOAD name — §3 token domain; UI labels
it via the checkout path it already displays). Scoped (services)
estimate: `Files=nil` + existing note (files not captured — showing
live file sizes would lie, schedule spec §3.3).

Wire: `api.BackupEstimateResponse` gains
`Files []BackupManifestItem \`json:"files"\`` (always present,
`[]` when none/unmeasured — mirror `volumes` array precedent);
`toEstimate` (`handler.go:1324`) maps. `Complete` semantics
unchanged (files measured = walk clean, :3191).

### 2.2 Volumes: `/system/df?type=volume` via optional backend seam

New optional interface beside `serviceVolumeLister` (`backup.go:583`):

```go
// volumeSizer is optional: a backend MAY report daemon disk usage
// per full volume name (snapshot.Backend via GET /system/df?type=volume).
// Absent seam or call failure = sizes unknown (Bytes 0 + existing note),
// never an error — estimate degradation rule.
type volumeSizer interface {
    VolumeSizes(ctx context.Context) (map[string]int64, error) // full name -> bytes
}
```

`internal/snapshot` `dockerBackend` implements it with one
`cli.DiskUsage(ctx, types.DiskUsageOptions{Types: []string{"volume"}})`
call, mapping `Volumes[].Name → UsageData.Size` (skip nil UsageData).
Estimate arms (managed :3147, adopted :3118, scoped
`estimateScopedVolumes` :3199): when `includeVolumes` and the seam
exists, ONE call per estimate fills `EstimateVolume.Bytes` by full
name (missing entry ⇒ 0/unknown for that row), sums `VolumesBytes`,
and the long-standing note ("volume sizes are not measurable without
copying") fires **only if any resolved volume stayed unknown**.
`Complete` recomputed: files measured AND (no volumes part OR every
resolved volume present in the map).

Measured cost (dev host, 46 volumes): type=volume 1.06s vs full
2.5–2.8s vs estimate total today 0.9–1.8s. **Decision: pay it in
the estimate path only** (BackupDialog open, restore-confirm fetch,
settings picker — all already estimate-shaped and user-paced);
never in capture, restore, list, or scheduler resolution (§5
resolution uses names only). Failure/timeout ⇒ unknown, dialog
still opens (existing degradation rule). The df number is
daemon-reported on-disk usage; the manifest number (§1) is staged
regular-file bytes — they are close on dev (`costs-db-data` df
168,766,387 vs last_total 168,767,592) but NOT the same measure;
§6 copy labels them as such ("now (host-reported)" vs backup bytes).

## 3. Restore selection granularity — backend 543b

### 3.1 DECISION: extend `restore_parts` with item tokens (537 seam)

One list, one grammar, both directions (§4 reuses it):

```
restore_parts := token+
token := "files" | "volumes" | "file:" <relpath> | "volume:" <shortname>
```

- `file:<name>` — `<name>` is a slash-relative payload path under
  `stack/` (e.g. `file:compose.yaml`, `file:conf/app.ini`). Validated:
  non-empty, no leading `/`, no `\`, no `..` segment (safeRel
  discipline, `backup.go:937`).
- `volume:<name>` — `<name>` is a SHORT archive name (no `/\`, not
  `.`/`..` — `stageRefs` guard, :666).
- Bare `files`/`volumes` keep 538 meaning exactly (part = all items).
  Bare + tokens of the same kind coexist; bare wins for that kind.

Parser (one place, extends `normalizeRestoreParts` :1470):

```go
type partSelection struct {
    Files    bool     // files part selected at all
    Volumes  bool
    FileSet  []string // nil = all files (bare/absent-part); non-nil sorted subset
    VolSet   []string // nil = all volumes; non-nil sorted subset (short names)
}
func parsePartTokens(parts []string) (*partSelection, error)
```

Resolution rules (pinned by tests like `restoreparts_test.go` matrix):

| input | meaning |
|---|---|
| absent/`null` | **today byte-identical**: derive from `include_volumes` (538 §A.2); FileSet/VolSet nil |
| `[]` / blank-only | 400 (unchanged string shape, list updated): `restore_parts must name at least one part (files, volumes, file:<name>, volume:<name>)` |
| unknown token | 400 `unknown restore part "<x>" (known parts: files, volumes, file:<name>, volume:<name>)` — 538 pins updated |
| malformed token (`file:` empty, `file:/x`, `volume:a/b`) | 400 naming the token |
| bare only | 538 semantics verbatim (incl. both-parts+empty-volumes proceeds exception) |
| tokens only | part(s) named by token kinds selected; subset = exactly those items |
| bare + tokens same kind | bare governs that kind (all); other kind per its tokens |

`RestoreOptions` keeps `RestoreParts []string` (538 field/tests);
RestoreOpts parses internally via `parsePartTokens` (defensive
re-validation precedent :1497). The >=1-item-total gate: handler
requires ≥1 token (today's rule); a token naming an item absent from
the payload is the arm-level 400 (§3.2) — the API cannot know payload
contents at job-start without extracting. UI enforces ≥1 ticked item
(§6); API empty-list 400 stands.

### 3.2 Per-arm step changes (validation BEFORE mutation, arm timing per 537 §A.2)

Item validation = every selected token item exists in the payload:
files ⊆ `payloadFileNames(payload)` (new helper: sorted regular-file
rel slash names under `<payload>/stack/`, symlink-skip walk);
volumes ⊆ `payloadVolumeNames(payload)` (:1534). ANY missing item
refuses the whole restore (no silent partial). Timing follows each
arm's existing extract point — the detail string names the state
honestly (537 §A.4 pattern):

| arm | validation point | abort state |
|---|---|---|
| managed overwrite (`restoreOverwrite` :2238) | after extract (:2338), alongside existing explicit-absent checks (:2371) — stack stopped, safety taken | `…; stack files untouched, stack stopped; safety backup <id> exists` |
| managed cross-host (prefetched) | pre-safety pre-check block (:2262) over `PrefetchedRoot` — extended with item checks | stack still running, no safety taken (existing note logic) |
| adopted overwrite (:1924) | after extract+validate-first (:1963), before safety (:2032) | `stack untouched and still running` |
| fresh local (`RestoreOpts` :1738ff) | after `restic restore` to tmp, before `installStack` | nothing installed |
| fresh cross-host (:1700ff) | on `PrefetchedRoot` payload, before `installStack` (:1704) | nothing installed |

New detail strings (append to 538 §A.4 table; coder pins verbatim):

- missing items: `selected item(s) not in this backup: <names>; ` +
  arm state clause. E.g. managed:
  `selected item(s) not in this backup: file conf/app.ini; stack files untouched, stack stopped; safety backup <id> exists` (400-class badRequest cause).
- subset success notes (both overwrite arms, after existing kept-notes):
  files subset ⇒ `only <names> restored; other stack files unchanged`
  (adopted: single compose — note omitted, `effFiles` path unchanged);
  volumes subset ⇒ `only volumes <names> restored; other volumes unchanged`.
  Both-parts-bare/absent ⇒ no new notes (538 strings byte-identical).

Step gating changes per arm:

- **Managed files step** (:2386): bare/absent-derived (FileSet nil) ⇒
  existing rename-aside + `copyDir` verbatim. Subset (FileSet
  non-nil) ⇒ **per-file replace, no whole-dir rename**: for each
  selected rel, copy payload file to staging `new/<rel>`, rename live
  `<rel>` aside to staging `old/<rel>` (if present), rename/copy new
  into place (0644 like `copyDir`); any failure rolls back placed
  files from `old/` (existing `rollbackRename` per-file analogue) and
  aborts with the stopped+safety detail. Unselected live files are
  never touched (bytes + mtime). `StagedKept`/cleanup (:2416ff)
  semantics carry over (staging root removed on deployed success).
  Files present only in payload (deleted live) are created.
- **Adopted files step**: payload has exactly `compose.yaml`;
  `file:compose.yaml` ≡ bare `files`; any other `file:` token fails
  §3.2 validation (honest: external stacks back up only the compose
  file). Writable preflight stays gated on effFiles (:2050) — now
  effFiles includes token-selected compose.
- **Volumes loop** (managed :2407, adopted :2145): iterate
  `payloadVols ∩ VolSet` (VolSet nil ⇒ all). `removeProjectContainers`
  runs iff ≥1 volume actually replaced (today: `len>0`). Live-volume
  warnings: live volume in payload but deselected ⇒ covered by the
  subset note above (no per-volume warning); live volume not in
  payload ⇒ today's warning verbatim. Stop+deploy run whenever ≥1
  item restores (unchanged 538 rule). Scoped payloads: file tokens ⇒
  existing explicit-files-absent 400; volume tokens subset the
  payload's volumes (subset of an already-subset set — §5 reconcile).
- **Fresh install**: files subset allowed AND volumes subset allowed
  (nothing live to preserve; recorded decision). `installStack`
  (:2732) gains internal filter params (coder's shape; the
  `skipVolumes` variadic maps to VolSet=empty-non-nil): files via new
  `copyDirFiltered(src,dst,onlySet)` (only==nil ⇒ `copyDir` verbatim),
  volumes loop filtered to VolSet. Files part still mandatory:
  no bare `files` and no `file:` tokens ⇒ existing
  `freshNoFilesPart409` (:1643) verbatim, all three call sites
  (prefetched :1692, local :1757, node roots). **Node-scope restore
  with any prefixed token ⇒ 400** `per-file/per-volume selection needs a single stack` at RestoreOpts (bare parts node behaviour unchanged).
- **Safety ALWAYS full** (538 §A.3, both arms `:2292`/`:2032`
  `truePtr()`) — untouched by tokens; safety capture itself records
  a manifest via §1.1 (it is an ordinary stack `RunOpts`).
- **Cross-host fetch unchanged** (whole payload fetched+verified
  upstream, `payload_dest.go:650`): subset applied at the restore
  steps after fetch. Fetch-optimisation is OUT (§8).

Jobs/audit: `RestoreParts` already flows job→opts (`jobs.go:264`,
`payload_dest.go:653`); sync restore handler (`handler.go:474`)
unchanged plumbing. Validation 400s at job-start create no job
(538 rule). Audit class `backup.restore` by path/kind — unchanged.

## 4. Backup selection (capture contract) — backend 543b

### 4.1 DECISION: mirror grammar in new `backup_parts` field

```jsonc
{ "kind":"backup", "backup_parts":["files","volume:db-data"], "destination":"…" }
```

- `BackupJobStartRequest` (`types.go:708`) and `BackupRunRequest`
  (`types.go:610`-block) gain `BackupParts *[]string
  \`json:"backup_parts,omitempty"\`` (pointer = absent-vs-empty
  precedent). On kind=restore ⇒ **400** `backup_parts is a backup
  option — a restore job cannot carry it` (mirror of 538's
  restore_parts-on-backup 400, `handler.go:574`). `restore_parts`
  on backup stays 400; `backup_parts` on restore 400s — both pinned.
- `RunOptions` (`backup.go:140`) gains `BackupParts []string` (raw
  tokens; nil = absent). Parsed by the same `parsePartTokens` inside
  capture (defensive, like restore). `jobRequest` mirrors it
  (`jobs.go:165`); `runJob` + dest arm pass through.
- **Absent = today byte-identical** (all files; volumes per
  `include_volumes`). Present ⇒ wins over `include_volumes` for step
  selection (documented precedence, UI sends one or the other).
  `[]` ⇒ 400 (same message shape with `backup_parts` subject).
- **Services interaction: refuse to combine.** `services` non-empty
  + `backup_parts` present (any) ⇒ 400 at handler:
  `backup_parts cannot combine with services scope — a
  single-container backup already selects volumes by service`
  (extend the existing services validations `handler.go:566-570`).
  Rationale: services IS a selection mechanism (volumes of named
  containers); two competing selectors on one capture is the
  ambiguity §5 migration rules exist to avoid. Scheduler never sends
  both (§5 legacy precedence).
- **Node scope**: bare parts allowed (map onto today's includeVolumes
  behaviour); any prefixed token ⇒ 400 `per-item backup selection
  needs a single stack` (sync run stack="" and job paths).

### 4.2 Capture steps per arm

Effective selection `sel := parse(BackupParts)` when present, else
derived `{Files:true, Volumes:includeVolumes(), sets nil}`.

- **Managed** (`captureTree` :686): new filtered variant —
  `copyDirFiltered(src, <tmp>/stack, sel.FileSet)` (nil ⇒ `copyDir`
  verbatim); volumes via existing `captureVolumesFiltered` (:750)
  with full-name set derived from short tokens
  (`resolveBackupVolumes` short→full map; bare ⇒ nil filter = today's
  loop verbatim). Files part off ⇒ no `stack/` staged (volumes-only
  payload shape, §4.3 tags).
- **Adopted** (`captureAdoptedTree` :716): files part on ⇒ stage
  compose (bare or `file:compose.yaml`; any other file token ⇒ 400
  pre-stop — validated in `RunOpts` after classification :1060,
  before the stop seam :1082, and fast-checked at job-start handler
  where enumeration is cheap); files off + volumes on ⇒ volumes-only
  staging via `stageRefs(resolveBackupVolumes-filtered)` (new small
  branch reusing `captureVolumesFiltered` into a stack-less root).
- **Unknown live item at capture** (manual explicit): job fails
  honestly naming it (`backup: selected file <x> not present` /
  volume equivalent) — never a silent skip of an explicit manual
  choice. (Scheduled/config resolution intersects live names by
  construction, §5 — different contract, stated there.)
- **Destination** (`captureForDestination`, `backup.go:1241`):
  applies the identical filtered capture (req carries BackupParts;
  its internal switch :1299-1308 gains the filtered branches).
  Dest manifest needs NO new fields for content (it lists staged
  files already); tag fields per §4.3.
- **Stop semantics unchanged** (whole-stack stop when requested).

### 4.3 Tags (additive; payload shape distinguishes the rest)

Existing: `scope=service:<svc>` (scoped), `files-only` (no volumes).
New, minted ONLY when `backup_parts` was explicit:

| case | tags added (beyond 538 set) |
|---|---|
| explicit, volumes part effectively absent | `files-only` (existing meaning) |
| explicit, files part effectively absent | `volumes-only` (new) |
| explicit with any prefixed token, or exactly one bare part | `partial` (new) |
| explicit `{files,volumes}` bare | `partial`? **No** — identical payload to today ⇒ NO new tags (byte-identical tag set; pinned) |

Decode (additive `api.BackupSnapshot` bools `partial`,
`volumes_only`, twin of `files_only` decode :3607; both converters
§1.2): UI availability (§6) = files unless scoped/`volumes_only`;
volumes unless `files_only`. Destination: `destManifest` gains
`Partial`/`VolumesOnly` omitempty bools (`destination.go:296`
precedent — old dests ignore, new dests stamp tags in
`backupReceivedTree` :931 tag block); `stageManifestOptions`
(:339) gains the two bools; writer computes them from the job's
effective selection via one shared helper
`effectiveSelectionTags(sel) (filesOnly, volumesOnly, partial bool)`
used by local, dest-send, and dest-receive paths (single source —
the `FilesOnly` dest computation at `destination.go:124` is folded
into it, behaviour for absent-parts byte-identical).

### 4.4 BBD dialog — DECISION: keep the 3-option radio, unchanged

The backup-before-deploy dialog (`ComposeEditor.tsx:562`) keeps
Full / Files-only / None exactly as shipped (539 copy), sending
today's `include_volumes` body (`:305`). Reasoning, recorded for
the operator veto in §0: BBD runs mid-edit on the deploy path —
its job is a fast safety habit, not a selection surface; per-item
checkboxes there would slow every deploy and invite tick-errors
with the editor's unsaved state at stake. The operator ask "in the
backup part also same" is delivered where backup is the primary
task: BackupDialog (§6) + stack-tab Backup-now paths + settings
scope (§5). If the operator wants BBD granularity after seeing
§0, it is a follow-up slice (the backend contract already carries
it — BBD would send `backup_parts` tokens; zero backend change).

## 5. Automatic-backup scope settings (persistent model) — backend 543b

### 5.1 Config extension (peer-local file, stays v1)

`BackupScopeConfig` (`config.go:42`) gains additive omitempty fields
(Go decode ignores them on old peers; old files decode to zero =
today's behaviour — file stays `backup-config-<stack>.json` v1,
unknown-version gate unchanged):

```jsonc
"scope": {
  "mode": "stack", "services": [], "include_volumes": true,
  "stop_during_backup": false,
  "selection_mode": "all",            // NEW: ""/absent = all; or "selected"
  "files": ["compose.yaml"],          // NEW: explicit file rel names
  "volumes": ["db-data"],             // NEW: explicit volume SHORT names
  "future_files": "include",          // NEW: "" = include (operator default)
  "future_volumes": "include"         // NEW: "" = include (operator default)
}
```

Go: `SelectionMode string`, `Files []string`, `Volumes []string`,
`FutureFiles string`, `FutureVolumes string` — all
`json:",omitempty"`. `isDefaults()` (`config.go:87`) extended:
defaults iff legacy-default AND selection all/absent AND lists empty
AND futures include/absent (all-defaults save still REMOVES the file).

### 5.2 Precedence ladder (exact; backup kind)

```
1. manual job/run backup_parts (explicit)          — wins over everything below
2. manual explicit services / include_volumes       — today (518)
3. config-sourced (scheduler / FromConfig) scope:
   a. mode=services + services (LEGACY)             — byte-identical to today
   b. selection_mode=selected                        — §5.3 resolution (backup_parts derived)
   c. otherwise (all)                                — cfg.include_volumes (today)
4. peer defaults include_volumes (518, unchanged)   — applies only when 1–3 silent
5. true                                             — today
```

Destination ladder unchanged (518 `resolveJobDefaults`, `jobs.go:209`).
Peer defaults file gains NO new fields (selection is per-stack intent;
a peer-wide file list is meaningless across stacks). Manual jobs
never auto-apply config selection (schedule spec §3.4 rule carried:
"config scope is never auto-applied to manual jobs") — BackupDialog
sends its own explicit `backup_parts` or absent.

### 5.3 Resolution (config-sourced runs only, at runJob time)

Scheduler sets `jobRequest.FromConfig=true` (new — today it passes
IncludeVolumes explicitly, `scheduler.go:406`; the explicit pass
stays for the legacy/all arms). In `runJob`'s backup arm, after the
backend opens and before dest/local dispatch (single seam covering
both destination.js stream capture and local restic): when
`req.FromConfig && req.BackupParts==nil`, load cfg and resolve:

```
if cfg.Scope.Mode=="services" && len(services)>0:  legacy — req.Services as today, no tokens
elif cfg.Scope.SelectionMode=="selected":
    liveFiles = managed ? walkNames(<state>/<stack>) : {"compose.yaml"}
    liveVols  = short names of resolveBackupVolumes(vols, stack)
    files = (cfg.Files ∩ liveFiles) ∪ (future_files==include ? liveFiles∖cfg.Files : ∅)
    vols  = (cfg.Volumes ∩ liveVols) ∪ (future_volumes==include ? liveVols∖cfg.Volumes : ∅)
    if !cfg.Scope.IncludeVolumes: vols = ∅          // legacy gate, §5.5
    tokens: files==liveFiles ⇒ "files"  else "file:<each>"; vols likewise ("volumes"/"volume:<each>")
    files∪vols empty ⇒ settle FAILED, detail:
      "configured selection matches nothing on this host — no backup taken"
      (scheduler attempt already recorded at creation, §4.3 state; notify fires)
else: all — req.IncludeVolumes from cfg as today
```

Notes: "future" = live item NOT named in the stored explicit list
(new file added after configuring). Selected+future-include for a
kind ⇒ whole kind live (equivalent to bare) — intended (operator's
ALL-includes-future is mode `all`; selected+include per-kind covers
"pin these volumes, take every file"). Stored names that vanished
live simply intersect away (no error — the config predates them;
validation §5.5 still shape-checks). Adopted: liveFiles={compose.yaml}
only. Resolution uses NAMES only (no df call — cost discipline §2.2).

Manual-dialog override for one run: BackupDialog explicit
`backup_parts` (or absent) fully determines that run; config file
is NOT mutated by manual runs (today's rule, unchanged).

### 5.4 Legacy `scope_services` migration — coexist, byte-identical

`mode:"services"` configs are **untouched and take precedence**
(ladder 3a): scheduled behaviour, tags (`scope=service:*`), payload
shape (volumes-only), estimate, and restore classification all stay
exactly as S2/511 shipped. New fields are inert under services mode;
save-time validation rejects the ambiguous combination instead of
storing a lie (§5.5). No migration rewrite of existing files (a
config without new fields decodes to all-mode = today). Downgrade
caveat (documented, safe direction): an older peer reading a
selected-mode config ignores the new fields and captures FULL —
more backup, never less; an older peer receiving `backup_parts`
jobs ignores the field (full capture); an older peer restoring with
`file:` tokens 400s unknown-part (honest). No new ADR (additive
peer-local config + additive wire/tags; 509 §5 ADR verdict and 537
§A.7 precedent).

### 5.5 Validation (settings save; 400s name the field, nothing written)

Extend `validateBackupConfig` (`config.go:399`) + handler
normalisation (trim/dedupe/sort via `normalizeServices` pattern):

- `selection_mode` ∈ {"", "all", "selected"} else 400.
- `future_files`/`future_volumes` ∈ {"", "include", "exclude"} else 400.
- `files[]`: each a valid rel path (no leading `/`, no `\`, no `..`
  segment); ≤512 entries else 400. **Existence NOT required**
  (future files are the point). `volumes[]`: short-name shape
  (no `/\`, not `.`/`..`); ≤512.
- `mode=services` + `selected` ⇒ 400 `scope.selection_mode selected
  cannot combine with mode services — certain-containers scope
  already selects by service`.
- `selected` + `include_volumes=false` + `volumes` non-empty ⇒ 400
  `scope.include_volumes=false excludes all volumes — clear
  scope.volumes or turn volumes on` (resolution §5.3 gate).
- Modes `all` + non-empty lists/futures: accepted, stored, inert
  until mode flips (UI disables controls in all-mode, §6) — forward
  compatible, never silently dropped.

Settings API: `BackupScopeSettings` (`types.go`, 511 block) gains
`selection_mode`, `files`, `volumes`, `future_files`,
`future_volumes`. GET (`settingsResponse`, `handler.go:656`) echoes
EFFECTIVE futures (`"include"` when stored "") and selection_mode
(`"all"` when "") so the UI needs no default logic; lists echo
stored (normalised). POST mapping (`handler.go:830ff`) reads the
same fields (full-config write semantics: absent = unset = default).
OpenAPI + `npm run gen` same commit. Audit: settings POST already
classifies `backup.run` owner-side (`internal/audit/middleware.go:266`)
— unchanged; no new route, so no new proxy lines.

Destination interplay: selection resolves at capture on the SOURCE
(§5.3 seam runs before dest dispatch — dest jobs are config-sourced
too when scheduled); payload already subset; dest receive/scoped
forget (`stack=`+`origin=` lanes, `destination.go:931ff`) unchanged
— selection does not affect lanes (verified in code: forget keys on
tags only). Restore of a selected-mode scheduled backup on the dest
peer uses §3 tokens against its payload normally; manifest recorded
dest-side (§1.1.2) drives its confirm UI.

## 6. Designer slice (544): three surfaces

Screenshot gates per surface at 1920 / 1280 / 412 (plus 869 where
the surface already has it); PNG-vs-baseline diffs regenerated only
for touched surfaces; BBD baselines must be byte-identical after
544 (proof §4.4 untouched). Use shipped primitives only — shadcn
`Checkbox` (Radix, supports `checked="indeterminate"` via the
pass-through in `ui/checkbox.tsx`), `RadioGroup`/`Switch` where the
repo already uses them in these files; no hand-rolled toggles.

### 6.1 Restore confirm v4 (`StackBackups.tsx` picker :273)

Structure keeps 539 part masters + adds item rows beneath each part:

- **Files section**: master row (existing testid) label becomes
  selection-aware: all ⇒ "Stack files", some ⇒ "Stack files (2 of 5
  selected)", none ⇒ "Stack files (none selected)". Item rows from
  `snap.files` (manifest): checkbox, name (mono), right-aligned
  size line `now <cur> → backup <after>` with per-side honest
  fallbacks: current from the confirm's estimate `files[]` matched
  by name (adopted: the single compose row, current = estimate
  files_bytes, label = checkout basename via existing
  `checkoutPath`); missing current ⇒ `now unknown`; missing after ⇒
  cannot happen with manifest (bytes recorded) — but a manifest
  row always has bytes. Deselected row renders its subline as
  `kept as-is — your current copy stays`.
- **Manifest absent** (`!snap.manifest_recorded`): no item rows;
  under the part master keep today’s part line + one honest line:
  `File list not recorded for this backup — restore all stack files
  or none.` (volumes twin: `Volume list not recorded…`). Part-level
  behaviour = 539 exactly.
- **Volumes section**: same shape from `snap.volumes`; current =
  estimate `volumes[]` matched by short name, bytes>0 ⇒
  `now <fmt> (host-reported)` else `now unknown`; unavailable parts
  (scoped/`files_only`/`volumes_only` tags) disable master+items
  with 539 reason lines.
- **Wire build** (job body at :807): per kind — all items ticked OR
  manifest absent ⇒ bare token; some ticked ⇒ `file:`/`volume:`
  tokens for ticked items only; none ticked ⇒ kind omitted. Confirm
  disabled iff total ticked items (available kinds) == 0 — extends
  existing `noneSelected` logic. Master indeterminate ⇔ some.
  Unchecking master clears items; checking master ticks all.
- Keep `restoreBeforeAfterLines` part lines as the section summary
  (they already say kept/replaced per part); item rows carry the
  per-item detail beneath. Whole-backup line stays.

testids (additive): item rows
`backup-restore-files-item-<i>` / `backup-restore-volumes-item-<i>`
(i = sorted index) + `…-item-<i>-label`; masters keep 539 ids.
Dashboard confirm reuses `RestorePartsPicker` (shared component —
both surfaces gain items together; screenshot both).

### 6.2 BackupDialog selection (`BackupDialog.tsx`)

Per-row collapsible section (native `<details>`-style via existing
patterns in-file; coder matches surrounding disclosure idiom):
"Choose files & volumes" — opened state lists, from the row’s
already-fetched estimate (§2):

- Files: checkbox per `estimate.files[]` (name + bytes), adopted ⇒
  single "Compose file" row. Volumes: checkbox per
  `estimate.volumes[]` (name + bytes or "size unknown").
- Master per kind + "All files & volumes" reset link per row
  (re-ticks everything, clears explicit selection ⇒ body absent).
- Deselecting ⇒ row job body sends `backup_parts` tokens (bare for
  fully-ticked kinds, tokens for partial; kind fully unticked ⇒
  omitted) INSTEAD of `include_volumes` (one selector on the wire,
  §4.1); estimate line + disabled logic (adopted-unreadable/pw,
  :283-308) unchanged. Collapsed/untouched row ⇒ today’s body
  byte-identical (`{kind, include_volumes, …}` :349).
- Empty-selection guard: all unticked ⇒ Backup button disabled for
  that row with hint `Select at least one file or volume.`

testids: `backup-pick-<rowkey>` (disclosure), `-files`, `-volumes`,
item testids `backup-pick-<rowkey>-item-<i>` with `data-item-name`.

### 6.3 Stack settings scope UI (`StackBackups.tsx` settings form ~:360)

- Radio group (shadcn `RadioGroup`, matching BBD idiom):
  **All files and volumes** — subline `Includes files and volumes
  added later.` / **Selected files and volumes** — reveals:
  - Files checklist + Volumes checklist sourced from the stack’s
    estimate (names + sizes, unknown-labelled) — stale names in
    stored config (not in estimate) render as ticked rows with
    `not present now` subline (they may be future files).
  - Two switch rows, default ON: `Include new files added later`,
    `Include new volumes added later` (writes
    `future_files`/`future_volumes` include/exclude).
- **Legacy certain-containers**: when server echo `mode==="services"`,
  render existing services picker block as today under its own
  heading (`certain containers only` copy from 511) and DISABLE the
  new radio (with subline `This stack uses the older
  certain-containers setting — switch it off above to use item
  selection.` pointing at the existing mode control the form
  already has). Saving with services mode untouched writes the
  legacy shape byte-identically (form state carries mode through).
- Validation strings from server 400s render verbatim under the
  field (existing form pattern). Client pre-check mirrors §5.5
  where the form already pre-checks.

testids: `backup-settings-scope-all`, `-scope-selected`,
`-future-files`, `-future-volumes`, item rows
`backup-settings-item-<i>`.

### 6.4 Surfaces deliberately unchanged

BBD dialog (§4.4 — baselines byte-identical); tab "Back up now"
quick path (absent parts = all; granularity lives in BackupDialog);
dashboard layout/stats; node-scope flows.

## 7. Slice split + tester arms (545)

**543 backend** (one slice, internal order): (i) §1 manifest
(sidecar v2 + rotation + wire fields + converters + OpenAPI/gen +
`payloadFileNames` helper); (ii) §2 estimate (file list + volume
sizer seam + `snapshot.Backend.VolumeSizes`); (iii) §3/§4 token
grammar + selective capture/restore (all arms) + tags (§4.3);
(iv) §5 config fields + validation + settings API + scheduler
resolution seam. Layer-1 (`scripts/test.sh --fast`) + new unit
matrices mirroring `restoreparts_test.go`/`scopeconfig_test.go`:
token parse matrix (bare/tokens/malformed/unknown/empty), subset
managed files step (unselected file bytes+mtime untouched), subset
volumes loop, fresh subset install, adopted token refusals,
capture subset → manifest contents, sidecar rotation, config
resolution matrix (all/selected × future on/off × legacy services),
estimate df filling + seam-absent degradation, dest manifest
round-trip with new tag fields.
**544 designer** (§6; baselines; `npm run gen:check`).
**545 tester** (real dummy arms on test peers; screenshots):
**546 scribe** (records, HANDOVER, STATUS).

Tester arms (dummy stacks only; each quotes live state before/after):

- **T1 restore single file**: managed 2-file dummy (`compose.yaml` +
  `extra.conf`, seeded via tester-owned stack build) + 1 volume;
  full backup; mutate all three; restore `file:extra.conf` only ⇒
  extra.conf == backup bytes; compose.yaml == mutated live;
  volume == mutated live; safety backup exists and is FULL (its
  manifest has files+volumes).
- **T2 restore single volume**: 2-volume dummy; restore
  `volume:<one>` ⇒ only that volume reverted; other volume + files
  untouched.
- **T3 absent item honesty**: restore `file:nope.conf` on managed ⇒
  refuses naming it, stack stopped + safety named, compose/volume
  untouched; adopted twin ⇒ still running, nothing taken.
- **T4 backup explicit subset**: backup `file:compose.yaml` +
  `volume:<one>` via BackupDialog-equivalent job ⇒ list row shows
  manifest with exactly those items (+`partial` chip in UI); mutate
  everything; restore the subset tokens ⇒ only subset reverted.
- **T5 destination subset + cross-host**: dest backup with
  `backup_parts` subset; manifest on DEST list row; cross-host
  restore subset on source ⇒ only ticked volume replaced.
- **T6 adopted**: backup with compose deselected (volumes only) ⇒
  restore leaves checkout compose byte-identical, volume reverted;
  `file:compose.yaml` restore works; `file:.env` ⇒ 400 (T3 shape);
  confirm shows single compose row with checkout label.
- **T7 scheduled selected + future INCLUDE**: config
  selected(`files=[compose.yaml]`, future_files=include,
  future_volumes default) on dummy; add NEW file live; trigger due
  run (scheduler fire via backdated state on the dummy peer —
  tester-owned mutation, 511 precedent) ⇒ manifest contains the new
  file.
- **T8 scheduled selected + future EXCLUDE**: same config with
  future_files=exclude ⇒ manifest lacks the new file, contains
  compose.yaml; plus volumes twin in one arm (new volume excluded).
- **T9 legacy services unchanged**: existing `mode=services` config
  dummy ⇒ scheduled run still volumes-only with `scope=service:*`
  tags, no `partial`; settings GET echoes legacy block (§6.3
  screenshot).
- **T10 fresh install subset**: restore (overwrite=false) to a
  nonexistent stack id with `file:compose.yaml` only + one
  `volume:` token ⇒ stack installs with only that file + volume;
  other payload items absent.
- **T11 manifest-absent honesty**: newest pre-543 dev backup
  (e.g. donly row) restore confirm screenshot ⇒ part rows +
  "not recorded" lines, no item checkboxes; ticks restore as 539.
- **T12 estimate sizes live**: costs + wp7dum1 estimates show
  `files[]` with bytes and volume bytes >0 from df seam
  (costs-db-data ≈168 MB) — quoted JSON; seam-failure honesty is
  unit-level (fake backend without sizer).

## 8. Explicit OUT

Node-scope per-item selection (§3/§4 400s); cross-host fetch
optimisation (whole payload still fetched); BBD granularity (§4.4);
per-service (511) attribution changes or combining with
`backup_parts` (§4.1 refusal); intra-volume file selection (volumes
are whole-unit items); manifest for node-scope snapshots (§1.1);
capture-time df sizing (estimate-only §2.2); renaming
`include_volumes`/`scope_services` or the sidecar file; retention/
schedule grammar changes; any RBAC (Zone-2 trusted, AGENTS §4).

## 9. Session-proof + citation index (planner gates)

Read first (544/545): this spec end-to-end; `AGENTS.md`;
`WP-7-backup-one-word-spec.md` §A (538 semantics this extends);
`WP-7-stack-backup-schedule-spec.md` §3 (S2 scope this reconciles);
`WP-7-backup-before-deploy-spec.md` (BBD decision boundary §4.4).

Key refs: capture `backup.go:686,716,750,770,1120,1241`;
restore `backup.go:1422,1460-1564,1924,2238,2732`;
estimate `backup.go:3049-3193,3263`; sidecar `backup.go:3350-3426`;
dest `destination.go:124,296,352,931`; config `config.go:42,87,399`;
jobs/scheduler `jobs.go:165,209`, `scheduler.go:396-413`;
types `internal/api/types.go:530,620,645,673,708`;
web `StackBackups.tsx:205,264,273,807,1415`,
`BackupDialog.tsx:238,349,553`, `ComposeEditor.tsx:230,305,562`.

Evidence: `/tmp/wp7-evidence/stackbackup-granular-planner/`
(`measured.txt` summary; `live-estimate.txt`, `live-systemdf*.txt`,
`live-lists.txt`, `live-settings-bbd.txt`, `code-*.txt` raw probes).

OPEN (for PM/operator, defaults taken — none block 543):
- O1 BBD granularity (§4.4 keeps radios; backend already supports
  tokens if operator wants it post-demo).
- O2 df cost on very large hosts (46 vols = 1.06s measured; a
  500-volume host may take longer — estimate stays correct-but-slow
  or degrades on timeout; follow-up could cache per peer if needed).
- O3 sidecar rotation threshold interacts with the 16 MiB load cap
  (rotation at 8 MiB keeps headroom; coder may tune with a pin test).
