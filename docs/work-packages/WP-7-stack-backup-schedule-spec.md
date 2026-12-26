---
date: 2026-12-26
session: 509
slug: stack-backup-schedule
topics: [backup, retention, schedule, scope, prune, planner]
---

# WP-7 — Stack-backup RETENTION + SCHEDULE + SCOPE amendment (session 509, PLANNER spec)

> **Status: PLANNER DRAFT — not yet operator-approved.** Frozen on PM
> sign-off. Operator requirements 2026-12-25 (§0). Parent specs (all
> shipped+verified, read in full where cited):
> `WP-7-stack-backup-spec.md` §§2.2/2.8/3.3/3.4 (§3.3 lines 593–671,
> §3.4 lines 672ff), `WP-7-stack-backup-destination-spec.md` §1.3–§1.4
> (lines 260–317) + ADR 0057, `WP-7-stack-backup-adopted-spec.md` §1.5–§1.6
> (lines 340–372), ADR 0056 (adopted write-back), ADR 0011 (restic
> engine). Evidence: `/tmp/wp7-evidence/stackbackup-schedule-planner/`
> (`SUMMARY.md`, `restic-grouping.log`, `forget-dryrun.log`,
> `service-mounts.log`, `service-mounts2.log`, `syncwalk-mainloops.txt`,
> `dev-snaps.json`, …). Measured on the dev host 2026-12-26 (reads +
> `--dry-run` only; no prune ran against any real repo; no password
> value was printed — only env *names*).
>
> **Dashboard note (binding):** Dash1 data shipped; the Dash2 page
> redesign is **pending operator sign-off**. Nothing in this amendment
> edits the Backups dashboard page; the new settings UI lives only on
> the per-stack Backups tab and must compose with both the signed tab
> (UI-2 redo, 502) and the pending Dash2 page (§5, S4).

---

## 0. Operator packet (PM v2 plain-English gate — read this first)

**What you asked for (2026-12-25), in your words' sense:** (1) fix the
retention prune so it actually prunes; (2) let you set retention and a
schedule *inside each stack's Backups tab*, for the whole stack or for
single containers, and choose what gets backed up.

**What you'll get (the outcome):**

- The Backups tab of every stack gains a **"Backup settings (on this
  host)"** section: *Keep last N snapshots* (a number), *Back up
  automatically* (on/off + when: "every day at 2:30 AM" or "every
  12 hours"), *What to back up* (whole stack, or tick specific
  containers), plus the existing data-volumes toggle context. Settings
  are saved per stack, on the host that owns the stack.
- **Pruning starts working.** Today keep-last prunes almost nothing
  (§2 proof: 28 dev snapshots in 28 one-snapshot groups, so "keep
  last 7" keeps everything). After the fix, each stack's lane keeps
  exactly its last N.
- Scheduled backups run by themselves on the owning host, through the
  same background-job machinery as the Back Up button (one at a time,
  visible in the tab, same success/failure honesty). No new backend,
  no new password handling.

**Demo proof (what the tester will show you live, §5):**

1. Create throwaway snapshots past the limit on a test stack → the
   oldest really disappear (list count drops, storage freed), while
   other stacks' snapshots are untouched.
2. Set a throwaway stack to "every 12 hours" (test arm uses a due
   time minutes away) → a scheduled backup fires on its own, appears
   as a normal snapshot, and the tab says when it last ran.
3. Pick one container of a multi-container test stack → back up →
   change only that container's data → restore that snapshot → only
   that container's data comes back; the compose file and the other
   container's data are untouched.

**If it breaks (honest failure shapes):**

- *Scheduler misfires:* the worst case is a backup at an unexpected
  time (load on the host) or a missed day (peer powered off — see the
  catch-up decision in §4). It can never restore or delete *live*
  data; backups only ever write snapshots. One active backup per
  stack still applies — a scheduled run colliding with your manual
  run simply waits for the next minute tick.
- *Settings disagreements between hosts:* impossible by design —
  settings live on one host only (§3.1), so two hosts can never fight
  over them. The cost: settings don't travel when a stack migrates or
  is restored onto a fresh host; you re-set them there. The tab says
  "(on this host)" so this is never a silent surprise.
- *Single-container restore surprises:* a single-container snapshot
  contains only that container's data volumes — restoring it never
  touches the compose file or other containers' data. (§3.2 decides
  this explicitly; it is the packet-grade decision needing your eye —
  see "PM call" below.)
- *Destination hosts:* if a stack's backups go to another host, that
  host keeps using **its own** keep-last number for what it stores
  (already true today, unchanged). Your per-stack number governs the
  copy on the stack's own host. Plain consequence: the two copies can
  hold different counts.

**Tradeoffs (accepted, named):**

- Schedule grammar v1 is deliberately small: daily-at-a-time or
  every-N-hours, in the **owning host's local clock**. No weekly,
  monthly, or cron expressions (§6).
- "Keep last N" counts **all of a stack's snapshots together** —
  whole-stack, single-container, and pre-restore safety copies share
  one counter (§1.2). Backing one container up hourly will push older
  whole-stack copies out sooner; raise N if that matters. (Separate
  per-container counters are explicitly OUT for v1, §6.)
- Snapshots taken before this ships keep their recorded sizes where
  known; nothing about old snapshots changes except that the fixed
  prune may now remove the oldest ones beyond N. That is the point —
  and the prune-fix slice (§5, S1) is separately reviewable and
  reversible on its own.
- A peer that is powered off at the scheduled time backs up **once,
  shortly after it next starts** (catch-up, §4), not once per missed
  day.

**PM call:** the one genuinely operator-shaped decision is §3.2 —
*single-container snapshots restore data only, never stack files.*
PM recommends shipping that (it matches "back up this container's
data", and a files-reverting restore from a data-only backup would
be the surprise). If you wanted single-container backups to also
carry (and restore) the compose files, say so before S2 starts; it
changes the restore design, not much else.

**Reversible?** Yes, slice by slice. S1 (prune fix) is a two-invocation
change with no format change. Settings/schedule are additive files;
deleting them returns the stack to today's behaviour (manual backups,
env keep-last). Rolling back the peer binary leaves snapshots,
settings files, and tags harmlessly in place; an old peer restoring a
single-container snapshot refuses honestly ("no stack payload") and
touches nothing (§5 ADR verdict).

---

## 1. Prune fix (S1 — small, FIRST, independently shippable)

### 1.1 The defect, measured

Local retention today is one unscoped invocation, in two places:
`internal/backup/backup.go:1027` (inside every `RunOpts`, best-effort
`_, _ =`) and `:2241` (`Forget()`):

```go
m.run(ctx, "forget", "--keep-last", fmt.Sprint(m.Keep), "--prune")
```

restic 0.16.4's default grouping is `host,paths`
(`restic forget --help`, measured in the peer image, evidence
`forget-dryrun.log`). Every Ferriage run stages into a **unique**
`os.MkdirTemp("", "ferriage-backup-*")` (`backup.go:962`, node arm
`:1108` via `captureForDestination`, dest receive roots likewise), so
every snapshot's `paths` is a group of one and keep-last **per group**
keeps every snapshot. Measured on the dev peer repo
(`deploy-peer-1`, `/stacks/.ferriage/restic-repo`, 2026-12-26,
evidence `restic-grouping.log` + `dev-snaps.json`):

- **28 snapshots, 28 distinct `(host,paths)` groups, group-size
  distribution `{1: 28}`**; hostname is `ferriage` throughout; every
  path matches `/tmp/ferriage-backup-<random>`.
- Per-stack counts: `wp7ui2fx`=7 (incl. 4 `pre-restore`), `donly`=4,
  `skip501b`=4, `wp7d2fx`=3, `costs`=2, others ≤2; 13 `pre-restore`
  snapshots repo-wide. `FERRIAGE_BACKUP_KEEP=7` is set on the dev
  peer (env name verified; value is the documented default 7).
- `--dry-run` proof (read-only against the real repo, evidence
  `forget-dryrun.log`): unscoped `forget --keep-last 7 --prune
  --dry-run` emits 28 consecutive `keep 1 snapshots` groups and
  removes **0**. The scoped variant
  `forget --keep-last 3 --prune --dry-run --tag stack=wp7ui2fx
  --group-by ''` keeps the newest 3 and reports
  `Would have removed … {3c4a2a0e 3fe30482 a8e9295d d79e790d}`
  (4 snapshots); `--keep-last 7` scoped removes 0 (count is exactly
  7), confirming the counter works when grouping is disabled.

The destination receive path already does this correctly
(`destination.go:887–888`, ADR 0057 / destination-spec §1.4):
`--tag stack=<n> --tag origin=<src> --group-by ''`. The parent spec
even named the risk (§2.8, destination-spec §1.4 residual): scoped
forget was made destination-only and the local unscoped invocation
left byte-identical. S1 retires that residual deliberately.

### 1.2 DECISION — local scoped forget lanes

After a successful local backup (and in standalone `Forget()`), run
**lane-scoped** forgets instead of the one unscoped call. A *lane* is
the set of snapshots one keep-last counter governs:

| Lane | Selector | Keep source (§3.1; S1 = env only) | Created by |
|---|---|---|---|
| Stack lane | `--tag stack=<name> --group-by ''` | per-stack override > `FERRIAGE_BACKUP_KEEP` > 7 | stack runs, incl. `scope=service:*` runs and `pre-restore` safety runs (§3.2) |
| Node lane | `--tag node --group-by ''` | env > 7 (no per-stack override exists) | node runs only (`ScopeNode`, `backup.go:50–53`) |

Exact invocations (restic 0.16.4 syntax measured via `--help` +
dry-runs above; `--tag` = "only consider snapshots including tag"):

```
# stack run (stack != "):
restic forget --keep-last <N> --prune --tag stack=<name> --group-by ''
# node run (stack == ""):
restic forget --keep-last <N> --prune --tag node --group-by ''
```

Semantics, each pinned:

1. **Safety snapshots count in the stack lane.** A `pre-restore`
   safety capture is an ordinary stack run with `ExtraTags`
   (`backup.go:1817` managed, adopted twin `:1613ff`); it carries
   `stack=<n>` and therefore counts toward keep-last like any stack
   snapshot. This *confirms* parent §3.3 B semantics verbatim ("it
   counts toward keep-last like any snapshot … accepted", spec
   lines 617–619; code comment `backup.go:1810`). Consequence, also
   as parented: a safety copy can evict the oldest ordinary snapshot;
   safety copies are the most valuable, so recency eviction is the
   accepted direction. No separate safety lane (that would need a
   negation selector restic doesn't offer on this path, and would
   resurrect the grouping bug for the most important snapshots).
2. **Service-scoped snapshots count in the same stack lane** (§3.2
   tag scheme, §6 OUT: no per-container counters in v1). One number
   per stack governs the whole lane; the tab copy must say so (§5 S4).
3. **Lanes never cross-prune.** A stack-lane forget's `--tag` filter
   excludes other stacks' and node snapshots; the node lane's
   `--tag node` excludes all stack snapshots (node snapshots carry
   tags `ferriage,node` and no `stack=` — `backup.go:1009` appends
   `stack=` only when `stack != ""`). This also *removes* the
   destination-spec §1.4 residual risk for local repos (a local
   unscoped forget grouping-forking foreign paths): there is no
   unscoped forget left on the local path.
4. **Destination receive forget is untouched.** `backupReceivedTree`
   (`destination.go:871–888`) keeps
   `--tag stack=<n> --tag origin=<src> --group-by ''` with the
   destination's own `Keep`. Per-stack overrides do **not** cross to
   the destination in v1 (§3.1 precedence table) — ADR 0057's
   "destination owns its repo retention" stands byte-identical, and
   S1 must not touch `destination.go` at all (fence §5).
5. **Placement unchanged:** forget runs only after a *successful*
   restic backup inside `RunOpts` (today `:1026–1027`, best-effort
   `_ =` — a forget failure never fails the backup; result/sidecar
   behaviour unchanged). A failed capture/restic still runs no forget.
6. **Standalone `Forget()`** (`backup.go:2237`, `POST /backup/forget`,
   Settings card + dashboard Prune, 505): becomes a **lane sweep** —
   one stack-lane forget per distinct `stack=` tag present in the
   repo (via `List()`), each with that stack's effective keep, plus
   the node lane. Best-effort per lane (one lane's restic error must
   not skip the others); errors joined into the returned error. If
   `List()` itself fails (pw gate already refused earlier at
   `:2239`), return the upstream error and run no lane — never fall
   back to an unscoped forget. `Result.Detail` wording changes from
   `kept last %d` to a lane-accurate string (coder keeps it
   machine-similar; UI displays it verbatim — checked in S4).
   `DeleteSnapshot` (`:2213ff`, exact-id forget) is **unchanged**.

### 1.3 Tests (S1)

- Fake-restic argv pins (existing `FERRIAGE_RESTIC` fake harness,
  `backup_test.go` precedent): stack `RunOpts` success → exactly one
  forget call with argv
  `forget --keep-last 7 --prune --tag stack=<n> --group-by ''`;
  node run → `--tag node` variant; **no** unscoped forget argv
  anywhere in the local path (assert over the fake's full argv log).
- `Forget()` sweep pin: fake repo with two `stack=` tags → two
  stack-lane forgets + one node-lane forget, correct keeps; one lane
  failing still runs the rest.
- Destination regression: existing destination suites pass untouched
  (scoped receive forget argv already pinned there — parent evidence
  §4.3(viii)); S1 adds an explicit "receive path argv unchanged" pin
  if not already present.
- Live (tester, S5 arm A): throwaway stack on a test peer, >keep
  snapshots via real backup jobs, one more run → lane count stays at
  keep; sibling stack's snapshots untouched; `--dry-run` transcript
  quoted before/after (pattern of §1.1 evidence). **No prune ever
  runs against the dev (`deploy-peer-1`) repo beyond `--dry-run`**
  in planner/tester arms unless the operator says so.

---

## 2. (reserved — numbering follows the task: §3 = retention/scope config, §4 = scheduler)

## 3. Retention override + scope config (backend, S2)

### 3.1 Persistence DECISION — one peer-local file per stack

**DECISION: all new per-stack backup settings live peer-locally** at

```
<stateDir>/.ferriage/backup-config-<stack>.json
```

Example (`wp7bk1`):

```json
{
  "version": 1,
  "stack": "wp7bk1",
  "retention_keep": 0,
  "schedule": { "enabled": false, "kind": "daily", "time": "02:30", "interval_hours": 0 },
  "scope": { "mode": "stack", "services": [], "include_volumes": true, "stop_during_backup": false },
  "destination": ""
}
```

Per-field sync ruling (the task asks per field; the answer is uniform,
with field-specific reasons):

| Field | Syncs with stack? | Ruling + evidence |
|---|---|---|
| `retention_keep` | **No — peer-local** | Retention is a property of the *repo that prunes* (ADR 0011 repo is per-peer, never synced, `backup.go:137–140` `<stateDir>/.ferriage/restic-repo`). A synced value would make a destination peer prune by the source's number, contradicting ADR 0057's tenant model (§1.2.4). |
| `schedule.*` | **No — peer-local** | Schedule is host intent: this host's clock, this host's power state, this host's password/destination reachability. Synced schedule = every peer's scheduler sees it (double-fire hazard, §4.4 eligibility is fragile); peer-local = exactly one peer (the tab's owner) ever fires. |
| `scope.*` (mode/services/include_volumes/stop) | **No — peer-local** | Same host-intent family; `stop_during_backup` in particular pauses *this* host's containers. Also the only option for adopted stacks, which have **no state dir** to sync from (adopted §1.1–1.2) — a synced-file design silently excludes adopted stacks from settings. |
| `destination` | **No — peer-local** | Destination reachability/password-set is per-host fact (destination-spec §1.5 honesty table is dest-side state). A synced destination could name a peer this host cannot dial. |

Evidence for the rejected alternative (in-stack
`.ferriage-backup.json`, which *would* sync): the sync walk
(`internal/sync/sync.go:196–235`, `BuildManifest`) skips only the
root `.ferriage/` subtree (`identity.DirName`, `identity.go:22`) and
symlinks — a dotfile inside `<stack>/` **would** sync, and
`ValidatePath` (`sync.go:148ff`) rejects only a segment exactly equal
to `.ferriage`, not `.ferriage-backup.json`. It was rejected on
merits, not impossibility:

1. **Adopted stacks have no stack dir** — settings would be
   managed-only, contradicting "adopted schedulable?" needing a
   yes (§4.5). Peer-local file needs only `<stateDir>/.ferriage/`
   (exists on every peer; precedent: `backup-sizes.jsonl` sidecar,
   `backup.go:2547`, ADR 0057 Dash1 amendment "peer-local derived
   view, never synced").
2. **Restore would revert settings.** `copyDir` (`backup.go:751`)
   copies dotfiles into every payload `stack/`, and overwrite
   restore Step 3 renames the live dir aside and installs the
   payload — restoring a January snapshot would silently revert
   December's schedule on that host. Peer-local config is outside
   the payload entirely (node capture skips dot-prefixed state-root
   entries, `backup.go:978` region — and `.ferriage/` is never in a
   stack payload at all).
3. **Two-peer edit conflict.** Synced file = sync LWW
   (`doc.go` projection, ADR 0012): two operators trimming the same
   schedule on two hosts → last writer wins, other edit vanishes
   silently, and every peer churns a sync event per settings save.
   Peer-local: no shared mutable file, no conflict story (§0).
4. **Migration story is honest either way, simpler peer-local:**
   settings do not travel on migrate/restore; the tab labels them
   "(on this host)". Adopt-state/import onto a new host starts from
   defaults — stated in §0, not hidden.

File mechanics: write tmp+rename inside `.ferriage/` (same-FS,
mode 0644 — the file holds no secrets; password is never in it,
destination-spec §1.1 rule), `version` gate (unknown version → read
as absent + one log line, never guess). Missing file = defaults
(zero config): retention unset, schedule disabled, scope whole-stack,
destination self. **The settings routes (§3.4) create/update/delete
this file; deleting the file (save with all-defaults) is fine** —
coder normalises all-default saves to file removal so "reset" is
free. Scheduler state (§4.3) is a *separate* file; config is
intent, state is history.

### 3.2 Scope model — what gets backed up

**DECISION (packet §0): service scope is volumes-only.** A
service-scoped backup captures **only the data volumes mounted by the
selected services** — no `stack/` files payload. Whole-stack scope
captures exactly today's payload (`stack/` + all resolved volumes,
or files-only when `include_volumes=false`). Shareable rules:

**Capture.**

- `RunOptions` gains `Services []string` (additive; nil/empty =
  whole-stack, byte-identical staging). Non-empty ⇒ service scope:
  staging root `ferriage-backup-*/` contains **only**
  `volumes/<short>/` for the selected services' volumes; no `stack/`
  dir is created. `captureVolumes` (`backup.go:622ff`) gains a
  filter variant: `captureVolumesFiltered(ctx, stack, dir, vols,
  only map[string]bool)` where `only==nil` is today's
  all-volumes loop verbatim (existing callers/tests pin this).
- **Service→volume attribution seam.** Today:
  `resolveBackupVolumes` (`backup.go:649ff`) unions
  `ListStackVolumes` (flat mounts, `snapshot/helper.go:53ff` —
  container mounts with **service attribution discarded**) with a
  `VolumeList` label/prefix scan, then strips the `stack_` prefix to
  short names. Measured shapes (evidence `service-mounts*.log`):
  `wp7bk1` service `marker` → mount `wp7bk1_data` (short `data`,
  prefixed shape); adopted `costs` service `costs-mariadb` → mount
  `costs-db-data` (short stays `costs-db-data`, no-prefix shape —
  ADR 0056 step 7 live/warned both shapes). New optional backend
  seam, implemented in `internal/snapshot` beside `ListStackVolumes`:

  ```go
  // in internal/backup volumeBackend's sibling optional interface:
  type serviceVolumeLister interface {
      ListServiceVolumes(ctx context.Context, stack string) (map[string][]string, error)
      // service name -> full volume names mounted by that service's
      // containers (All:true, oneoff excluded — adopt.List rules,
      // adopt.go:66ff); a volume shared by two services appears
      // under both.
  }
  ```

  Attribution is container-mount truth (inspect each project's
  containers, group mounts by `com.docker.compose.service` label) —
  the same inspect pass `ListStackVolumes` already does, kept
  per-service. `resolveBackupVolumes` short-name mapping applies
  unchanged to the attributed full names. Rules:
  - Volume mounted by a selected *and* an unselected service →
    **included** (you cannot back up half a shared volume; estimate
    and run detail note "volume X is shared with <other>").
  - Selected service with **no container** (defined-but-never-created,
    or all containers gone): contributes no volumes in v1. Compose-
    model attribution (`compose config` service→volumes, deploy
    `composeServiceNames` precedent `deploy/handler.go:798ff`) is
    **OUT v1** — the stack's services are still *listable* for the
    UI from containers+compose (§3.4), but capture needs real mounts.
    Estimate says so plainly (§3.3).
  - Backend without the seam (old wiring/tests) + services requested
    → honest upstream refusal ("this peer cannot map services to
    volumes — single-container backup unavailable"), never a silent
    full capture.
- **Empty capture refuses before restic.** If the selected services
  resolve to zero volumes: refuse (`conflict`, 409-class) naming the
  services — "service(s) db have no data volumes to back up on this
  host". No empty snapshot is ever created. Same refusal when
  `mode=services` meets `include_volumes=false` (job/config save:
  400 "single-container backup needs data volumes on"). A
  files-only service snapshot is meaningless (files are stack-wide)
  and must not exist.
- **Adopted twin:** `captureAdoptedTree` (`backup.go:593ff`) with
  services ⇒ volumes-only staging too (no `stack/compose.yaml`
  staged), volumes resolved under the **real** stack name (adopted
  §1.0 rule, already in the twin). Classification/read still happens
  first (unreadable adopted refuses before any staging, as today).
- **Destination transfer:** a service-scoped staged root streams
  exactly as today (manifest lists `volumes/…` entries only; the
  manifest format is file-set-generic, destination-spec §1.2). The
  destination tags it with the service scope tags (§3.2 tags) so its
  list/restore decode the scope. No wire change.
- **Stop semantics:** `stop_during_backup` (config/job) stops the
  **whole stack** before capture, as today — there is no
  per-container stop in v1 (stopping one service of a live stack
  whose volumes another service writes to would be a false safety).
  Default off; scheduled runs honour the config value (§4.5).

**Tags.** Service-scoped runs append one tag per selected service,
sorted: `scope=service:<svc>` (colon is legal in a restic tag; the
`--tag a,b,c` join at `backup.go:1018` is comma-separated). Whole-stack
runs add **no** scope tag (today's tag set byte-identical under
`stack=` filtering; decode absent = whole-stack). `pre-restore`
continues to append as today. Destination runs add the same
`scope=service:*` tags alongside `origin=` (tag set
`ferriage,stack,stack=<n>[,scope=service:<svc>…],origin=<src>`).
List decode: `api.BackupSnapshot` gains additive
`scope_services []string,omitempty` (parsed from `scope=service:`
tags in the list conversion, twin of `origin_peer`
`destination.go:312ff` / `stack=` decode `backup.go:2609ff`). Old
peers omit it; old peers *listing* a service snapshot see an
unfamiliar opaque tag (0057 precedent: harmless).

**Restore semantics — the volumes-only branch (DECISION).**
Restoring a service-scoped snapshot with `overwrite=true` runs a
**volumes-only overwrite** on both arms:

1. Step-0 resolve unchanged (explicit id must carry `stack=<n>`;
   snapshot's `scope_services` decoded).
2. **Safety first — whole-stack.** `restoreOverwrite` Step 1
   (`backup.go:1794ff`, safety at `:1817`) and the adopted twin
   (`:1549ff`) must take a **full-stack** safety capture (all files +
   all volumes per the restore's `include_volumes`, `pre-restore`
   tag) — never a subset safety of the thing being replaced. Failure
   aborts untouched (phase `safety`), as today. `skip_safety` keeps
   today's meaning.
3. **Stop** (Step 2, unchanged).
4. **Extract + validate before files/volumes** — payload root found
   by the extended finder (below); a volumes-only payload is
   *recognised*, not "no stack payload" abort.
5. **Skip Step 3 entirely** — no rename-aside, no `stack/` install,
   no compose replace (managed `backup.go:1868ff` Step 3; adopted
   ADR 0056 step 6). Live files are byte-untouched. This is the
   branch that prevents the compose-file-revert surprise.
6. **Step 4 volumes replace, payload volumes only** (managed
   `:1894ff` / adopted): `removeProjectContainers` →
   remove→create→populate each payload volume (live short→full map
   first, `stack+"_"+short` fallback — ADR 0056 step 7 verbatim);
   live volumes not in payload left + warned (today's wording).
   Detail gains one plain clause: "only <services>' data was
   restored; stack files unchanged".
7. **Step 5 deploy health-gated, whole stack** (today's `deployFn` /
   adopted checkout deploy) — the stack must come back up on the
   restored volumes. Unhealthy keeps replaced volumes, never
   auto-reverts (today's rule). Phase vocabulary unchanged
   (`safety|stop|files|volumes|deploy|done`); the files phase is
   entered and immediately passed with the note above (no new phase
   string — old pollers stay valid).

Payload finder extension: `findStackPayload` (`backup.go:2043ff`)
today requires a `ferriage-backup-*` dir holding `stack/`. Extend
to also return a *volumes-only root* (dir holds `volumes/` with ≥1
child, no `stack/`) as a distinct outcome the two overwrite arms
branch on; fresh-install (`installStack`) still requires `stack/`.
Cross-host (E2): the same extension applies after payload fetch —
`PrefetchedRoot` handling in both arms (`:1854ff` managed) must
classify the fetched root the same way. Export
(`handler.go:623` "no stack payload" 502) for a volumes-only snapshot
produces a tar with manifest + `volumes/…` only — valid by the same
generic manifest discipline; UI copy says data-only.

Explicit refusals (pinned strings are coder's, shapes binding):

- Fresh-install restore (`overwrite` absent/false) of a
  volumes-only snapshot → **409** "snapshot contains only
  <services>' data — open the stack and use Restore (overwrite) to
  put it back" (never a half-install).
- Volumes-only restore with `include_volumes=false` on the restore
  request → the payload volumes *are* the point; refuse 400
  ("this snapshot holds only data volumes — restore it with volumes
  on") rather than silently no-oping. (Today `include_volumes=false`
  + files payload = "volumes kept as-is"; a volumes-only payload
  under that flag would restore *nothing* — refusal is the honest
  shape.)
- Old peer (pre-S2 binary) restoring a volumes-only snapshot → its
  finder aborts "restored snapshot has no stack payload; stack files
  untouched, stack stopped" — safe, honest, no corruption. This is
  the mixed-version story (§5 ADR verdict); the new peer's refusal
  above is the forward path.

### 3.3 Estimate + list display of scope

`Estimate` (`backup.go:2299ff`, handler `handler.go:285ff`) gains an
optional services filter: `api.BackupEstimateRequest` gains additive
`services []string,omitempty` (payload-in-body, ADR 0033 — the
estimate is already a POST-read, audit-exempt). When non-empty:

- `Volumes` lists only the attributed subset (full filter path of
  §3.2 — containers; down services contribute nothing);
- `FilesBytes` reports **0 with note** "single-container backup —
  stack files are not included" (files are not captured; showing
  their size would lie about the snapshot);
- a note per selected service resolving to no volumes: "service X
  has no data volumes on this host — its data cannot be backed up
  until it has run once" (or the zero-volume refusal preview when
  *all* selected services are empty);
- shared-volume note (§3.2) when applicable.
Empty/absent `services` = today's estimate byte-identical (existing
pins hold). List rows carry `scope_services` (§3.2 tags); the tab
renders a chip ("db only", "db + cache") and the dashboard (Dash2,
pending sign-off) may consume the same field later — **no dashboard
change in this amendment** (§5 S4 fence).

### 3.4 Settings routes + job/config validation

Owner routes (reporting peer proxies; `rewritePath` mechanical like
parent §3.4 lines — reminder: no wildcard, explicit lines in
`meshread.RegisterStackProxy`, existing backup lines at
`meshread.go:3653–3657`):

```
GET  /stacks/{name}/backup-settings            (read; absent file = defaults, 200)
POST /stacks/{name}/backup-settings            (write full config body; ADR 0033 payload-in-body)
→ proxy: GET/POST /peer/mesh/stacks/{name}/backup-settings
```

- Response shape (additive `internal/api/types.go` +
  `npm run gen` same commit): the §3.1 config fields flattened —
  `stack, retention_keep, schedule{enabled,kind,time,interval_hours},
  scope{mode,services,include_volumes,stop_during_backup},
  destination`, plus echoes the UI needs without extra calls:
  `effective_keep` (resolved number after precedence), `password_set`
  (host fact, for the honest-skip copy), `services_known []string`
  (union below, for the scope picker — the picker must not depend on
  the tab having fetched stack services separately), `last_run`
  (scheduler state §4.3 echo: `{attempted_at, succeeded_at,
  snapshot, error}` or absent). Unknown/absent config ⇒ defaults
  with the same echoes. This is a GET — **stack name in path is
  routing, not payload data** (ADR 0033-clean, same as
  `GET /stacks/{name}/backups`).
- Write validation (400s, field-named messages; nothing written on
  any failure):
  - `retention_keep`: 0 (unset) or 1–365. Negative/>365/non-integer
    → 400. (`unlimited` keep is OUT v1 §6.)
  - `schedule.kind`: `daily` requires strict `HH:MM` (00–23:00–59);
    `interval` requires `interval_hours` 1–168. Unknown kind → 400.
    `enabled=false` still validates present fields (no silent
    half-configs).
  - `scope.mode=services` requires ≥1 service, each **known**:
    known = union of `adopt.List` services for the stack (daemon
    labels, `adopt.go:82ff`) and compose-model services (deploy
    `composeServiceNames` precedent). Empty known-set (stack never
    deployed anywhere) ⇒ accept names (runtime refusal §3.2 is the
    truth) — mirrors deploy `unknownServices` empty-set rule
    (`deploy/handler.go:952ff`). Unknown name → 400 naming it.
    `mode=services` + `include_volumes=false` → 400 (§3.2).
  - `destination`: `""`/`"self"` or a peer ref string (shape only;
    reachability is the job's honesty at run time, §4.5 — validating
    reachability at save time would go stale by morning).
  - Duplicated/unsorted `services` ⇒ trimmed+deduped+sorted
    (deploy `parseDeployRequest` precedent, `deploy/handler.go:991ff`).
- Audit: write is a real owner-side config action → `backup.run`
  classification on the **owner** (mirror backup-jobs POST); the
  reporting peer records nothing for the proxy forward (parent §3.4
  one-entry rule). Coder adds the middleware line + proxy exemption
  twins of the existing backup-jobs lines; tester proves exactly one
  entry, on the owner. Read GET = read class, no audit change.
- Manual jobs: `BackupJobStartRequest` gains additive
  `services []string,omitempty` (backup kind only; set on restore
  kind → 400). `jobRequest` (`jobs.go`) mirrors it into
  `RunOptions.Services`. Tab scope picker is the manual-run surface;
  config `scope` is the scheduled-run source **and** the tab's
  initial picker state (operator can diverge for one manual run
  without saving — the Save button is the only writer).

### 3.5 Precedence (retention)

| Context | Effective keep |
|---|---|
| Owner-local stack lane | `retention_keep` (if >0) > `FERRIAGE_BACKUP_KEEP` > 7 (`NewManager`, `backup.go:521ff` today) |
| Owner-local node lane | `FERRIAGE_BACKUP_KEEP` > 7 (no override — node has no stack config) |
| Destination receive lane | destination peer's env > 7 (ADR 0057, unchanged; override does not cross, §1.2.4) |
| Tab "Backup now" | same owner-local rule for the post-run forget; the run's scope/destination come from the picker, not the saved config |

Standalone `Forget()` sweep uses per-stack effective keeps (§1.2.6).

---

## 4. Scheduler (backend, S3)

### 4.1 Placement + loop

New `internal/backup/scheduler.go`: `(*Handler).ScheduleLoop(ctx)`
launched from `cmd/peer/main.go` beside the existing detached loops
— `go sampler.Loop(ctx)` (`main.go:543`), `go statsStore.Loop(ctx)`
(`:546`), `go sync.PublishWithTracker(...)` (`:574`) — all hanging off
the one `signal.NotifyContext` (`main.go:523`). Wiring is the only
`main.go` change (fence §5): handler already exists there
(`backupHandler`, `main.go:198`, Aggregator `:281`).

- **Tick: 60s** (`time.NewTicker`, `peerstats.Loop` precedent
  `peerstats.go:409ff` — same shape, `ctx.Done()` exit). First tick
  fires immediately on loop start (catch-up needs no 60s wait, §4.2),
  then every 60s. Cost per tick when nothing is due: `ReadDir` of
  `<stateDir>/.ferriage/` filtered to `backup-config-*.json` +
  parse each (a handful of small files, no daemon, no restic, no
  `List()`) — negligible; this is why 60s beats the sync loop's 30s
  (`main.go:103`) and peerstats' 5s (`TickInterval`,
  `peerstats.go:47`): due-granularity beyond a minute buys nothing
  for daily/interval schedules and the tester arm (§5) can still
  fire within a minute.
- Disable switch: `FERRIAGE_BACKUP_SCHEDULE_DISABLE=1` (precedent:
  `FERRIAGE_PEER_STATS_DISABLE=1`, `main.go:495`) — loop not started,
  settings still readable/writable, tab shows "automatic backups are
  off on this host" (settings echo §3.4 carries it or the tab reads
  summary… coder: add `schedule_disabled` bool to the settings
  response echo, cheap).
- Shutdown: peer `ctx` cancel kills the loop; in-flight scheduled
  jobs carry a ctx derived from that same peer ctx (not the tick's),
  so shutdown cancels them through the existing `CommandContext`
  restic-child path (`Manager.run`). HTTP shutdown's 5s budget
  (`main.go:589`) is unchanged — a cancelled scheduled backup settles
  `cancelled` in the job store exactly like a manual cancel; no new
  drain semantics.

### 4.2 Due algorithm + missed-run policy

Per stack config, per tick (peer-local `time.Now()` — the peer
process's zone, container `TZ`; **no tz field is stored**, §0/§4.6):

- `enabled=false` ⇒ never due.
- **daily `HH:MM`:** due iff now ≥ today's `HH:MM` **and** no attempt
  recorded for today (`last_attempt_at` date ≠ today, local date).
  This single rule *is* the missed-run policy: **catch-up once**.
  Peer off at 02:30, on at 09:00 ⇒ due on first tick, fires once,
  records today's attempt; tomorrow fires at 02:30. Peer off for a
  week ⇒ still exactly one catch-up run (not seven).
  *Rejected alternative:* skip-to-next-slot (no catch-up) — silent
  multi-day gaps after a weekend shutdown are precisely the loss
  scenario backups exist for; a late copy beats no copy, and the
  load is one job behind the same one-active guard as any manual run.
- **interval `H`:** due iff `last_attempt_at` is zero (never — fires
  on first tick after enabling, which is what "every 12 hours
  starting now" means to an operator) or `now − last_attempt_at ≥ H`.
  Overdue-by-anything fires once; next slot counts from the attempt.
- Attempt is recorded **when the job is actually created** (§4.4) —
  or when the tick deliberately skips for pw-unset (§4.5, anti-spam
  record) — never on a mere "due but busy" observation.

Manual runs do **not** touch scheduler state (a manual backup at
09:00 does not satisfy a 02:30 daily slot later that day; predictable,
and the tab's "last run" echo (§4.3) is labelled *scheduled*). This
is a deliberate v1 simplicity ruling, stated in UI copy §5-S4.

### 4.3 Last-run persistence — dedicated peer-local state file

`<stateDir>/.ferriage/backup-schedule-state.json`:

```json
{ "version": 1,
  "stacks": { "wp7bk1": {
      "last_attempt_at": "2026-12-26T02:30:04Z",
      "last_skip_at":    "2026-12-26T02:30:04Z",
      "last_success_at": "2026-12-26T02:31:55Z",
      "last_snapshot":   "abc123…",
      "last_error":      "" } } }
```

Written tmp+rename by the scheduler only (single writer; manual jobs
never write it). Rejected alternatives, with evidence: (a) derive
from repo `List()` newest-per-stack — needs pw+repo every tick (blind
exactly when pw-unset, §4.5), conflates manual runs with scheduled
attempts, and `List` is a restic exec per tick (the cost §4.1 avoids);
(b) scan `backup-sizes.jsonl` (Dash1 sidecar, `backup.go:2547`) —
lines carry snapshot/sizes/origin but **no stack field**
(`appendSizeRecord`, `backup.go:2550ff`), so per-stack last-run
cannot be derived without a sidecar format change; (c) in-memory
only — peer restart forgets attempts and catch-up (§4.2) would
re-fire daily slots already served, plus interval slots reset every
restart. The dedicated file is the smallest honest store; its loss
(wiped `.ferriage/`) degrades to "never ran" = one catch-up run —
safe direction. The settings GET echoes the per-stack entry (§3.4
`last_run`) so the tab shows "Last automatic backup …" from the same
source the scheduler reads.

Outcome recording: scheduler creates the job through the handler's
job-start path (§4.4) and observes settlement by polling its own
`JobStore` (in-process, 1s… coder's choice inside fence; the job
worker already settles `done/failed/cancelled` + `Notify`s,
`jobs.go:181ff`). On settle: success ⇒ `last_success_at` +
`last_snapshot` (+ clear `last_error`); failure ⇒ `last_error` =
job error verbatim. Attempt timestamp is written at creation so a
peer dying mid-backup does not retry the slot on restart beyond the
one catch-up.

### 4.4 Job creation through the existing store (collisions)

Scheduled backup = a `jobRequest{Kind: backup}` started exactly like
`POST /stacks/{name}/backup-jobs` (`handler.go:410ff`): same
`JobStore` (`jobs.go`), same **one-active-per-stack 409**
(`activeFor`, `jobs.go:141ff`), same destination branch
(`runDestBackupJob` when `destination` set and not self), same
adopted capture arm (D1, `RunOpts` classification), same notify +
SSE publish. Implementation shape (inside S3 fence): extract the
handler's start logic into a shared `startBackupJobInternal(ctx,
stack, req) (jobID, activeJobID string)` both the HTTP handler and
the scheduler call — the HTTP handler's externally visible behaviour
(status codes, strings, audit) byte-identical.

Collision ruling: due + `activeFor(stack) != nil` (manual run in
flight) ⇒ **skip this tick without recording an attempt**; next tick
(60s) retries. A manual job running for hours therefore delays, never
loses, the slot — and when it settles, the next tick fires the
scheduled run. (Recording an attempt here would mark the slot served
by a run the schedule didn't make — against §4.2's manual-runs-don't-
count ruling.)

Scope/destination for the scheduled run come **only** from the saved
config (§3.1): `scope.services`, `scope.include_volumes`,
`scope.stop_during_backup`, `destination`. Tab picker divergence
(§3.4) never leaks into scheduled runs.

### 4.5 Honest skips (no spam loops)

| Condition at due tick | Behaviour |
|---|---|
| Owner pw unset (local dest) | **No job created.** Record `last_skip_at` (= attempt for the slot) + one log line (`ferriage backup-schedule: <stack> skipped — no backup password set on this host`). Daily: one line/day. Interval: one line/slot. Tab copy already exists (`backupNoPasswordCopy`); settings echo shows last skip via `last_run.error = "no backup password set on this host"`. |
| Destination pw-unset/offline/old-peer | Job **is** created (destination may be transiently down; manual path honesty applies) and settles failed with §1.5-destination strings verbatim via `runDestBackupJob`; attempt recorded ⇒ no retry until next slot. `last_error` carries it; notify `backup.failed` fires once through the existing path. |
| Stack 404 / deleted since config saved | Skip tick, no attempt recorded, one log line per config-mtime change (in-memory mtime memo — a deleted stack with a stale config file must not log every minute forever). Config file itself is left alone (operator deletes it via Reset §3.1). |
| Adopted unreadable at due time | Job created; `RunOpts` refuses with the D1 `ErrAdoptedUnreachable*` verbatim; settles failed, attempt recorded. Adopted stacks **are schedulable** (capture arm exists, D1) — the §2.4-style refusal is restore-only and does not apply. |
| Corrupt config file (bad JSON/version) | Skip stack this tick; one log line per distinct file mtime (memo as above); never blocks other stacks. Settings GET on a corrupt file answers defaults + (coder) an `error` echo — never a 500. |
| `stop_during_backup` in config, adopted checkout unreachable | Job fails with today's honest string (`backup.go:947` region, AdoptedStopFn-missing arm) — config opted in, failure is named, stack untouched. Default remains **off** (§3.2); enabling it for an adopted stack is an explicit per-stack operator choice in the tab, with warning copy (S4). |

### 4.6 Schedule grammar (v1, binding)

```
schedule: {
  enabled: bool,
  kind: "daily" | "interval",
  time: "HH:MM",          // daily only; 24h, peer-local clock, no tz field
  interval_hours: 1..168  // interval only
}
```

That is the whole grammar. Weekly/monthly/cron/DST rules are OUT
(§6): DST transitions ride the host clock's own interpretation of
local `HH:MM` (a skipped 02:30 on spring-forward day fires at first
tick ≥03:00 wall — the date-based due rule §4.2 makes this fall out
naturally; a repeated 02:30 on fall-back day fires once, the
local-date attempt record prevents the double). UI renders two
controls only: "Every day at [time]" / "Every [N] hours" + on/off.

Node-scope scheduling is **OUT** (confirming adopted-spec §1.6's
node exclusion boundary): schedules are per-stack; a node backup
(en​v keep, manual/Settings) is never auto-fired. Rationale: node
runs are the Settings/MCP disaster-recovery unit (ADR 0011) with no
tab surface to configure them on; per-stack schedules compose to
cover the operator's stated intent.

---

## 5. Slices, fences, ADR verdict, tests

### Slice S1 — prune fix (tiny, first)

- **Fence:** `internal/backup/backup.go` (forget call sites
  `:1027`, `Forget()` `:2237–2245` region; lane helper in same file)
  + `internal/backup/*_test.go` (new pin file or additions — coder's
  existing-harness choice). **Nothing else.** `destination.go`
  untouched (byte-identical receive forget is an S1 acceptance pin).
- **Done when:** §1.3 tests green; Layer-1 7/0 first-run quoted;
  `scripts/dev refresh-go` + `dev check`; tester dry-run/live arms
  (S5-A). No UI, no types, no config in S1. Ship-able alone — if the
  operator wants prune fixed before anything else moves, S1 is the
  whole merge.

### Slice S2 — retention + scope backend (no scheduler, no UI beyond API)

- **Fence (exact):**
  - new `internal/backup/config.go` + `config_test.go` (file
    read/write/validate/defaults, precedence resolution);
  - `internal/backup/backup.go`: `RunOptions.Services` + effective-keep
    parameter plumbing (`RunOpts` takes resolved keep — coder chooses
    field vs Manager accessor, pinned by argv tests), stack-lane
    forget uses effective keep; `captureVolumesFiltered`;
    volumes-only payload classification in the finder + both
    overwrite arms (§3.2 restore branch) + fresh-install refusal;
    `Estimate` services filter; `scope_services` list decode
    (conversion site beside `origin_peer`/`stack` decode);
  - `internal/backup/handler.go`: settings GET/POST handlers,
    `services` on job start (§3.4), estimate `services` pass-through;
  - `internal/backup/jobs.go`: `jobRequest.Services` threading only;
  - `internal/snapshot/helper.go` (+ its test): `ListServiceVolumes`
    seam implementation (container inspect grouped by service label);
  - `internal/api/types.go` + `openapi.go`: additive fields
    (`BackupSettings*`, `BackupEstimateRequest.services`,
    `BackupJobStartRequest.services`, `BackupSnapshot.scope_services`);
    `npm run gen` same commit, `gen:check` clean;
  - `internal/meshread/meshread.go`: two proxy lines (§3.4);
  - `internal/audit/middleware.go`: settings-write classification +
    proxy exemption twins of backup-jobs lines.
  - **OUT of fence:** `destination.go` behaviour (tags pass through
    the existing ExtraTags/tags assembly only — if coder finds a
    destination.go edit unavoidable, STOP and escalate to PM),
    `web/**`, `cmd/peer/main.go`, snapshot formats.
- **Tests (unit, fake-based):** config parse/merge precedence
  (file > env > 7; version gate; corrupt ⇒ defaults+echo);
  validation table (every 400 in §3.4 + save-writes-nothing proof);
  scoped-forget argv per lane with *overridden* keep (stack lane
  uses file value; node lane ignores it; dest receive argv still
  env value — the §3.5 table as argv pins); subset capture fakes
  (two services, disjoint volumes ⇒ only selected staged, no
  `stack/` dir; shared volume ⇒ included once; zero-volume ⇒
  refusal, restic never invoked); volumes-only restore fakes
  (managed + adopted: files untouched assertion, subset volumes
  replaced, safety is full-stack, deploy called; fresh-install
  refusal; `include_volumes=false` refusal); estimate filter fakes;
  `scope_services` decode round-trip; settings route httptest via
  proxy (exactly one audit entry, owner-side).

### Slice S3 — scheduler backend

- **Fence:** new `internal/backup/scheduler.go` + `scheduler_test.go`;
  `internal/backup/handler.go` (shared start-internal extraction
  only, behaviour byte-identical — existing handler/job suites are
  the pin); `internal/backup/jobs.go` (only if the extraction needs
  a seam there); `cmd/peer/main.go` wiring only (start loop +
  disable env log line, beside `:543`); settings response gains
  `schedule_disabled` echo (`internal/api/*` additive, gen same
  commit). **OUT:** `web/**`, `destination.go`, sync, deploy.
- **Tests (fake clock — binding):** injectable clock (handler/loop
  `Now` seam, Manager `Now` precedent `backup.go:224`); table-driven
  due matrix: daily before/at/after slot, already-attempted today,
  catch-up after 3-day gap (exactly one fire), interval zero/partial/
  overdue; pw-unset skip records attempt + no job + single log
  (assert via log-capture seam or state-file-only assertion —
  coder's harness choice, spam-freedom pinned by ticking 5× and
  asserting one skip record); busy-stack skip (active job ⇒ no
  attempt, fires next tick after settle); corrupt-config skip;
  adopted-unreadable job-failure settle; state-file round-trip +
  loss-degrades-to-catch-up; manual-run-does-not-reset-slot pin.

### Slice S4 — designer settings UI (tab only)

- **Fence:** `web/src/components/StackBackups.tsx` (+test),
  `web/src/api/client.ts` + generated types (client fns for
  settings GET/POST beside existing backup fns), `tests/baselines/*`.
  **Explicitly OUT:** `web/src/nav/Backups.tsx` (dashboard page —
  Dash2 sign-off outstanding; this amendment must not pre-empt it),
  `BackupDialog.tsx` behaviour except reading the same scope helpers
  if needed (escalate if a dialog edit seems required).
- **Surface (designer brief, §2 visual-first contract applies):** a
  `SectionShell` (existing component, `StackBackups.tsx:176`)
  titled **"Backup settings (on this host)"** placed directly below
  the Backup-now row (`:567`) and above the snapshot sections —
  same scroll column, no new tab/route. Contents:
  1. *Keep last* — number input (1–365, empty = "7 (host default)"
     placeholder showing `effective_keep` echo);
  2. *Automatic backups* — switch + segmented Daily-at-[time] /
     Every-[N]-hours (grammar §4.6 exactly; no cron UI);
  3. *What to back up* — Whole stack / Certain containers radio;
     container checkboxes from `services_known` with per-service
     volume names from the estimate (`v.name` list, existing
     `volumeNames` memo `:370` precedent), disabled-with-reason when
     a service resolved no volumes;
  4. existing include-volumes checkbox stays the manual-run toggle;
     in `Certain containers` mode it is forced on + explained
     (§3.2 refusal made visible before it can happen);
  5. *Destination* — note + preselected chip from saved config
     (existing DestChip machinery `:149ff`); scheduled runs use the
     saved value (§3.4).
  Save button (disabled when pristine/invalid with field errors
  inline); "last automatic backup …" line from `last_run` echo;
  honest notes verbatim-shaped: pw-unset, schedule-disabled-on-host,
  adopted stop warning when `stop_during_backup` is on.
- **Layouts (every surface, named — designer gates):**
  (a) wide 2nd-tab full-width ≥1920×1080; (b) narrow 1280×800;
  (c) phone portrait 412×869; (d) phone landscape 869×412 (sheet/
  dialog precedent from console-tabs 469 — confirm-dialog and any
  popover used by the picker must fit). PNG baselines before/after
  per layout at the standard thresholds; settings section must not
  push snapshot sections into horizontal overflow at 412 (the 441–453
  responsive lessons — no fixed-width assumptions, ≥40px targets).
  Operator sign-off on screenshots before S4 closes (visual-first
  contract). Dash2 page untouched ⇒ its pending baselines unaffected
  (tester asserts no diff there).
- **Tests:** vitest — settings load/save round-trip (mock client),
  validation mirroring §3.4 (client-side pre-checks only; server is
  truth), scope picker ⇒ job body carries `services`, destination
  prefill, pw-unset/schedule-disabled notes, pristine-disable.

### Slice S5 — tester integration (live arms)

- **A. Prune actually prunes (S1+S2):** throwaway stack (test-peer
  `wp7bk1`-family pattern) → run backups until lane = keep+3 (via
  job API; keep set small through a saved `retention_keep=3`
  settings POST — proves override plumbing live) → next run →
  lane count = 3, oldest ids gone (list), sibling stack lane count
  unchanged, node snapshots (if any) untouched. Plus a `--dry-run`
  transcript on the dev repo quoted read-only (never executed).
- **B. Scheduled fire:** throwaway stack, schedule daily at
  next-minute time (or interval — daily-at-next-minute keeps the
  arm inside one tick+job) → snapshot appears with no manual action;
  tab/settings `last_run` shows attempt+success+snapshot id; second
  tick does not re-fire.
- **C. Scope capture + restore:** multi-service throwaway (two
  services with volumes, `wp7bk1`-style ×2) → select one service →
  backup → snapshot row chip shows the service; mutate both
  services' volumes + compose file → restore snapshot (overwrite)
  → selected service's data back, other service's mutated data
  intact, compose file byte-identical to mutated version. Screenshot
  the confirm consequence line.
- **D. Honest skips:** pw-unset test peer (or settings on a stack
  whose owner has no pw — test-p1 *has* a pw; use a fresh peer
  container without `restic.pw` if the fleet script allows, else
  unit-backed + one live log-line capture) → due schedule ⇒ no job,
  one log line, skip recorded. Destination-offline scheduled run ⇒
  job settles failed with destination string, no retry storm
  (one attempt).
- **E. Layouts:** S4 PNG set at the four named viewports + operator
  sign-off recorded.
- Layer-1 7/0 quoted per slice; full `scripts/test.sh` at S5.

### ADR verdict — NO new ADR (ruled, with precedents)

| Change | Verdict | Rationale vs precedents |
|---|---|---|
| Scoped local forget (§1) | **No ADR** | Bugfix realising ADR 0011 retention intent; the scoped+`--group-by ''` shape was already decided for dest in ADR 0057. No repo/tag/format change. |
| `scope=service:` tags + `scope_services` field | **No ADR** | Additive opaque tags + additive API field; ADR 0057 set the `origin_peer` decode precedent explicitly as additive. Old peers list/restore whole-stack snapshots unaffected. |
| Volumes-only payload + restore branch | **No ADR** | Mirror of the existing files-only payload (`include_volumes=false` ⇒ no `volumes/`); manifest/stream formats unchanged (file-set generic, destination-spec §1.2). No new write mechanism (volumes replace = ADR 0056 step 7 / parent Step 4 verbs). Contrast 0056 (new destructive write *channel* into external checkouts ⇒ ADR) and 0057 (new cross-host trust boundary ⇒ ADR) — neither occurs here. Mixed-version: old peer aborts volumes-only restore honestly (§3.2), the safe direction. |
| Peer-local config + scheduler state files | **No ADR** | Peer-local derived/local state precedent (stats.db ADR 0019; backup-sizes sidecar, ADR 0057 Dash1 amendment). Never synced ⇒ no wire/state-sync format touches AGENTS §3's sacred list. |
| Schedule grammar + catch-up policy | **No ADR** | Product behaviour on top of existing jobs; recorded here + STATUS. If the operator vetoes catch-up (§0 packet), that is a one-line policy flip in S3, revisit then. |

Coder records this verdict in the S2 STATUS row (409 precedent:
"wire verdict ADDITIVE no-ADR" quoted with reasons).

---

## 6. Explicit OUT

- **Node-scope scheduling** (§4.6) and per-stack settings for node
  backups (node lane keeps env keep only).
- **Cron/weekly/monthly grammar**, timezone field, DST rules beyond
  host-clock fall-out (§4.6). Interval >168h, daily multiple times.
- **Per-container/per-service retention counters** — single stack
  lane (§1.2.2). (Future lane split would need the `scope=stack`
  positive-tag migration §1 was spared by deciding this now.)
- **Retention override crossing to a destination peer** (§3.5) —
  dest env keep governs received snapshots (ADR 0057 unchanged).
  Passing keep in the transfer manifest is a wire change ⇒ own packet.
- **Compose-model volume attribution** for never-created services
  (§3.2) — container mounts only in v1.
- **Per-service stop** during backup/restore (§3.2) — whole-stack stop.
- **Cross-peer schedule conflict resolution** beyond "peer-local =
  no shared file exists" (§3.1). No consensus, no primary election.
- **Dashboard (Backups page) changes** — schedule chips, settings
  entry points on Dash2 — until Dash2 sign-off lands; this amendment
  composes by *not touching it* (S4 fence).
- **Settings travel on migrate/import/restore** (§3.1.4) — fresh
  defaults on the new host, labelled in the UI.
- **`keep-last unlimited`** and time-based retention
  (`--keep-within`): OUT v1; the number input is 1–365.
- **Scheduler HA / exactly-once**: peer-local best-effort; a peer
  that reboots mid-job settles nothing and catch-up covers the slot
  (§4.2). No job persistence migration (parent §3.4 in-memory ruling
  stands).

## 7. Session-proof + citation index (planner gates)

- **Measured grouping proof:** §1.1 — 28 snapshots / 28 groups-of-1 /
  unscoped dry-run removes 0 / scoped dry-run keep-3 removes 4
  (`forget-dryrun.log`, `dev-snaps.json`). Dev fleet at measure
  time: `scripts/dev check` EXIT 0, 10/10 fresh, peer `bbd0294b…`
  (`dev-check.log`) — the repo measured is the live dev peer's.
- **Service→volume shapes measured:** prefixed (`wp7bk1_data`) and
  no-prefix (`costs-db-data`) mounts, labels
  `com.docker.compose.service` present on all inspected containers
  (`service-mounts.log`, `service-mounts2.log`); test-p1 repo shows
  dest-received snapshots already carrying `origin=` with scoped
  paths — dest lane verified live, untouched by design.
- **Sync inclusion measured in code:** root `.ferriage/` skipped,
  in-stack dotfiles *would* sync (`sync.go:196–235`), `copyDir`
  copies dotfiles (`backup.go:751ff`) — the §3.1 rejection is
  argued from these, not assumed.
- **Key file:line:** forget sites `backup.go:1027` / `:2241`;
  dest scoped forget `destination.go:887–888`; capture seam
  `backup.go:565ff` (`captureTree`), `:622ff` (`captureVolumes`),
  `:649ff` (`resolveBackupVolumes`), `snapshot/helper.go:53ff`
  (`ListStackVolumes`); restore steps `backup.go:1794ff` (safety
  `:1817`, files `:1868`, volumes `:1894`, deploy `:1952`), adopted
  twin `:1549ff`; jobs `jobs.go:141ff` (one-active), `:181ff`
  (worker); estimate `backup.go:2299ff`; loops `main.go:523`
  (signal ctx), `:543/:546/:574` (Loop launches), `:103` (30s sync),
  `peerstats.go:47` (5s), `:409ff` (Loop shape); UI
  `StackBackups.tsx:176` (SectionShell), `:185` (component), `:567`
  (Backup-now row), `:370` (volumeNames); services enumeration
  `adopt.go:29ff/82ff`, `deploy/handler.go:798ff` (compose names),
  `:952ff` (unknownServices union rule).
- **No product code was changed by this planner session.** Exactly
  one new file (this spec) + evidence under
  `/tmp/wp7-evidence/stackbackup-schedule-planner/`. No commits, no
  STATUS/HANDOVER edits (per brief).
