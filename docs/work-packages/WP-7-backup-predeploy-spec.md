---
date: 2026-12-28
session: 547
slug: backup-predeploy
topics: [backup, predeploy, compose-editor, settings, add-stack]
status: PLANNER — slices 548 backend / 549 designer / 550 tester / 551 scribe (STATUS rows govern after scribe)
supersedes: WP-7-backup-before-deploy-spec.md §3 (531) dialog-every-time as the ONLY Save & Deploy path — dialog survives as the `ask` arm; §5 (532) files-only tagging unchanged. WP-7-backup-granular-spec.md §5.3 futures semantics audited in §A, unchanged.
evidence: /tmp/wp7-evidence/stackbackup-predeploy-planner/ (measured.txt + live-settings-wp7dum1.json)
---

# WP-7 — Predeploy-backup behaviour setting + editor note (session 547 planner)

> Operator ask (2026-12-28, sense): (1) check new files/volumes are
> included by default; (2) editing compose in Ferriage then
> Save & Deploy should automatically take a backup first — of the
> compose file only — with a small note near the editor stating
> this (below the editor in the info area on mobile, not on top);
> (3) additionally a "full backup, save and deploy" option exists;
> the behaviour must be settable in the stack's Backups tab AND
> chosen at new-stack creation.
>
> READ-ONLY planner session: no code edits, no fleet mutation
> (GET probes only), no commits. Tree measured: HEAD `f9b8fb4`
> ahead 2 + uncommitted 524–544 stack (531 editor dialog, 532
> files-only tagging, 543 granular selection + futures, 544
> settings scope UI). All file:line refs are that tree; designer/
> backend must re-measure before editing (Tier-1 loop).

## 0. Operator packet (plain — the only part the operator must judge)

**What you'll see.** Save & Deploy in the compose editor stops
asking every time. By default it quietly takes a snapshot of the
stack's files only (compose + stack files, no data volumes),
then saves and deploys — the result line names the snapshot it
took. A small note by the editor says exactly what will happen
(side on wide screens, under the editor with the other info
notes on mobile). In the stack's Backups tab settings you can
change this per stack: files-only snapshot / full snapshot
(files + data volumes) / ask me each time / no snapshot. The
⋯ menu gains a one-off "Full snapshot & Save & Deploy" for when
you want the big one just this once. Creating a new stack asks
the same choice up front (default: files-only).

**If it breaks.** Worst case: a deploy goes out without the
snapshot you expected (setting misread), or a snapshot is taken
slower than wanted. Guardrails: a failed snapshot never saves
or deploys (today's retry / continue-without / cancel panel);
a host with no backup password never blocks deploying (result
line says plainly no snapshot was taken); the setting is
per-stack on its owning host, absent = files-only for every
existing stack, so nothing changes silently for stacks nobody
touched except the dialog disappearing (the ask you made).

**Tradeoff / reversible.** One new setting field in the
existing per-stack backup config; old peers ignore it. Scheduled
backups are untouched. Fully reversible: set it back to
files-only (or ask) in the same tab. No format migration, no
ADR (additive peer-local config field, 543/§5.4 precedent).

## A. Include-future default audit (measured verdict)

Question: is "new files/volumes included by default" true at
every layer, or does some layer exclude by accident?

| # | layer | ref | verdict |
|---|---|---|---|
| A1 | config decode | `config.go:50-51` omitempty; `:119-139` absent file = `defaultBackupConfig` (futures `""`) | ✅ `""` is the stored default |
| A2 | isDefaults / file removal | `config.go:105-106` `"" \|\| "include"` = default → all-defaults save REMOVES file (`:151-156`) | ✅ cannot persist an accidental exclude; removal returns to A1 |
| A3 | validation | `config.go:388-394` `{"", "include", "exclude"}` else 400 `scope.future_*` | ✅ absent accepted |
| A4 | settings GET echo | `handler.go:685-690` `effectiveFuture("")=="include"`; `:719-720` response always effective | ✅ UI never sees `""` |
| A5 | settings POST round-trip | `handler.go:934-938` verbatim trim; absent → `""` → A2 | ✅ old clients omitting fields keep include |
| A6 | scheduler resolution | `jobs.go:338-340` only `selected`+`FromConfig` resolves; `resolveKind` includes live-not-stored iff `future != "exclude"` (`""` ⇒ include). Scheduler sets `FromConfig:true` (`scheduler.go:407`) | ✅ `""` included; `all`/services arms return nil tokens = whole-kind capture |
| A7 | UI initial state | `StackBackups.tsx:558-559` `future !== "exclude"` (absent-safe, defaults ON); form seeded ONLY from GET echo (`:704` null, `:789-791` first load) — no hardcoded initial exclude | ✅ |
| A8 | UI POST write | `StackBackups.tsx:608-609` writes explicit `"include"`/`"exclude"` from the boolean | ✅ explicit include survives round-trip; pristine-compare (`:874`) consistent |
| A9 | estimate / picker | futures not read on estimate path (names only, §5.3 note) | ✅ n/a |

**Exclude-by-accident scan:** `grep '== "include"'` over
`internal/backup` + `StackBackups.tsx` + `BackupDialog.tsx`
returns ONLY `config.go:105-106` (isDefaults, correct direction).
No layer gates on explicit `"include"`. **Verdict: default-ON
at every layer.**

**Live proof (measured, this session):** `GET
/api/stacks/wp7dum1/backup-settings` = 200,
`selection_mode:"all"`, `future_files:"include"`,
`future_volumes:"include"`, `password_set:true` — and the
container check confirms `backup-config-wp7dum1.json` is
ABSENT on dev (`/stacks/.ferriage/`, also zero config files on
dev+p1 fleet-wide). Same echo for `donly` and `costs`. So the
absent-file → effective-include path is live-proven. No live
`selected`-mode config exists to probe — tester creates one
(550 arm I).

**Unit gap (not a product bug):** `granular543_test.go:360-375`
covers explicit `exclude`/`include` only; the ABSENT `""`
resolution arm has no direct unit pin. 550 adds the live arm +
548 adds a one-line unit pin (§E) so A6 can never regress
silently.

## B. Predeploy behaviour setting (the core)

### B.1 Enum + field (DECIDED)

New additive field on `BackupScopeConfig` (`config.go:42-52`),
sibling of the 543 fields — it is scope-adjacent intent, same
file, same POST:

```go
PredeployBackup string `json:"predeploy_backup,omitempty"`
```

Values (wire strings exact):

| value | meaning on Save & Deploy | stored `""`? |
|---|---|---|
| `"compose-only"` | automatic files-only snapshot, no dialog (DEFAULT) | `""` ≡ `"compose-only"` (effective) |
| `"full"` | automatic full snapshot, no dialog | explicit |
| `"ask"` | today's 531 choice dialog | explicit |
| `"none"` | no snapshot, no dialog — today's no-backup path | explicit |

**Absent-field rule:** `""` = `"compose-only"` everywhere
(validation accepts `""`; GET echoes effective always;
isDefaults treats `""`/`"compose-only"` as default). Every
existing stack (config absent or pre-548 file) therefore gets
the operator's ask-#2 behaviour with zero migration.

**Why all four (packet-grade reasoning):**

- `compose-only` — ask #2 verbatim; fast (files only, usually
  sub-second-to-seconds), protects the exact thing being edited.
- `full` — ask #3 verbatim ("full backup, save and deploy");
  data-volume safety before risky compose changes (ports,
  env-side changes that recreate containers).
- `ask` — keeps 531 for operators who prefer choosing per
  deploy (and is the escape hatch if automatic modes ever feel
  wrong). Costs nothing to keep: the dialog already exists.
- `none` — deliberate per-stack opt-out (e.g. stacks whose
  deploys are already guarded externally, or a host with no
  backup password where the operator still wants zero friction
  beyond the strip note). Footgun risk is real, so it is
  labelled as such IN THE UI (§D subline, danger tint) but it
  is the operator's stack and Zone-2 trust applies (AGENTS §4):
  a persistent `none` chosen knowingly in settings is a
  decision, not an accident — the dialog-era `none` already
  existed with less friction than this requires.

Rejected alternatives: two-value enum only (drops ask/none the
operator already has today — a regression); boolean
`full_backup` (cannot express ask/none; compose-only is not
"false full" once ask exists).

**Where it is NOT read:** scheduler (`scheduler.go` — scheduled
backups unaffected, stated in UI subline), peer defaults file
(518 surface gains no field — predeploy is per-stack intent),
BackupDialog manual runs (explicit picker already decides),
cross-host migrate snapshot (MigrateDialog chip untouched).

### B.2 Semantics per value (editor Save & Deploy, dirty only)

Primary button keeps today's contract: `compose-save-deploy`
(`ComposeEditor.tsx:419`) disabled unless `dirty` (and
`!saving`, dialog/job not running). Click dispatch reads the
setting (fetched per §B.4) and:

- **`compose-only`**: NO dialog. Run the backup job exactly as
  531's compose arm does today — `runBackupJobToSettled(stack,
  peer, {kind:"backup", include_volumes:false}, …)`
  (`ComposeEditor.tsx:302-311`) — then `runSave()` (`:178`) →
  `runDeployHalf()` (`:207`). While the job runs: primary shows
  "Backing up…" (existing `backupBusy` label `:420`), editor
  controls disabled as today. Success strip (`:449-454`,
  `compose-backup-result`): `backupDoneLine(job)` kind-prefixed
  per §B.5. Failure: the 531 failure panel (`:545-558`) —
  Retry / Continue without snapshot / Cancel, buffer intact,
  nothing saved. The dialog chrome is reused for the failure
  arm only (phase `failed` without ever entering `choosing`);
  designer implements this as the same Dialog with phases
  `backing-up|failed` (running panel `:533-544` visible during
  automatic runs too — the operator must see progress, and
  Cancel-backup already exists `:540`).
- **`full`**: identical with `include_volumes:true`.
- **`ask`**: today's flow byte-identical except preselect
  (§B.3). Estimate fetch, pw-off/unreadable disables, all
  testids unchanged.
- **`none`**: today's no-backup path byte-identical:
  `saveDeploy()` directly (`:223-227`), no dialog, no strip
  (existing deploy outcome surfaces only).

Manual-job invariant (measured, must preserve): editor jobs
carry EXPLICIT `include_volumes` and `FromConfig=false`, so
`resolveJobDefaults` (`jobs.go:213-245`) never substitutes
config scope or peer defaults, and `resolveConfigSelection`
(`jobs.go:295`) never applies the scheduled selection to a
predeploy run. 548 must not change this; 550 arm A asserts the
minted snapshot is files-only even on a `selected`-config
stack. Wire stays `include_volumes` bool — no `backup_parts`
on this path (532's files-only tag mint keys off it).

**Destination/stop/services:** absent as today (no
`destination`, no `stop_during_backup`, no `services` in the
job body `:305`). Peer-default destination resolution at job
start (518) still applies inside `resolveJobDefaults` exactly
as 531 shipped — unchanged.

### B.3 Ask-mode preselect (DECIDED: compose-only)

On dialog open in `ask` mode, preselect = `compose` (was
`full`, `ComposeEditor.tsx:270-273`), subject to the same
availability fallbacks (pw-unset / unreadable / estimate error
⇒ none preselected, both backup options disabled — 531 §3.3
table unchanged). Justification: the new system-wide default
is compose-only (B.1); preselecting full would make `ask` mode
behave FULL-first for every legacy stack, contradicting the
operator's stated default. One-click Continue in ask mode now
matches compose-only mode's outcome. Rationale recorded here
so 549 does not "restore" full silently.

### B.4 Password-unset owner (DECIDED: degrade, never hostage)

Automatic modes (`compose-only`/`full`) on a pw-unset OWNER
host (the peer that owns the stack — for remote stacks the
editor's `peer` prop routes there):

1. Editor fetches settings once per editor mount (or per
   Save & Deploy click — designer picks mount-fetch, matches
   the note in §C which needs the same value; a stale setting
   between mount and click is acceptable Zone-2 behaviour and
   the click re-reads `password_set` from that same response).
   `api.backupSettings(stack, peer)` (`client.ts:501`) returns
   `password_set` (`handler.go:724`) AND (after 548)
   `predeploy_backup` effective — one cheap GET serves note,
   dispatch, and pw gate. NO estimate fetch on the automatic
   path (estimate is ~1–1.8s measured, 531 §2.3 — automatic
   must stay snappy; estimate remains ask-mode-only).
2. `password_set === false` + automatic mode ⇒ SKIP the job
   entirely, run `saveDeploy()`, and set the result strip:
   `No snapshot taken — no backup password configured on this
   host. Save & Deploy continued without a snapshot.` (final
   wording designer, §B.5 lingo: row noun = snapshot). Never
   attempt-and-fail (a doomed job + failure panel for a known
   config state is theatre), never block deploy.
3. Settings GET failure (older peer without the field, proxy
   hiccup): degrade to `ask` mode behaviour? NO — degrade to
   today's 531 dialog with estimate-driven preselect-full
   fallback ONLY when the response is absent/unreadable
   entirely (pre-548 peer). Once 548 is fleet-wide this arm is
   dead; it exists so a mixed fleet never loses the safety
   choice. Designer records the arm; tester covers the
   reachable case (pw-unset via snake-a, §E arm E).
4. `ask` mode pw-unset: unchanged 531 (dialog, options
   disabled, amber `backupNoPasswordCopy` panel `:635-641`,
   none preselected).
5. Adopted-unreadable stacks (`files_bytes===0`): editor is
   read-only/unavailable there (note hidden §C) — no arm.
   Adopted-readable: automatic compose-only/full run the same
   job; capture is files-only by construction (532) and the
   strip kind-prefix says so (§B.5).

Remote stacks: setting + `password_set` come from the OWNER
via the existing stack-proxy (`stackPath`, client.ts:501);
editor already routes compose/save/deploy the same way.
Nothing new server-side for dispatch — the setting is read,
never enforced, by the peer (editor-path only; a raw API
deploy never takes a predeploy snapshot — state it, don't
build it).

### B.5 Result strip + failure copy (lingo v2, 537)

537 rule: ACTION=back up/backed up, ROW=snapshot (backups are
the feature). 531 shipped pre-lingo copy; 549 applies 537
CE-1..CE-6 text in the touched arms (dialog labels → "Full
snapshot (files + data volumes)" / "Files-only snapshot" /
"No snapshot"; continue buttons CE-5; strip CE-6). Automatic
arms add the kind prefix the dialog used to convey:

| arm | strip (`compose-backup-result`, existing slot `:449-454`) |
|---|---|
| compose-only ok | `Files-only snapshot · {backupDoneLine} — saved; deploy started` (sync path: `— saved; deployed`; save refused / deploy failed suffixes per 531 §3.4 step 3, kind prefix kept) |
| full ok | `Full snapshot · {backupDoneLine} — saved; deploy started` |
| pw-unset degrade | `No snapshot taken — no backup password configured on this host. {hostLabel} can't back up until one is set — saved and deployed without a snapshot.` (designer final wording within this; must name the host via `hostLabel` `:244`) |
| continue-without (failure) | CE-6: `No snapshot taken — continued without a snapshot after the backup failed. {detail}` (existing `:347` reworded) |
| none mode | no strip (byte-identical today) |

`backupDoneLine` (`BackupDialog.tsx:82-90`) unchanged.
Failure panel copy unchanged except CE-6 noun swaps
(`ComposeEditor.tsx:545` "Backup failed" is ACTION ✓ keep;
buttons "Retry backup"/"Continue without backup" CE-4 keep).

### B.6 ⋯ menu one-off override (DECIDED)

Menu (`:428-435`) gains ONE item, always rendered in the
writable arm regardless of setting:

- `compose-full-backup-deploy` — icon `HardDrive` (already
  imported `:3`), label "Full snapshot & Save & Deploy"
  (operator's "full backup, save and deploy"; lingo noun for
  the row it will mint). Disabled rule: same as primary
  (`saving || backupBusy || dialogOpen || content===null ||
  !dirty`). On select: bypass dialog AND setting → run §B.2
  full arm (job `include_volumes:true` → save → deploy),
  pw-unset degrade per B.4.2 identically.

Why always (even when setting=`full`, where it duplicates the
primary): menu contents must not rearrange under the operator
when a setting flips (muscle memory, screenshot stability);
a duplicate-effect item costs one line. Why no symmetric
"Files-only snapshot & Save & Deploy" item: proliferation —
in compose-only mode the primary IS that item; in ask mode
the dialog offers it in one click; in full/none modes the
operator who wants files-only-once sets compose-only or uses
ask. One override item is the ask; two would be a menu
smorgasbord. Save/Deploy items unchanged (`compose-save`,
`compose-deploy`).

### B.7 Read-only / unavailable arms

Unchanged: read-only arm renders disabled Save placeholder, no
primary/menu/note (§C hides the note). Unavailable pane
(`:455-459`) unchanged. External-writable arm: Save & Deploy
is live there today (writable row `:414-441`) — setting
applies identically (capture on the checkout host peer).

## C. Editor note (placement DECIDED)

One note, text reflects the CURRENT effective setting (§B.4
fetch), testid `compose-backup-note`, rendered only when:
content loaded, NOT readOnly, unavailable===null, and the
settings fetch settled (before settle: render nothing — no
layout flash of wrong text; after settle with fetch failure
on a pre-548 peer: render the `ask` template, matching B.4.3).

Templates (designer final wording within these; lingo v2 —
"snapshot" row noun, no bare "backup" row):

| setting | note text |
|---|---|
| compose-only | `Before deploying, Ferriage automatically saves a files-only snapshot of this stack — change this in the Backups tab.` |
| full | `Before deploying, Ferriage automatically saves a full snapshot (files + data volumes) of this stack — change this in the Backups tab.` |
| ask | `You'll be asked whether to save a snapshot before deploying — change this in the Backups tab.` |
| none | `No automatic snapshot before deploying — change this in the Backups tab.` |

**Placement — ONE DOM node in the footer group (DECIDED).**
Measured layout (`ComposeEditor.tsx:376-523`): header row
`:382` → error/result strips → Monaco `:477` → footer notes
`:504-523` (schema note at `:504` is `max-md:hidden` today).

The note node sits in that footer group, immediately BEFORE
the schema-note `<p :504>`, at ALL widths (single DOM node,
testid `compose-backup-note` exactly once):

- desktop (`md:`+): directly under the editor — close to the
  compose editor as asked, above the schema/external notes.
- mobile (`<md`): in the info area below the editor, NOT on
  top — exactly as asked. (It must NOT copy the schema note's
  `max-md:hidden`; hiding on mobile is the failure mode.)

Rejected alternatives (measured): header-row placement
(`:443`) would need the block container (`:377-380`, flex-col
only in `fill` mode) refactored to flex+order for mobile
repositioning — risk to the 449 fullscreen/`fill` layouts —
or a second node per breakpoint, which duplicates the testid
in DOM. Footer-group placement satisfies both clauses of the
ask ("close to the editor" + "below in the info area on
mobile") with zero layout machinery. Hidden when `isFs`
(matching `:504` precedent), and in read-only / unavailable /
loading states (§B.7 conditions above). Designer verifies at
1920/1280/412 (§E) and MUST NOT add a second node or a JS
breakpoint to "improve" this.

## D. Setting surfaces (DECIDED)

### D.1 Stack Backups tab settings form

In `StackBackups.tsx` settings section (`:1256`
`backup-settings-section`), after the "What to back up" block
(`:1387ff` area, after destination/stop rows — designer picks
the exact slot adjacent to automatic-backup controls; must be
INSIDE the `settingsForm` conditional `:1269`, disabled while
`settingsSaving` like siblings):

Radio group "Before Save & Deploy" (`role="radiogroup"`,
`aria-label="Before Save & Deploy"`), four native radios
(one per §B.1 value), each label + plain subline:

| value | label | subline | testid (input) |
|---|---|---|---|
| compose-only | `Files-only snapshot first (default)` | `Save & Deploy first saves a snapshot of the stack's files only — no data volumes — then saves and deploys. No question asked.` | `backupsettings-predeploy-compose-only` |
| full | `Full snapshot first` | `Save & Deploy first saves a full snapshot (files + data volumes), then saves and deploys. Slower on big volumes.` | `backupsettings-predeploy-full` |
| ask | `Ask every time` | `Show the choice dialog on every Save & Deploy.` | `backupsettings-predeploy-ask` |
| none | `No snapshot` | `Save & Deploy without saving a snapshot first. Your edits have no way back through Backups.` (danger tint: `text-destructive` subline when selected, §B.1 rationale) | `backupsettings-predeploy-none` |

Group error line `backupsettings-predeploy-error` (field
mapping: server `predeploy_backup` → new key in
`settingsErrorField :623`-area; value never invalid from this
UI, mapping is parity/defence).

Form plumbing (measured, mechanical): add
`predeployBackup: "compose-only"|"full"|"ask"|"none"` to
`BackupSettingsForm` (`:520-535`); `settingsFormFromResponse`
(`:537`) maps `s.scope.predeploy_backup` (unknown/absent ⇒
`"compose-only"`); `settingsRequestFromForm` (`:589`) writes
`scope.predeploy_backup`. Pristine-compare (`:874`) and
Save-button disabled rule (`:1664-1668`) then cover the field
for free — 549 MUST verify changing ONLY this radio un-pristines
the form (tester arm F). Scheduled-scope subline somewhere in
group: `Automatic (scheduled) backups are not affected.` (one
line, `text-xs text-muted-foreground`).

### D.2 Add Stack dialog (managed creation)

Same radio group in `AddStackDialog.tsx`, labelled
"Before Save & Deploy" (legend), default `compose-only`
preselected, testids namespaced `add-stack-predeploy-*`
(`add-stack-predeploy-compose-only|full|ask|none`), placed
after the hosts fieldset / before "Don't start" (`:298`
area). Sublines reuse D.1 text (shortened only if 412-or-dialog
width demands; designer screenshots §E).

Persistence (DECIDED: write-only-if-nondefault, per created
host): creation today is `api.saveCompose` + `api.deploy` per
host (`:172-194`, loop `:204-208`). After BOTH succeed on a
host (created+deployed or created-not-started), if the chosen
value ≠ `compose-only`, write it via
`api.saveBackupSettings(name, req, host)` — req built from a
GET-first merge: fetch `api.backupSettings(name, host)` GET,
patch ONLY `scope.predeploy_backup`, POST back (full-config
POST semantics `handler.go:912ff`; GET-then-POST preserves
every other field incl. a peer-default-seeded echo). Failure
of the settings write NEVER fails the creation: record in the
per-host result detail (`created + deployed — couldn't save
the snapshot setting: {msg}`) and continue the rollout.
`compose-only` writes nothing: absent config ≡ default
(§A2/B.1), filesystem stays clean, and isDefaults removal
semantics are honoured. Resolve arms (overwrite/purge
`:217-245`) reuse `saveAndDeploy` — the settings write rides
the same helper so a purge-recreate also stamps the chosen
behaviour (purge already destroyed the old stack dir; its
config file fate is the peer's existing purge semantics —
549 does not change it, notes only).

Why not write-always: an explicit `"compose-only"` in every
new stack's file would (a) defeat isDefaults file-removal,
(b) freeze today's default into stored config so a future
default change would not reach those stacks. Write-if-
nondefault is the 543 futures precedent exactly.

Adopt flow (`AdoptDialog.tsx:30-40` plan/confirm only): NO
setting affordance — adopted stacks get default compose-only
(absent ≡ default) and change it in the Backups tab anytime.
Stated in spec + 549 does not touch AdoptDialog.

Remote creation: `host.value` URL rides
`saveBackupSettings(name, req, peer)` via `stackPath` proxy —
setting lands on the OWNER peer config. No new backend route.

### D.3 Backend (548) exact changes

1. `internal/backup/config.go`: `BackupScopeConfig.PredeployBackup`
   (§B.1); `isDefaults()` extended `(""||"compose-only")`;
   `validateBackupConfig` enum `{"",compose-only,full,ask,none}`
   else 400 `scope.predeploy_backup must be compose-only, full,
   ask or none, got %q` (field-named, nothing written).
2. `internal/api/types.go`: `BackupScopeSettings` +
   `PredeployBackup string \`json:"predeploy_backup"\`` (no
   omitempty on the wire struct — GET always echoes effective,
   mirroring futures); request struct same field.
3. `internal/backup/handler.go`: `effectivePredeploy(v)`
   (`""`→`"compose-only"`, mirror `effectiveFuture :685`);
   `settingsResponse` echoes it (`:716ff`); POST mapping
   trims it (`:934ff` block). GET of a pre-548 file ⇒
   `"compose-only"`.
4. `internal/api/openapi.go`: `BackupScopeSettings` schema +
   `predeploy_backup` string property (`:2785` block);
   `npm run gen` (web types) same commit — `gen:check` green.
5. NO scheduler/jobs/capture changes. `scheduler.go`,
   `jobs.go` untouched (grep proof in evidence).
6. Audit: unchanged — settings POST already `backup.run`
   owner-side (`middleware.go:311`), proxy exemption
   (`:166`) covers the field for free. No new route ⇒ no new
   audit case, no ADR 0033 issue (payload in POST body).

Old-peer downgrade: pre-548 peer ignores the field; its GET
echo lacks `predeploy_backup` — UI maps absent ⇒ compose-only
(D.1) and its POST omits the field (full-config semantics:
absent = default). Safe direction (more snapshot, never less
than the editor's dispatch expects), documented like 543 §5.4.

## E. Slices

### 548 backend

Fence: `internal/backup/config.go`, `internal/backup/handler.go`,
`internal/api/types.go`, `internal/api/openapi.go`,
`web/src/api/types.ts` (gen), tests. NO `scheduler.go`/`jobs.go`/
`backup.go` edits.

Tests: defaults echo (absent file ⇒ `compose-only`; stored
`""` ⇒ `compose-only`); round-trip (POST full ⇒ GET full;
POST compose-only ⇒ file removed iff otherwise-defaults);
isDefaults matrix (`""`/`compose-only` default, other three
non-default); invalid enum 400 names `predeploy_backup`,
nothing written; futures absent-arm pin (§A gap: selected +
`FutureFiles:""` resolves include live-not-stored — one table
row in the existing resolution matrix). Layer1
`scripts/test.sh --fast` + `gen:check`.

### 549 designer

Fence: `web/src/components/ComposeEditor.tsx` (+test),
`StackBackups.tsx` (+test), `AddStackDialog.tsx` (+test).
Reuse `BackupDialog.tsx` copy fns; no client.ts change needed
(`backupSettings` exists) except none expected.

Editor: settings fetch on mount (peer-aware), dispatch per
§B.2/B.4, failure panel reuse, menu item §B.6, note §C,
537/CE copy in touched arms, ask preselect §B.3. Unit arms:
four dispatch values (URL-order assertions: automatic =
jobs POST → compose PUT → deploy, NO estimate call; ask =
estimate first), pw-unset degrade strip + no jobs POST,
menu override under `none` setting, note text per setting +
hidden read-only, settings-form radio round-trip +
pristine-on-radio-only-change, add-stack nondefault write
(mocked GET+POST per host) + default writes nothing +
write-failure detail line.

Screenshots (real browser, Tier-1 `refresh-ui`, BEFORE
baselines first per AGENTS §2): 1920/1280/412 —
`predeploy-549-after-note-{1920,1280,412}.png` (note visible:
footer group all widths; 412 proves BELOW editor in info
area), `predeploy-549-after-menu-1920.png` (override item),
`predeploy-549-after-settings-1920.png` (radio group),
`predeploy-549-after-addstack-1920.png`. Automatic-run and
failure states attempted live on a dummy; un-capturable
states omitted with OPEN note, never faked (531 §3.7 rule).

### 550 tester

Arms (dummy stack on dev, pw-set host; pw-unset via snake-a
summary-proven host or p2 if reachable):

- **T-A default automatic**: absent config stack, edit compose,
  Save & Deploy ⇒ NO dialog, files-only snapshot minted
  (list shows new row, restore-parts = files only / tag per
  532), deploy healthy, strip names files-only + snapshot id.
  Repeat on a `selected`-config stack ⇒ predeploy still
  captures by explicit `include_volumes:false` (config
  selection NOT applied).
- **T-B full setting**: set `full` via settings POST, edit,
  Save & Deploy ⇒ no dialog, full snapshot (volumes present).
- **T-C ask setting**: dialog opens, preselect =
  files-only arm (B.3), estimate line present; Continue ⇒
  sequence as 531.
- **T-D none setting**: direct save+deploy, zero backup jobs
  (list count unchanged), no strip.
- **T-E pw-unset degrade**: snake-a (or p2) stack editor,
  setting compose-only ⇒ no dialog, no job, deploy proceeds,
  strip = B.4.2 wording naming the host. (If no pw-unset
  stack is editor-reachable live: unit-arm + OPEN note.)
- **T-F menu override**: setting=none, ⋯ → "Full snapshot &
  Save & Deploy" ⇒ full snapshot minted, then save+deploy.
  Settings form: change ONLY predeploy radio ⇒ Save enables,
  POST carries it, GET echoes it, reload shows it.
- **T-G note placement**: screenshots 1920 (note under editor
  footer group) + 412 (note below Monaco in info area, NOT
  above editor; single `compose-backup-note` node —
  `querySelectorAll` count == 1 at both widths); read-only
  arm: note absent.
- **T-H creation**: AddStackDialog new dummy stack with
  `full` ⇒ config echo `predeploy_backup:"full"` on that
  host; second dummy with default ⇒ GET echoes
  `compose-only` AND no config file (or file without the
  field). Cleanup both.
- **T-I include-future live**: dummy with `selected` config
  (files=[compose.yaml], futures ABSENT in stored file —
  written via direct file or POST-omitted-fields), add a new
  stack file, run scheduled/check backup (config-sourced
  path) ⇒ manifest/list includes the new file. Legacy
  configs byte-identical: pre-548-shaped config file (no new
  fields) ⇒ GET echoes futures include + predeploy
  compose-only, scheduled run unchanged.

Gates: Layer1 FIRST `7 passed, 0 failed`; `gen:check` clean;
`scripts/dev check` fleet line quoted (10 fresh typical —
quote actual); fence start=end; cleanup disclosed
(dummies/configs removed, snapshot counts on real stacks
unchanged except disclosed dummy rows).

### 551 scribe

STATUS rows 547–551; AGENTS.md lingo subsection applied (537
§1 canonical text — scribe-owned per 537); HANDOVER rewrite;
memory log + index row (same commit); commits of the
548+549+550 diff (records separate); fleet line + estate
count; push PENDING operator word — NO push/tag/release.

## F. Fences / non-goals

- No scheduler, capture, restore, destination, or peer-defaults
  changes. No new routes, no new audit actions, no wire-format
  change beyond one additive settings field (no ADR, 543
  precedent; PM records the deviation-from-ADR-threshold
  reasoning here: peer-local intent file, backward-readable).
- No enforcement server-side: raw API deploys never snapshot
  (editor-path feature, stated B.4).
- BackupDialog manual picker, MigrateDialog chip, AdoptDialog:
  untouched.
- Tone: new user copy obeys 537 lingo (snapshot=row). Internal
  identifiers keep `backup` (testids/API fields unchanged
  except additive `predeploy_backup`).

## G. OPEN (carried, non-blocking)

- Effective-predeploy echo on pre-548 peers: UI absent-map
  (D.1) — covered by mixed-fleet degradation B.4.3; no live
  old-peer arm required (fleet refreshes uniformly Tier-1/2).
- Pw-unset live editor arm depends on a reachable pw-unset
  stack (T-E fallback stated).
- `full` predeploy on very large volumes takes as long as it
  takes (531 posture, running panel + Cancel) — no progress
  % (existing job model), cosmetic 412 footer wrap carried.
