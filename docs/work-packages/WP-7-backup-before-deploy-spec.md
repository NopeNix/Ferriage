---
date: 2026-12-27
session: 530
slug: wp7-backup-before-deploy
topics: [backup, compose-editor, ui, restic]
status: spec-by-planner-530 (STATUS rows govern after scribe)
evidence: /tmp/wp7-evidence/stackbackup-backupbeforedeploy-planner/ (measured.txt + summary/list/stacks/est-*.json)
---

# WP-7 backup-before-deploy in the compose editor — spec (session 530 planner)

> Session-proof spec for a fresh coder. Read end-to-end, then the
> "Read first" list (§2). No operator decision is re-litigated:
> operator ask 2026-12-27 (paraphrased in §0 by PM) is APPROVED —
> Save & Deploy becomes the standard button, Save-only/Deploy-only
> move behind a ⋯ menu, and Save & Deploy asks
> **No backup / Full backup / Compose only** before anything is
> written, riding the existing WP-7 backup jobs. Everything else is
> planner-decided under `PRODUCT.md` defaults (quality > speed,
> sustainable, reversible) and was **measured in code + live
> read-only probes on dev `:8435`** this session — evidence in the
> `evidence:` dir above (`measured.txt` carries every file:line).
> Where the PM prompt's assumed ground truth disagreed with
> measurement, measurement wins and the delta is recorded (§2).

---

## 0. Operator packet (plain — the only part the operator must judge)

**Outcome you'll see.** On a stack's Compose tab the button row
shrinks to one obvious action — **Save & Deploy** — plus a ⋯
menu holding Save and Deploy. Clicking Save & Deploy no longer
writes immediately: a dialog asks whether this change should be
protected by a backup first — **Full backup** (files + data
volumes, preselected), **Compose only** (files only, fast), or
**No backup**. Continue runs the backup on the stack's own peer,
then saves and deploys. The result line afterwards names the
snapshot taken.

**Demo proof.** Tester slice (§6) on throwaway dummy stacks only:
full-backup edit+deploy with the new snapshot listed in the
Backups tab; compose-only edit where restoring the snapshot
brings the compose file back but a volume marker changed in the
meantime **stays changed** (proof the snapshot held no volumes);
no-backup path unchanged; a backup that fails (or is already
running) aborts **before** anything is saved, with Retry /
Continue-without-backup / Cancel; ⋯ menu Save and Deploy still
work; a stack on another peer (p1) edited from the dev UI backs
up on p1. Screenshots at 1920 / 1280 / 412 for the row, menu,
dialog and result states.

**If it breaks.** Worst case is a dialog that refuses to proceed:
your unsaved edit stays in the editor untouched, the live stack
keeps running the old compose, and No-backup remains available
whenever backups are unavailable (no password on the owning peer,
unreadable external file, estimate failure). A backup that
succeeds but a save that is then refused (invalid compose) leaves
a harmless extra snapshot and says so. Nothing here can silently
deploy an unbacked change the operator did not choose: the
no-backup choice and the continue-after-failure override are
both explicit clicks, labelled as such.

**Tradeoff.** Saving a change now costs one extra click (Continue
in the dialog) and, for Full, a backup that takes seconds on
measured stacks (dummy full backups on test peers settled in
~2–6s; the dialog's own estimate probe measured 1.4–1.8s). The
gain: every editor change can carry a one-click safety copy —
the recovery point the operator asked for — instead of relying
on remembering to back up first. Reversible: the dialog is the
only new surface; the no-backup path is today's sequence.

---

## 1. Verdicts (measured — do not re-derive)

Full evidence: `measured.txt` in the evidence dir. Headline
verdicts the slices rely on:

1. **Client surface: complete, zero `client.ts` additions.**
   `api.backupEstimate` / `startBackupJob` / `backupJob` /
   `cancelBackupJob` (`web/src/api/client.ts:459-496,561-573`)
   are all peer-aware via `stackPath` (`client.ts:113-122`), and
   `runBackupJobToSettled` (`web/src/components/backupJob.ts:26-43`,
   1s poll) already drives one owner job to settlement — the
   exact sequencing primitive this feature needs.
2. **Today's Save & Deploy has NO confirm modal.** The only
   confirm in `ComposeEditor.tsx` is the inline dirty-Deploy bar
   (`compose-deploy-confirm`, lines 306-320). The backup dialog
   is therefore the first gate on the Save & Deploy path; the
   dirty-Deploy bar is untouched (§3.5).
3. **Compose-only restores already work server-side** on all
   four arms (managed overwrite, adopted D2 write-back,
   fresh-install, cross-host prefetched) — missing `volumes/`
   dir ⇒ "volumes kept as-is (snapshot has no volumes)", volumes
   untouched (managed `backup.go:2183-2192`, adopted
   `backup.go:1950-1960`, `installStack` `backup.go:2484-2523`).
   No restore-engine change. The restore **confirm copy** is
   wrong for files-only snapshots today and must be fixed (§5.3).
4. **Tagging gap: YES.** Whole-stack `include_volumes=false`
   mints no distinguishing tag (local `backup.go:1163-1180`,
   destination `destination.go:921-926`); sizes cannot
   distinguish either. One additive tag + decode field is the
   **only required backend change** (§5.1–5.2).
5. **Durations:** no per-job duration is recorded server-side
   (`BackupJob.started_at/finished_at` only). Live burst gaps on
   dummy peers bound full backups at ~2–6s for the measured
   stacks; `costs` (adopted, `last_total_bytes` 168,767,592)
   duration is **unknown** and must not be measured by running a
   backup on it (planner rule; tester measures on dummy p1).

---

## 2. Ground truth (measured 2026-12-27; deltas vs prompt noted)

### 2.1 Editor today (`web/src/components/ComposeEditor.tsx`)

- Buttons (writable arm, 274-293): `compose-save` (outline,
  disabled `saving||content===null||!dirty`), `compose-save-deploy`
  (primary variant since session 119, same disabled rule,
  title "Save, then deploy (pull + recreate + health gate)"),
  `compose-deploy` (outline, disabled `saving||busy||content===null`),
  `compose-fullscreen-btn` (ghost icon). All `max-md:h-10`.
- `save()` (166-182) → `api.saveCompose(stack, content, peer, true)`
  (`client.ts:724-738`, PUT body `{content, overwrite}`) →
  `setDirty(false)`, `setSavedAt`, `onSaved?.()`. Server
  (`internal/compose/compose.go` servePut 261-383): managed =
  atomic rename of `<state>/<name>/compose.yaml` **only**, after
  a render-validation 400 gate; adopted-writable = checkout file
  in place + `<file>.ferriage-bak` overwritten per save. Sibling
  files (`.env`…) are never written by the editor.
- `saveDeploy()` (184-209): save, then `onDeploy()` if the parent
  owns deploy else sync `api.deploy`. In the real app
  `StackDetail.tsx:203-210` always passes `onDeploy` +
  `deploying` from `useDeployJob(stack.name, peerUrl)`
  (`StackDetail.tsx:73`), so the deploy half is the parent's
  async job + `DeployStatusBar` (289-292); the editor never sees
  its outcome. **Delta vs prompt:** there is no
  ConfirmDestructive/ack pattern on this path to interoperate
  with — do not invent one (§3.5).
- `deployOnly()` (218-234) runs the **last saved** compose; dirty
  ⇒ inline `compose-deploy-confirm` bar (306-320, verbatim copy
  in §3.5) with `compose-deploy-confirm-btn` /
  `compose-deploy-cancel-btn`; clean ⇒ direct.
- Dirty: `dirty` state (43), set on Monaco `onChange` (333-336);
  `unsaved`/`saved` badges (255-261). No beforeunload guard.
- Read-only external arm (246-273): only a **disabled**
  `compose-save` + fullscreen render; Save & Deploy / Deploy
  absent. Adopted-unavailable (301-305, via
  `lib/adoptedCompose.ts` classifier): Monaco absent, row
  renders disabled (`content===null`). Both arms unchanged by
  this spec (§3.1).
- Remote: `peer` prop → every api call via `stackPath`; backup
  estimate/jobs ride the identical proxy (`/peer/mesh/stacks/…?
  peer=`). Paths compose with zero new plumbing.

### 2.2 Backup jobs server-side (`internal/backup/`)

- Routes (`handler.go:67-69`): `POST /stacks/{name}/backup-jobs`
  (202 `{id}`; body `kind?/include_volumes?/stop_during_backup?/
  destination?/snapshot_peer?/services?`, `handler.go:526-586`),
  `GET …/backup-jobs/{id}`, `POST …/backup-jobs/{id}/cancel`.
  One active job per stack ⇒ 409 verbatim
  `backup job <id> already running for stack "<name>"`.
  Worker detached from request ctx (ADR 0044); cancel kills the
  peer ctx incl. the restic child (`jobs.go:226-232`).
- Statuses `running|done|failed|cancelled`; live backup phase
  `capturing`, settled phase `done` (`jobs.go:24-36`).
  `BackupJob` carries `started_at`/`finished_at` — client-side
  elapsed is derivable; no duration field exists.
- `include_volumes=false`: `captureTree` (`backup.go:685-706`)
  stages `stack/` only; `captureAdoptedTree` (`backup.go:715-740`
  region) stages labelled compose bytes as `stack/compose.yaml`
  only. Both return before `captureVolumes`. Services-scoped +
  false is a 400 (`backup.go:1121-1123`) — editor never sends
  `services`.
- Estimate (`backup.go:2810-2946` `estimateScoped`): adopted
  classification notes verbatim (`external stack — …`, 2846-2863),
  `password_set` bool, `files_bytes`, `volumes[]` (bytes always
  0 = unknown), `complete` false when volumes included unknown.
  UI-1 classification (`BackupDialog.tsx:284-319`): readable
  adopted = `files_bytes>0`; unreadable = settled && `==0`;
  pw-off = `password_set===false`.

### 2.3 Live probes (dev `:8435`, this session; JSON in evidence dir)

- `GET /healthz` 200 `auth:off`; public URL 302 to NetBird
  (expected). `GET /api/stacks` 200 in 0.32s.
- `GET /api/peer/mesh/backups/summary` ×3: 1.49s / 1.54s / 1.51s.
  Peers: dev + test-p1..p5 `password_set:true`; **snake-a
  `password_set:false`, reachable, 0 snapshots** (2026-12-27).
- `GET /api/peer/mesh/backups/list` 3.07s. Dummy-peer snapshot
  bursts (p1 `wp7dum1` 5.3MB processed): successive gaps
  4.25/4.23/2.24/2.28/4.13s; p2 (~42MB): ~4.0s ×6; p5 (83–105MB):
  3.8–5.7s. These are end-to-end successive-run gaps from a
  back-to-back harness — quote as "≈2–6s wall for measured dummy
  stacks", never as recorded durations. Long gaps elsewhere =
  idle time, not duration.
- Read-only estimates (POST, ADR 0033 body; **no job started**):
  `donly` true 1.72s / false 1.44s — `{files_bytes:87,
  complete:true, password_set:true, snapshot_count:4}`;
  `costs` true 1.76s — `{files_bytes:1205, complete:false,
  last_total_bytes:168767592, adopted:true, volumes:[costs-db-data]}`,
  false 1.74s — `{complete:true, volumes:[]}`. Estimate latency
  ~1.5–1.8s ⇒ the dialog needs an explicit estimating state (§3.3).

---

## 3. Designer slice (editor UX) — session 531

### 3.1 Button row + ⋯ menu

Writable arm becomes, left→right: **[Save & Deploy]** (primary,
unchanged testid/styling/disabled rule) · **[⋯]** ghost icon ·
fullscreen (unchanged). Save-only and Deploy-only leave the row
and live in the menu. Read-only and unavailable arms render
**exactly as today** (disabled `compose-save` placeholder, no
menu, no primary) — parity, and their existing tests stay green.

- Trigger: `data-testid="compose-more-btn"`, ghost `Button`
  (`MoreHorizontal` lucide), `aria-label="More actions"`,
  `aria-haspopup="menu"`, `size="sm"`, `h-10 min-w-10
  max-md:h-10` (fullscreen-button sizing precedent, line 270).
  Present (disabled) whenever the writable row renders, incl.
  `content===null` loading/unavailable states, so layout never
  jumps.
- Menu: `ui/dropdown-menu` (Radix wrapper,
  `web/src/components/ui/dropdown-menu.tsx`) — first action-menu
  use in the app (precedents are radio menus:
  `ThemeSwitcher.tsx:26-44`, `MeshMap.tsx:969-997`). Use
  `DropdownMenu` + `Trigger asChild` + `Content align="end"
  data-testid="compose-more-menu"` + `DropdownMenuItem`s.
  Radix provides arrow/Home/End/Esc/typeahead + roles; jsdom
  tests open it with Enter/Space keydown (`useTheme.test.tsx:35`
  precedent) or click.
- Items (testids **kept**, moved into the menu — existing greps
  survive; `ComposeEditor.test.tsx` updated to open the menu
  first, §3.7):
  - `compose-save`: `Save` icon + "Save", hint via title attr
    "Save without deploying"; disabled rule identical to today
    (`saving||content===null||!dirty` — note: today `!dirty`
    makes a clean Save pointless; keep).
  - `compose-deploy`: `Rocket` + "Deploy", title unchanged
    ("Deploy the last saved compose (pull + recreate + health
    gate)"); disabled rule identical (`saving||busy||
    content===null`); click behaviour identical incl. the
    dirty inline-confirm (§3.5).
  - No separator/label needed at two items. Menu closes on
    select (Radix default) — including for Deploy-while-dirty,
    where the inline bar then appears in the editor body.
- While `saving`/backup/dialog running (§3.4), trigger + items
  disabled; primary shows the running label (§3.4).

### 3.2 Choice dialog — structure

Plain `ui/dialog` (`Dialog/DialogContent/DialogTitle/
DialogDescription`, BackupDialog language `BackupDialog.tsx:
380-395`), **not** `ConfirmDestructive` (no ack checkbox;
choice + Continue semantics differ — §2 delta). `DialogContent
data-testid="compose-backup-dialog"`, `max-w-[560px]`,
`w-[96vw]`, `max-md:w-[96vw]` (editor-anchored, not BackupDialog
full-bleed). Open-on-primary-click only when dirty (button is
disabled when clean — unchanged semantics: a clean Save & Deploy
does nothing today and still does).

- Title: `Back up before deploying?`
- Description: `Save & Deploy first backs up <stack> as it is now
  on <hostLabel>, then saves your edit and deploys it.` —
  hostLabel derivation mirrors `BackupDialog.tsx:377`:
  `peer===undefined → "this peer"`, else
  `shortPeerLabel(peer)` (import from `./MigrateDialog`, as
  BackupDialog:26 does). Designer verifies the remote case
  renders sanely (tester arm T7 screenshot).
- Radiogroup: `role="radiogroup" aria-label="Backup before
  deploying"`, three label-cards each wrapping a native
  `<input type="radio" name="compose-backup-choice">` (arrow-key
  group navigation free; card ring on `:checked`/focus-visible —
  designer matches BackupDialog `DestChip` visuals,
  `BackupDialog.tsx:167-190`, ≥40px tall on coarse pointers).
  Testids on inputs: `compose-backup-opt-full`,
  `compose-backup-opt-compose`, `compose-backup-opt-none`.
- Footer: Cancel (`compose-backup-cancel`, ghost) + Continue
  (`compose-backup-continue`, primary). Continue label is
  dynamic and truthful per choice: full → `Back up & Save &
  Deploy`; compose → `Back up compose & Save & Deploy`; none →
  `Save & Deploy without backup`. Cancel/Esc/backdrop/X at
  choice time ⇒ close, **zero side effects** (no save, no job,
  buffer + dirty untouched). While running, Esc/backdrop/X are
  inert (`onOpenChange` guard `if (!o && !busy)` precedent,
  `BackupDialog.tsx:380`); the only exit is Cancel-backup (§3.4).

### 3.3 Options, defaults, disabled states (estimate-driven)

On open, fetch **one** estimate: `api.backupEstimate(stack,
{include_volumes:true}, peer)` (volumes list + adopted + pw in
one call; compose-only availability needs no second fetch).
While in flight: all radios + Continue disabled, line
`Measuring <stack>…` (`compose-backup-estimating`); ~1.5–1.8s
measured (§2.3) — reuse BackupDialog's estimating posture, do
not block dialog paint. Estimate **error** ⇒ error line verbatim
(`compose-backup-estimate-error`), both backup options disabled,
No-backup preselected+enabled (deploy is never hostage to the
estimate).

Copy (exact; reused fns imported from `./BackupDialog`, never
reworded): per-option description lines——

- **Full backup** — `Compose files and data volumes. Takes as
  long as it takes — you'll get a snapshot id when it finishes.`
  + estimate line via `backupEstimateLine(est)`
  (`BackupDialog.tsx:63-76`, `compose-backup-estimate-line`) when
  settled. First-backup bracket honesty ("files X + volumes,
  size unknown") comes free from that fn.
- **Compose only** — `Stack files only — data volumes are NOT in
  this snapshot. Restoring it later replaces the files and
  leaves today's volumes as they are; volume data changed after
  this backup stays changed.`
- **No backup** — `Save and deploy without a safety copy. The
  edit replaces the current compose file with no way back
  through Backups.`

Availability (predicates re-derived locally as 3 tiny helpers —
**no BackupDialog refactor**, frozen 524-529b territory; the
four exported copy fns **are** imported: `adoptedEstimateNote`,
`backupNoPasswordCopy`, `backupEstimateLine`, `backupDoneLine`):

| State | Full | Compose | None | Preselect |
|---|---|---|---|---|
| estimating / estimate error | disabled | disabled | enabled* | none (error→none) |
| runnable (pw set, readable) | enabled | enabled | enabled | **Full** |
| pw-unset owner (`password_set===false`) | disabled | disabled | enabled | none |
| adopted unreadable (settled, `files_bytes===0`) | disabled | disabled | enabled | none |
| adopted readable | enabled | enabled | enabled | **Full** |

*Continue disabled while estimating; enabled after settle/error
on the preselected choice.

- Pw-unset line: `backupNoPasswordCopy(hostLabel)` verbatim
  (`BackupDialog.tsx:56-58`) in `compose-backup-nopassword`
  (amber panel language, BackupDialog:487-491 precedent).
  Never preselect a disabled option — preselect falls to
  No-backup (the only always-available choice).
- Adopted note: `adoptedEstimateNote(est)` verbatim when
  non-null (`compose-backup-adopted-note`) — under the options,
  both readable (files-only capture honesty: ".env not backed
  up") and unreadable cases. Unreadable shows this panel
  **instead of** the pw panel if both apply (BackupDialog §5
  order, `BackupDialog.tsx:411-448`).
- **Default = Full backup** (when runnable): operator asked for
  backup-before-change as the useful default; measured friction
  is seconds (§2.3); one-click Continue keeps today's
  one-click feel (primary → Continue). Reversible PM default —
  recorded here, not operator-asked per AGENTS §7 PM v2.

### 3.4 Sequencing, progress, failure

State machine in `ComposeEditor` (local `useState` phases:
`idle | choosing | backing-up | failed` + `backupChoice` +
`backupJob` + `result` strip state). Extract the existing save
body into a `runSave(): Promise<boolean>` helper shared by
Save-only and all Save & Deploy paths (**behaviour-identical**:
`setDirty(false)`/`setSavedAt`/`onSaved?.()` only after
`saveCompose` resolves; errors to `compose-error`).

**Confirm (backup option):**
1. Phase `backing-up`: dialog body swaps to running panel —
   `compose-backup-running`, spinner (`Loader2 animate-spin`),
   primary line `Backing up <stack>…`, subline
   `Capturing on <hostLabel> — the stack keeps running.` (+
   `files and volumes` / `files only` per choice). Job request:
   `runBackupJobToSettled(stack, peer, {kind:"backup",
   include_volumes: full}, onUpdate, isCancelled)` — **no**
   `destination`, **no** `stop_during_backup` (absent = false;
   §2.2/OPEN-2), **no** `services`. Capture job id from
   `onUpdate` for cancel. Editor buttons disabled throughout.
2. **Cancel-backup button** (`compose-backup-cancel-job`,
   "Cancel backup", BackupDialog:211-217 precedent): calls
   `api.cancelBackupJob(stack, id, peer)`; poll settles
   `cancelled` ⇒ failure panel (step 4) with error
   `job.error || "backup cancelled"`. Buffer preserved; nothing
   saved. (Offered — the endpoint exists and abort-before-save
   is this feature's core promise.)
3. **Job done** ⇒ close dialog, phase `idle`, result strip
   (`compose-backup-result`, persistent under the button row
   until next edit/save): `backupDoneLine(job)` verbatim
   (`BackupDialog.tsx:82-90` — "~0 new data / X new data stored
   (Y scanned) · snapshot <short>…", destination echo included
   if a peer-default destination applied) + phase suffix.
   Then **immediately**: `runSave()` → deploy half exactly as
   today (`onDeploy()` else `api.deploy`). Suffix updates:
   `— saving…` → `— saved; deploy started` (onDeploy handoff;
   outcome shown by parent's `DeployStatusBar`, unchanged) or,
   sync path, `— saved; deployed` / on throw the verbatim error
   goes to `compose-error` (existing slot) and the strip keeps
   `snapshot <id> · compose saved · deploy failed` — designer
   implements suffix as part of strip state, never claiming
   deploy success the editor cannot see. Save-refused (400
   render gate): error verbatim in `compose-error`, strip reads
   `backupDoneLine + " · save refused — stack unchanged"`,
   `dirty` stays true, buffer intact. (Snapshot exists; that is
   honest and harmless.)
4. **Job failed/cancelled** (incl. start 409 already-running,
   thrown verbatim by the client): dialog stays open, failure
   panel `compose-backup-failed`: line `Backup failed — nothing
   was saved or deployed. Your edit is still in the editor.` +
   verbatim `job.error || job.result?.detail || thrown message
   || "backup failed"` (BackupDialog:363 precedent chain).
   Buttons: **Retry backup** (`compose-backup-retry` — fresh
   `runBackupJobToSettled` same choice; a 409-retry will 409
   again until the running job settles, verbatim each time) ·
   **Continue without backup** (`compose-backup-continue-without`
   — explicit operator override: closes dialog, runs today's
   `saveDeploy` byte-identical, result strip records
   `No backup taken — continued without backup after the backup
   failed.` + verbatim error as detail line) · **Cancel**
   (`compose-backup-failed-cancel` — close, nothing saved,
   buffer intact).

**Confirm (No backup) / Continue-without:** today's
`saveDeploy()` sequence byte-identical (save → onDeploy/deploy →
onSaved), no dialog residue except the override strip above.
**Cancel at choice:** nothing happens (§3.2).

### 3.5 Untouched behaviours (regression-pinned)

- Dirty Deploy-only inline bar: copy verbatim — `unsaved changes
  — Deploy runs the last saved compose, not the editor
  content.` + `compose-deploy-confirm-btn` "Deploy saved anyway"
  + `compose-deploy-cancel-btn` Cancel (`ComposeEditor.tsx:
  306-320`). Reachable only via ⋯ → Deploy while dirty (§3.1).
- Clean Deploy-only: direct deploy, no confirm (existing test).
- Save-only via ⋯: today's `save()` semantics.
- Fullscreen button, badges, external/readOnly notes, Monaco
  path/`peer` embedding: unchanged.

### 3.6 Designer fence

**Edit:** `web/src/components/ComposeEditor.tsx`,
`web/src/components/ComposeEditor.test.tsx` (full rewrite of the
button-row tests: open-menu-first clicks; keep every existing
assertion's intent — events 119 highlight, dirty-confirm,
unreachable pane, fullscreen). **Reuse, do not edit:**
`BackupDialog.tsx` (import 4 fns), `backupJob.ts`, `client.ts`,
`StackDetail.tsx`, `adoptedCompose.ts`. New baselines per §3.8.
Tier-1 loop (`scripts/dev refresh-ui`) per AGENTS §5; Layer1
before commit.

Unit coverage required (mocked fetch, existing harness style
`ComposeEditor.test.tsx:28-42`): primary+menu presence &
disabled rules; menu open via keyboard; dialog opens on
Save & Deploy (dirty), preselect Full on runnable estimate;
pw-unset disables both backup options + verbatim
`backupNoPasswordCopy` + No-backup preselect; estimate error
degrades the same way; full sequence order asserted from
recorded fetch URLs (estimate → backup-jobs POST → poll →
PUT compose → deploy via onDeploy mock); backup failure ⇒ no
PUT, buffer/dirty intact, failure panel verbatim; Retry;
Continue-without ⇒ PUT+deploy + override strip; Cancel-backup
mid-run ⇒ cancelled settle, no PUT; no-backup path URL-order
identical to today's test; readOnly/unavailable arms unchanged.

### 3.7 Screenshot gates (designer, real browser, Tier-1)

1920 / 1280 / 412 baselines under
`tests/baselines/compose-backupbeforedeploy-531-after-*.png`:
`row` (primary+⋯+fullscreen), `menu-open`, `dialog` (Full
preselected + estimate line; dev `donly`), `result` (strip with
snapshot id after a dummy run). `dialog-pwunset` (1920) + `running`
+ `failed` states: attempt live first — pw-unset via a snake-a
stack editor if reachable in UI (summary measured `password_set:
false`, §2.3); running/failed via the tester's 409 trick
(§6 T4 method) on a dummy. Any state that cannot be captured
live is **omitted with an OPEN note in STATUS**, never faked
with a unit-render screenshot. Before-PNGs from current live UI
captured first per AGENTS §2 (row with three buttons).

---

## 4. (reserved — backend is §5; numbering keeps prompt §4/§5 mapping)

## 5. Backend slice (files-only tagging + restore copy) — session 532

### 5.1 Mint `files-only` (both arms)

Tag literal: `files-only` (hyphen; restic-safe charset
`[A-Za-z0-9._-]` precedent `destination.go:311-316`).

- **Local:** in `RunOpts` tag assembly (`backup.go:1163-1180`),
  after the `scope=service:` loop and before `ExtraTags`: if
  `!opts.includeVolumes() && len(opts.Services)==0` append
  `"files-only"`. (Services runs refuse false upstream and badge
  via `scope_services` — never double-tag. Node scope with a
  files-only default mints too: truthful, harmless.)
- **Destination:** additive manifest field mirroring 511b
  `ScopeServices` plumbing exactly: `destManifest.FilesOnly bool
  \`json:"files_only,omitempty"\`` (`destination.go:293-307`);
  `manifestForStage(..., services ...[]string)` gains the flag
  via a trailing `filesOnly ...bool` (variadic precedent — but
  note two variadics cannot coexist in Go; designer folds into
  ONE trailing struct or passes services+filesOnly via a small
  options struct — planner intent: manifest carries it, old
  dest binaries ignore the unknown field, new dest reading an
  old manifest stamps nothing, both byte-identical to today for
  full runs); origin-side call site `destination.go:121` passes
  `!req.IncludeVolumes` dereferenced via the jobRequest's
  resolved value (jobs resolve defaults before capture —
  `resolveJobDefaults` `jobs.go:188-215` makes it non-nil;
  designer pins the exact deref); dest-side
  `backupReceivedTree` (`destination.go:910-927`) gains the
  same trailing-flag treatment and mints `"files-only"` between
  scope tags and `origin=` (tag-order comment updated).
  Payload/export call sites (`handler.go:1148`,
  `payload_dest.go:293`) pass nothing ⇒ absent ⇒ no tag
  (export/payload archives are full-fidelity transfers of
  whatever tree exists; cross-host *restore* of a files-only
  snapshot keeps volumes-as-is by payload contents, §2 verdict 3).

### 5.2 Decode + wire

- `filesOnlyTagValue(tags []string) bool` beside
  `scopeServicesTagValue` (`backup.go:3341-3353` twin):
  exact-match `"files-only"`.
- `api.BackupSnapshot.FilesOnly bool \`json:"files_only,omitempty"\``
  (`internal/api/types.go` after `ScopeServices`, ~559) +
  OpenAPI snapshot schema entry mirroring `scope_services`
  (`internal/api/openapi.go`); `cd web && npm run gen`
  regenerates `web/src/api/types.ts` (`gen:check` green in
  Layer1, `scripts/test.sh:174`).
- Stamp in **both** converters: `toList` (`handler.go:1267-1285`)
  and `snapshotsToAPI` (`summary.go:434-444`). Absent tag ⇒
  false/omitted ⇒ every pre-existing snapshot reads full
  (correct: no files-only mint existed before this slice).

### 5.3 StackBackups badge + restore-confirm copy (same slice)

`web/src/components/StackBackups.tsx` (+ `.test.tsx`):

- Row badge beside the `scopeChipLabel` badge (732-734):
  `{snap.files_only && <Badge variant="secondary"
  data-testid={\`backup-filesonly-${snapshotShortId(snap)}\`}>files
  only</Badge>}`. Exclude `"files-only"` from the generic muted
  tag span filter (729-731) alongside `scope=service:`.
- `restoreConsequences` (590-611): files-only branch **first**
  (before adopted/managed volume claims — the current adopted
  line interpolates *live-estimate* volume names as if replaced,
  and the managed line claims volumes "in this snapshot" are
  replaced; both misleading here):
  - managed: `This snapshot holds stack files only — data volumes
    are not in it. Restoring replaces the files and leaves
    today's volumes exactly as they are; volume data changed
    since this snapshot stays changed.`
  - adopted: same files-only lines (checkout path interpolated
    as today) **plus** retain verbatim the existing Portainer
    line `if another tool manages this stack (e.g. Portainer),
    it may overwrite this restore`.
  Safety-copy line (already first) unchanged — the safety taken
  during this restore is a full capture (`include_volumes:true`
  from `doRestore`, `StackBackups.tsx:626`; server safety
  respects restore opts `backup.go:2064/1835`), recoverable via
  its own row.
- Dashboard (`web/src/nav/Backups.tsx`) files-only chip: **out
  of fence** (OPEN-4 follow-up candidate; per-stack tab is where
  restore happens).

### 5.4 Backend tests (pin the fence)

New/extended in `internal/backup/` following
`scopeconfig_test.go:574-584` (`TestScopeServicesListDecode`)
+ `destination_test.go:745` patterns:

- Local mint: whole-stack `include_volumes=false` ⇒ tags contain
  `files-only`; full ⇒ absent; `pre-restore` safety of a
  files-only restore ⇒ minted (opts propagate); services scope
  ⇒ never minted (and false+services still refused).
- Decode: `toList` + `snapshotsToAPI` stamp `FilesOnly` true/
  absent-false over hand-tagged snapshot rows.
- Destination: manifest round-trip carries `files_only`;
  `backupReceivedTree` tag set contains `files-only` iff set;
  old-manifest (field absent) ⇒ no tag.
- Restore (existing suites must stay green untouched-pin):
  files-only managed + adopted overwrite settle done with
  `volumes kept as-is (snapshot has no volumes)` in detail —
  add only if coverage is absent (check `slicec_test.go`/
  `adoptedd2_test.go` first; do not duplicate).

### 5.5 Backend fence (exact files)

`internal/backup/backup.go`, `internal/backup/destination.go`,
`internal/backup/handler.go`, `internal/backup/summary.go`,
`internal/api/types.go`, `internal/api/openapi.go`,
`web/src/api/types.ts` (generated), `web/src/components/
StackBackups.tsx`, `web/src/components/StackBackups.test.tsx`,
`internal/backup/*_test.go` (new `filesonly_test.go` or extend
scope/destination tests). Nothing else. No wire-format break:
additive tag + additive omitempty field (AGENTS §3 — no ADR
needed; rationale recorded here + STATUS, following the
`scope_services` 511b precedent which needed none).

Ordering: **532 backend before/with 531 designer** — the dialog
works without the tag, but the badge + restore copy (tester
arms T2/T8) need `files_only` on the wire. PM numbers slices.

---

## 6. Tester slice — session 533 (arms)

Dummy stacks only (fresh tester-created dummies on p1/p5 +
dev `donly`-class throwaway; **never** `costs` or any real stack
for backup runs). All via real UI unless stated; quote snapshot
ids, fetch-order logs, and API list rows in evidence.

- **T1 Full happy (managed, p1 via dev UI — doubles as T7
  remote-arm proof):** edit compose (marker comment) → Save &
  Deploy → dialog preselects Full → Continue → result strip
  snapshot id == newest `stack=` row for that stack on **p1** in
  mesh list; GET compose shows marker; deploy healthy
  (DeployStatusBar/stacks API); mutate volume marker → restore
  snapshot via Backups tab → compose reverts **and** volume
  marker reverts (full includes volumes).
- **T2 Compose-only:** edit compose + mutate volume marker →
  deploy via Compose only → mutate volume marker again →
  Backups row shows `files only` badge → Restore → confirm
  carries the files-only consequence lines (no "volumes
  replaced") → compose reverted, volume marker **stays mutated**
  (the defining proof), stack healthy.
- **T3 No-backup unchanged:** snapshot count for the stack
  before/after equal; network order = PUT compose → deploy-job
  POST (today's sequence); deploy healthy.
- **T4 Failure abort (live 409 trick):** start a backup job on
  the dummy via API, then UI Save & Deploy → Full → Continue ⇒
  failure panel verbatim (`already running`), **no PUT compose
  issued**, GET compose unchanged, editor buffer + dirty intact;
  Cancel ⇒ still nothing. Then Continue-without-backup on a
  fresh failure ⇒ saves+deploys, override strip text present,
  no new snapshot. (Pw-unset is *not* a failure simulator — it
  disables options, T9.)
- **T5 Cancel running:** p5-class dummy (slowest measured),
  Full → Cancel backup ⇒ settles cancelled, failure panel,
  server compose untouched. If the job settles done first
  (too fast), record honestly and retry on the largest dummy.
- **T6 ⋯ menu:** Save-only (GET compose updated, no deploy job
  started); Deploy-only clean (deploys saved); Deploy-only dirty
  ⇒ inline confirm verbatim copy, Cancel hides + no deploy,
  confirm-btn deploys the *saved* (old) compose.
- **T7 Remote owner:** covered by T1 (p1 stack, dev UI,
  `peerUrl` set) — backup job + snapshot land on p1, estimate
  fetched via proxy. Screenshot dialog on the remote stack.
- **T8 Adopted:** tester-created adopted-writable dummy on dev
  (not `costs`): Compose-only backup-before-deploy ⇒ badge
  `files only`; restore confirm includes Portainer line +
  files-only lines; checkout compose reverted, adopted volume
  marker untouched. Full-adopted arm optional if time (D1+D2
  already proven in WP-7; this slice proves the *editor* path).
- **T9 Pw-unset:** snake-a stack editor if reachable from dev
  UI ⇒ both backup options disabled, verbatim
  `backupNoPasswordCopy` panel, No-backup preselected and
  functional. If no snake-a stack is editor-reachable: unit
  coverage (§3.6) stands and the arm is recorded **NOT ATTEMPTED
  (env)** with the unit evidence quoted — never faked.
- **T10 Parity:** read-only adopted editor (disabled Save, no
  menu/primary), unavailable pane, fullscreen — existing unit
  tests + one live screenshot each where reachable.
- Gates: Layer1 7/0, `gen:check` green, `tsc` green; fleet
  `scripts/dev check` quoted; baselines §3.7 diffed ≤2% (repo
  convention) with hashes in STATUS.

---

## 7. Risks / decisions recorded (PM v2 sustainable defaults)

1. **Default Full** (§3.3) — one extra click + seconds of
   backup vs unrecoverable editor overwrite. Override is always
   one radio away. Reversible in one line if the operator
   vetoes at demo.
2. **No destination picker, no pause-stack chip in the editor
   dialog** — scope discipline: BackupDialog owns those
   (`destination.go` round-trip + badges come free via
   `backupDoneLine` echo if a peer-default destination applies).
   OPEN candidates below, not slice scope.
3. **No ConfirmDestructive ack** on the choice dialog — choosing
   No-backup is *labelled* but not checkbox-gated; Zone-2
   trusted-operator posture (AGENTS §4): the dialog itself is
   the friction, honestly worded. The ack modal remains for
   restore/delete.
4. **`files-only` tag, not `scope=files`** — distinguishable from
   `scope=service:` decode without overloading `scope_services`
   semantics; generic-tag span exclusion handled in §5.3.
5. **Editor result strip vs DeployStatusBar split** — editor
   reports backup+save truthfully, deploy outcome stays with
   the existing parent-owned status bar (§3.4 step 3). No
   second deploy poller forked.

## 8. OPENs

- **OPEN-1 (tester env):** pw-unset editor screenshot/arm
  depends on a snake-a stack being editor-reachable from the
  dev UI (T9 honest-manual above).
- **OPEN-2 (follow-up candidate):** pause-stack
  (`stop_during_backup`) chip parity in the editor dialog —
  deliberately absent (§3.4); databases edited blind are the
  motivating case if PM wants a later slice.
- **OPEN-3 (follow-up candidate):** audit record for
  continue-without-backup override — today only the editor
  result strip evidences it; a server audit event would need
  its own fence.
- **OPEN-4 (follow-up candidate):** `files only` chip on the
  Backups **dashboard** (`web/src/nav/Backups.tsx`) — per-stack
  tab only in this slice (§5.3).
- **OPEN-5 (measure in tester):** real full-backup duration on
  a p1 dummy ≥100MB processed (started/finished delta quoted);
  `costs`-scale (168MB) duration remains unknown by design.
