---
date: 2026-12-28
session: 537
slug: backup-one-word
topics: [backup, restore, parts, copy, terminology]
status: PLANNER — operator concept approved; slices 538 backend / 539 designer / 540 tester / 541 scribe
supersedes: docs/work-packages/WP-7-backup-lingo-spec.md §1 (user-copy rule only; its §0 inventory method + §2–§4 copy discipline otherwise carry)
---

# WP-7 — One backup, restorable in parts (session 537 planner)

> Operator decision: one word **backup** for the saved thing, everywhere in
> user copy; a backup is made of **parts** (today: stack files + data
> volumes) and restore may pick parts; the design must not hardcode a
> two-part world. READ-ONLY planner session: no code edits, no fleet
> mutation, no commits. Evidence:
> `/tmp/wp7-evidence/stackbackup-oneword-planner/` (`measured.txt`,
> `snapshot-grep.txt` — 244 raw lines). Tree measured: HEAD `f9b8fb4`
> ahead 2 + uncommitted 524–536d stack (`HANDOVER.md` still reads 521 —
> scribe 541 rewrites it).

**Measured corrections to the tasking assumptions** (planner duty — these
change slice scope, quoted so 538/539 do not chase ghosts):

1. **536d did NOT already rename the BBD options.** Measured copy at
   `ComposeEditor.tsx:568,574,580` is still “Full snapshot (…)” /
   “Files-only snapshot” / “No snapshot”, `:530` “save a snapshot of
   {stack}”, `:347` “No snapshot taken…”, `:658` “Save & Deploy with
   files-only snapshot”. The sweep (§B) fixes all of these; the
   before-deploy spec's intended strings (`WP-7-backup-before-deploy-spec.md`
   §3.3: Full backup / Compose only / No backup) are the target shape.
2. **The 535 rule (§1 of the lingo spec) never landed** — `grep` of
   `AGENTS.md` finds no backup-wording subsection. Rule v2 below therefore
   *replaces* v1 wholesale at scribe time; there is no stacked edit.
3. **The cross-host (prefetched) restore arm is not in
   `destination.go`.** `destination.go` is backup-to-destination capture +
   manifest. The prefetched restore plumbing is
   `payload_dest.go:650-657` (`runCrossHostRestoreJob` → `RestoreOpts{
   PrefetchedRoot: …}`). 538 touches `payload_dest.go`, **not**
   `destination.go` (explicit no-change, to prevent churn).
4. **Export filename already says backup**: `handler.go:1161`
   `ferriage-backup-<stack>-<short>.tar.gz`. Nothing to rename there;
   only the done-line prefix in web copy changes (§B).

## 0. Measured restore machinery (code evidence)

Dispatch: `RestoreOpts` (`internal/backup/backup.go:1482`). Adopted +
`overwrite=false` refuses 409 before pw/repo (`:1491-1500`); prefetched
(cross-host) branch `:1502-1554`; local fresh-install `:1569-1635`;
overwrite dispatch `:1564-1567`.

| arm | safety capture | files step | volumes step | writable preflight |
|---|---|---|---|---|
| managed overwrite `restoreOverwrite` `:2047` | `:2069-2083` `RunOpts{IncludeVolumes: opts.IncludeVolumes, ExtraTags:["pre-restore"]}` | `:2153-2176`, gated `if !volOnly` (rename-aside staging + `copyDir`) | `:2195-2220`, gated `opts.includeVolumes()`; `!include` → note “volumes kept as-is” (`:2197`) | n/a (state dir) |
| adopted overwrite `restoreAdoptedOverwrite` `:1748` (extract **before** safety `:1775-1816`) | `:1841-1851`, same `opts.IncludeVolumes` follow | compose read `:1819-1829` + atomic replace `:1902-1937`, gated `if !volOnly` | `:1959-1990`, same gates (`:1963`) | `:1869-1891`, inside the `else` of `volOnly` — **verified skipped today for volumes-only payloads**; stop-seam checkout triple still resolved best-effort (`:1856-1862`) |
| cross-host | same two functions via `PrefetchedRoot` (`payload_dest.go:650`); payload fetched+verified before safety | `findStackPayload(PrefetchedRoot)` (`:2106` / `:1776`) | same gates | same adopted gate |
| fresh-install `installStack` `:2491` | none | `copyDir` `:2501` unconditional | loop `:2506-2522` **unconditional — fresh arm ignores `include_volumes` today** (quirk; pinned in §A.5) | n/a |

Payload-shape helpers: `findStackPayload` `:2427`, `findVolumesOnlyPayload`
`:2380` (scoped/volumes-only payload: `volumes/` children, no `stack/`),
`classifyVolumesOnly` `:2365`, `volumesOnlyDetailClause` `:2334`
(“only %s data was restored; stack files unchanged” — pinned by
`scopeconfig_test.go:386,436`). Scoped payload + `include_volumes=false`
refuses 400 today (“restore it with volumes on”, `:2133` managed /
`:1804` adopted). Safety **follows** the restore's `include_volumes`
today in both arms — a files-only-selected restore currently mints a
files-only safety backup (pinned by `filesonly_test.go`
`TestFilesOnlyPreRestoreSafetyMinted`, which 538 must update).

Request/job plumbing measured: `BackupRestoreRequest` (`types.go:673-681`),
`BackupJobStartRequest` (`types.go:704-710`) — pointer-bool trio
`overwrite?/include_volumes?/skip_safety?`, plus `Services []string`
precedent (`types.go:710`, `handler.go:560` services-on-restore 400).
Sync: `handler.go:480-484`. Jobs: `handler.go:571-574` → `jobRequest`
(`jobs.go:165ff`) → `runJob` `jobs.go:258-262`; cross-host
`payload_dest.go:650-657`. `resolveJobDefaults` (`jobs.go:213-235`)
touches only backup-kind fields — restore kind is untouched there.
Audit classifies by path/kind (`internal/audit/middleware.go:262,346`,
action `backup.restore`) — no body change. Exactly-once:
`JobStore.activeFor` (`jobs.go:141`), one running job per stack.

## A. Restore part selection (backend contract, additive) — session 538

### A.1 Decision: parts list, not bools

**Picked: `restore_parts: ["files", "volumes"]`.** Justification:
(a) operator extensibility demand — a future part is a new string in one
registry (§A.7), not a new wire field + new bool per request type;
(b) codebase precedent for open sets exists (`Services []string`,
`normalizeServices` `config.go:411` trim/dedupe/sort; unknown-value 400s
at `handler.go:560-565`); (c) the bool trio stays exactly as-is for
backwards compat — the list is additive alongside it. A per-part bool
shape (`restore_files?`) was rejected: it hardcodes today's two parts
into two request structs + OpenAPI + web types, which is precisely the
2-part world the operator ruled out.

Exact JSON (both request types):

```jsonc
// POST /backup/restore            (BackupRestoreRequest, types.go:673)
// POST /stacks/{name}/backup-jobs (BackupJobStartRequest, types.go:704, kind=restore)
{ "stack": "costs", "snapshot": "<id>", "overwrite": true,
  "restore_parts": ["files", "volumes"],   // optional; see semantics
  "skip_safety": false }                    // unchanged
```

Go fields: `RestoreParts *[]string \`json:"restore_parts,omitempty"\`` on
both API structs (pointer mirrors the absent-vs-false bool precedent:
absent/`null` = pointer nil; `[]` = pointer to empty slice — the
distinction the error semantics below need). Internal:
`RestoreOptions.RestoreParts []string` (`backup.go:1421`; nil = absent).
OpenAPI: `restore_parts: {type: array, items: {type: string}}` added to
both schemas (`openapi.go:2720`, `:2743`) + summaries.

Semantics (all pinned by 538 tests, §D):

| input | meaning |
|---|---|
| absent or `null` | **today, byte-identical**: derive from `include_volumes` — nil/true → all parts in payload; explicit `false` → files part only (volumes kept) |
| `[]` (empty list) | **400** `restore_parts must name at least one part (files, volumes)` — honest error, never a silent full restore; no job created |
| `["files"]` / `["volumes"]` / both | exactly those parts; `include_volumes` then ignored for step selection (documented precedence; UI sends only `restore_parts` from 539 on) |
| unknown name | **400** `unknown restore part "<x>" (known parts: files, volumes)` at the handler, before pw/job creation (services precedent `handler.go:560`) |
| duplicates / whitespace | trimmed + deduped (`normalizeServices` pattern); `["files","files"]` ≡ `["files"]` |
| `restore_parts` on kind=backup | **400** `restore_parts is a restore option — a backup job cannot carry it` (same precedent line) |

### A.2 Per-arm step gating (538 implementation contract)

One normalizer in `backup.go`: `knownRestoreParts = ["files","volumes"]`
(the single registration point, §A.7) + `selectedParts(opts)`
(absent → derived from `include_volumes()`; present → as validated).
Handler validation (unknown/empty/backup-kind) happens **before**
`RestoreOpts`/job start; the arm re-validates defensively (direct
`RestoreOpts` callers must not bypass it).

Payload presence, resolved at the existing payload-known point in each
arm (managed after extract `:2105-2144`; adopted after `:1775-1816`;
prefetched via the finders on `PrefetchedRoot`):

- `hasFiles` := stack payload present (`findStackPayload != ""`).
- `hasVolumes` := payload `volumes/` dir exists with ≥1 child dir
  (today's `payloadVols`, `:2181-2194` / `:1944-1957`).
  **Measurement gate for 538:** confirm whether a full capture with zero
  live volumes stages an empty `volumes/` dir. If indistinguishable from
  files-only staging, fall back: volumes-absent = `len(payloadVols)==0`
  (matrix below still holds; pin whichever is measured).

Effective-part resolution:

- **Explicit selection:** a selected part absent from the payload →
  abort before any mutation step, honest detail (§A.4), code
  `badRequest` (400) — except `volumes` selected + `files` selected +
  `hasFiles` + volumes dir present-but-empty → proceed with today's
  “volumes kept as-is (this backup has no data volumes)” note (nothing
  was lost; the part existed and was empty). Explicit `["volumes"]` on a
  files-only backup → 400 (nothing would be restored).
- **Derived/absent selection:** intersect with payload — scoped payload
  → volumes-only restore exactly as today; files-only payload → files
  restore + volumes-kept note exactly as today; scoped payload +
  derived-files-only (`include_volumes=false`) → today's 400 string
  preserved byte-identical. This is what keeps absent-field behaviour
  byte-identical.
- **Files step:** managed `if !volOnly` (`:2153`) becomes
  `if wantFiles` — when deselected: no staging dir, no rename, live dir
  byte-untouched, `StagedKept` stays false, step-6 cleanup/detail become
  selection-aware (§A.4). Adopted: compose read (`:1819`) and replace
  (`:1902`) gated on `wantFiles` the same way `volOnly` gates them today.
- **Volumes step:** both `opts.includeVolumes()` gates become
  `wantVolumes` (managed `:2197,2203`; adopted `:1963,1968`); the
  kept-notes fire on `!wantVolumes` (deselected) resp. empty payload.
- **Adopted writable preflight:** runs **only when `wantFiles`**
  (today it already runs only when `!volOnly`, `:1869-1891` — the new
  gate extends that verified skip to files-deselected full payloads;
  the stop-seam checkout triple stays best-effort resolved, `:1856-1862`
  pattern). A volumes-only restore of an adopted stack with an
  unwritable/missing checkout compose must proceed to stop/deploy —
  tester arm T3.
- **Stop + deploy always run** when ≥1 part restores (volumes-only
  today stops the whole stack, §3.2; files swap equally needs stopped
  containers). Unchanged.

Validation timing honesty: managed extracts after stop today, so an
explicit-absent-part abort there lands with the stack stopped + safety
backup existing — the abort detail must say so via the existing
`safetyNote` pattern. Adopted extracts first, so its abort is
stack-untouched-and-running. Cross-host payload is fetched before
safety, so its absent-part abort is pre-safety. 538 does **not** reorder
managed extract-before-stop (phase-order churn, separate wart).

### A.3 Safety backup is ALWAYS full

Change point: two sites — managed `:2070-2073`, adopted `:1841-1845`:
`IncludeVolumes: opts.IncludeVolumes` → an explicit `true` pointer
(full capture of the live stack, tags `pre-restore` unchanged). Safety
never follows part selection; only `skip_safety` skips it (unchanged,
`securitySkippedNote` = “safety backup skipped by operator choice”,
`:1441`). Consequence, stated plainly: a files-only-part restore now
mints a **full** safety backup (slower/bigger than today's files-only
safety) — that is the operator-approved semantics (the safety copy must
be able to bring volumes back; tester arm T5/T6 proves it).
`filesonly_test.go` safety pin flips in 538.

### A.4 Result detail strings (stable, testable)

Backend detail strings are user-visible (UI renders `job.result.detail`);
538 renames snapshot→backup **inside restore-path details only** (§B
fence: identifiers/fields/tags untouched) and adds selection clauses.
Existing pinned substrings preserved where they already encode the
selected outcome (“volumes kept as-is”, scoped clause).

| case | string (new/changed parts marked) |
|---|---|
| managed files-deselected success note | `stack files kept as-is` |
| adopted files-deselected success note | `compose file kept as-is` |
| volumes deselected (any payload) | `volumes kept as-is` (unchanged) |
| volumes selected, payload has none | `volumes kept as-is (this backup has no data volumes)` (renamed from “…snapshot has no volumes”) |
| scoped payload (unchanged) | `volumesOnlyDetailClause` verbatim (`only %s data was restored; stack files unchanged`) |
| safety exists (abort/fail notes) | `safety backup <id> exists` (renamed; `managedvol_test.go:143` pin updates) |
| explicit files absent | `this backup holds only data volumes — restore it with the volumes part; stack files untouched, stack stopped; <safetyNote>` (400; adopted variant: `…; stack untouched and still running; …`) |
| explicit volumes absent (volumes-only selection) | `this backup has no data volumes — nothing to restore; stack files untouched, stack stopped; <safetyNote>` (400; adopted `…still running…` variant) |
| no stack payload at all | `restored backup has no stack files; stack files untouched, stack stopped; <safetyNote>` (renamed; managed) / adopted `restore payload failed: restored backup has no stack files; stack untouched and still running; <safetyNote>` |
| deploy-fail detail | managed: `restored but deploy failed: %v (%s); <replacedClause>; <safetyNote>` (+ `; previous stack files kept at %s` only when files were replaced); adopted: `…; <replacedClause>; <safetyNote>` where `replacedClause` = both→`files and volumes stay replaced` / `compose file and volumes stay replaced`, files-only→`files stay replaced; volumes unchanged` / `compose file stays replaced; volumes unchanged`, volumes-only→`volumes stay replaced; stack files unchanged` / `volumes stay replaced; compose file unchanged` |

538 updates the pinning tests for every renamed string (grep-driven:
`volumes kept as-is`, `safety snapshot`, `stay replaced`, `no stack payload`,
`holds only data volumes` across `internal/backup/*_test.go`).

### A.5 Fresh-install arm

A fresh install has no live stack, so the files part is mandatory there.
Decisions:

- **Derived/absent selection: byte-identical to today** — `installStack`
  installs files + volumes unconditionally (`:2506-2522`), ignoring
  `include_volumes`. Pin with a test; do not “fix” in 538 (wirecompat
  discipline; a future spec may revisit).
- **Explicit selection without `files`** → refuse before install, 409
  (state conflict, vols-only-fresh precedent `:1529`):
  `restore without the stack files part needs an existing stack — open the stack and use Restore (overwrite), or restore with stack files selected`.
  Applies in both prefetched (`:1535`) and local (`:1597`) fresh paths +
  node-mode roots (`:1613`, per root).
- **Explicit `["files"]`** → install files only: `installStack` gains a
  volumes-skip parameter (internal signature; 3 call sites + tests).
  Explicit both → today. Scoped/volumes-only payload fresh → existing
  409 string preserved.
- Adopted + `overwrite=false` refusal (`:1496`) stays first: a
  volumes-only restore of an adopted stack still requires
  `overwrite=true` (today's D1/D2 rule, unchanged).

### A.6 Jobs, audit, exactly-once

`BackupJobStartRequest.RestoreParts` → `jobRequest.RestoreParts` →
`RestoreOpts` at `jobs.go:258-262` **and** `payload_dest.go:650-657`
(cross-host must carry it — today only `IncludeVolumes` is carried
there). `resolveJobDefaults` does **not** touch restore-kind parts
(absent must stay absent for §A.2 derivation; pin). Validation failures
400 at job-start create **no job** (one-active-per-stack untouched,
`jobs.go:141`). Audit unchanged (`backup.restore`, path/kind classified,
body not inspected for the new field). Scheduler never sends
`restore_parts` (backup kind only) — no change.

### A.7 Extensibility seam (future parts)

`knownRestoreParts` (`backup.go`, one const slice) is the registry:
handler validation, the normalizer, and error strings all read it.
Adding a part later = new payload-presence check in the §A.2 helpers +
new arm gate; the wire shape, absent=edge semantics, and UI checkbox
rendering (539 renders rows from the same known list shape) do not
change. An old peer receiving a future part name rejects it 400 if it
validates, or ignores the unknown JSON field entirely if it predates
`restore_parts` (mixed-fleet caveat — §E OPEN-2).

**Per-volume granularity: v1 = volumes is ONE part** (all payload
volumes; a scoped payload contains only its services' volumes by
construction). Recorded as explicit v1 scope; future `volumes:<name>`
part names are the recorded seam (§E OPEN-1) — not designed now.

## B. Terminology sweep (user copy only) — designer slice 539

### B.1 Rule v2 (canonical text — scribe 541 applies verbatim)

Destined for **AGENTS.md §2**, new subsection after the §2 bullet list;
**PRODUCT.md** gets a one-line pointer under `## Tradeoff defaults`
(replacing the 535 pointer text that never landed):

```md
### Backup wording (user copy only)

- **Backup** = ONE saved copy of a stack (exactly one list row) AND the
  action ("Back up", "Backing up…", "Backed up: …"). Rows are always
  called backups: "Restore backup", "Delete this backup",
  "3 backups stored on this host", "Backup from Dec 26, 11:25 AM".
- A backup consists of **parts**. Today: stack files and data volumes.
  Restore picks parts. Future parts may be added without renaming the
  whole. Part labels in copy: "stack files", "data volumes",
  "files only" (a backup holding only the files part).
- **Safety backup** = the automatic backup taken before a restore.
  Always introduce it once per surface ("Safety backup: a copy of the
  current state, saved automatically before restoring — you can
  restore that instead"); never bare "safety copy"/"pre-restore".
- **Restore** buttons say "Restore backup" (row buttons name the row;
  confirm headlines: "Restore backup from <date>?"). Consequences say,
  in order: what is restored (per part, §C), the safety backup, where
  it is fetched from.
- The word **"snapshot" does not appear in user copy.** Internal names,
  API fields, restic tags, testids, and on-disk names are not user copy
  and are never renamed for this rule. Backend detail strings shown
  verbatim to users follow this rule too (§A.4); specs/docs may use
  "snapshot" technically.
- **Slogan test:** a first-time user must parse every string from
  adjacent context (date, size, stack/host name, part names).
```

This supersedes `WP-7-backup-lingo-spec.md` §1 in full (that rule called
the row a “snapshot” — the exact thing the operator reversed). Scribe
annotates the 535 spec's status line `SUPERSEDED by WP-7-backup-one-word-spec.md (537)`.

### B.2 Inventory + replacements

244 raw `snapshot` lines measured (`snapshot-grep.txt`); after removing
identifiers/testids/comments/API keys (`BackupSnapshot`, `snapshotShortId`,
`isSafetySnapshot`, `data.snapshots`, `safety_snapshot`, `has_snapshots`,
`snapshotsTotal`, testids), **~140 user-facing occurrences** remain.
Mechanical core rule for every row below: `snapshot→backup`,
`snapshots→backups`, `Snapshot→Backup`, `safety snapshot→safety backup`,
`whole snapshot→whole backup` (plural/case preserved). Exact strings
(measured tree line refs; copy text is the contract, lines drift):

**`web/src/components/BackupDialog.tsx`** (3 user lines)
- `:392` subtitle (×2 arms): “Each backup saves a snapshot — a
  point-in-time copy; later backups only store what changed…” →
  “A backup is one saved copy of a stack, with its stack files and data
  volumes. Later backups only store what changed, so they are usually
  much smaller.”
- `:84` done line: `` ` · snapshot ${id}…` `` → `` ` · backup ${id}…` ``.

**`web/src/components/StackBackups.tsx`** (~28 user lines)
- `:135` `Snapshot ${short} (${when})…` → `Backup ${short} (${when})…`
- `:138` “This is a safety snapshot — …” → “This is a safety backup — …”
- `:178,181` `(whole snapshot)` → `(whole backup)`; `:196-197`
  “Whole-snapshot size recorded for this snapshot: …” → “Whole-backup
  size recorded for this backup: …” (×2 arms)
- `:206` “…except in the safety snapshot.” → “…except in the safety backup.”
- `:212` “…this snapshot holds no stack files…” → “…this backup holds no stack files…”
- `:224` “NOT in this snapshot” / “since the snapshot stays changed” → “NOT in this backup” / “since the backup”
- `:232` “Volumes not in this snapshot stay as they are.” → “…in this backup…”
- `:346` `— snapshot ${id}…` → `— backup ${id}…`
- `:676` `SAFETY_LINE` “Safety snapshot: a copy of the current state…” → “Safety backup: …” (rest unchanged; §C definition slot)
- `:677` `SKIP_WARNING` “No safety snapshot will be taken…” → “No safety backup…”
- `:683` `` `Restore ${stack} from snapshot ${id} (${when}).` `` → `` `Restore ${stack} from backup ${id} (${when}).` `` (restore-from line; §C keeps this as consequence[0])
- `:687` “This snapshot is stored on … first. The safety snapshot is saved…” → “This backup…” / “The safety backup…” (both arms)
- `:811` row label `Snapshot from {when}` → `Backup from {when}`
- `:813` badge `Safety snapshot` → `Safety backup`
- `:822` badge `Files only — no data volumes` → **KEEP verbatim** (part label per rule v2; no “snapshot” present)
- `:832-833` title/aria `Export snapshot ${short}` → `Export backup …`; `:845-846` `Delete snapshot …` → `Delete backup …`
- `:860` button `Restore snapshot` → `Restore backup`
- `:872` hint “Each snapshot is one saved copy of this stack. Back up now to save a new one, or restore an earlier snapshot below.” → “Each backup is one saved copy of this stack, with its stack files and data volumes. Back up now to save a new one, or restore parts of an earlier backup below.”
- `:994` “snapshots (empty = this host's default)” → “backups (…)”; `:996` “Keep the newest N snapshots…” → “Keep the newest N backups…”
- `:1283` “Loading snapshots…” → “Loading backups…”; `:1288` “No snapshots yet — … save the first snapshot.” → “No backups yet — … save the first backup.”
- `:1324` title `Restore snapshot from ${when}?` → `Restore backup from ${when}?` (§C headline)
- `:1332-1333` “Skip the safety snapshot” / “…saving a safety snapshot… no snapshot to roll back to.” → backup ×3
- `:1339` warn span → backup ×2; `:1344` ack `restore the snapshot from…` → `…backup…`
- `:1358,1360-1361` delete confirm snapshot×3 → backup×3
- `:1377` `` `Snapshot ${id}… restored` `` → `` `Backup ${id}… restored` ``; `:1383` “Safety snapshot skipped…” → “Safety backup skipped…”; `:1384` “Safety snapshot ${id}… saved first.” → “Safety backup …”

**`web/src/components/BackupStatus.tsx`** (4 user lines)
- `:62` “Saved copies (snapshots) of stacks…” → “Backups are saved copies of stacks and their data volumes. Later backups only store what's new or changed…” (first-use definition, §B.3)
- `:64` “No snapshots stored yet — back up the node to create the first snapshot.” → “…first backup.”
- `:77` `{n} snapshot{s}` count → `{n} backup{s}`; `:88` tag map `"safety snapshot"` → `"safety backup"`
- `:105-106` title “Keep only the newest snapshots…” + button “Delete old snapshots” + done “Old snapshots deleted (newest kept)” → backups ×3

**`web/src/components/ComposeEditor.tsx`** (BBD — measured still snapshot, §0.1)
- `:347` result `` `No snapshot taken — continued without a snapshot after the backup failed.` `` → `` `No backup taken — continued without a backup after the backup failed.` ``
- `:530` “Save & Deploy will first save a snapshot of {stack} exactly as it is now on {host} — so you can restore it later…” → “…save a backup of {stack} exactly as it is now on {host} — so you can restore it later…”
- `:568` label `Full snapshot (files + data volumes)` → `Full backup (files + data volumes)`; `:569` desc “…you'll be shown the snapshot id…” → “…the backup id…”
- `:574` label `Files-only snapshot` → `Files-only backup`; `:575` desc “NOT in this snapshot… after this snapshot stays changed.” → backup ×2
- `:580` label `No snapshot` → `No backup`; `:581` desc “…without saving a safety snapshot first.” → “…safety backup…”
- `:658` button arms “Save & Deploy with files-only snapshot” / “without a snapshot” → “…files-only backup” / “…without a backup”

**`web/src/components/MigrateDialog.tsx`** (1 user line; `:533` title already
“Stop source before snapshot. Off = live snapshot…” — also user copy, sweep it)
- `:533` title → “Stop source before taking the copy. Off = live copy — databases may be inconsistent.” (The migrate pre-move copy is the ADR 0002 transfer format, not a WP-7 backup row; “copy” keeps the meaning without importing backup semantics — rule v2 bans the s-word in user copy, not the concept.)
- `:537` title “Save a snapshot of the source stack before migrating…” → “Save a backup of the source stack before migrating, kept on this host as a way back if the move goes wrong.”

**`web/src/nav/Backups.tsx`** (~56 user lines; patterns + line anchors)
- `:38` `NODE_SCOPE_TITLE` “Whole-node snapshot — managed from a stack” → “Whole-node backup — managed from a stack” (title/aria user copy)
- `:76` prune consequences “only the newest snapshots… every snapshot stored here, including snapshots that arrived…” → backups ×3; `:90` “Snapshots stored on other hosts…” → “Backups stored on other hosts…”
- `:274` basis “the snapshots' added sizes add up to 0” → “the backups' added sizes…”; `:510` “how many snapshots are kept is unknown” → backups; `:512` “newest ${k} snapshots are kept” → backups; `:666` “starts deleting old snapshots” → “…old backups”
- `:803` `Pruned ${n} snapshots from…` / `Pruned snapshots on…` → backups; `:820` `Deleted all snapshots (${n} before)` / `Deleted every snapshot on…` → backups; `:857` “keeping the newest ${keep} snapshots.” → backups
- `:871` restore-from `from snapshot ${id}` → `from backup ${id}`; `:873` “This snapshot is stored on… a safety snapshot is saved…” → backup ×2
- `:915` `` `Snapshot from ${when} restored` `` → `` `Backup from ${when} restored` ``; `:917` “Safety snapshot ${id} saved first.” → backup
- `:955` `` `Exported snapshot ${id} — …` `` → `` `Exported backup ${id} — …` `` (filename verbatim unchanged — already `ferriage-backup-…`, §0.4)
- `:972-973,979-980,986-987` titles/aria `Restore/Export/Delete snapshot ${short}` → backup ×3 pairs
- `:1126` forecast aria “if the newest snapshots are kept and older ones deleted” → backups; `:1165` caveat “Expected size if snapshots keep being saved at the current rate, with older ones deleted…” → “Expected size if backups keep being taken at the current rate, with older backups deleted to keep only the newest ones. … Deleting old backups frees about as much as a new backup adds…” (full plain-word rewrite of this one paragraph; rest of paragraph unchanged)
- `:1246` “at least 5 snapshots record how much new data they added. Newer snapshots record this…” → backups ×2; `:1261` header “Snapshots alone would fill the free space…” → “Backups alone would fill…”
- `:1308` “each stack's snapshot stored when it ran” → “each stack's backup stored…”; `:1321,1365` “${n} snapshots with a recorded added size…” → backups
- `:1395` count “${n} snapshot{s} listed across…” → backups; `:1416` “keep the newest snapshots per host, or delete every snapshot…” → backups ×2
- `:1424` CardTitle “Snapshots per day” → “Backups per day”; `:1429` “No snapshots yet — snapshots per day will appear here.” → backups ×2; `:1431` aria `Snapshots per day: …` → “Backups per day: …”
- `:1446` “Snapshot counts per stack, all peers.” → “Backup counts per stack, all peers.”; `:1450` empty ×2 → backups
- `:1476` “offline — its snapshots cannot be listed” → backups
- `:1509` “${x} of ${y} snapshots” → backups; `:1512` aria `Search snapshots` → `Search backups`
- `:1515` list sub (first-use definition slot, §B.3)
- `:1523` emptyLabel ×2-arms → backups; `:1528` title “Data this snapshot added” → “Data this backup added”; `:1529` title “Total data examined to make this snapshot” → “…this backup”
- `:1530` header title `Safety snapshot` + cell text `Safety snapshot` → `Safety backup` ×2; `:1551` badge `Safety snapshot` → `Safety backup`
- `:1574` pruning explainer “the newest snapshots stay… Safety snapshots (saved automatically before a restore) count… like any other snapshot. Snapshots stored on a host are pruned… including snapshots that arrived… Snapshots stored elsewhere…” → backups ×6 (mechanical)
- `:1575` “Delete every snapshot on this host… every snapshot stored…” → backups ×2
- `:1592` column header `Snapshots` → `Backups`; `:1598` meta `${n} snapshot{s} · …` → backups
- `:1602-1603` `Prune snapshots on ${label}…` title+aria → backups; `:1613-1614` `Delete every snapshot stored on ${label}` → backups; `:1619` “Delete all snapshots” → “Delete all backups”
- `:1647-1648` defaults titles “New snapshots include/is files-only…” → “New backups include…” / “New backups are files-only…”
- `:1654` defaults intro “Defaults for new snapshots saved on this host: how many snapshots to keep… Defaults never move snapshots already stored…” → backups ×3 + §B.3 definition
- `:1695` aria `Number of newest snapshots to keep` → backups; `:1719` “Where new snapshots from this host are stored.” → backups
- `:1798` title `Restore snapshot from…?` → `Restore backup from…?`; `:1801` ack → backup
- `:1808,1810,1811` delete confirm ×3 → backup; `:1818,1820,1821` prune ×3 → backup; `:1828,1830-1832` forget-all ×4 → backup

**`web/src/nav/model.ts`**
- `:47` hint “Every snapshot stored on any host… find, restore, export or delete a snapshot here…” → “Every backup stored on any host this host talks to — find, restore, export or delete a backup here, or on each stack's Backups tab.”

**Backend-verbatim details** are 538's (§A.4), not designer's string surgery.
**Untouched (fence):** all identifiers (`BackupSnapshot`, `snapshotShortId`,
`isSafetySnapshot`, `snapshotWhen`, `snapshotWholeSizeLabel`…), API fields
(`snapshot`, `snapshots`, `safety_snapshot`, `files_only`, `scope_services`),
restic tags (`pre-restore`, `files-only`, `stack=`, `scope=`), testids,
on-disk paths/filenames, `internal/snapshot` feature. Designer updates
exact-string test assertions only; **zero testid changes**.

### B.3 First-use definitions (one per surface, existing slot, no glossary)

| surface | definition (exact slot) |
|---|---|
| BackupDialog subtitle (`:392`) | “A backup is one saved copy of a stack, with its stack files and data volumes.” (full replacement in §B.2) |
| StackBackups tab sub/hint (`:872`) | “Each backup is one saved copy of this stack, with its stack files and data volumes.” Safety defined in restore confirm (`SAFETY_LINE`, §C) |
| Global Backups list sub (`Backups.tsx:1515`) | “Every backup stored on any host, grouped by stack. Restore, export or delete a backup right from here. A backup is one saved copy of a stack, holding its stack files and data volumes — restoring can pick which parts to put back. Restoring always saves a safety backup first — a copy of the current state, kept so you can go back.” |
| BBD dialog desc (`ComposeEditor.tsx:530`) | “…will first save a backup of {stack}…” (backup named as the saved copy; definition rides the BackupDialog reuse) |
| BackupStatus desc (`:62`, §B.2) | “Backups are saved copies of stacks and their data volumes…” |
| Defaults intro (`Backups.tsx:1654`) | “…how many backups to keep…” (definition inherited from list sub on same page — do not duplicate a second sentence) |

## C. Designer slice (session 539): restore confirm v3

Shared helper: both confirms render through `ConfirmDestructive`
(`web/src/components/ConfirmDestructive.tsx`) with `restoreBeforeAfterLines`
(`StackBackups.tsx:191`, already shared by tab + dashboard). V3 keeps that
helper but makes it selection-aware: extend `RestoreBeforeAfterOpts` with
`filesSelected`/`volumesSelected` (default `true` — existing callers/tests
byte-identical), so each part line switches replaced↔kept wording:

- files selected (default): today's line verbatim (backup-renamed).
- files deselected: “Compose stack files: kept exactly as they are — you chose not to restore them, so nothing about your current files changes.” (adopted: “Compose file {where}: kept exactly as it is — you chose not to restore it. Other files in the checkout stay as they are.”)
- volumes selected: today's line verbatim (backup-renamed, safety-except clause per `skipSafety`).
- volumes deselected: “Data volumes: kept exactly as they are — you chose not to restore them (nothing about volume data changes). Volume data changed since the backup stays changed.”

**Layout order (both surfaces):** headline `Restore backup from <date>?`
→ restore-from consequence line (`Restore <stack> from backup <id> (<when>).`)
→ cross-host fetch consequence (when present, unchanged shape) → **part
rows** → whole-backup size subline → safety highlighted box → ack.

Part rows live in the `extra` slot (`ConfirmDestructive.tsx:26-28`,
rendered between irreversible line and ack at `:131`). To put parts
*before* the safety box, the safety box is rendered **inside `extra`,
after the part rows**, and the `irreversible` prop is not used for the
safety line on these two confirms (dashboard today passes
`irreversible={SAFETY_LINE}` at `Backups.tsx:1799` — v3 moves it into
extra; stack tab today passes it as `irreversible` at `StackBackups.tsx:1328`).
Skip-safety box (stack tab only, unchanged in substance) renders after
the safety box inside the same `extra`. Adopted Portainer line stays a
consequence bullet (not a part row).

Each part row (`ui/checkbox`, mirroring the skip-safety row pattern at
`StackBackups.tsx:1330-1339`, ≥40px coarse pointers):

| row | label | under-line (the selection-aware before→after line) | availability |
|---|---|---|---|
| files | `Stack files` | files line above; current size from `estimate.files_bytes` when measured (>0), else “current size unknown”; version clause “the copy from the version from <date> (<short-id>)” (existing `version` string) | disabled+unchecked when `scope_services` non-empty (scoped backup): reason line “Not in this backup — this backup holds only data volumes.” |
| volumes | `Data volumes` | volumes line above; volume names when known (existing `volumeNames`); “Current volume size: unknown (it can't be measured without copying it)” kept verbatim | disabled+unchecked when `snap.files_only`: reason “Not in this backup — this backup holds no data volumes.” |

Whole-backup subline (once, under the rows, existing `wholePart` content
moved out of the volumes line): “Whole backup size recorded: {whole}
(files and volumes together).” or “…: unknown.”

State rules:

- Defaults: every *available* part checked (full → both; files-only →
  files; scoped → volumes). Adopted: both available unless scoped/files-only.
- **At-least-one gating:** Confirm button disabled while none selected —
  requires an additive optional `confirmDisabled?: boolean` prop on
  `ConfirmDestructive` (button `disabled={!ack || confirmDisabled}`,
  `:131`; all other callers unaffected). Hint line when none:
  “Select at least one part to restore.” (`data-testid` per surface below).
  Ack checkbox alone no longer implies confirmable.
- Payload sent: `restore_parts` = checked parts (explicit list, §A.1);
  `include_volumes` **removed** from restore job bodies
  (`StackBackups.tsx:713`, `Backups.tsx:908` today send `include_volumes:
  true` — drop it; `skip_safety` sending unchanged). Estimate fetches
  (`include_volumes: true`) unchanged.
- Testids (new, additive): stack tab `backup-restore-part-files`,
  `backup-restore-part-volumes`, `backup-restore-parts-hint`; dashboard
  `backupdash-restore-part-files`, `backupdash-restore-part-volumes`,
  `backupdash-restore-parts-hint`. Existing testids unchanged.
- Dashboard skip-safety: **not added in 539** (dashboard never had it;
  out of scope — §E OPEN-4). Dashboard safety box = `SAFETY_LINE` (backup-renamed) rendered in `extra`.

**Screenshot gates (1920 / 1280 / 412, real browser, PNG-vs-baseline)** —
arms: (1) full backup, volumes unchecked (kept wording + gating reachable);
(2) files-only backup, volumes row disabled with reason; (3) scoped
backup, files row disabled with reason; (4) adopted full backup
(checkout-path files line). Both surfaces where the arm exists (tab +
dashboard confirm for arms 1–2). Baselines (new):
`backup-restore-parts-full-1920.png`, `-full-1280.png`, `-full-412.png`,
`backup-restore-parts-filesonly-1920.png`, `-filesonly-412.png`,
`backup-restore-parts-scoped-1920.png`, `-scoped-412.png`,
`backup-restore-parts-adopted-1920.png`, `backup-restore-parts-adopted-412.png`,
plus regenerated copy-only baselines for every surface whose pixels
changed in §B (existing names; screenshot wins after operator sign-off).

539 files (only these): `web/src/components/BackupDialog.tsx`,
`StackBackups.tsx`, `BackupStatus.tsx`, `ComposeEditor.tsx`,
`MigrateDialog.tsx`, `ConfirmDestructive.tsx` (additive prop only),
`web/src/nav/Backups.tsx`, `web/src/nav/model.ts`, `web/src/api/types.ts`
(`restore_parts?: string[]` on restore job request types, `:304-307` /
`:411-413` shapes), `web/src/api/client.ts` only if its restore-job
typing needs the field pass-through, plus the existing test files for
each. Tier-0 vitest for touched files + `scripts/test.sh --fast`;
Tier-1 `scripts/dev refresh-ui` + `scripts/dev check` before screenshots.

## D. Slice split

**538 backend** — files: `internal/api/types.go` (both request structs),
`internal/api/openapi.go` (schemas `:2720,:2743` + restore/job summaries),
`internal/backup/backup.go` (`knownRestoreParts`, normalizer,
`RestoreOptions.RestoreParts`, both overwrite arms' gating +
§A.3 safety sites `:1841,:2070` + §A.4 strings, `RestoreOpts` fresh
guards `:1502-1554,:1569-1635`, `installStack` volumes-skip param),
`internal/backup/handler.go` (sync validate `:464-484`, job-start
validate+copy `:560-574`), `internal/backup/jobs.go` (`jobRequest` field,
`runJob` `:258`, no `resolveJobDefaults` change beyond pinning),
`internal/backup/payload_dest.go` (`:650` cross-host carry).
Explicitly **no change**: `internal/backup/destination.go`,
`internal/backup/summary.go`, `internal/backup/scheduler.go`.
Tests: new `internal/backup/restoreparts_test.go` (normalizer matrix:
absent/null/`[]`/unknown/dupes/explicit-subsets × derived
`include_volumes` matrix; explicit absent-part 400s; fresh explicit
files-only install; job-start 400s create no job) + updates to
`filesonly_test.go` (full safety), `sliceb_test.go`, `adoptedd2_test.go`,
`managedvol_test.go`, `scopeconfig_test.go`, `skipsafety_test.go`,
`payload_dest_test.go` per §A.4 grep. Gate: `go test ./internal/backup/…
./internal/api/…` + `scripts/test.sh --fast`.

**539 designer** — §B sweep + §C v3, files listed in §C. Copy-only proof
for §B hunks (JSX/string/title/aria only); §C hunks classified separately
(layout/state). No testid renames.

**540 tester** — arms (real code paths, Tier-1/2 as fits):
T1 full backup → restore files-only: volumes byte/content unchanged,
files replaced, detail names kept volumes. T2 full backup → restore
volumes-only: files byte-unchanged, volumes replaced. T3 adopted
volumes-only restore against an **unwritable checkout fixture**: no
writable preflight refusal, restore completes. T4 cross-host
(`snapshot_peer`) part restore (files-only selection; payload fetched).
T5 safety always full: files-only-part restore, then restore the safety
backup fully — volumes come back. T6 API defaults: absent `restore_parts`
× `include_volumes` absent/true/false, sync + job, behaviour identical
to pre-538 (incl. scoped-payload 400 string). T7 explicit-part errors:
`[]` 400, unknown part 400, files-only backup + explicit `["volumes"]`
400, backup-kind + `restore_parts` 400, fresh-install explicit
`["volumes"]` 409, fresh explicit `["files"]` installs without volumes.
T8 terminology: grep zero `snapshot` (case-insensitive) in user strings
of the §B surfaces (test assertion strings + JSX/title/aria/result copy;
identifier/testid hits enumerated in evidence and excluded by name) +
539 screenshot gates re-verified at 1920/1280/412. Fleet check +
`scripts/test.sh --fast` green before sign-off.

**541 scribe** — apply rule v2 to `AGENTS.md` §2 (verbatim §B.1) +
`PRODUCT.md` pointer; annotate `WP-7-backup-lingo-spec.md` status
SUPERSEDED; STATUS rows 524–541; HANDOVER rewrite; memory log + index;
local commits only. **No push/tag/release** (operator-word gated, AGENTS §6).

Rollback: 538 is additive-wire (absent field = old behaviour; old peers
ignore it); revert per-slice. 539 copy/layout revert per file. No data
migration anywhere.

## E. OPEN

- **OPEN-1 (v2 per-volume parts):** part names could grow
  `volumes:<name>` (payload loop already iterates names — managed
  `:2203`). Deferred by design; the list shape is the seam, no v1 wire prep.
- **OPEN-2 (mixed fleet):** a pre-538 peer ignores `restore_parts`
  entirely and restores all-in-payload — a subset choice made against an
  old owner peer silently widens. Mitigation today: fleet upgrades
  together (`scripts/dev check` freshness); a future “part-capable”
  probe is out of scope. Recorded, not solved.
- **OPEN-3 (future parts registration):** a new part needs: entry in
  `knownRestoreParts`, payload-presence helper branch (§A.2), arm gate,
  UI row availability predicate. No generic plugin seam in v1 — the
  helpers are the seam.
- **OPEN-4 (dashboard skip-safety parity):** dashboard confirm has no
  skip-safety toggle today; 539 keeps that asymmetry. Parity is a
  separate operator-visible choice, not smuggled into the sweep.
- **OPEN-5 (zero-volume full backups):** UI cannot distinguish “full
  backup whose stack had no volumes” from files-only by row alone
  (`files_only=false`, live-estimate is current-state) — volumes row
  stays enabled there; API §A.2 empty-dir rule decides. 538's
  measurement gate (§A.2) pins the behaviour; if it proves confusing in
  540 screenshots, follow-up spec, not a 539 hack.
- **OPEN-6 (technical “snapshot” untouched):** `CONCEPT.md:41,70,101-110,121,155,163,176`,
  ADR 0002 `internal/snapshot` tarballs, restic's own vocabulary, and
  OpenAPI internal summaries keep the technical word — rule v2 governs
  user copy (+ backend details shown to users). Export filename measured
  already-backup (`handler.go:1161`) — closed, no OPEN.
- **OPEN-7 (managed extract-after-stop):** absent-part aborts in the
  managed arm land post-stop (§A.2 timing honesty). Reordering extract
  before stop is a separate behaviour change with its own test churn.

## Evidence index

`/tmp/wp7-evidence/stackbackup-oneword-planner/`: `measured.txt`
(plumbing + per-arm part-step refs + counts), `snapshot-grep.txt`
(244 raw lines, per-surface).
