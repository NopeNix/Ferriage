---
date: 2026-12-25
session: 492
slug: wp7-stack-backup-adopted
topics: [backup, restic, adopted, external-stacks]
status: frozen-by-planner-492 (STATUS rows govern after scribe)
parent: docs/work-packages/WP-7-stack-backup-spec.md (1023l, frozen — cited as WP7-BACKUP §x; this file AMENDS it, never edits it)
evidence: /tmp/wp7-evidence/stackbackup-adopted-planner/ (SUMMARY.md, raw/*.json|txt)
---

# WP-7 stack-backup ADOPTED (external-stack) arm — amendment spec (session 492 planner)

> Session-proof amendment for a fresh **D1 coder**. Read this file,
> then WP7-BACKUP §3.1/§3.2/§3.3/§3.6/§3.8 + §2.2/§2.6 adopted rows,
> then AGENTS.md §3. Slices A+B+C of the parent are shipped and
> verified (491 E2E proof, UI-1 signed off): today estimate/list
> answer `adopted:true` for external stacks and Run 409s adopted at
> `internal/backup/backup.go:595`. This amendment makes the
> **capture** arm real for readable external stacks *before* UI-2,
> so the Backups tab designs for real behaviour, and it specs —
> but does **not** build — restore-to-adopted pending the operator
> packet in §0/§6. No product code changed by this planner session.

---

## 0. Operator Packet (plain — the only part the operator must judge)

**Outcome you'll see (Slice D1, the part being built).** External
(externally-managed) stacks — the ones Ferriage found by their
Docker labels and did not create — become backup-able wherever
Ferriage can read their compose file on that host. In the Back up
dialog their rows stop being greyed-out "import it first" and
instead show a real size line (compose file size + volume names,
sizes "unknown" as today) and can be run like any other stack.
Their snapshots then appear as real rows in the per-stack backup
list (the future Backups tab). External stacks whose compose file
Ferriage cannot read on that host stay calmly un-backup-able with
the same honest words as today ("not present on this host" /
"present but can't be read"), already proven live for the
`api`/`svc16` shape.

**What D1 deliberately does not do: restore onto an external
stack.** Taking a backup is read-only and safe. Putting one back
means writing over files and data volumes in a place Ferriage
does not own — that is the pain/irreversible decision reserved
for you, in §6. Until you decide, Restore on an external stack
stays an honest refusal with a plain remedy ("backups can be
taken; restoring onto an external stack isn't supported yet —
import it into Ferriage first, then restore there"), and the
Backups tab (UI-2) will be designed around exactly that.

**Demo proof.** Tester slice records live on the dev host only:
a throwaway external stack Ferriage can read (compose file under
the peer's host bind, the `costs` shape) backs up with its volume
marker intact, the snapshot lists as real, a second run stores
~nothing new; the two already-unreadable dev stacks (`api`,
`svc16`) show the honest refusal verbatim; and a throwaway stack
readable only through the host-read channel backs up labelled
compose-only. No real operator stack is mutated.

**If it breaks.** A failed external backup says so per stack in
plain words (partial success labelled per stack, never blanket
green). Capture never writes to the checkout, never stops the
stack unless you ticked "pause while backing up", and a pause
that can't restart says "LEFT STOPPED — start it from the Stacks
page" (today's managed-stack honesty, reused). Nothing about
managed-stack backup/restore changes shape in D1.

**Tradeoff.** External backups capture the compose file plus
data volumes — *not* neighbouring checkout files (`.env`,
Dockerfiles, scripts). That matches what snapshot export/migrate
already capture for external stacks today, and it keeps secrets
handling unchanged. The cost: a restored compose file (when
restore comes) still expects your `.env` where it always was.
Backing up everything in the checkout folder is a bigger,
separate decision (out of scope, §3.5).

**My call (sustainable default).** Build capture-only D1 now
(§1, §3.1); restore stays honestly refused in D1; write-back
restore (§2 option i) is fully specced as conditional D2 but
built **only if you pick it in §6**, after UI-3. Restore-as-state
-import (option ii) I recommend against outright (§2).

**Reversible?** D1: yes, cheaply — no wire-format, payload, tag
or repo-layout change; behaviour widens only where a compose
file is readable. Reverting the slice restores today's 409.
D2 (if you choose it): designed with a safety snapshot first +
extract-before-stop (§2), so even a bad restore is undoable by
restoring the safety copy — but it writes to your checkout files,
which is why it is your call, not mine.

---

## 1. Capture arm (D1 — BUILD)

### 1.0 Measured ground truth this amendment stands on

Live classes measured this session on the dev peer (`:18080`,
reads only; evidence `raw/live-table.txt`, verbatim bodies in the
planner transcript/SUMMARY). 7 adopted stacks on the dev peer:

| stack | labelled compose | GET /compose class | writable | running | named volumes (daemon) |
|---|---|---|---|---|---|
| api | `/stacks/api/compose.yaml` | **409 not-present** | n/a | 1/1 | none |
| svc16 | `/stacks/svc16/compose.yaml` | **409 not-present** | n/a | 1/1 | none |
| costs | `/home/user/costs/docker-compose.yml` | 200 present-readable, 1205 B | true | 1/1 | `costs-db-data` 168.8 MB |
| deploy | `/home/user/Ferriage/deploy/docker-compose.yml` | 200, 6763 B | true | 2/2 | `ferriage_state` 329.8 MB |
| owui-tooling | `/home/user/workspace/owui-tooling/docker-compose.test.yml` | 200, 1506 B | true | 1/1 | `owui-tooling_owui_test_data` 1.175 GB |
| scripts | `/home/user/Ferriage/scripts/test-peers.yml` | 200, 7728 B on disk | true | 7/7 | `scripts_test-p{1..5}-{docker,sock,state}` |
| snake | `/home/user/Ferriage/scripts/snake-peers.yml` | 200, 4789 B on disk | true | 4/6 | `snake_snake-{a..d}-{docker,sock,state}` |

Verbatim (api; svc16 identical modulo name/path):
`stack "api" is adopted only (no Ferriage state dir) and its compose file /stacks/api/compose.yaml is not present on this host — the Ferriage peer on this host can't read it, so it can't edit, export or migrate the file from here. Normally external stacks migrate directly without importing first. Restore the file at that path, or paste the compose contents into the migrate dialog to migrate this stack from them. Services, logs and stats still work.`

Current adopted surfaces (all 7, measured): estimate 200
`{files_bytes:0, volumes:[], complete:false, adopted:true,
notes:["external stack — import into Ferriage to back up", …]}`;
list 200 `{snapshots:[], adopted:true}` with `status.snapshots`
forced to 0 (`ListForStack` adopted arm,
`internal/backup/backup.go:1369`).

**New finding — adopted snapshot-export drops volumes (do not
copy that shape).** `POST /stacks/costs/export` live-probed this
session (read-only): 200, manifest `files:["stack/compose.yaml"]`,
`total_bytes:1205`, stack `.export-adopted-costs` — **no entry
for `costs-db-data` (168.8 MB)**. Cause in code:
`exportAdopted` stages under `.export-adopted-<name>` and calls
`Export(…, tmpName, …)` (`internal/snapshot/handler.go:262-281`);
`Export` → `resolveVolumes(ctx, vols, tmpName)`
(`internal/snapshot/snapshot.go:264`) → `ListStackVolumes`
matches containers by `project == tmpName`
(`internal/snapshot/helper.go:65`) → empty; the
label/prefix scan (project==tmpName or prefix `tmpName+"_"`)
also misses. The ADR 0045 comment "volumes via daemon copy"
(`handler.go:145-151`) is therefore aspirational vs measured
behaviour. Migrate's `captureAdoptedLocal`
(`internal/migrate/adopted.go:24-55`) uses the same temp-name
shape — **coder: do not reuse either temp-name export path for
backup capture**; resolve volumes under the *real* stack name
(§1.2). Whether snapshot-export volume capture gets its own fix
is a separate WP (STOP-escalate note, §3.3) — D1 must not edit
`internal/snapshot`.

### 1.1 Staging shape (decision)

Adopted capture stages the **same ADR 0002/0011 payload** as
managed stacks, into the same temp tree restic backs up:

```
<tmp>/ferriage-backup-*/stack/compose.yaml     ← labelled compose bytes
<tmp>/ferriage-backup-*/volumes/<short>/…      ← daemon copy-out (if include_volumes)
```

- Compose bytes come from **one** classified read:
  `adopt.ReadLabelledComposeClassified(ctx, &stack, 0, newClient)`
  (`internal/adopt/labelled.go:81`) against the `adopt.Stack`
  returned by the existing `Manager.adoptedStack`
  (`backup.go:218`, Lister override in tests, daemon otherwise).
  Channels, in order (labelled.go doc): same-fs → `/host-root`
  suffix-strip → daemon `CopyFromContainer` per service
  container → `HostRead` (`docker run cat /:/host:ro`,
  `internal/adopt/hostread.go`). Cap: pass `0` — the helper
  defaults `<=0` to 64 MiB (`labelled.go:86`), the same value as
  snapshot's unexported `adoptedMaxBytes`
  (`internal/snapshot/handler.go:84`). No new constant, no
  export needed. (Note the editor read caps at 4 MiB —
  `internal/compose/compose.go:30` — the classified helper's
  64 MiB is the backup read's cap; a >4 MiB compose is captured
  but still not editor-writable, which only matters to D2.)
- Staged filename is **always `compose.yaml`** regardless of the
  labelled basename (`docker-compose.yml`, `test-peers.yml`, …),
  exactly as `exportAdopted` (`handler.go:271`) and migrate
  (`adopted.go:42`) do. Payload uniformity beats basename
  fidelity; D2 (§2) inherits this and §2.3 notes the rename duty.
- **Adjacent checkout files are NOT captured** — no `.env`, no
  Dockerfile, no `conf/`, nothing else in the compose dir.
  Evidence/precedent: snapshot adopted export captures compose
  only (§1.0 probe); migrate adopted capture compose only
  (`adopted.go`); `snapshot/plan.go:23-62` adopted plan is
  deliberately `files=[compose.yaml]`, volumes empty. Measured
  adjacency makes the point concrete: `costs/.env` (mode 600,
  secrets — contents never read this session),
  `owui-tooling/.env`, `deploy/Dockerfile*`+`entrypoint.sh`+
  `dev/` (evidence `raw/adjacent.txt`). Capturing the checkout
  tree would drag secrets + arbitrary operator files into every
  peer's restic repo with no defined bound. **Decision: compose
  bytes only.** The estimate note (§1.4) says so plainly.
  Bind-mount *content* capture is OUT (§3.5) — bind mounts are
  host paths, not volumes; they are neither captured nor listed.
- Capture is **read-only against the checkout**: no temp file,
  no `.ferriage-bak`, no probe file in the operator's dir on the
  capture path. (Contrast in-place *edit* in
  `internal/compose/compose.go:547`, which writes `.tmp`+
  rename+`.ferriage-bak` — that discipline belongs to D2/write
  surfaces, not capture.)

### 1.2 Volumes (decision — same semantics, real name)

`include_volumes` means exactly what WP7-BACKUP §3.2 decided,
for both origins:

- `nil`/true → capture every volume `resolveBackupVolumes`
  (`backup.go:358`) resolves **under the real stack name**:
  `ListStackVolumes` container-mounts primary (bare
  `docker volume create` volumes carry no label), label/prefix
  scan fallback for stopped stacks. This function is already
  origin-independent — it keys on daemon project labels/mounts,
  never on the state dir. The **name bug to avoid** is §1.0's:
  resolving under any temp-dir name silently returns nothing.
  Short archive name = full minus `<stack>_` prefix when present
  (existing rule; note measured hyphen case: `costs-db-data`
  has no `costs_` prefix, so its short name stays
  `costs-db-data` — correct and archive-safe).
- `false` → files-only payload (no `volumes/` entries), restore
  detectability unchanged (WP7-BACKUP §3.2/§3.3.4).
- Un-archive-safe names skipped as today (`captureTree`
  discipline); a volume copy-out failure fails the run honestly
  (named volume, stack untouched unless stop was requested —
  §1.3 honesty applies verbatim).
- Implementation shape (coder latitude inside the fence):
  teach `captureTree` (`backup.go:309`) an adopted variant or
  add `captureAdoptedTree` beside it — either way the staged
  tree, volume loop and error strings stay identical. Do **not**
  materialise a fake state dir to reuse the state path (that is
  option ii's confusion leaking into capture; temporary hidden
  dirs under the state dir are the snapshot-export shape §1.0
  warns about — the payload must not depend on them).

### 1.3 Run path + `stop_during_backup` for adopted (decision)

`Manager.RunOpts` (`backup.go:589`) guard today (595):
state-dir missing + `isAdopted` → `conflict(state.ErrAdopted(stack))`.
D1 replaces that single branch:

```
state dir present                      → today's path, byte-identical
adoptedStack found, ComposeFile == ""  → 409 ErrAdopted verbatim (backup.go:596 today)
adoptedStack found, classified miss    → 409 ErrAdoptedUnreachableReason(name, path, miss.String())
                                          (internal/state/stacks.go:141 — reuse, do not reword)
adoptedStack found, readable           → adopted capture (§1.1/§1.2), same pw/repo/retention order
neither                                → 404 "stack not found" (today)
```

Order preserved: classification **before** password check (as
today), so an unreadable external stack answers its 409 even on
a password-less peer, and a readable one on a password-less
peer answers the existing 409 unconfigured. Tags unchanged:
`ferriage,stack,stack=<name>` (+ `opts.ExtraTags`, unused by D1
capture; D2's safety snapshot reuses it). **No origin tag** —
decided: adding `origin=adopted` would change repo content for
zero query benefit (list/estimate derive origin live from
state-dir absence, below), and a stack later adopt-state'd
keeps its snapshots valid under the same `stack=` tag. Old
peers listing the repo are unaffected either way.

**Stop/restart.** Today the seam is state-dir-only
(`handler.go:80-103` `mgr()` StopFn →
`deploy.Stop(ctx, filepath.Join(sd, s), …)`). For adopted, D1
wires the checkout-aware twins already exported by
`internal/deploy`: `deploy.StopProject(ctx, project, file, dir, cfg)`
(`deploy.go:438`) and `deploy.DeployProject(ctx, project, file, dir, cfg)`
(`deploy.go:180`), where `project = stack`, `file = basename(labelled
compose)`, `dir =` peer-visible checkout dir resolved the
`adoptedDir` way (`internal/deploy/handler.go:124-161`:
WorkingDir/ComposeFile dir, same-fs then `adopt.HostRootPath`
variants — **read that function; mirror its candidate order in
backup via a small local resolver over `adopt.Stack`, since
`adoptedDir` is unexported handler code and `internal/deploy`
is read-only reuse in this fence**). Rules:

- `stop_during_backup=true` + adopted + checkout dir **not**
  peer-visible (daemon-copy/HostRead-readable only, or dir
  vanished) → abort *before* capture, stack untouched, error:
  `backup: stop stack before backup: external stack "<name>" checkout <path> is not reachable from this peer, so it cannot be paused; stack untouched` (phase `stop`). Never fall back to daemon-direct stop in D1 — the daemon-direct lifecycle (`handler.go:239` `lifecycleDirect`) is unexported deploy-handler behaviour; needing it = STOP-escalate (§3.3).
- Checkout resolvable → stop via StopProject (compose stop +
  orphan remainder, `deploy.go:438ff`); capture while stopped;
  restart via DeployProject **only if it was running before**
  (`wasRunningBefore`, `backup.go:254`-area: `adoptedStack`
  RunningCount — already origin-correct). Failure honesty reuses
  `restartOrLeftStopped` **verbatim**, including
  `; stack LEFT STOPPED — start it from the Stacks page`. A
  stack that was stopped before is never started.
- Multi-file labels (`deploy` carries 4 config files; read
  order takes the first, `adopt.go:firstConfigFile`): stop/
  deploy with the first file only, matching `adoptedDir`/
  `composeBase` precedent (`handler.go:163`). Documented
  limitation; overlays are OUT (§3.5).
- The handler seam: extend `LifecycleFunc` use so the funcs
  resolve origin themselves (state dir present → today's
  `deploy.Stop/Deploy`; else checkout StopProject/
  DeployProject). Tests fake the seam as today — D1 unit tests
  assert the adopted stop pair is *not called* on the
  unreachable-checkout abort, and *is* called with
  (project, file, dir) on the reachable arm.

### 1.4 Estimate upgrade (decision)

`Manager.Estimate` (`backup.go:1393`) adopted arm today returns
early: files 0, volumes `[]`, note "external stack — import into
Ferriage to back up". D1 replaces the early return with a real
adopted arm. The endpoint never errors for unreadable adopted
(dialog must open — WP7-BACKUP §3.1); only a missing
non-adopted stack is 404 (today).

| case | files_bytes | volumes | complete | notes (exact new strings) |
|---|---|---|---|---|
| readable (any channel) | **byte length of the compose bytes** (one classified read, capped as §1.1) | `resolveBackupVolumes` rows under real name, `bytes:0` (unknown, §2.8 honesty — no new size source) | false whenever volumes included-and-resolved or volumes bytes unknown; true only if files measured ∧ (volumes excluded ∨ none resolved) — same rule as state arm | `external stack — compose file read from <label path> on this host; other checkout files (such as .env) are not backed up` + existing `volume sizes are not measurable without copying — shown as unknown` when volumes present |
| unreadable, miss=`not-present` | 0 | `[]` (do not resolve — a volumes-only estimate would imply a runnable backup D1 refuses, §1.3) | false | `external stack — its compose file <path> is not present on this host, so it cannot be backed up from here until the file is restored at that path` |
| unreadable, miss=`not-accessible` | 0 | `[]` | false | `external stack — its compose file <path> is present on this host but this peer cannot read it, so it cannot be backed up from here until its permissions are fixed` |
| unreadable, miss=unknown | 0 | `[]` | false | `external stack — its compose file <path> cannot be reached from this peer, so it cannot be backed up from here` |
| no label (`ComposeFile==""`) | 0 | `[]` | false | `external stack — import into Ferriage to back up` (today's note, retained for this sub-case only) |

Notes reuse the **482 class vocabulary verbatim** at the clause
level (`is not present on this host` / `is present on this host
but` / `can't be reached` — `ErrAdoptedUnreachableReason`,
`stacks.go:141ff`; UI classifier `web/src/lib/adoptedCompose.ts:28`
keys on the same clauses). Snapshot facts (`has_snapshots`,
`snapshot_count`, one `restic stats` for `last_total_bytes`,
8s-bounded) run for adopted **exactly as for state** after the
class read — today they are skipped by the early return; D1
must not skip them (a readable adopted stack with snapshots
shows "Last whole-stack size …" per WP7-BACKUP §3.1 wording).
`password_set` note appends as today when unset.
`total_bytes` = known-parts sum (files only); UI renders
"unknown" for volumes, never 0-as-data (existing dialog rule).

**No new wire fields in D1.** `adopted:true` + `files_bytes>0`
⇒ readable; `adopted:true` + `files_bytes==0` + class note ⇒
not runnable. (Edge: a readable *empty* compose file measures
0 — it is not a deployable compose file; treating it as
not-runnable is correct, and Run would stage it only to fail
health/render downstream. Documented, accepted.) If the coder
finds a ≥1 case this cannot express, additive omitempty field +
`npm run gen` is the fenced remedy (§3.2), never a silent shape
change.

### 1.5 List upgrade (decision)

`ListForStack` (`backup.go:1369`) adopted arm today blanks
snapshots and forces `status.snapshots=0`. D1: an adopted stack
answers **status verbatim (owner truth) + snapshots filtered by
`stack=<name>` tag** — identical filtering to the state arm —
with `adopted:true` retained. Before any adopted capture this
returns `[]` (measured today); after D1 captures it returns the
real rows, which is the entire point for UI-2's Backups tab.
`status.snapshots` becomes the repo-wide count (as on state
rows) — the forced-zero was honesty theatre for the empty era;
UI-2 keys "no backups yet" off the filtered list length, not
the status count (WP7-BACKUP §3.8 repo-uninitialized row says
the same).

### 1.6 Jobs + node scope (decisions)

- **Jobs:** `kind=backup` needs no job-layer change — `runJob`
  (`jobs.go`) calls `RunOpts`, which now admits readable
  adopted. `kind=restore` on adopted: refused in D1 at the
  Manager layer (§2.4), job settles `failed` with the refusal
  error; one-active-per-stack, cancel, settle-prune unchanged.
- **Node scope `Run("")`: adopted EXCLUDED.** Node capture
  walks state dirs only (`backup.go` node arm, "never
  .ferriage/"); D1 does not add adopted stacks to it. Rationale:
  (a) a node snapshot's restore-onto-fresh-host story assumes
  state-dir payloads — compose-only external payloads restore
  to *somewhere*, and that somewhere is exactly the undecided
  §2 question; (b) one unreadable external stack would poison
  (or be silently skipped by) every node run; (c) per-stack
  capture already covers the operator journey. Node result
  shape/detail unchanged; adopted stacks are backed up per
  stack. Revisit only via its own packet post-D2.

---

## 2. Restore-to-adopted — analysis + recommendation (D2 is CONDITIONAL)

**Recommendation: option (iii) backup-only v1. Build D1 (§1);
keep restore honestly refused (§2.4); spec write-back (i) as
conditional D2 (§2.1) to build only on the operator's §6 pick,
after UI-3. Option (ii) is recommended against.** Evidence
first, per option.

Shared facts (measured): restore-overwrite today
(`restoreOverwrite`, `backup.go:957`) order is safety capture →
stop (`backup.go:992`) → **extract payload** (`backup.go:1001`,
"a restic failure here leaves the (stopped) stack's files
intact") → rename-aside → volumes → health deploy. 491's bogus-
restore lesson (tester summary a4ii): stop precedes extract, so
a dead snapshot id left the stack **stopped** (files intact,
marker unchanged, healed by manual start). Current code
mitigates file damage, not the stop. Any adopted restore design
must extract-and-validate **before** stop (§2.1 order) — this
is a required deviation from today's managed order, specced for
D2 explicitly.

### 2.1 Option (i): write-back overwrite (conditional D2 design)

Flow: resolve target (step-0 tag rules, WP7-BACKUP §3.3) →
**extract to tmp + validate** (payload found, `stack/compose.yaml`
present and non-empty; render check optional) → safety capture
via the D1 adopted arm (extra tag `pre-restore`) → **writable
preflight** (below) → stop checkout (StopProject) → atomic
compose replace at the labelled path → volumes replace
(blobset discipline: remove→create→populate, payload volumes
only; live volumes not in snapshot left + warned) → health
deploy from checkout (DeployProject). Phases reuse B's
vocabulary verbatim (`safety|stop|files|volumes|deploy|done`,
`Result.Phase/SafetySnapshot/StagedKept`); abort-after-stop
wording keeps "stack stopped" honesty. `.ferriage-bak` beside
the checkout file: the safety snapshot supersedes it — decision
for D2 coder: **do not write `.ferriage-bak`** (an operator dir
acquires Ferriage litter on every restore; the safety snapshot
in-repo is the recovery path, and restoring *it* is itself a
write-back). If PM wants the editor precedent kept, that is a
one-line D2 delta — flagged, not defaulted.

**Write channel per read-class (the crux).** There is exactly
one write mechanism available, and it is the ADR 0045 editor's:
same-fs file, or `/host-root` mount, probe = file writable +
parent dir writable (rename needs dir write; tmp+rename
preserving mode — `internal/compose/compose.go:285`
`writablePath`, `:347` `writableFile`, `:547ff` servePut). There
is **no daemon write channel**: `CopyFromContainer` is
copy-*out*; daemon copy-in exists only into a container's own
filesystem (exec+tar), and writing the compose path *inside a
service container* does not write the host checkout (unless
that path is itself a bind mount of the checkout — then it is
the same-fs case again). `HostRead` is `cat` from a `:ro`
mount; no HostWrite exists in `internal/adopt` (read-only
package by design). Therefore:

| read-class (capture) | write-back possible? |
|---|---|
| same-fs readable | yes iff file+dir writable by peer uid (probe) |
| /host-root readable | yes iff mount is rw **and** file+dir writable through it (measured dev: `/home/user→/host-root` appears RW in inspect, peer uid=0, all 5 readable stacks report `writable:true` — but ADR 0045 records the *shipped* mount as `:ro`; per-peer reality varies and must be probed, never assumed) |
| daemon-copy readable | **no** — honest refusal naming the missing write channel |
| HostRead readable | **no** — same |

481 trap (root peer): permission-based unreadable/unwritable
fixtures are meaningless against a uid=0 peer — D2 tester arms
must use channel absence (daemon-copy-only / HostRead-only /
`:ro` mount), not chmod, on a root peer.

**External-manager conflict (Portainer).** No detection exists:
`adopt.Stack` carries only compose labels
(`com.docker.compose.project/.service/.config_files/.working_dir`);
nothing in the codebase distinguishes a Portainer-managed stack
(grep: no Portainer handling anywhere in product code). A
Portainer stack's compose lives in Portainer's own store; our
containers carry compose labels, so such a stack *looks*
adopted. Writing the checkout file under it risks a fight:
Portainer redeploys its stored model over ours (or refuses, or
duplicates). Detectable-via-labels is **unproven** — D2 candidly
budgets a label survey arm before any Portainer claim, and
until then write-back copy must name the risk ("if another tool
manages this stack (e.g. Portainer), it may overwrite this
restore"). Detection work is OUT of D1 (§3.5); in D2 it is a
survey, not a build assumption.

**Failure-mode table — option (i):**

| failure | state left | honesty |
|---|---|---|
| extract/validate fails | stack **still running** (extract precedes stop in D2) | phase `files`, nothing touched |
| safety capture fails | untouched, running | phase `safety` |
| writable preflight fails (after safety) | untouched, running; safety snapshot exists | phase `files`, names path + "not writable from this peer" |
| stop fails | safety exists, stack as-was | phase `stop` (today's wording) |
| compose write fails mid-rename (tmp written, rename fails / cross-device tmp) | original intact (tmp+rename is atomic same-dir; tmp must live **in the checkout dir**, never /tmp — EXDEV otherwise) | phase `files`, tmp cleaned, stack stopped, safety named |
| compose replaced, volume replace fails | **new compose + old/partial volumes, stopped** — the asymmetric case | phase `volumes`, named volume, safety + "restore the safety snapshot" recovery; no auto-rollback (WP7-BACKUP §3.3.4 reasoning) |
| volumes replaced, deploy unhealthy | replaced state kept (that IS the restore) | phase `deploy`, `Healthy:false` (today's shape) |
| checkout path deleted since backup | preflight stat fails → refused **before** stop | phase `files` preflight, "compose file <path> no longer exists" |
| permission denied mid-restore (dir becomes ro) | covered by compose/volume rows above + preflight probe re-checked at write time (TOCTOU, editor precedent `writablePath` re-check) | verbatim error in Detail |

Residual risk stated plainly: between compose-replace and
deploy, another manager (Portainer/human `git pull` in the
checkout) can change the file under us. No locking exists or is
proposed; the safety snapshot + phase honesty are the mitigation.

### 2.2 Option (ii): restore-as-state-import — recommended AGAINST

Mechanics: install payload into `<stateDir>/<name>/` (today's
fresh-install `installStack`), creating Ferriage state where
none existed. Honest consequences, each disqualifying alone:

- **Origin flip + two owners.** `state.Origin`
  (`internal/state/stacks.go:105ff`) flips to `state` the moment
  `compose.yaml` exists under the state dir. The original
  checkout still exists with running containers carrying the
  same project labels. Ferriage now manages via its copy;
  the operator's edits to the checkout silently stop applying;
  sync propagates the state copy mesh-wide. `adopt, don't
  rewrite` (AGENTS §3) inverted: Ferriage has forked the stack.
- **Name/volume collisions with live containers.** Fresh-install
  refuses existing volumes (`installStack`); overwrite would
  `VolumeRemove(force)` volumes the still-running external
  containers mount — data destruction under a running MariaDB
  (`costs` shape) unless stopped first, and stopping via the
  checkout then deploying from state means compose recreates
  containers from a *different* working dir (bind mounts,
  `.env` interpolation, relative paths all silently re-point —
  `costs` compose interpolates from its checkout `.env`, which
  D1 does not capture, §1.1). The restore would "succeed" into
  a differently-wired stack.
- It is adopt-state + import fused, with neither dialog's
  warnings. If an operator wants state ownership, the existing
  explicit paths (adopt-state, then managed restore) already do
  it with informed consent. Option (ii) adds no capability —
  only confusion. **Rejected.**

### 2.3 Option (iii): backup-only v1 (RECOMMENDED, = D1)

Capture/list/estimate/jobs-backup real (§1); restore refused
honestly (§2.4) with remedy. UI-2's Backups tab then designs
against real list behaviour (rows exist, sizes/tag honesty,
`pre-restore` badge n/a) with Restore disabled-with-reason for
adopted — and if the operator later picks (i), D2 flips exactly
that button + §2.1 flow, nothing in UI-2's list needs redesign.
Failure modes under (iii) are only capture failures (§1.3
honesty) — no write-back partial states exist to tabulate.
Cost, stated honestly: an operator with a broken external stack
still hand-restores (checkout from git/backup media) or
adopt-states first. That is today's remedy, now with backups
existing to restore *from* once imported/migrated.

### 2.4 D1 restore refusal (BUILD — exact behaviour)

Any restore naming an adopted stack (state dir absent +
`adoptedStack` found) is refused **before** safety/stop/extract,
in both sync (`POST /backup/restore`, incl. `overwrite:true`)
and job (`kind=restore`) paths, and for the fresh-install path
too (installing a state dir under a live external name is
option ii by stealth, §2.2):

- HTTP **409** body (string-only contract, keeps the
  classifier's `is adopted only` substring):
  `stack "<name>" is adopted only (no Ferriage state dir) — backups can be taken from this external stack, but restoring onto it is not supported yet. Import it into Ferriage first (POST /stacks/<name>/adopt-state) or migrate it, then restore there. Its snapshots are listed at GET /stacks/<name>/backups.`
- Job path: settle `failed`, error = same string; no phase
  progression, no safety snapshot taken (a safety capture for a
  refused restore would be a backup the operator didn't ask
  for — and under (iii) they can run one explicitly).
- Audit: existing path classifications already record the
  attempt (`backup.restore` sync by path; job start by kind —
  `internal/audit/middleware.go:240ff/:286ff`). No new action.
- Managed restore untouched byte-for-byte, including today's
  stop-before-extract order (the extract-first reorder is a D2
  adopted-arm requirement, §2.1; touching managed order is OUT
  of D1 — if the coder wants it, STOP-escalate as its own arm).

### 2.5 ADR verdict (ruled explicitly)

**D1: no ADR.** Additive on existing endpoints; restic payload
(`stack/compose.yaml`+`volumes/`), tags, repo layout, snapshot
format, sync format all unchanged; 409 strings reuse ADR 0045/
482 contracts (`ErrAdopted*`); precedents: ADR 0045 (adopted
export/edit read-order), WP7-BACKUP §3.7 (409a additive verdict),
snapshot-parity NO-ADR ruling (session 317, code aligned to
documented contract). **D2 (if (i) chosen): ADR required** —
write-back *bulk* restore (compose+volumes over an externally
owned checkout, incl. manager-conflict stance) extends ADR
0045's single-file editor write into destructive-restore
territory; that extension gets its own ADR in the D2 slice, not
a silent fence note. Option (ii) would likewise have required
one (origin-semantics change) — moot, rejected.

---

## 3. Slice shape, fence, gates

### 3.1 Slices (decision: split D1 now, D2 conditional)

| Slice | Fence (may touch) | Must achieve | Gates |
|---|---|---|---|
| **D1 backend-D1 (capture)** | `internal/backup/{backup,handler,jobs}.go` + **new** `internal/backup/adopted_test.go` (or additions to slice tests); `internal/api/{types,openapi}.go` **only if** §1.4's no-new-fields assumption breaks (additive omitempty + `npm run gen` same commit); audit classification **only if** a route shape surprises (none expected — no new routes) | §1.1–§1.6: classified-read capture under real name, volumes, estimate/list upgrades, stop seam for adopted, restore refusal §2.4, jobs backup-kind admitted | Layer1 **7/0 first-run quoted**; gen:check clean if types touched (run regardless); unit tests §3.4; `scripts/dev refresh-go` + `dev check` hashes |
| **UI-1.5 dialog follow-up** (may precede or follow UI-2; PM sequences) | `web/src/components/BackupDialog.tsx` (+test), `web/src/lib/adoptedCompose.ts` only if a copy fn is needed, baselines | §5 dialog deltas: runnable-when-readable | Layer1 7/0; PNG 1920/1280/412 + operator sign-off (AGENTS §2) |
| **D2 backend-D2 (write-back) — CONDITIONAL on §6 pick (i)** | D1 fence + (only with PM widening) one exported writable-path helper reused from compose/adopt instead of duplication; **new ADR** (§2.5) | §2.1 flow incl. extract-before-stop for adopted, preflight, phases | as D1 + §2.1 failure arms live; operator packet re-confirmed |

One coder slice for D1 (capture+estimate+list+refusal share
`RunOpts`/`Estimate`/`ListForStack` surgery — splitting would
touch the same guards twice, WP7-BACKUP §3.6 amendment (i)
reasoning verbatim).

### 3.2 Tester arms (dev host only; tester owns live legs)

Password: dev peer already `password_set:true` (measured; 491
provisioned + left real backups). Tester uses it **read-carefully**:
arms that run backups create real snapshots on the dev peer —
throwaway stacks only for anything mutated.

1. **Readable+writable, volumes (costs-shape, throwaway):**
   host checkout under `/home/user` (peer `/host-root` rw
   channel): compose (alpine sleep + named volume with marker
   file) → estimate asserts files_bytes == compose byte len,
   volumes row present bytes-unknown, complete:false → backup
   job (include_volumes) done → list shows snapshot
   `adopted:true` → second run data_added ~small. THEN mutate
   marker; **restore attempt → 409 §2.4 verbatim, marker still
   mutated, stack still running** (refusal-before-touch proof).
   Cleanup: down throwaway, remove checkout + volume.
   (Using real `costs` itself for a capture-only arm is
   acceptable to PM if fixture time bites — capture is
   read-only vs the stack; mutation arms stay throwaway.)
2. **Readable via HostRead only (outside /home/user):**
   checkout under `/tmp/wp7ad/` (not under the `/home/user→/host-root`
   mount): `writable:false` on GET compose (channel proof);
   estimate readable; backup (files+volumes) done; restore →
   409 §2.4. This arm proves capture does not depend on the
   write channel existing.
3. **Not-present (live, no fixture):** `api` + `svc16` verbatim
   §1.0: estimate files 0 + not-present note; backup job → 409
   `ErrAdoptedUnreachableReason…not present…` byte-equal to the
   GET compose body measured in §1.0; list `adopted:true`, `[]`.
4. **Not-accessible:** **unit-only, labelled honestly** (482/
   483 precedent): fake classified miss via Lister override.
   Live chmod arm is invalid against the uid=0 dev peer (481
   trap) — tester must say so, not fake it. (Hand-labelled
   container trick does not help: HostRead cat runs as root.)
5. **Stop arm:** readable throwaway (arm 1 fixture) running +
   `stop_during_backup:true` → done, stack running after
   (DeployProject restart); stopped-before stack + stop option
   → still stopped after. Unreachable-checkout stop abort is
   unit-only (arm 2 with pause ticked → §1.3 error, stack
   untouched — actually live-provable on arm 2: assert error
   string + still running).
6. **p1/491 regression:** state-stack marker round-trip still
   passes (managed path byte-identical); p2 password-unset
   adopted estimate shows readable-class + password note, run
   409 unconfigured. One-audit-entry inherited from slice C —
   re-assert owner-side `backup.run` count increments exactly
   once per adopted job (proxy forward adds none).

### 3.3 STOP-escalate notes (fence integrity)

STOP and escalate to PM if any of these prove necessary — each
is a fence widening needing explicit ruling, not coder latitude:
(a) editing `internal/adopt`, `internal/compose`,
`internal/deploy` (incl. exporting `writablePath`/`adoptedDir`),
or `internal/snapshot` (incl. the §1.0 temp-name volume bug —
its own WP; the classified-read cap needs no export, §1.1);
(b) daemon-direct stop (`lifecycleDirect`) needed for the stop
arm; (c) managed restore order (§2.4) needs touching;
(d) adjacent-file capture or `.env` handling changes (§3.5).

### 3.4 Unit tests (fake backend/Lister — D1 gate, all required)

files-only adopted capture (no `volumes/` staged); volumes
capture resolves under **real** name (fixture volumes labelled
project=`<stack>`, assert staged short names — the §1.0
regression pin); unreadable ×3 classes → estimate notes +
Run 409 byte-equal `ErrAdoptedUnreachableReason`; no-label →
409 `ErrAdopted` verbatim; readable+pw-unset → 409
unconfigured; stop-unreachable abort (seam not called, stack
untouched wording); stop-reachable pair called with
(project,file,dir) + wasRunning false→no start; restore refusal
×{sync overwrite, sync fresh, job} asserting no safety/stop
calls; list returns tagged rows for adopted (fixture repo);
estimate stats path for adopted (`last_total_bytes` populated);
node-scope excludes adopted (fixture: node run stages state
stacks only). Existing backup suites (slicea/b/c, fix490) stay
green untouched in intent.

### 3.5 Explicit OUT (do not add)

Bind-mount content capture; adjacent checkout files (incl.
`.env` secrets — handling unchanged: not captured, not listed);
Portainer/coexistence detection (survey is D2-only, §2.1);
checkout-tree capture; overlay/multi-file compose resolution
beyond first-file precedent; node-scope adopted inclusion;
managed restore reorder; snapshot-export §1.0 bug fix (separate
WP); scheduling; repo replication; any wire/payload/tag format
change; PROD hosts (AGENTS §5/§6 — dev only, no push/tag/release);
restore-to-other-peer (migrate, ADR 0025).

---

## 4. Acceptance summary (D1)

`scripts/test.sh --fast` → `7 passed, 0 failed` first-run quoted;
gen:check clean; §3.4 units green; §3.2 live arms 1/2/3/5/6 PASS
with verbatim bodies captured (arm 4 unit-labelled); managed
regression (491 arms) unaffected; `git status --short` shows
only §3.1 D1 fence files. Scribe/STATUS/HANDOVER close-out is
not this slice's to write.

---

## 5. UI impact notes (for UI-1.5 dialog follow-up + UI-2 Backups tab)

Grounded in shipped UI-1 (`BackupDialog.tsx`): `isAdopted`
(`:174`) today disables every adopted row with
`BACKUP_ADOPTED_COPY` ("This stack is external — import it into
Ferriage first, then it can be backed up."). D1 changes the
*backend truth* under three UI states; the dialog must key off
the estimate, not origin alone:

| state | dialog row | copy |
|---|---|---|
| adopted + readable (`adopted:true`, files_bytes>0) | **runnable** (badge stays `external`); estimate lines like managed (files = compose bytes, volume rows name+unknown); stop chip enabled (backend aborts honestly if checkout unpauseable — row shows that error verbatim) | no amber block; estimate note line carries §1.4 readable note verbatim (no new strings in TS) |
| adopted + unreadable | disabled, amber panel (existing classes) | class copy from estimate note (§1.4 strings) via `classifyAdoptedComposeError` (`adoptedCompose.ts:28`) where the 409 token is present; estimate-note forms are plain text — render note verbatim, do not re-derive clauses client-side |
| adopted + no password | disabled (existing noPassword path; note: today `noPassword` excludes adopted — D1 removes that exclusion so readable-adopted+pw-off shows the password panel, unreadable shows class panel first) | existing `backupNoPasswordCopy` verbatim |

`runnable()` becomes: `!noPassword && !(adopted && files_bytes==0
&& estimate settled) && phase!=='running'` — with the settled-
loading guard (never fire on an unmeasured row; today adopted
short-circuits because origin is known synchronously — D1 rows
must wait for their estimate, states already carry
`estimating`).

**Backups tab (UI-2) inputs from this spec (parent §3.6 UI-2 row
stands, with these adopted deltas):** adopted ⇒ **real panel,
not the calm unavailable panel** parent §3.8 specced for the
409 era: snapshot rows from §1.5 list (short id, time, tags,
size-or-unknown); unreadable-adopted ⇒ rows may still exist
(captured when readable earlier) — show them, Back up button
disabled with §1.4 note. Restore per row under recommendation
(iii): button **disabled with remedy copy** — title/tooltip +
inline note: "Restoring onto an external stack isn't supported
yet — import it into Ferriage first, then restore there. (A
safety copy is saved automatically when restoring managed
stacks.)" No ConfirmDestructive for adopted in UI-2 under
(iii). If the operator picks (i) in §6 *before* UI-2 is built,
UI-2 instead enables Restore → ConfirmDestructive consequences
name the checkout path + volume names + §2.1 manager-conflict
line; PM re-issues that copy set then — do not build both.

---

## 6. Operator decision packet — RESTORE (closing; the pain/irreversible call)

Plain version, for your answer in chat. **D1 (backup-able
external stacks) proceeds either way** — it only reads.
Restoring *onto* an external stack is the decision:

**Option (i) — Ferriage writes it back.** Restoring an external
stack overwrites its compose file at its real path on that host
(only where Ferriage provably can write — same-filesystem or a
read-write host mount; elsewhere it refuses and says why), and
replaces its data volumes, after a safety backup and with the
stack paused. *You'll see:* restore works on external stacks
you own outright. *If it breaks:* a safety copy exists first and
the restore names the exact phase it stopped at; worst case is
"new compose file, old data, stack paused, safety copy named" —
recoverable in one more restore. *Risk named:* if another tool
(Portainer) also manages that stack, the two can fight over the
file; we cannot reliably detect that today. *Reversible:* the
safety copy makes it undoable.

**Option (ii) — restore becomes a Ferriage copy.** Restoring
creates Ferriage's own managed copy alongside your external
stack. *You'll see:* two definitions of one stack; your edits
to your file stop mattering; its data volumes risk being
replaced under still-running containers. **I recommend against
this** — it turns "yours" into "ours, diverged".

**Option (iii) — backups only, for now (my recommendation).**
External stacks get real backups today; restore stays a calm
refusal with instructions (import into Ferriage first, then
restore there — where today's safety-copy restore already
works). *You'll see:* snapshots listed on the Backups tab,
Restore button explaining itself. *Tradeoff:* hand-restoring a
broken external stack remains manual until/unless you pick (i)
later — the decision can be revisited after UI-3 with the
Backups tab in front of you.

**My call:** (iii) now, revisit (i) after UI-3. Pick (i), (ii)
or (iii) — or veto D1's capture scope — in plain words; D2 is
built only on an explicit (i).
