---
date: 2026-12-28
session: 535
slug: backup-lingo
topics: [backup, snapshot, restore, copy, lingo]
status: PLANNER — for operator packet via PM; designer slice = session 536
SUPERSEDED by WP-7-backup-one-word-spec.md (537) — rule v2 in AGENTS.md §2 (applied scribe 554); §1 v1 superseded in full, inventory/copy-discipline otherwise carry
---

# WP-7 — Backup lingo rule + copy clarity overhaul (session 535 planner)

> Operator feedback (verbatim): *"i dont like the way we use lingo here,
> we have snapshots we have backups and user has no clue what is what its
> not clear what happens on push of restore change that make it clearer
> and set a general lingo rule which term to use for what"*
>
> READ-ONLY planner session. No code edits, no fleet mutation, no commits.
> Evidence: `/tmp/wp7-evidence/stackbackup-lingo-planner/`
> (`measured.txt` = classified inventory + clean recount, `raw-grep.txt`,
> `focused.txt`, `worst.txt`, `worst-clean.txt`).
> Scope fence: internal identifiers (`BackupSnapshot`, `data_added_bytes`,
> restic tags incl. `pre-restore`/`files-only`, testids, API fields, on-disk
> filenames/sidecars) are **not** user copy and are untouched (§5).

## 0. Audit method + measured state

Surfaces grepped (file:line for every string in evidence):
`web/src/components/{BackupDialog,StackBackups,BackupStatus,ComposeEditor,MigrateDialog}.tsx`,
`web/src/nav/{Backups.tsx,DefaultsPage.tsx,model.ts}`, incl. JSX text,
quoted/template strings, `aria-label`/`title`/`placeholder`, badges,
empty/error states, confirm headlines/consequences, aria summaries.

Extractor classes: `ACTION` (back up/backing up/backed up/restore verb) ·
`ROW-ENTITY` (a single saved copy / a row) · `FEATURE` (Backups
page/tab/settings area) · `SAFETY` (pre-restore copy wording) ·
`COUNT` (N snapshots …) · `JARGON-UNEXPLAINED`.

**Clean recount (CSS-class strings misread by the naive extractor removed;
see `measured.txt` tail): 261 user-copy occurrences —**

| class | count |
|---|---|
| FEATURE | 133 |
| ROW-ENTITY | 48 |
| ACTION | 31 |
| JARGON-UNEXPLAINED | 23 |
| COUNT | 13 |
| SAFETY | 12 |
| (COUNTS header artefact) | 1 |

Naive total was 274. The FEATURE bucket is inflated by correct uses
(`Backups` tab titles, “backups on/off”, settings labels) — the problem is
not volume, it is the ~72 worst-offender lines (`worst.txt`) where a
**row is called a “backup”**, a **safety copy is never defined**, or
**jargon stands unexplained**. Worst offenders, quoted:

- `Backups.tsx:1575-76,1592,1791,1794,1801,1804-05` + `:1548` —
  “Prune backups on …”, “Delete every backup (stored) on …”,
  “Pruned snapshots …”, “Deleted every backup on …” (`:815`):
  the same row-set is called both *backups* and *snapshots* on one surface.
- `StackBackups.tsx:736` + `Backups.tsx:1503,1524` — badge/header
  “pre-restore” (bare restic tag shown to users, never defined);
  `:588,589,597,1254-55,1306` — “safety copy” / “Skip safety backup”
  mixed for the same thing, never introduced as a *snapshot*.
- `BackupDialog.tsx:75,89` — “Last whole-stack size …” + “(X scanned)”;
  `Backups.tsx:272-74,317,352-53,510-16,666,1138,1219,1281,1294` —
  “recorded sizes”, “keep-last (saturation)”, “levels off”,
  “avg/day over N day(s)”, “upper bound … never pruned”, all unexplained
  on first use. `model.ts:47` — “incl. foreign-origin snapshots”.
- Restore buttons: `StackBackups.tsx:1268` row button is bare “Restore”
  while the row leads with a mono short-id (`:730`), not a date+stack
  label — a first-timer cannot tell *what* will be restored until the
  confirm (whose headline `Restore ${stackName}?` at `:1246` /
  `Backups.tsx:1771` likewise omits the snapshot date; the date is only
  in consequence line 1). Cross-host/files-only/adopted consequence
  lines (`StackBackups.tsx:597-616`, `Backups.tsx:863-867`) are good
  copy but bury the safety line after the fetch line.

Verdict on the PM-leaning rule: **validated, with two improvements** —
(1) “safety snapshot” must replace the bare “safety copy” as the noun
(the copy *is* a snapshot row, deletable/restorable like any other;
calling it a “copy” hides that it appears in the list with a
`pre-restore` badge), and (2) the row button rule needs the
adjacent-label test made mechanical (§1, R4) because StackBackups rows
lead with the short id, not the date.

## 1. THE RULE (canonical text — scribe applies in close slice)

Destined for **AGENTS.md §2 (visual-first contract)**, as a new
subsection `### Backup / snapshot / restore wording` immediately after
§2's bullet list (AGENTS.md:44–70 today: §2 is where every
user-visible/pixel rule lives; §5 host contract and §3 mesh contract
are the wrong homes). **PRODUCT.md** gets only a one-line pointer under
`## Tradeoff defaults` (PRODUCT.md:51): “Backup/snapshot wording
follows AGENTS.md §2 — Backups page | snapshot = one saved copy |
safety snapshot defined on first use.” Designer (536) must **not** edit
AGENTS.md/PRODUCT.md; scribe applies both in the close slice.

```md
### Backup / snapshot / restore wording (user copy only)

- **Backup** = the action/process and the feature area. Verbs:
  "Back up", "Backing up…", "Backed up: …". Feature names: Backups
  page/tab, Backup dialog, "Automatic backups" settings.
- **Snapshot** = ONE saved point-in-time copy = exactly one list row.
  Rows are always called snapshots: "Restore this snapshot",
  "Delete this snapshot", "3 snapshots stored on this host",
  "Snapshot from Dec 26, 11:25 AM". A row is never called a "backup"
  in user copy (no "Delete backup" / "Prune backups" buttons).
- **Safety snapshot** = the automatic snapshot taken before a restore.
  Always introduce it once per surface ("Safety snapshot: a copy of
  the current state, saved automatically before restoring — you can
  restore that instead"); never bare "safety copy"/"pre-restore".
- **Restore** buttons say "Restore" only when the adjacent row label
  already shows snapshot + date + stack; otherwise "Restore snapshot".
  Every restore confirm headline names what + when:
  "Restore snapshot from <date>?". Consequences say, in order:
  what is replaced, the safety snapshot, where it is fetched from.
- **Slogan test:** a first-time user who has never heard "snapshot"
  must still parse every string from adjacent context (date, size,
  stack/host name). Jargon (scanned, recorded sizes, whole-stack,
  keep-last, levels off) is glossed in plain words on first use per
  surface or dropped. Internal names/API fields/restic tags/testids
  are not user copy and never renamed for this rule.
```

## 2. Copy table (current → new, exact)

Conventions: `${…}` = existing interpolation, unchanged. “Keep” rows are
audited-and-correct under the rule (designer must not churn them).
Length discipline: replacements must fit existing containers at
412/1280/1920 (verify in gates, §4); where a replacement is longer, the
first-use gloss (§3) is the place to spend characters, not the button.

### 2.1 Stacks → Back up dialog (`BackupDialog.tsx`)

| # | file:line | current | new |
|---|---|---|---|
| BD-1 | :390 title, :581 button | `Back up stack(s)` / `Back up` | **Keep** (ACTION ✓) |
| BD-2 | :393 subtitle | `One backup job per stack, stored on {host} — incremental snapshots, deduplicated. Closing this dialog does not stop a running job.` (and owner variant) | `One backup per stack, stored on {host}. Each backup saves a snapshot — a point-in-time copy; later backups only store what changed, so they are usually much smaller. Closing this dialog does not stop a running backup.` / owner: `One backup per stack, run by the host that owns it. Each backup saves a snapshot — a point-in-time copy; later backups only store what changed, so they are usually much smaller. Closing this dialog does not stop a running backup.` |
| BD-3 | :72 estimate | `First backup copies everything — about {total} ({bracket}).` | **Keep** (plain; “size unknown” bracket arm at :459 also keep) |
| BD-4 | :75 estimate | `Last whole-stack size {last}; a new backup only stores what changed since (usually far smaller).` | `The last backup of this whole stack was {last}. This backup only stores what's new or changed since then — usually far smaller.` |
| BD-5 | :89 result | `Backed up: {added} new data stored ({scanned} scanned) · snapshot {id}… on {host}` (`~0 new data` arm likewise) | `Backed up: {added} of new data stored · snapshot {id}… on {host}` — **drop “(X scanned)”** (processed bytes are already shown per-snapshot in lists; unexplained here). `~0 new data` arm → `Backed up: almost no new data stored · snapshot …`. Fallback :86 `Backed up · snapshot …` **keep**. |
| BD-6 | :329-330 status | `Ready — one backup job per stack, stored on {host}.` / `…run by its owning peer.` | `Ready — one backup per stack, stored on {host}.` / `Ready — one backup per stack, run by the host that owns the stack.` (“peer” → “host” matches StackBackups/Backups vocabulary; “owning-peer jobs” chip :396 → `runs on each stack's own host`) |
| BD-7 | :321,:323 | `Backing up…` / `Starting backup…` / `All fired stacks backed up.` | **Keep** |
| BD-8 | :447,452,457-462 | `External stack — this peer can't back it up from here.` / `Measuring…` / row labels `Files`,`Volume {name}`,`none`,`excluded` | **Keep** |
| BD-9 | :506 | `Cancel this backup` | **Keep** (ACTION ✓) |
| BD-10 | :521-522,:552,:559-560 | `Back up to:` / `Back up the stack's Docker volumes along with its files. Volume sizes can't be measured without copying, so they show as unknown above.` / `Pause stack while backing up` + `Recommended for databases — it stops, backs up, then starts again.` | **Keep** all (first-use volume gloss already present) |
| BD-11 | :570 hint | `Backups are incremental — later runs only store what changed.` | `Later backups only store what changed — that's why they're usually much smaller than the first.` (drops “incremental” jargon; BD-2 already defines snapshots on this surface, so no second gloss needed) |
| BD-12 | :57,:104-105,:448,:485-487,:501,:364 | no-password copy (`(FERRIAGE_RESTIC_PASSWORD) — backups are off…`), `Store backups on {label}`, `no backup password on {label}`, `backup failed` | **Keep** (FEATURE/ACTION ✓; env var name is operator-meaningful, not jargon to hide) |

### 2.2 Stacks → stack Backups tab (`StackBackups.tsx`)

| # | file:line | current | new |
|---|---|---|---|
| SB-1 | :794-795 heading+sub | `Backups` / `Snapshots stored for this stack — back up now, or restore one below.` | Heading **keep**. Sub → `Each snapshot is one saved copy of this stack. Back up now to save a new one, or restore an earlier snapshot below.` (first-use definition on this surface, §3) |
| SB-2 | :430-448 section heads | `Stored on this host` / `Stored on {host}` | **Keep** (COUNT-adjacent, clear) |
| SB-3 | :730-749 row | `{shortId}` ` {when}` badges `pre-restore`(:736), scope chip, `files only`(:746), size, origin; buttons `Export`/`Delete` (sr-only text, title/aria `Export/Delete snapshot {id}` :755-56,768-69), `Restore` (:787 visible) | Row lead → `Snapshot from {when}` (keep mono short-id as `title`, visible text becomes the date phrase — designer may keep short-id span but the *first* visible token must be `Snapshot from …`). Badges: `pre-restore` → **`Safety snapshot`**; `files only` → `Files only — no data volumes` (badge text; confirm already explains, badge must not). Buttons: visible `Restore` → **`Restore snapshot`** here (adjacent-label test fails today: row leads with short-id); `Export`/`Delete` visible text **keep** (title/aria already say “snapshot {id}” ✓). |
| SB-4 | :800-801,:829,:842 | `Back up to:` / `Back up the stack's Docker volumes…` / `Backing up…` / `Back up now` | **Keep** |
| SB-5 | :888,:902,:917,:927,:950,:967,:1015-16,:1091,:1125-32 | `Backup settings (on this host)` / `Keep last` + `backups (empty = host default)` / `Automatic backups` / `(FERRIAGE_BACKUP_SCHEDULE_DISABLE=1)…` / `Daily backup time` / `What to back up` / `Whole stack` / `Scheduled backups use this destination.` / `Stop the stack during backup…` | Keep all **except**: :917 → `snapshots (empty = this host's default)` (the number counts rows=snapshots, rule R2) and add first-use gloss next to :902 (see §3): `Keep last` label appends nothing visible; add helper text under the field: `Keep the newest N snapshots; older ones are deleted automatically.` (only if §4 gates show the existing note row doesn't wrap badly at 412 — otherwise put gloss in the settings intro line, designer choice recorded in PR). |
| SB-6 | :1174-1188,:1203-1210 | `Loading backups…` / `No backups yet — use “Back up now” above to take the first one.` | `Loading snapshots…` / `No snapshots yet — use “Back up now” above to save the first snapshot.` |
| SB-7 | :588-589 safety lines | `A safety copy of the current state is saved first — you can restore that instead.` / `No safety copy will be taken — the current state is overwritten without recovery.` | `Safety snapshot: a copy of the current state is saved automatically before restoring — you can restore that instead if anything goes wrong.` / `No safety snapshot will be taken — the current state is overwritten and cannot be brought back.` (both constants, StackBackups + identical copy in `Backups.tsx:40` — change together) |
| SB-8 | :592 consequence-1 | `Restore {stack} from snapshot {id} ({when}).` | **Keep** (what+when ✓ — becomes the confirm headline source, SB-11) |
| SB-9 | :597 cross-host | `This snapshot is stored on {host}; it is fetched to this host. No safety copy is taken.` / `…and the safety copy is saved here first.` | `This snapshot is stored on {host}; it will be fetched to this host first.` + (non-skip arm appends ` The safety snapshot is saved on this host.`) — keep fetch-then-safety order explicit; drop duplicated skip sentence (SKIP_WARNING already follows/precedes). |
| SB-10 | :601 files-only; :611-616 adopted/managed; :604,:614 Portainer line | files-only line; checkout-path overwrite lines; `if another tool manages this stack (e.g. Portainer), it may overwrite this restore` | files-only: `This snapshot contains this stack's files only — your data volumes are not in it. Restoring replaces the files and leaves today's volumes exactly as they are; volume data changed since this snapshot stays changed.` Adopted: keep substance, `The compose file at its checkout path ({path}) is overwritten with this snapshot's copy…` (lowercase mid-sentence “snapshot's” is fine). Portainer line → `If another tool (e.g. Portainer) manages this stack, it may overwrite this restore later.` (capitalise sentence start; it is its own consequence bullet). Managed/adopted/files-only/cross-host/services-scoped arms otherwise **keep** — audited, consequences are complete; only SB-7/9/11 change their framing. |
| SB-11 | :1246 restore confirm | title `Restore {stack}?`; checkbox `Skip safety backup` (:1254) + desc `Restore without first saving a safety copy…` (:1255); skip warning :1261; ack :1266 `I understand — restore {stack} from {id}.`; confirm `Restore` :1268 | Title → **`Restore snapshot from {when}?`** (date via `snapshotWhen(t.snap)`; stack name is the panel context + consequence-1 repeats it). Checkbox label → `Skip the safety snapshot`; desc → `Restore without first saving a safety snapshot of the current state. Faster, but there will be no snapshot to roll back to.` Skip warning → `No safety snapshot will be taken — the current state is overwritten and cannot be brought back.` (same as SB-7 skip arm). Ack → `I understand — restore the snapshot from {when} ({id}).` Confirm button `Restore` **keep** (headline now carries what+when ✓). |
| SB-12 | :1280-1283 delete confirm | title `Delete snapshot {id} of {stack}?`; irreversible `This snapshot is permanently deleted from {host}'s backup history. It cannot be restored afterwards.`; ack `…delete snapshot {id}.` | Title → **`Delete the snapshot from {when}?`**; irreversible → `This snapshot is permanently deleted from {host}. It cannot be restored afterwards.` (drop “backup history” — rows are snapshots, host is the place); ack → `I understand — delete the snapshot from {when}.` |
| SB-13 | :131-138 delete consequences | `Snapshot {id} ({when}) of {stack} — stored on {host}.` / safety: `This is a safety copy taken before a restore — deleting it removes that recovery point.` | Line 1 **keep**. Safety → `This is a safety snapshot — a copy saved automatically before a restore. Deleting it removes that way back.` |
| SB-14 | :247-255 last-run | `Last automatic backup attempted {when} — {error}` / `Last automatic backup {when} — snapshot {id}…` | **Keep** (“automatic backup” = FEATURE/action ✓; the snapshot id is named as snapshot ✓) |
| SB-15 | :1299-1306 restore done | `Snapshot {id}… restored — healthy/not healthy.` / `Safety copy {id}… saved first.` / backend-verbatim `safety backup skipped by operator choice.` | Done line **keep** first clause. Safety → `Safety snapshot {id}… saved first.` Skipped note: backend `detail` string is **not** client copy (501 fencing — surface verbatim, SB comment :1302-04); designer must not rewrite the matched substring, but the *displayed* note may be normalised: display `Safety snapshot skipped (you chose to skip it).` — **only if** the detail-match guard stays; otherwise keep verbatim arm. Flagged OPEN-2. |
| SB-16 | :559,:647,:880 errors | `backup failed` / `restore failed` | **Keep** (lowercase error fallbacks; capitalising is churn) |

### 2.3 Global Backups page (`nav/Backups.tsx`) — Stats / Backups / Pruning / Defaults

| # | file:line | current | new |
|---|---|---|---|
| GB-1 | :1365 storage head; :1367 `storageCopy` :128-132; :1371 count line | `Backup storage` / `stored bytes unknown…` etc. / `{N} snapshots listed across {M} peers · totals can lag a just-finished backup by up to 30s` | **Keep** all (COUNT ✓; “snapshots listed” is exactly rule R2) |
| GB-2 | :1389 retention pointer | `Pruning lives in the Pruning tab — keep-last per peer, or delete every backup on a host.` | `Pruning lives in the Pruning tab — keep the newest snapshots per host, or delete every snapshot on a host.` (first gloss of keep-last on this surface, §3) |
| GB-3 | :1397-1402 per-day | `Snapshots per day` / `Bucketed by calendar day in your locale.` / empty `No backups yet — snapshots per day will appear here.` | Headings **keep**; empty → `No snapshots yet — snapshots per day will appear here.` |
| GB-4 | :1418-1423 by-stack card | `Backups by stack` / `Snapshot counts per stack, all peers.` / empty `No backups yet — counts per stack will appear here.` | Title **keep** (FEATURE ✓); sub **keep**; empty → `No snapshots yet — counts per stack will appear here.` |
| GB-5 | :1365-… coverage notes | `{host} offline — its backups cannot be listed` / `Backups off (no backup password) on {hosts} — stored bytes unknown there.` | `…its snapshots cannot be listed` / `Backups are off (no backup password) on {hosts} — stored size unknown there.` |
| GB-6 | :1485,:1488,:1496 list head | search `Search backups` (aria) / placeholder `Search stack, host, origin, id, date…` / sub `Every snapshot stored on any peer, grouped by stack. Restore, export or delete right from here — restore always saves a safety copy first.` / count `{a} of {b} backups` / empty `No backups match “{q}”.` · `No backups yet — snapshots will appear here.` | aria → `Search snapshots`; sub → `Every snapshot stored on any host, grouped by stack. Restore, export or delete a snapshot right from here. **Snapshot = one saved copy of a stack.** Restoring always saves a safety snapshot first — a copy of the current state, kept so you can go back.` (first-use definitions on this surface, §3 — bold only if house style allows; plain otherwise). Count → `{a} of {b} snapshots`. Empty match → `No snapshots match “{q}”.`; empty all → `No snapshots yet — snapshots will appear here.` Placeholder **keep**. |
| GB-7 | :1501-1504 columns | `Added` / `Processed` / `Safety`→`pre-restore` | `Added` → **`New data`**, `Processed` → **`Looked at`** with `title` glosses: `New data` title `Data this snapshot added (shared data counts once)`, `Looked at` title `Total data examined to make this snapshot`. Header `Safety` → **`Safety snapshot`**; cell badge `pre-restore` → **`Safety snapshot`**. (If header width fights at 1280, `Safety` header may stay with badge doing the naming — designer records choice; badge change is mandatory.) |
| GB-8 | :945-960 row actions | title/aria `Restore/Export/Delete snapshot {id}`, visible `Restore`/`Export`/`Delete` | **Keep** (visible “Restore” passes R4 here: row shows stack + short-id + when in adjacent cells ✓ — the one surface where bare Restore is licensed. Designer: verify at 412 the When cell is visible beside the action; if actions wrap below, switch visible label to `Restore snapshot`.) |
| GB-9 | :38 node badge title | `whole-node backup — manage from a stack` | `Whole-node snapshot — managed from a stack` (**snapshot** = row noun; “manage” verb form) |
| GB-10 | :269-274 no-line reasons | `backups off (no password) — no stored size` / `no snapshots yet` / `0 of {N} snapshots have recorded sizes yet` / `only {k} snapshot(s) with recorded sizes ({k} of {N}) — needs 5+` / `recorded sizes add up to 0 — nothing to project` | `backups off (no backup password) — stored size unknown` / keep / `0 of {N} snapshots say how much new data they added yet` / `only {k} of {N} snapshots say how much new data they added — at least 5 needed` / `the snapshots' added sizes add up to 0 — nothing to project from` |
| GB-11 | :317 basis; :352-353 lane reasons | `avg/day over {d} day(s) {a}..{b} · {k} of {N} snapshots have recorded sizes · thin history` / `no recorded sizes yet` / `only {k} of {N} with recorded sizes — needs 5+` | `average new data per day over {d} days ({a} to {b}) · {k} of {N} snapshots record their added size` + thin arm → `· short history — treat with care`; lane: `no added sizes recorded yet` / `only {k} of {N} snapshots record their added size — at least 5 needed` |
| GB-12 | :510-516 sim basis | `keep-last unknown — expected size not estimated` / `assumes keep-last {K} on every stack` / `{n} stack(s) over keep-last` / `keep-last per stack` | `how many snapshots are kept is unknown — expected size not estimated` / `assumes the newest {K} snapshots are kept on every stack` / `{n} stack(s) keeping more than the newest-N limit` / `newest-N limit applies per stack` (keep-last glossed once at GB-2/GB-13; these basis strings are `title`-tooltips in the table — full sentences are affordable) |
| GB-13 | :666 trend basis; :1099,:1106 aria | `levels off at {cap} (keep-last saturation)` / aria `…in 365 days with keep-last pruning, upper bound … never pruned` / `capped at {x} by keep-last` | `stops growing at {cap} (the newest-N limit starts deleting old snapshots)` / aria `…in 365 days if the newest snapshots are kept and older ones deleted, upper bound {x} if nothing is ever deleted` / `limited to {x} by the newest-N limit` |
| GB-14 | :1138 forecast caveat | `Expected size if backups keep arriving at the current rate and keep-last pruning keeps deleting the oldest snapshots. Dotted lines are an upper bound (never pruned). Dashed trend lines use measured daily repository sizes and level off where keep-last pruning saturates. Pruning frees about as much as a new snapshot adds, so repositories with heavily shared data can creep above the solid line.` | `Expected size if snapshots keep being saved at the current rate, with older snapshots deleted to keep only the newest ones. Dotted lines show the size if nothing were ever deleted. Dashed lines follow the measured size each day and stop growing once the keep-newest limit kicks in. Deleting old snapshots frees about as much as a new snapshot adds, so hosts whose stacks share a lot of data can grow past the solid line.` (first-use keep-last gloss on forecast surface, §3) |
| GB-15 | :1219,:1232-1234 table | `…once 5+ snapshots have recorded sizes. Newer backups carry recorded sizes; older snapshots don't.` / th `Levels off at` / `Backups alone fill free space in (never pruned)` | `…once at least 5 snapshots record how much new data they added. Newer snapshots record this; older ones don't.` / th → **`Stops growing at`** / `Snapshots alone would fill the free space in (if nothing is deleted)` |
| GB-16 | :1281,:1294,:1338 by-stack forecast | `Recorded sizes are what each stack's backups added when they ran — shared (deduplicated) data isn't split between stacks.` / `{n} more stacks, {k} with recorded sizes total — each under 5, no per-stack rate` | `Added size = how much new data each stack's snapshot stored when it ran. Data shared between stacks is counted once, not split.` / `{n} more stacks ({k} snapshots with a recorded added size in total) — each has fewer than 5, so no per-stack average yet` |
| GB-17 | :1547-1548 pruning explainer | `Prune now applies this host's keep-last setting per stack — the newest snapshots stay, older ones in that lane are deleted. Safety copies made before a restore count toward keep-last like any snapshot. … Copies stored elsewhere keep their own host's setting.` / `Delete every backup on this host is the real wipe: every snapshot stored on that host is deleted, then the repository is pruned. There is no undo.` | `**Prune now** applies this host's keep-the-newest setting separately for each stack: the newest snapshots stay, older ones are deleted. Safety snapshots (saved automatically before a restore) count toward the limit like any other snapshot. Snapshots stored on a host are pruned by that host's setting — including snapshots that arrived from other hosts. Snapshots stored elsewhere keep their own host's setting.` / `**Delete every snapshot on this host** is the real wipe: every snapshot stored on that host is deleted, then the empty space is reclaimed. There is no undo.` (drop “repository is pruned” jargon-double) |
| GB-18 | :1575-76,:1581,:1586-87,:1592 prune/forget buttons | title/aria `Prune backups on {host}` / visible `Prune now`·`Prune` / title/aria `Delete every backup stored on {host}` / visible `Delete every backup`·`Delete all` | Titles → `Prune snapshots on {host} (keep the newest only)` / `Delete every snapshot stored on {host}`. Visible **keep** `Prune now`/`Prune` (partnered with GB-17 explainer above the table ✓ slogan test passes in context). Visible forget → **`Delete all snapshots`** / mobile `Delete all` **keep** (title carries noun). |
| GB-19 | :176,:1791-1805 prune confirm | title `Prune backups on {host}?` / consequences :76-77 (`Retention applies {host}'s keep-last setting…` / `{N} snapshots are stored… beyond the keep-last limit are permanently deleted.`) / irreversible `Pruned snapshots on {host} cannot be restored afterwards.` / ack `…prune backups on {host}.` / confirm `Prune` | Title → **`Prune snapshots on {host}?`**; cons-1 → `This host keeps only the newest snapshots (its keep-last setting) — applied to every snapshot stored here, including snapshots that arrived from other hosts.`; cons-2 **keep** with `keep-last limit`→`newest-N limit`; irreversible → `Deleted snapshots on {host} cannot be restored afterwards.`; ack → `I understand — prune snapshots on {host}.`; confirm `Prune now` (was `Prune` — headline now carries the noun, button verb is fine either way; `Prune now` matches GB-18). |
| GB-20 | :1801-1805 forget-all confirm | title `Delete every backup on {host}?` / cons :88-90 (`Deletes all {N} stored snapshots…` / `Stored size on {host}: …` / `Backups stored on other hosts are not affected.`) / irreversible `Every snapshot stored here is permanently deleted…` / ack+confirm `Delete every backup` | Title → **`Delete every snapshot on {host}?`**; cons-1 → `Deletes all {N} snapshots stored on {host} — every stack, including snapshots that arrived from other hosts.`; cons-3 → `Snapshots stored on other hosts are not affected.`; ack → `I understand — delete every snapshot stored on {host}.`; confirm → **`Delete every snapshot`**. Irreversible **keep**. |
| GB-21 | :815,:798 done lines | `Deleted every backup on {host}` / `Deleted all snapshots ({n} before) — {host}` / `Pruned {n} from {host}` / `Pruned on {host}` | `Deleted every snapshot on {host}` / **keep** arm-2 / `Pruned {n} snapshots from {host}` / `Pruned snapshots on {host}` |
| GB-22 | :863-867 dash restore cons; :1771-75 confirm | `Restore {stack} from snapshot {id} ({when}).` + SAFETY_LINE + fetch line; title `Restore {stack}?`; ack `…restore {stack} from {id}.`; confirm `Restore` | Cons-1 **keep**. Fetch+safety line → `This snapshot is stored on {host}; it will be fetched to this host, and a safety snapshot is saved here first.` Title → **`Restore snapshot from {when}?`**; ack → `I understand — restore the snapshot from {when} ({id}).`; confirm `Restore` **keep**. SAFETY_LINE becomes SB-7 new text. |
| GB-23 | :888-890 done line | `Snapshot {id} restored ({stack}) — healthy/not healthy. Safety copy {id} saved first.` | `Snapshot from {when} restored ({stack}) — healthy/not healthy. Safety snapshot {id} saved first.` (designer: `when` from target snap; if unavailable keep current id-first form but still rename safety copy) |
| GB-24 | :1781-1786 dash delete confirm | title `Delete snapshot {id} of {stack}?`; irreversible `…deleted from {host}'s backup history…`; ack `…delete snapshot {id}.` | Same pattern as SB-12: title **`Delete the snapshot from {when}?`**, irreversible `This snapshot is permanently deleted from {host}. It cannot be restored afterwards.`, ack `I understand — delete the snapshot from {when}.` |
| GB-25 | :1626-27 defaults intro; :1642,:1646 badges/notes; :1664-72 keep field; :1678,:1692 dest; :1620-21 inc titles; :851-852,1723,1725 done/reset | intro `Per-host defaults for new backups… Defaults never move a backup stored on another host…` / `backups on/off` / `Backups are off on this host until a password is set…` / `Keep last` + `unset — keeping {K} (host env {env})` / `Where new backups from this host are stored.` / `Backups include data volumes…`·`Backups are files-only…` / `Saved on {host} — effective keep {K}.` | Intro → `Defaults for new snapshots saved on this host: how many snapshots to keep, where they are stored, and whether data volumes are included. A stack's own settings override these. Defaults never move snapshots already stored on another host.` Badge `backups on/off` **keep** (FEATURE state ✓). Pw-off note **keep**. Keep field: label → `Keep the newest` + note arm → `unset — keeping the newest {K} (host setting {env})` / `keeping the newest {n} when saved` (aria `Keep last on {host}` → `Number of newest snapshots to keep on {host}`). Dest note → `Where new snapshots from this host are stored.` Inc titles → `New snapshots include data volumes…` / `New snapshots are files-only (no data volumes)…`. Done → `Saved on {host} — keeping the newest {K} snapshots.` Reset note :1723 `the host env keep applies again` → `the host's own setting applies again.` |

### 2.4 BackupStatus card (`BackupStatus.tsx`, Settings → Defaults)

| # | file:line | current | new |
|---|---|---|---|
| BS-1 | :59,:62 title+desc | `Backups (restic)` / `Incremental, deduplicated snapshots of stacks + volumes (ADR 0011). The repo password lives in the peer's env/file only — never here.` | Title **keep**. Desc → `Saved copies (snapshots) of stacks and their data volumes. Later snapshots only store what's new or changed, so they are usually much smaller. The password for this store lives in the host's environment/file only — never here.` (drops restic/ADR/dedup jargon; “repo”→“store” first-use plain word) |
| BS-2 | :63-64,:70 | `(FERRIAGE_RESTIC_PASSWORD) — backups are disabled…` / `Repo not initialized yet — run a backup to create it.` / `Could not load backup status.` | :63 **keep**; :64 → `No snapshots stored yet — back up the node to create the first snapshot.`; :70 → `Could not load backup status.` **keep** |
| BS-3 | :77,:79,:86-89 rows | `{N} snapshot(s)` / `last: {ts} ok={true}` / `{id12}` `{time}` `{tags}` `{size} bytes` | Count **keep**. `last: … ok=true` → `last backup: {ts} — OK` / `— failed` (designer: map `last_backup_ok` bool; no new data). Tag row: hide nothing (tags are row metadata — but a raw `pre-restore` tag here must display as `safety snapshot`; designer maps that one tag string in this render only). `{size} bytes` → formatted size via existing `fmtBytes` if already imported in this file's deps — **only if zero-risk**; else keep raw bytes (OPEN-3). |
| BS-4 | :102-106 buttons | `Back up node` (ok msg `Node backup complete`) / `Prune (keep last)` (msg `Retention pruning done`) | `Back up node` **keep** (ACTION ✓); ok → `Node backed up`. Second button → **`prune` label → `Delete old snapshots`** with `title="Keep only the newest snapshots on this node"`; ok msg → `Old snapshots deleted (newest kept)`. (Visible noun needed: this card has no explainer above the button, slogan test fails today.) |

### 2.5 ComposeEditor before-deploy (BBD) dialog + result strip

| # | file:line | current | new |
|---|---|---|---|
| CE-1 | :530-533 dialog head | title `Back up before deploying?`; desc `Save & Deploy first backs up {stack} as it is now on {host}, then saves your edit and deploys it.` | Title **keep**. Desc → `Save & Deploy will first save a snapshot of {stack} exactly as it is now on {host} — so you can restore it later — then save your edit and deploy it.` (defines snapshot on this surface, §3) |
| CE-2 | :560-563 options | `Full backup` / `Compose only` / `No backup`; descs: full `…you'll get a snapshot id when it finishes.`; compose `Stack files only — data volumes are NOT in this snapshot. Restoring it later replaces the files and leaves today's volumes as they are; volume data changed after this backup stays changed.`; none `Save and deploy without a safety copy. The edit replaces the current compose file with no way back through Backups.` | Labels → `Full snapshot (files + data volumes)` / `Files-only snapshot` / `No snapshot`. Full desc → `Everything: compose files and data volumes. It takes as long as it takes — you'll be shown the snapshot id when it finishes.` Compose desc **keep** except `after this backup`→`after this snapshot`. None desc → `Save and deploy without saving a safety snapshot first. Your edit replaces the current compose file, with no way back through Backups.` Estimate line under full option reuses BD-4 ✓ (no separate change). |
| CE-3 | :540-548 running | `Backing up {stack}…` / `Capturing on {host} — the stack keeps running. files only/files and volumes` / `Cancel backup` | **Keep** all |
| CE-4 | :550-558 failed | `Backup failed — nothing was saved or deployed. Your edit is still in the editor.` / `Retry backup` / `Continue without backup` | **Keep** all (consequence explicit ✓ — model for restore confirms) |
| CE-5 | :658 primary actions | `Back up & Save & Deploy` / `Back up compose & Save & Deploy` / `Save & Deploy without backup` | `Back up & Save & Deploy` **keep**; middle → **`Save & Deploy with files-only snapshot`**; last → **`Save & Deploy without a snapshot`** (button-length check at 412 in gates; ACTION noun must be visible, not buried) |
| CE-6 | :316-347 result strip | `{backupDoneLine} — saving…` / `…save refused — stack unchanged` / `…compose saved · deploy failed` / `No backup taken — continued without backup after the backup failed. {detail}` | Done-line inherits BD-5 ✓ no direct edit. Last → `No snapshot taken — continued without a snapshot after the backup failed. {detail}`. Middle arms **keep**. |
| CE-7 | :420,:248,:313 bubbles | `Backing up…` (Save & Deploy button) / `backup failed` / `backup cancelled` | **Keep** |

### 2.6 MigrateDialog + nav hints (minimal touch — only rule violations)

| # | file:line | current | new |
|---|---|---|---|
| MD-1 | `MigrateDialog.tsx:537` chip | label `Backup source`; title `Snapshot backup of source before migrating. Kept on this peer under .ferriage/snapshots/ as a rollback net.` | Label **keep** (it names an action-option, FEATURE-ish, and testids/labels churn risk outweighs gain). Title → `Save a snapshot of the source stack before migrating, kept on this host as a way back if the move goes wrong.` (drops “.ferriage/snapshots/” path + “rollback net” jargon; on-disk path untouched, just no longer user copy). Stop-first chip :533 `Stop source before snapshot. Off = live snapshot — databases may be inconsistent.` **keep** (rows-as-snapshots ✓). |
| NH-1 | `model.ts:47` Backups hint | `Snapshots stored on each peer this host talks to (incl. foreign-origin snapshots) — restore lives on each stack's Backups tab.` | `Every snapshot stored on any host this host talks to — find, restore, export or delete a snapshot here, or on each stack's Backups tab.` |
| NH-2 | `model.ts:65` Defaults hint | `Backups (restic, ADR 0011) + Notifications (Shoutrrr, ADR 0007) + Auto-Update (ADR 0009) — stacked cards on one page, not separate menu entries.` | `Automatic backups, notifications and auto-update settings — stacked cards on one page, not separate menu entries.` (drops engine/ADR names from a nav hint; ADRs remain in docs) |
| NH-3 | `DefaultsPage.tsx:17,20,32` | `Global defaults for backup, notifications, and auto-update…` / section aria `Backups` | **Keep** (FEATURE ✓) |

### 2.7 Export filename

Filename is server-provided (`a.download = filename`,
`StackBackups.tsx:680-684`, `Backups.tsx` doExport) and shown verbatim in
the done line (`Exported {id} — {filename} ({size})`). **No designer
change**: the pattern is not constructed in web copy; renaming a
server filename is a wire/format touch outside this copy-only slice
(§5 fence). Done line prefix `Exported {id}` → `Exported snapshot {id}`
in `Backups.tsx` doExport (one-word, in-scope); StackBackups export has
no done line today — do not invent one.

## 3. Definitions on first use (per surface, no glossary page)

Each surface defines *snapshot* and (where it appears) *safety snapshot*
exactly once, in its existing subtitle/intro slot — no new UI element:

| surface | snapshot defined at | safety snapshot defined at |
|---|---|---|
| BackupDialog | BD-2 subtitle | n/a (no safety concept here) |
| StackBackups tab | SB-1 subheading | SB-7 SAFETY_LINE (restore confirm) + SB-13 (delete confirm, for pre-existing safety rows) |
| Global Backups list | GB-6 subheading | GB-6 (same paragraph, second sentence) |
| Global forecast | GB-14 caveat (keep-newest gloss) | GB-17 explainer (pruning tab) |
| Pruning tab | GB-17 explainer | GB-17 explainer |
| Defaults tab | GB-25 intro (“how many snapshots to keep”) | n/a |
| BackupStatus card | BS-1 description | n/a (no restore here) |
| BBD dialog | CE-1 description | CE-2 “No snapshot” option desc |

Rule for designer: if a surface's slot is too short at 412 for the
definition, shorten elsewhere on that surface first; never drop the
definition to fit a button.

## 4. Designer slice (session 536) — exact scope

**Files (only these):**
`web/src/components/BackupDialog.tsx`, `web/src/components/StackBackups.tsx`,
`web/src/components/BackupStatus.tsx`, `web/src/components/ComposeEditor.tsx`,
`web/src/components/MigrateDialog.tsx` (MD-1 title only),
`web/src/nav/Backups.tsx`, `web/src/nav/model.ts`.
Plus their existing test files (below). **Not** `DefaultsPage.tsx`
(audited, no changes), not API/types, not Go.

**Test strategy (copy assertions updated, testids unchanged):**
- Update exact-string assertions in `BackupDialog.test.tsx` (BD-4 :131,
  BD-5 :432), `StackBackups.test.tsx` (SB-7/SB-11/SB-13 strings),
  `Backups.test.tsx` (GB-10/11/12/13 basis+reason strings :589,618,622,
  624,671,881,899; GB-19/20 confirm strings), `ComposeEditor.test.tsx`
  (CE-2/CE-5/CE-6), `BackupStatus.test.tsx` (BS-1/BS-4), `model.test.ts`
  if it pins hint text. Grep-driven: designer runs
  `grep -rn "recorded sizes\|whole-stack\|scanned\|safety copy\|Delete every backup\|Prune backups" web/src --include="*.test.*"`
  and updates every hit; zero hits remain afterwards (except the
  SB-15 backend-detail guard pair, which tests the *match*, not display).
- **No testid changes** (assert by testid still passes; only
  `toHaveTextContent`/exact-string expectations move).
- Tier-0: `go test` untouched (no Go changes); run the five vitest
  files + `scripts/test.sh --fast`. Tier-1: `scripts/dev refresh-ui`,
  `scripts/dev check` hash sanity before screenshots (stale-binary trap).
- **Copy-only proof:** `git diff` review points — every hunk is inside a
  JSX text / string literal / template literal / title / aria-label;
  zero logic, state, handler, payload, or testid hunks. Any hunk the
  reviewer cannot classify as copy-only fails the slice.

**Screenshot gates (1920 / 1280 / 412, real browser, PNG-vs-baseline):**
1. BackupDialog open (BD-2 subtitle + BD-4 estimate + BD-5 wording after a run if harness allows; otherwise estimate arm suffices and done-line is unit-asserted).
2. Stack Backups tab: populated rows (SB-3 badges/buttons) + restore confirm (SB-11, default and skip-checked arms) + delete confirm for a safety row (SB-13).
3. Global Backups: Stats (forecast caveat GB-14 + basis GB-11/12), Backups list (GB-6/7/8), Pruning tab + prune & delete-all confirms (GB-17–20), Defaults tab (GB-25).
4. BBD dialog (CE-1/CE-2 arms) + failed arm (CE-4 keep-proof) — result strip is unit-asserted (CE-6).
Baselines: regenerate only the captures whose pixels changed for copy
reasons; paste before/after pairs in PR per AGENTS §10.2. If a baseline
disagrees with the screenshot, screenshot wins after operator sign-off.

## 5. Rollback / scope fence

- **Untouched:** all internal identifiers (`BackupSnapshot`,
  `backupEstimateLine` function names, `data_added_bytes`,
  `total_bytes_processed`), API fields/endpoints, restic tags
  (`pre-restore`, `files-only`, `stack=`, `scope=`) in storage and
  logic (display mapping only: `pre-restore`→“Safety snapshot” badge),
  testids, on-disk filenames/sidecars/`.ferriage/snapshots/` layout,
  export filename pattern (§2.7), i18n (none exists).
- **Rollback:** copy-only diff per surface ⇒ revert per-file; no data
  migration, no wire change, no fleet state involved. Worst case is a
  text revert + baseline regeneration.
- **Out of scope:** renaming the Backups page/tab itself, a glossary
  page, tooltips beyond the GB-7 header titles, `CONCEPT.md` §
  “Backup / Restore / Export” technical usage (internal spec language —
  Australian spelling note: CONCEPT uses “snapshot” technically and
  correctly; the rule governs *user copy*, not specs).

## 6. OPEN / decisions for PM packet

- **OPEN-1 (operator consequence):** SB-3/GB-8 visible button becomes
  “Restore snapshot” on the stack tab (longer button; at 412 the row
  may wrap differently). Alternative judged worse: keep bare “Restore”
  and rely on the confirm — rejected, that is the exact complaint.
- **OPEN-2 (SB-15):** backend-verbatim skipped-safety detail — display
  normalisation proposed but needs PM/tester concurrence that the
  verbatim-fencing precedent (501) is not violated. Safe fallback: keep
  verbatim arm, change only “Safety copy”→“Safety snapshot” in the
  client-built arm.
- **OPEN-3 (BS-3):** raw `{size} bytes` formatting — included only if
  `fmtBytes` is already available without new imports churn; else defer.
- **OPEN-4:** counts in §0 are grep-measured over the full 524–533
  uncommitted tree as found; if 524–533 lands/changes before 536 starts,
  designer re-runs the §0 greps and re-anchors line numbers (copy text,
  not lines, is the contract).

## 7. Evidence index

`/tmp/wp7-evidence/stackbackup-lingo-planner/`: `measured.txt`
(classified inventory + clean recount), `raw-grep.txt` (978 raw
candidate lines), `focused.txt` (per-surface section dumps),
`worst.txt` (72 worst-offender lines), `worst-clean.txt`.
