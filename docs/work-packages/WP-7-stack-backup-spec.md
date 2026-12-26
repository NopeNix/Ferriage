---
date: 2026-12-24
session: 485
slug: wp7-stack-backup
topics: [backup, restic, stacks, mesh, ui]
status: frozen-by-planner-485 (STATUS rows govern after scribe)
evidence: /tmp/wp7-evidence/stackbackup-planner/ (SUMMARY.md, measureB.log, df-arm2.log, backup-json.log, raw/*.json)
---

# WP-7 stack-backup — spec (session 485 planner)

> Session-proof spec for a fresh coder. Read this file end-to-end,
> then the "Read first" list (§2). Operator decisions D1–D3 are
> APPROVED in PM chat 2026-12-24 (restated §0/§3) — do not
> re-litigate. Everything technical below is planner-decided under
> `PRODUCT.md` defaults (quality > speed, sustainable, reversible)
> and was **measured in code + live restic 0.16.4** by this planner
> session — evidence under `/tmp/wp7-evidence/stackbackup-planner/`.
> Where PM-supplied ground truth disagreed with measurement, the
> measurement wins and the delta is recorded (§2.9).

---

## 0. Operator Packet (plain — the only part the operator must judge)

**Outcome you'll see.** Every stack in the whole mesh gets a
"Back up" button (select stacks on the Stacks page → Back up; a
small dialog shows how much data each stack holds and lets you
choose "include data volumes" and "pause the stack while backing
up"). Each stack's page gains a third tab, **Backups**, listing
its snapshots with a **Restore** button per snapshot. Restoring
asks a serious confirm ("this replaces the live stack"), first
saves a safety copy of whatever is live right now, then puts the
chosen snapshot back and only calls it done when the stack is
healthy again. A new **Backups** item under Stacks in the left
menu shows one table of every peer's backup status — including
honest "no password set on that peer yet" / "peer offline" rows.

**Demo proof.** Tester slice (§6) records, on the dev host only:
before/after screenshots at 1920×1080, 1280×800 and 412px phone
for each UI surface; a live run that backs up a throwaway stack
with a fresh marker file in its volume, changes the marker,
restores that snapshot, and shows the old marker back with the
stack healthy — plus the safety snapshot present in the list.
Each UI slice ends at an operator visual sign-off gate.

**If it breaks.** A failed backup or restore says so in plain
words per stack (partial success is labelled per stack, never a
blanket green). A restore that fails halfway leaves the stack in
the named state from §3.5 (stopped, safety copy kept, both
versions listed) — never a silently half-replaced stack, never
data loss without the safety copy. Peers with no backup password
or that are offline show grey honest rows, not errors or zeros
presented as real backups.

**Tradeoff.** Backups of big stacks can take minutes, so the run
happens as a background job you can watch and leave — instead of
a new special "jobs" screen, progress reuses the existing
status-bar pattern and the Backups tab. Annoyance now: a restore
always spends time making a safety copy first. That is the
price of "never lose the live version by accident".

**My call (sustainable default).** Approved decisions D1–D3
above; background jobs for long runs (§3.4); size shown only
when honestly measurable, otherwise "size unknown" (§3.1);
no scheduling, no off-site copy in v1 (§5 OUT list).

**Reversible?** Yes, cheaply: every wire change is additive
(new optional fields, new endpoints); old peers keep today's
behaviour. Undoing the feature = revert the slice commits; the
restic repos on peers are untouched by the revert. The one
irreversible-flavoured moment — a restore replacing live
files/volumes — is gated by the destructive confirm AND the
automatic safety snapshot, so even that is undoable by restoring
the safety snapshot.

---

## 1. Why

Ferriage's restic backup engine already exists and works
(`internal/backup`, ADR 0011): incremental deduplicating
snapshots per stack or per node, retention keep-last 7, a
Settings → Backups (restic) card, MCP tools. What is missing is
the **product surface** the operator approved in five pieces:
today `GET :18080/backup` on the dev peer answers
`password_set:false, snapshots:0` (measured §2.9) because no
password env is set there; there is no per-stack backup entry
point in the Stacks UI, no per-stack snapshot list with restore,
no mesh-wide view, and **restore refuses any stack that already
exists** (`installStack` fresh-install only), so "put this
stack back to yesterday" — the core journey (`PRODUCT.md`
journey 4: "a restore actually restores") — is impossible for a
live stack. This WP wires the existing engine to the three
approved surfaces (D3a/b/c), makes restore overwrite-capable
(D1), and runs it all per owning peer across the mesh (D2),
with honest size estimates and background jobs for long runs.

## 2. Read first — Input snapshot (measured 2026-12-24 by planner; verify, don't trust)

Evidence dir: `/tmp/wp7-evidence/stackbackup-planner/` —
`SUMMARY.md` (one-page), `measureB.log` (clean restic sequence),
`df-arm2.log` (populated-volume df arm), `backup-json.log`
(`restic backup --json`), `raw/*.json`, `measure*.sh` (rerunnable).

### 2.1 Contracts & decisions to read
- `AGENTS.md` (whole file; §2 visual-first, §3 mesh-first +
  ADR 0033 payload-in-body, §5 fast loop, §7 question budget/PM v2,
  §9 test layers, §10 after-action) — already the operating contract.
- `PRODUCT.md` (journeys/anti-goals/defaults) — §0/§1 above derive from it.
- `CONCEPT.md` lines 99–114 (Backup/Restore/Export first-class:
  incremental, per-stack volumes+bind+overlay+compose+env, node
  backup, restore verification health-gated) and line 187 (restic).
- `docs/decisions/0011-restic-backup.md` (accepted: CLI-in-peer,
  repo `<stateDir>/.ferriage/restic-repo` never synced, password
  env/file-only never API, retention `forget --keep-last N
  --prune` default 7, health-gated restore, surfaces incl.
  `BackupStatus` UI).
- `docs/decisions/0022-mesh-stack-proxy.md` (accepted: reporting-
  peer proxy, `?peer=` configured-only SSRF guard, audit actor
  forwarded, owning-peer status verbatim).
- Precedents for §3.6 ADR verdict: ADR 0025 (migrations,
  async jobs + summary), ADR 0044 (deploy-jobs async pattern —
  read `docs/decisions/0044-deploy-jobs.md`), WP-7 slice 409a
  verdict recorded in `docs/work-packages/STATUS.md` row 409
  ("wire verdict ADDITIVE no-ADR (§2.2/2.4: new POST preview +
  GET migration-plan/volume-exists + per-item compose_override,
  snapshot formats untouched, F4 precedent)").

### 2.2 Backend as measured (file:line — re-verify before coding)
`internal/backup/` = `backup.go` (815l), `handler.go` (247l),
`backup_test.go` (201l, fake restic/backend harness — reuse it).

- Tags: `backup.go:511-515` `tags = ["ferriage", scope]` +
  `"stack="+stack` for stack scope; `restic backup --tag
  <comma-joined> --host ferriage <tmp>`. Scopes `ScopeStack`/
  `ScopeNode` at `backup.go:44-50`.
- Repo: `repoDir` `backup.go:137-140`
  `<stateDir>/.ferriage/restic-repo`; `ensureRepo` `:441`
  (`restic init`, needs password); retention applied **inside
  every Run** (`:521` `forget --keep-last <Keep> --prune`,
  best-effort `_ =`) and standalone `Forget` `:457`/`:777-785`.
  Keep default 7 from `FERRIAGE_BACKUP_KEEP` (`NewManager`
  `:185-194`).
- Password: `password()` `:111-126` reads
  `FERRIAGE_RESTIC_PASSWORD` else `FERRIAGE_RESTIC_PASSWORD_FILE`;
  `run()` `:420-431` passes repo+password via **child env**
  (`RESTIC_REPOSITORY`, `RESTIC_PASSWORD`), never argv. Status
  exposes only `password_set: bool` (`Status` `:67-77`).
  `unconfigured()` `:107` maps to **409 conflict** (errno class
  `"conflict"`) — password-unset surfaces as 409 today; keep.
- Run path: `Manager.Run(ctx, stack, vols)` `:458`. Adopted
  guard `:463-467`: state dir missing + `isAdopted` →
  `conflict(state.ErrAdopted(stack))` (409; wording
  `internal/state/stacks.go:119-121` "is adopted only … adopt it
  into Ferriage first (POST /stacks/{name}/adopt-state) or import
  a snapshot (POST /stacks/{name}/import)"); neither → 404
  "stack not found". `isAdopted` `:154-182` (Lister override for
  tests, else `adopt.NewClient`+`adopt.List`). Stage via
  `captureTree` `:233` (stack dir symlink-skipping `copyDir`
  `:369` + `resolveBackupVolumes` `:275`: `ListStackVolumes`
  mounts primary, label/prefix `VolumeList` scan fallback;
  `untarVolume` `:306` via daemon copy-out) into
  `os.MkdirTemp("ferriage-backup-*")`, then one restic backup,
  then forget, then `parseSnapshotID(out)` `:527` scrapes text
  `snapshot <id> saved`. **Result loses sizes today**: `Result`
  (`:85-93`) = scope/stack/snapshot/healthy/detail/pruned only;
  `out` is discarded (`_ = out` `:522`).
- Restore path: `Manager.Restore(ctx, stack, snapID, vols,
  deployFn)` `:543`. Empty `snapID` → `List()[0]` = newest of
  **the whole repo, not filtered by stack** (`:552-562`) — a
  latent wrong-stack hazard the overwrite work must fix (§3.3
  step 0). `restic restore <id> --target <tmp>` `:569`, payload
  located by `findStackPayload` `:623` (walks for
  `ferriage-backup-*` holding `stack/`) / `findNodePayloads`
  `:656`, installed by `installStack` `:687` which **refuses**:
  existing stack dir → `badRequest("stack already exists")`
  (`:689-371` in file ≈ `:369-371`), existing volume →
  `badRequest("volume already exists: "+full)` (`:388-390`).
  Health gate: caller `deployFn` (`handler.go:133-142` →
  `deploy.Deploy`); deploy error returns a Result with
  `Healthy:false` + detail, **not** an error (`backup.go:592-596`).
  Node snapshots restore every stack (loop `:580-583`) — OUT of
  scope here (§5) except preserving today's behaviour.
- Errors: `Error{Code,Msg}` `:95-108` → HTTP in
  `handler.go:227-241` (bad_request 400 / not_found 404 /
  conflict 409 / upstream 502 / default 500).
- Handler: `RegisterWith` `handler.go:31-37` —
  `GET /backup`, `POST /backup/run` (4096B body cap),
  `POST /backup/restore` (8192B), `POST /backup/forget`; wired
  `cmd/peer/main.go:198` `backup.RegisterWith(mux, stateDir,
  notifier, bus)`. Audit: `internal/audit/audit.go:56-58`
  actions `backup.run/.restore/.forget`; middleware mapping
  `internal/audit/middleware.go:189-194` by exact path
  (`/backup/run` etc.); **unknown mutating routes fall through
  to a generic record** (`middleware.go` tail: `return
  Action(p), p, true`) — new mutating routes must get explicit
  cases or they audit under raw-path action names. GETs are
  exempt. Proxy path: stack-proxy forwards on the **owning**
  peer under `/stacks/...`, so owner-side audit sees the real
  `/stacks/{name}/...` route; the reporting peer's audit must
  NOT double-record the proxy forward as a backup action
  (today proxy forwards record under their `/peer/mesh/...`
  generic action only if mutating and unmatched — check
  `classify`/prefix handling when adding proxy routes; the
  deploy precedent audits `deploy-jobs` explicitly,
  `middleware.go:237-242`).
- `Snapshot` struct `backup.go:57-65` parses restic
  `snapshots --json` **including `Summary json.RawMessage` and
  `Size uint64`** — but on the shipped restic 0.16.4 both fields
  are **absent** (measured §2.8: keys are only
  `hostname,id,paths,program_version,short_id,tags,time,tree,
  username`). `handler.toList` `handler.go:189-214` drops
  Summary anyway; API `BackupSnapshot` (§2.3) has
  id/short_id/time/tags/paths/size only. **Consequence: any
  per-snapshot size must come from `restic stats` or from the
  `backup --json` summary line at run time — never from
  `snapshots --json` on 0.16.4.** (`size` is also why
  `BackupStatus.tsx` prints `0 bytes` today for real snapshots.)

### 2.3 API types & OpenAPI as measured
- `internal/api/types.go:529-580`: `BackupSnapshot{ID,ShortID,
  Time,Tags,Paths,Size int64}`, `BackupStatus{Repo,Initialized,
  Snapshots,PasswordSet,Restic,LastBackupAt,LastBackupOK,
  LastError}`, `BackupList`, `BackupRunRequest{Stack}` (only!),
  `BackupRestoreRequest{Stack,Snapshot}`, `BackupResult{Scope,
  Stack,Snapshot,Healthy,Detail,Pruned}`.
- `internal/api/openapi.go`: paths `/backup` `:1334`,
  `/backup/run` `:1351`, `/backup/restore` `:1379`,
  `/backup/forget` `:1406`; header comment `:50-53`; component
  schemas near `:2120` (`last_backup_at` …) — **new schemas must
  be added there**. Codegen: `web/package.json:13-14`
  `"gen": "node scripts/gen-types.mjs"`, `"gen:check": "node
  scripts/gen-check.mjs"` (regenerates `web/src/api/types.ts`
  from a live peer at `$FERRIAGE_PEER_URL`, default `:18080`,
  fails on drift). `scripts/test.sh:174` wires gen:check into
  Layer 1.5. **Rule: any `internal/api/types.go` change ⇒
  `npm run gen` in `web/` in the same slice commit.**
- MCP twins exist (`internal/mcp/tools.go:532-586`
  `list_backups/run_backup/restore_backup/forget_backups`) —
  additive fields flow through JSON bodies; coder must check
  whether tool arg schemas need the new optional fields
  (nice-to-have, not a gate; do not break existing arg shapes).

### 2.4 Mesh as measured
- Stack proxy: `internal/meshread/meshread.go:3618`
  `RegisterStackProxy` — explicit per-route `mux.HandleFunc`
  lines `:3620-3648` (compose/deploy/deploy-jobs/start/stop/
  restart/DELETE/down-v/render/pull/export/import/adopt-plan/
  adopt-state/stats/services/…/console). **There is no wildcard
  proxy route** — each new proxied owner route needs its own
  line here. `serve` `:3653`: `?peer=` required (400 absent),
  `resolvePeer` `:4040` (configured URL via `PeerListURLs()` or
  ADR 0046 routed `ResolveTarget` via≠""; else 404),
  `rewritePath` `:4061-4065` `strings.Replace(p,
  "/peer/mesh/stacks", "/stacks", 1)`, timeout: GETs use
  aggregator `Timeout` (10s default, `:47`) or
  `routedCallBudget` when via-routed; **non-GET gets a 180s
  floor** (`:3685-3689`: `if timeout < 180*time.Second`) with
  the session-102 comment (120s health gate + carrier 30s
  default previously 502'd *after* the far peer succeeded).
  Audit actor: comment `:3698-3701` — BFF-set `X-Ferriage-Actor`
  forwarded by `peerCall` (`:2574+`, hop-by-hop dropped,
  routed arm clones headers + Via trail); owning peer audits
  under its own action names. Dead peer → `writeRangeErr` 502
  with `errorKind` (ADR 0018), never 500.
- Summary precedent: `internal/migrate/handler.go:53`
  `GET /peer/mesh/migrations/summary`, handler `:284-309`
  (store list → lean `api.MigrationSummary` rows →
  `MigrationSummaryListResponse{Migrations}`; types
  `internal/api/types.go:1065-1088`). NOTE: this summary is
  **reporting-peer-local** (its own job store) — it does not
  fan out to peers. For backups the global page needs per-peer
  rows, so the aggregator must fan out (pattern:
  `meshread.Aggregator.peerCall` `:2574` / stacks aggregate
  `RegisterStacks` `:2837`), or the UI calls per-peer owner
  routes. §3.4 decides: one aggregating endpoint.
- Job precedents (for §3.4): deploy-jobs ADR 0044 —
  `internal/deploy/jobs.go` (Job phases
  pulling/recreating/health-checking/done; statuses
  running/done/failed/cancelled; in-memory `JobStore`, one
  active job per stack `:164-166`, settled pruned after 20min
  `:140-149`, deep-copy snapshots) + `handler.go:1107`
  `POST /stacks/{name}/deploy-jobs` → 202 `{id}`, worker on
  `context.Background()` (migrations precedent: closing browser
  cancels nothing), GET poll, POST cancel; UI hook
  `web/src/components/deployJob.ts` (1s poll, cancel kills
  peer-side ctx). Migrations ADR 0025: persistent JSONL store
  (`internal/migrate` Store) because moves must survive peer
  restart mid-flight. Backup jobs are shorter-lived and
  idempotent-ish (a lost job = re-run), so deploy-jobs
  in-memory shape is the right precedent (§3.4).

### 2.5 Volume resolution & df facts as measured
- `internal/snapshot/plan.go:76` `PlanStack` (migration-plan):
  file NAMES + volume descs via `planStack`+`resolveVolumes`,
  **no `VolumeCopyOut`, no sizes** — the cheap-dialog-read
  precedent. `resolveVolumes` lives in `internal/snapshot`
  (Backend interface `snapshot.go:110` includes
  `VolumeInspect`); backup's twin is `resolveBackupVolumes`
  (§2.2). Adopted stacks answer compose-only plan
  (`plan.go:29-62`: `files=[compose.yaml]`, volumes empty,
  origin "adopted"; unreadable label → 404/409 honesty).
- `internal/migrate/preview.go:60-64` + `:233`: `PreviewVolume.
  Bytes` is **always 0** — "VolumeInspect omits UsageData
  outside /system/df, so v1 always answers 0". Verified live
  (§2.8): `docker volume inspect` UsageData = `null` even for a
  populated volume; only `docker system df -v` reports a size.
- Overwrite precedent (restore): `internal/snapshot/blobset.go`
  volume install ≈ `:563-595`: existing volume + `!overwrite`
  → rollback cleanup (`VolumeRemove` created) + 400; existing +
  overwrite → `VolumeRemove(full, true)` then create+populate;
  stack dir existing → `mergeStackDir` (overwrite arm) else
  rename. Backup restore should mirror this cleanup discipline
  (§3.3).

### 2.6 UI as measured
- `web/src/components/StacksTable.tsx` (446l): selection state
  `:133`, filtered-rows select-all `:183-201`, `selectedRows`
  `:203-206`, actionable predicates `actionableRow` `:88`
  (not migrating), `isStopped/isRunning` `:104/108`. Selection
  bar `:283-296` (`data-testid="stacks-selection-bar"`): count
  badge, **Migrate button only** (`migrate-open-btn` →
  `setMigrateOpen(true)`), Start/Stop subsets, Remove,
  clear-X. Dialogs mounted `:295-321` (`AddStackDialog`,
  `MigrateDialog` with `rows={selectedRows} mesh={mesh}`,
  `RemoveDialog`). Bulk lifecycle runs **sequentially per row**
  with per-row failure collection (`runLifecycle` `:249-268`:
  `failed.push(`${name}: ${msg}`)`, clear selection only on
  full success) — the partial-failure honesty pattern for
  multi-stack backup (§3.2). Mesh rows carry `peerUrl?`
  (`MeshStackRow` `:16-24`); client `stackPath` (§2.6 client)
  routes remote rows through the proxy automatically.
- `web/src/components/StackDetail.tsx` (400l): tabs are
  `"services" | "compose"` only — state `:122`, `useMedia(
  WIDE_QUERY)` with `WIDE_QUERY = "(min-width: 1600px)"`
  (`web/src/hooks/useMedia.ts:28`). **Wide mode has NO tab row**
  (`:214-273`: split services|compose with `ResizableHandle`,
  rail on its own line `:216-243`). Narrow mode `Tabs` `:275-323`
  with `forceMount` contents (`:317-322`) and
  `data-[state=inactive]:hidden` (session 120/123 keep-alive
  contract — both panes stay mounted across breakpoint).
  Adopted ⇒ `stack.origin === "adopted"` `:73`; export/import
  rail buttons `:225-241` (Import hidden when adopted).
  Calm-alert precedent **in this file** `:39-64`:
  `classifyAdoptedComposeError` (409 "is adopted only") →
  amber bordered `IoUnavailableAlert` with `role="alert"`;
  everything else raw red `stack-io-error`. Lib:
  `web/src/lib/adoptedCompose.ts` (`classifyAdoptedComposeError`
  `:28`, copy fns `:70-107`).
- `web/src/components/MigrateDialog.tsx` (651l): the approved
  dialog language to reuse — `Chip` checkbox `:101-116`,
  `SegGroup` `:119+`, `DEFAULTS` settings `:71-84` (incl.
  `include_volumes:true, stop_before_snapshot:true,
  overwrite_volumes:false, overwrite_stack:false`), preview
  fetch-on-open `:276-318` (`api.migratePreview`, loading/
  error states), `shortPeerLabel` `:55-65` (412px overflow fix),
  `ConfirmDestructive` usage for overwrites. Server settings
  type `internal/migrate/migrate.go:73` etc.
- `web/src/components/ConfirmDestructive.tsx` (session 430):
  shared modal — props `testId,title,consequences[],
  irreversible,acknowledgeLabel,acknowledgeTestId,confirmLabel,
  confirmTestId,cancelTestId?,onConfirm,onCancel`; ack checkbox
  resets on open; **Cancel holds initial focus** (safe default);
  Esc/backdrop/X → onCancel. Use verbatim for restore (§3.3).
- `web/src/components/BackupStatus.tsx` (112l): Settings →
  Defaults card (node). Honesty pattern to reuse:
  `noPassword` (`:31` `!data.status.password_set`) disables
  actions + names the env var (`:54-56`); uninitialized repo
  copy `:56`; snapshot rows id/time/tags/`{size} bytes` `:75-84`
  (size prints 0 today — §2.2). Live refetch on `backup` SSE
  topic `:27`. Client fns §2.6.
- Nav: `web/src/nav/model.ts` — `NAV` sections; Stacks section
  children: `stacks-list` "Stacks", `stacks-migrations`
  "Migrations" (both `wired:true`). Wiring: `web/src/App.tsx`
  leaf switch (`:226-239`: `stacks-migrations` →
  `<Migrations/>`, `settings-defaults` → `<DefaultsPage/>`,
  else `<Placeholder/>`), hash `#/leaf` persistence.
  Global-page pattern: `web/src/nav/Migrations.tsx` (381l —
  summary list + detail sheet, `api.migrationsSummary()`,
  `fmtBytes` from `nav/statsfmt`, DataTable usage).
- Client: `web/src/api/client.ts` — `stackPath(name, peer,
  leaf)` `:113-121` (local `/stacks/...`, remote
  `/peer/mesh/stacks/...?peer=`), backup fns `:677-720`
  (`backup() GET /backup`, `runBackup(stack)` POST body
  `{stack}`, `restoreBackup(stack, snapshot?)`,
  `forgetBackups()`) — **all local-only today (no peer arg)**;
  `migrationPlan` `:214-220` is the peer-aware GET precedent;
  `useDeployJob` hook pattern `components/deployJob.ts:1-60`.
  Types mirror in `web/src/api/types.ts:214-256` (generated —
  hand-edit only via `npm run gen`).

### 2.7 Scripts / gates as measured
- `scripts/test.sh --fast` = Layer 1. Buckets (era note session
  399+: **7 passed/0 failed**): gofmt, go vet, golangci-lint
  (optional skip), `go test ./...`, web lint, web tsc, web test
  (`scripts/test.sh:82-126`). Layer 1.5 (not in --fast): CLI
  e2e + `gen:check` (`:174`). Layer 3: Playwright PNG baselines
  vs `tests/baselines/` (`:851-881`).
- Fast loop (AGENTS §5): `scripts/dev refresh-go` (host binary +
  `deploy/dev/docker-compose.fast.yml` overlay — mounts only,
  **no env surface**, see §3.5), `refresh-ui`, `scripts/dev
  check` (hash table; stale-binary trap).
- Password injection surfaces (measured):
  `deploy/docker-compose.yml:71-73` peer env
  `FERRIAGE_RESTIC_PASSWORD: ${FERRIAGE_RESTIC_PASSWORD:-}` +
  `..._FILE` + `FERRIAGE_BACKUP_KEEP:-7` (host env interpolation);
  `scripts/test-peers.sh:116-141` generates a per-peer compose
  overlay echoing `environment:` lines (`FERRIAGE_ADDR`,
  `FERRIAGE_STATE_DIR`, `GOMEMLIMIT`, bootstrap map) — the place
  to add one conditional echo line (§3.5). No restic env exists
  in `scripts/test-peers.yml` today.

### 2.8 Restic 0.16.4 measurements (this session; rerunnable scripts in evidence dir)
Throwaway repo+volume `wp7probe_data` under `/tmp`/peer image
(`nopenix/ferriage:skeleton`, `restic 0.16.4 compiled with
go1.22.5`), staged payload files 1,000,000 + 2,500,000 +
123,456 (+500,000 in B3) bytes, stack file 40B. Cleanup verified
(volume gone, repos deleted).

| Source | Measured | Verdict for estimate |
|---|---|---|
| `snapshots --json` (0.16.4) | keys only `hostname,id,paths,program_version,short_id,tags,time,tree,username`; **`size` absent, `summary` absent** on every snapshot | Useless for size on shipped restic. PM ground truth "Summary parsed but dropped" is true in code but moot: nothing to parse. |
| `restic backup --json` summary line | B1: `data_added:1002181, total_bytes_processed:1000000, total_duration:0.30, snapshot_id:…`; B2 (no change): `data_added:349, files_unmodified:1` | **The incremental truth, at run time only.** Capture it during Run (replace text scrape) → per-snapshot `data_added` persistable in Result. |
| `restic stats --json <id>` (restore-size) | `total_size = logical bytes` (4,123,469 ≈ staged file bytes 4,123,456 + tree overhead), `total_file_count` | Per-snapshot logical size on demand; cost = one stats call per snapshot (walks trees — seconds for big repos). Use lazily (list endpoint optional field), never in dialog-open path for all snapshots. |
| `restic stats --json --mode raw-data` | `total_size` (stored-ish), `total_uncompressed_size`, compression fields | Repo accounting, not a user estimate. Skip v1. |
| `docker system df -v` | populated volume: `wp7probe_data 4.123MB` ✓ correct; **whole-daemon cost 3.92s** (DF_NS=3923398433) on this fleet (2s empty) — enumerates every image/container/volume | Correct but too expensive + too broad for a dialog open; also unavailable via the Go volume backend surface used by backup (would need a new daemon call + parsing). **Rejected as estimate source** (keep 0/unknown honesty like preview.go). |
| `VolumeInspect` UsageData | `null` even populated (confirming `preview.go:60-64`) | No source. |
| Staged-tree logical walk (`captureTree` output / `du -sb`) | stack 4,136B (du incl. dir blocks) vs file-sum 40B; volumes 4,127,552B du vs 4,123,456B file-sum. Walk cost = the capture itself (copy-out per volume) — i.e. doing the backup to measure it | File-sum walk of the **state dir** is cheap (regular files only); volume logical size without copy-out has **no honest cheap source** (df rejected above). Measure before capture only where free; else unknown. |

Sequence B (text output, same payload): B1 first
`Added to the repository: 3.459 MiB (3.458 MiB stored)`,
`processed 4 files, 3.456 MiB`; B2 no-change `Added: 349 B
(289 B stored)`; B3 +500,000B file `Added: 491.479 KiB`,
`processed 5 files, 3.932 MiB`. First vs incremental is
unmistakable in `data_added` and in the text line — wording in
§3.1 uses exactly this.

Retention empirical: `restic forget --keep-last 2 --prune` on
4 snapshots left the 2 newest (ids `ed2b8ee4,a0c99f22`).
Note: keep-last is **global per repo**, not per stack — a node
repo mixing stacks+node snapshots keeps the last N overall
(today's behaviour; safety-snapshot interplay decided §3.3).

### 2.9 Corrections to PM-supplied ground truth (measured wins)
1. **Live dev peer**: `GET :18080/backup` →
   `{"repo":"/stacks/.ferriage/restic-repo","initialized":true,
   "snapshots":0,"password_set":false}` — PM said
   `password_set:false, snapshots:0` ✓, but `initialized` is
   **true** (empty repo dir exists), not false. Specs/tests must
   not assume initialized=false ⇒ never-backed-up.
2. **`Snapshot.Summary`/`Size`**: present in Go struct, dropped
   in `toList` ✓ — but on restic 0.16.4 the JSON fields simply
   **do not exist** (measured). Any design reading size from
   `snapshots --json` would fabricate zeros. §3.1 sources sizes
   from `backup --json` (run time) + `stats` (on demand) only.
3. **"Stacks page selection bar: only Migrate button"** —
   imprecise: bar also has Start/Stop/Remove/clear
   (`StacksTable.tsx:283-312`). The Backup button joins that
   bar; no other semantics change.
4. **Migrations summary is reporting-peer-local**, not a mesh
   fan-out (§2.4) — the global Backups page cannot copy its
   handler shape verbatim; §3.4 specifies the aggregating
   variant.
5. All other PM claims verified true as stated (tags, repo
   path, password discipline, keep-last 7, `installStack`
   refusals, `Bytes:0`, proxy rewritePath/180s, UI files).

---

## 3. Decision (target shape)

### 3.1 Size estimate — honest sources only (§2.8 evidence)

**Estimate endpoint** (owner peer, per stack):
`GET /stacks/{name}/backup-estimate?include_volumes=<bool>` —
wait, ADR 0033: payload data in body, query for routing only.
A GET with a boolean query is routing-shaped, but to stay
ADR-0033-clean make it **POST** `/stacks/{name}/backup-estimate`
with body `{"include_volumes":true}` (read-only POST precedent:
`/peer/mesh/expand`, `/update/check` — audit-exempt explicitly,
§3.4). Response (additive types in `internal/api/types.go` +
openapi + gen):

```json
{
  "stack": "demo",
  "include_volumes": true,
  "files_bytes": 4096,          // state-dir regular-file sum; 0 = unknown/empty, see notes
  "volumes": [{"name":"data","full":"demo_data","bytes":0}],
  "volumes_bytes": 0,           // 0 = unknown (never fabricated)
  "total_bytes": 0,             // sum of KNOWN parts only; 0 = unknown
  "complete": false,            // true only if every part measured
  "has_snapshots": false,       // repo has >=1 snapshot for this stack
  "last_added_bytes": 0,        // data_added of newest stack snapshot, 0 = none/unknown
  "last_total_bytes": 0,        // total_bytes_processed of newest, 0 = none/unknown
  "notes": ["volume sizes are not measurable without copying — shown as unknown"]
}
```

Rules:
- `files_bytes`: walk the stack state dir summing regular-file
  sizes (same symlink-skip discipline as `copyDir`,
  `backup.go:369`). Cheap (local FS), dialog-open-safe.
  Unreadable ⇒ 0 + note, never an error that kills the dialog.
- Per-volume `bytes`: **0 = unknown, always in v1** — the only
  correct source (`system df`) costs ~4s whole-daemon per call
  (§2.8) and no Go backend surface exists; `VolumeInspect`
  gives null. Do NOT call df from this endpoint. (Precedent:
  `preview.go:233` Bytes:0 with the same honesty comment —
  mirror the comment.)
- `last_added_bytes`/`last_total_bytes`: from the run-time
  `backup --json` summary captured by Slice A (§3.6) and stored
  **where?** Options weighed: (a) parse `stats` per snapshot at
  estimate time — one stats call on the newest stack snapshot
  only, gives logical `total_size` (= last_total_bytes honest
  equivalent) but NOT `data_added`; (b) persist run summaries
  in a small peer-local JSONL sidecar under `.ferriage/`
  (like audit/migrations stores) keyed by snapshot id.
  **Decision: (b) is over-built for v1; use (a) plus run-time
  capture for the *result* only.** I.e.:
  - `POST /backup/run` result gains `data_added_bytes` +
    `total_bytes_processed` parsed from `restic backup --json`
    summary line (measured fields §2.8; replace/extend the
    `parseSnapshotID` text scrape — keep text fallback).
  - Estimate's `last_*` = `restic stats --json <newest-stack-id>`
    `total_size` → `last_total_bytes`; `last_added_bytes` stays
    0/unknown in the estimate (labelled "last backup added:
    unknown" or omit in UI copy — UI shows it only when >0).
  - One stats call on dialog open for ≤1 snapshot per stack:
    acceptable (local repo). If stats fails/times out →
    zeros + note, dialog still opens.
- **Wording (exact strings for UI, honest about first vs
  incremental):**
  - No snapshots for stack: "First backup copies everything —
    about {total} (files {files}[ + volumes, size unknown])."
  - Has snapshots: "Last whole-stack size {last_total}; a new
    backup only stores what changed since (usually far less)."
  - After an actual run (job result): "Backed up: {data_added}
    new data stored ({total_bytes_processed} scanned)" — B1/B2
    numbers above are the shape; a no-change run must read as
    "~0 new data", never as a full-size backup.
- `complete:false` whenever any part is 0-unknown; UI renders
  "unknown" text, never "0 B" for volumes.

### 3.2 Backup-run options (additive, defaults preserve today)

`BackupRunRequest` gains optional fields (Go zero values =
today's behaviour; JSON omitempty):

```go
type BackupRunRequest struct {
    Stack string `json:"stack,omitempty"`
    IncludeVolumes *bool `json:"include_volumes,omitempty"` // nil = true (today: always capture)
    StopDuringBackup *bool `json:"stop_during_backup,omitempty"` // nil = false (today: never stop)
}
```

Pointer bools (not bare bool) so "absent" ≠ "false" is
preservable and old clients keep working; MCP/CLI untouched
unless trivial.

- `include_volumes=false`: `captureTree` variant stages stack
  files only (skip `resolveBackupVolumes` loop). Snapshot stays
  restic-format; restore of such a snapshot with volumes
  requested later must say the snapshot has no volume data
  (payload has no `volumes/` entries — detectable at restore;
  §3.3 step "payload check"). UI chip default **on** (Migrate
  dialog precedent `include_volumes:true`).
- `stop_during_backup=true`: before capture, stop the stack the
  migrate way (`orchestrate.go:440` stop-before-snapshot
  precedent; peer-side `deploy.Stop(ctx, stackDir, cfg)`
  `deploy.go:427` — compose stop, containers kept), capture,
  then **restart only if it was running before** (wasRunning
  check = running_count>0 via adopt list or stopped-marker;
  migrate precedent tracks `wasRunning`). Failure honesty:
  stop fails → abort run, stack untouched, error says so;
  capture fails → attempt restart, result/error names both
  ("backup failed: X; stack was restarted" / "...; stack LEFT
  STOPPED — start it from the Stacks page"). Never silently
  leave it stopped. Adopted stacks already 409 before this
  (§2.2) — stop logic is state-stacks only. Wiring: backup
  Manager needs a stop/start func injected like `deployFn`
  (handler builds it from `deploy` pkg; tests fake it).
- Multi-stack (dialog) semantics: **one run per stack, on its
  owning peer** (D2). UI runs sequentially (StacksTable
  `runLifecycle` precedent §2.6), collects per-stack outcomes,
  dialog/report shows per-stack rows: done (snapshot id +
  data_added), failed (message), skipped (adopted/password).
  Selection is never cleared on partial failure (same rule).
  No new multi-stack server endpoint in v1.

### 3.3 Overwrite restore semantics (D1) — exact order & failure honesty

New additive field on `BackupRestoreRequest`:
`Overwrite *bool json:"overwrite,omitempty"` (nil/false =
today's fresh-install-only behaviour, byte-identical).
`Manager.Restore` gains an options param (struct, not 6 bools).
**Step 0 (both modes):** resolve target snapshot by stack tag
when `snapID==""` (filter `List()` by `stack=<name>` tag,
newest first) — fixes the repo-wide-latest hazard (§2.2);
explicit id must carry the requested stack's tag or 400
"snapshot does not belong to stack X" (node snapshots: explicit
`-node` flow unchanged, out of scope §5).

Order for `overwrite=true` (each step's failure state MUST be
reported verbatim in `Result.Detail` + a machine field
`phase` — see below):

1. **Safety snapshot first.** Run a normal stack backup of the
   live stack (respecting the restore request's
   `include_volumes` if sent, else true) tagged additionally
   `pre-restore` (tags become `ferriage,stack,stack=<n>,
   pre-restore`). If it fails → **abort, nothing touched**,
   error names the safety failure. Its snapshot id returns in
   every later outcome (`Result.SafetySnapshot`).
   Retention: it counts toward keep-last like any snapshot
   (Run already forgets; §2.8 global keep-last) — consequence
   documented, accepted (keep-last 7 default; safety copies
   are the most valuable snapshots to keep — if anything,
   they evict the oldest ordinary ones first by recency).
2. **Stop the stack** (`deploy.Stop`, containers kept — NOT
   DownV: files/volumes are replaced explicitly below).
   Stop fails → abort; stack still live as before; safety
   snapshot exists (harmless).
3. **Replace files.** Move live `<stateDir>/<stack>` aside to
   `<stateDir>/.ferriage/restore-staging-<stack>-<ts>/old`
   (rename, same FS — atomic-ish, never copy-over-live), then
   install payload `stack/` into place (reuse `installStack`
   copy path). Rename fails → attempt rollback rename back,
   report both.
4. **Replace volumes.** For each payload volume: existing
   `VolumeRemove(full, true)` (blobset overwrite precedent
   §2.5) → `VolumeCreate` → `populateVolume`. For each live
   volume **not** in payload: leave it (warn in detail) —
   never delete data the snapshot doesn't know about.
   `include_volumes=false` restore (payload has no volumes):
   skip this step entirely, detail says "volumes kept as-is".
   Failure mid-volume → stack stays stopped, files already
   replaced, safety snapshot + `old/` staging intact; detail
   phase=`volumes`, message names the volume; UI offers
   "restore the safety snapshot" as the recovery path (it is
   one click in the Backups tab). Do NOT auto-rollback volumes
   (asymmetric state is worse than a named stopped stack with
   a safety copy).
5. **Deploy health-gated** (existing `deployFn`). Unhealthy/
   error → files+volumes stay replaced (that IS the restore),
   `Healthy:false` + detail (existing shape `backup.go:592`);
   stack may be running-unhealthy — honest, user-actionable.
   Never auto-revert to safety (operator chose the snapshot).
6. Cleanup: remove `old/` staging only on full success
   (healthy or unhealthy-but-deployed? — **only when step 5
   deployed at all**; on deploy error keep `old/` and say so).
   Pre-existing staging dirs from crashed restores: next
   overwrite restore for that stack removes/replaces its own
   staging (name is per-stack deterministic + ts suffix;
   sweep `restore-staging-<stack>-*` older than the run start).

`Result` gains (all omitempty, additive):
`Phase string` (`safety|stop|files|volumes|deploy|done`),
`SafetySnapshot string`, `DataAddedBytes int64`,
`TotalBytesProcessed int64`, `StagedKept bool`.
Audit: still `backup.restore` (same action); detail carries
phase. Notify `backup.failed` on abort phases safety/stop/
files/volumes (existing handler notifies on error return;
deploy-unhealthy is a Result not error today — keep).

Fresh-install path (`overwrite` absent/false) unchanged
except step-0 tag filtering. `installStack` refusals stay for
that path.

### 3.4 Mesh design (D2) — summary + owner proxy + LONG-RUN decision

**Owner routes (per stack, on the owning peer)** — new in
`internal/backup/handler.go` RegisterWith, all POST-reads
audit-exempt or GETs (§2.2 audit rules):
- `POST /stacks/{name}/backup-estimate` (§3.1) — read-only POST
  (ADR 0033), audit-exempt explicitly.
- Per-stack list: extend existing `GET /backup` filtering?
  **Decision: `GET /stacks/{name}/backups`** → `BackupList`
  shape filtered to this stack's tag (+ status block of the
  owner). Rationale: stack-scoped, proxy-rewritable (below),
  reuses `Manager.List` internally; `/backup` stays the node
  surface for Settings/MCP.
- Run/restore jobs (below) under `/stacks/{name}/backup-jobs…`
  (deploy-jobs naming precedent, proxy-friendly).

**Proxy registration** (`meshread.RegisterStackProxy`,
explicit lines — there is no wildcard, §2.4):
```
POST /peer/mesh/stacks/{name}/backup-estimate
GET  /peer/mesh/stacks/{name}/backups
POST /peer/mesh/stacks/{name}/backup-jobs
GET  /peer/mesh/stacks/{name}/backup-jobs/{id}
POST /peer/mesh/stacks/{name}/backup-jobs/{id}/cancel
```
`rewritePath` maps them to `/stacks/{name}/backups…` ✓
(mechanical `Replace`). SSRF/audit/budget inherited:
configured-peer-only `resolvePeer`, actor forwarded,
owner audits; reporting peer must not generic-audit the
forward as its own backup action — verify against
`middleware.go` classification and add explicit exemptions
for the proxy GET/POST-estimate (mutating-looking POSTs on
the reporting peer: estimate is on the **exempt list**;
backup-jobs POST start is audited reporting-side as generic
path action unless classified — mirror deploy-jobs explicit
case `ActionDeploy`? No: add `backup-jobs` under
`/peer/mesh/stacks/` → `ActionBackupRun` reporting-side too?
**Decide: do not double-audit.** Reporting peer records
nothing for proxy forwards (owner records the real action,
ADR 0022 "one entry per real action, recorded where it
happened"); add proxy-path exemptions mirroring the existing
`/peer/mesh/stacks/` GET/log exemptions. Tester proves
exactly one audit entry lands on the owner.)

Budgets: estimate GET/POST = read (10s default; stats call
inside must be bounded <8s by ctx — on timeout return zeros+
note, never hang the dialog). List = read.

**LONG-RUN decision: async jobs, not sync-with-180s.**
Evidence: proxy non-GET floor is 180s (§2.4) and even that
502'd historically at 120s health gates; a multi-GB volume
capture (daemon copy-out + restic) routinely exceeds 180s,
and a sync 502 *after* the owner finished is the worst honest
failure (session-102 lesson, quoted in `serve` comment).
Deploy-jobs (ADR 0044) solved exactly this shape: 202 +
poll + cancel, worker detached from request ctx.
**Therefore:**
- `POST /backup/run` (local, sync) **stays sync** for
  Settings/MCP/CLI compat — but gains `?async`… no: new owner
  routes only:
  `POST /stacks/{name}/backup-jobs` `{include_volumes?,
  stop_during_backup?}` → 202 `{id}`; worker calls
  `Manager.Run` with options; `GET …/backup-jobs/{id}` →
  job snapshot `{id, stack, kind:"backup"|"restore",
  status, phase, result?, error?, safety_snapshot?,
  started_at, finished_at}`; `POST …/{id}/cancel` →
  ctx cancel (restic child dies with ctx via
  `exec.CommandContext` — verify capture loop honours ctx;
  `captureTree` threads ctx ✓, `untarVolume` copies honour
  ctx only via backend — best-effort, documented).
  One active job per stack (deploy-jobs `activeFor` rule →
  409 with running job id). In-memory store, settled pruned
  20min (deploy precedent). Peer restart drops jobs —
  acceptable (re-run; migrations-grade persistence is OUT).
- Restore-overwrite via proxy: same job family,
  `POST /stacks/{name}/backup-jobs` with
  `{"kind":"restore","snapshot":"<id>","overwrite":true,
  "include_volumes":true}`. Local `POST /backup/restore`
  stays sync (Settings card/CLI), gains the overwrite field.
- UI: BackupDialog + Backups tab poll the job (1s,
  deployJob.ts pattern — extract/generalise hook
  `useBackupJob` mirroring `useDeployJob`; do NOT fork
  deployJob.ts semantics).

**Global summary endpoint** (Backups page, D3c):
`GET /peer/mesh/backups/summary` on the reporting peer —
aggregates by fanning out `GET /backup` (status only needed:
password_set/initialized/snapshots/last_*) to self + every
configured peer via `Aggregator.peerCall` (10s budget,
concurrent, per-peer failure isolated). Shape (lean, summary
precedent §2.4):

```json
{"peers":[
  {"peer":"self","hostname":"this peer","reachable":true,
   "password_set":false,"initialized":true,"snapshots":0,
   "last_backup_at":"","error":""},
  {"peer":"http://…","hostname":"…","reachable":false,
   "password_set":false,"initialized":false,"snapshots":0,
   "error":"peer unreachable: …"}
]}
```
Honesty rules: offline peer → `reachable:false` + error text,
**zero = "unknown because offline", never presented as a real
0** (UI copy distinguishes). password_set:false →
reachable row with that flag (UI: "backups off — no password
on that peer"). Self always first. No snapshot listing here
(page drill-down goes to StackDetail Backups tab via proxy).
Audit: GET exempt. Cache: none (live fan-out; page is
operator-opened, SSE `backup` topic refetch like
BackupStatus).

### 3.5 Live-proof password provisioning (Slice tester, dev host only)

Goal: ONE throwaway test peer gets a restic password; dev peer
(`:18080`) and prod untouched; secret never committed/printed.

Mechanism (measured §2.7 — pick the file-password arm, it
matches ADR 0011 and never puts the secret in `ps`/compose env
echo):
1. Tester (run as user): `install -m 600 /dev/null
   ~/.config/ferriage-wp7-test/restic.pw` then write a
   generated throwaway password into it (600, owner-only,
   dir 700). Never `echo` it to logs/chat/evidence; evidence
   records only `password_set:true` + file mode (`stat -c %a`).
2. Injection into ONE test peer: `scripts/test-peers.sh`
   overlay generator (§2.7, the `environment:` echo block
   ~`:116-141`) — coder adds ONE conditional block in Slice A
   or tester slice (decided in §3.6 fence): if
   `~/.config/ferriage-wp7-test/restic.pw` exists, emit for
   peer p1 only:
   ```
   echo "      FERRIAGE_RESTIC_PASSWORD_FILE: /run/secrets/restic.pw"
   volumes: - $HOME/.config/ferriage-wp7-test/restic.pw:/run/secrets/restic.pw:ro
   ```
   (mount line joins the existing per-peer `volumes:` echo
   block). Absent file ⇒ emits nothing (today's behaviour).
   Dev peer uses `deploy/docker-compose.yml:71-72` host-env
   interpolation — tester must NOT export
   `FERRIAGE_RESTIC_PASSWORD` globally (would hit dev peer on
   next recreate); the file arm on p1 only is the whole point.
3. Proof: `GET p1:8080/backup` → `password_set:true`;
   run backup → restore-overwrite smoke on a throwaway stack.
   Teardown: stop test peers, `shred -u` the pw file (or
   `rm` + note), verify dev peer still `password_set:false`.
4. AGENTS §5 respected: test-peers are dev DinD peers, not
   PROD LAN hosts; no SSH onboarding involved.

### 3.6 Slice chain (PM chain CONFIRMED with two amendments)

Amendments vs PM draft: (i) **estimate+options+summary fields
travel together** in Slice A (they share `captureTree`/
`Run` surgery — splitting them would touch the same lines
twice); (ii) **jobs are Slice B's second half, not C** —
overwrite restore over the proxy without jobs re-creates the
180s-sync trap inside Slice C; mesh proxy (C) then only adds
routes+summaries over already-jobbed owner endpoints.

| Slice | Fence (may touch) | Must achieve | Gates |
|---|---|---|---|
| **A backend-A** | `internal/backup/{backup,handler,backup_test}.go`, `internal/api/{types,openapi}.go`, `internal/audit/{middleware,audit}.go` (new-route classification only), `web/src/api/types.ts` (via `npm run gen` only), MCP arg schemas in `internal/mcp/tools.go` **only if** trivially additive | §3.1 estimate endpoint + `last_total` via stats; §3.2 options (`include_volumes`, `stop_during_backup`); run `--json` capture → `Result.DataAddedBytes/TotalBytesProcessed/SafetySnapshot/Phase` fields (Phase used by B); `GET /stacks/{name}/backups`; step-0 tag-filtered latest (fix §2.2 hazard) | Layer1 7/0; gen:check; unit tests (fake backend: files-only capture, stop-fail abort, stats-zero honesty, adopted 409, password-unset 409) |
| **B backend-B** | `internal/backup/*`, `internal/deploy/{deploy,handler,jobs}.go` **read-only reuse** (inject stop/deploy fns; no edits unless a shared seam is missing — then stop and escalate), new `internal/backup/jobs.go` (+test), `internal/api/{types,openapi}.go`, audit classifications | §3.3 overwrite restore full order; backup/restore job store + owner routes `/stacks/{name}/backup-jobs…`; cancel; one-active-per-stack 409 | Layer1 7/0; gen:check; unit tests (safety-first abort, phase honesty each failure, old-staging keep/clean, files-only restore keeps volumes, wrong-stack snapshot 400) |
| **C backend-C** | `internal/meshread/meshread.go` (proxy lines + summary handler — summary may live in `internal/backup/summary.go` new file, registered from `cmd/peer/main.go`), `cmd/peer/main.go` (wiring only), `internal/api/{types,openapi}.go`, `internal/audit/middleware.go` (proxy exemptions), `web/src/api/types.ts` via gen | §3.4 proxy routes ×5; `GET /peer/mesh/backups/summary` fan-out; exactly-one-audit-entry proof in tests (httptest owner+proxy) | Layer1 7/0; gen:check; `scripts/dev check` after refresh-go |
| **UI-1** | `web/src/components/StacksTable.tsx`, **new** `web/src/components/BackupDialog.tsx`, `web/src/components/BackupDialog.test.tsx`, `web/src/api/client.ts` (peer-aware backup fns + estimate), `web/src/lib/adoptedCompose.ts` (only if a backup copy fn is needed — else local), `tests/baselines/*backup*` | D3a: Backup button in selection bar (§2.6 slot, next to Migrate); dialog = MigrateDialog language (chips: include volumes default on, stop-during-backup default off; per-row estimate lines §3.1 wording; adopted rows shown disabled with calm copy, never selectable-silent); run = sequential per-stack jobs on owners, per-stack result rows (§3.2); **NO restore button anywhere in UI-1** | Layer1 7/0; PNG baselines 1920/1280/412 (dialog open + partial-failure state); **operator visual sign-off** |
| **UI-2** | `web/src/components/StackDetail.tsx`, **new** `web/src/components/StackBackups.tsx` (+test), `web/src/api/client.ts`, `tests/baselines/*backuptab*` | D3b: third tab "Backups" (`tab` union + `TabsTrigger` `tab-backups`) in narrow mode; **wide ≥1600px (no tab row today): Backups becomes a third split pane? NO — decision: wide mode gets the tab as a rail button that opens the same panel as a sheet/full-width pane swap…** — see decision note below. Per-snapshot rows (id short, time, tags incl `pre-restore` badge, size-or-unknown); Restore per row → `ConfirmDestructive` (consequences name stack+snapshot time; irreversible line replaced by safety-snapshot truth: "A safety copy of the current state is saved first — you can restore that instead." but ack still required) → restore job → status via DeployStatusBar pattern; adopted stack ⇒ calm amber unavailable panel (IoUnavailableAlert pattern §2.6), no dead buttons; password-unset peer ⇒ calm panel naming env var (BackupStatus copy precedent) | Layer1 7/0; PNG 1920/1280/412 (tab + confirm modal); **operator sign-off** |
| **UI-3** | `web/src/nav/model.ts` (one leaf), `web/src/App.tsx` (one branch), **new** `web/src/nav/Backups.tsx` (+test), `web/src/api/client.ts` (summary fn), `tests/baselines/*backups-page*` | D3c: Stacks section leaf `stacks-backups` "Backups" (icon `DatabaseBackup` lucide, as in BackupStatus); one DataTable over summary rows (peer/hostname, reachable, password_set, snapshots, last backup, error/calm note); offline/password rows honest (§3.4); row click → Stacks page filtered? NO deep-link magic v1: row click opens that peer's first stack? — **decision: no click action v1** (title tooltip "open the stack to restore"); SSE `backup` topic refetch | Layer1 7/0; PNG 1920/1280/412; **operator sign-off** |
| **tester** | no product files (evidence only under `/tmp/wp7-evidence/stackbackup-tester/`) | §3.5 password/live proof on p1: backup→mutate→overwrite-restore→marker+healthy; safety snapshot listed; adopted 409 calm UI; password-unset peer row; offline peer row (stop p5); one-audit-entry check; fresh `scripts/dev check` | tester PASS/FAIL per §4 arms |
| **scribe** | records only (STATUS/HANDOVER/memory) | close-out commit(s) per AGENTS §10 | — |

**Wide-mode Backups decision (UI-2):** StackDetail wide mode
(`StackDetail.tsx:214`) is a 2-pane split with a resizable
handle and session-120/123 "one tree" keep-alive (console WS +
editor survive breakpoint crossings). Adding a third split
pane breaks that contract and the split-fr persistence
(`lib/sizes`). **Decision: in wide mode, "Backups" is a rail
button (next to Export/Import, `stack-backups` testid) that
swaps the right pane content** (`split-compose` div renders
`<StackBackups/>` instead of compose while active, with a
close affordance returning to compose; services pane untouched;
state owned in StackDetail like `panelState`). Narrow mode:
real third tab. Both render the same `StackBackups` component;
forceMount/keep-alive semantics preserved (backups panel has
no WS/editor state to preserve; job polling lives in the hook).
If the coder finds the pane-swap materially fights the
120/123 contract, STOP and escalate to PM — do not ship a
3-pane redesign silently.

**Every slice:** `scripts/test.sh --fast` = **7/0** before
commit (AGENTS §9/§10, pre-commit hook = Layer 1); type changes
⇒ `cd web && npm run gen` + gen:check clean; Go changes ⇒
`scripts/dev refresh-go` + `scripts/dev check` (hashes, not
memory); UI slices ⇒ PNG baselines at **1920×1080 + 1280×800 +
412px phone** before/after (AGENTS §2) + operator sign-off
gate (§0). Never commit between micro-iterations (§5 fast loop).

### 3.7 ADR verdict — NO new ADR required (additive wire)

Ruled explicitly: **additive, no ADR**, per precedents:
- 409a verdict (STATUS row 409): new POST preview + GET
  plan/exists + per-item fields = additive/no-ADR because
  snapshot formats untouched (F4 precedent). Here: restic
  repo format, snapshot payload (`stack/`+`volumes/` tree),
  tags, and `.ferriage/` layout are **unchanged**; new fields
  are omitempty JSON on existing bodies + new endpoints;
  old peers/clients keep working (pointer-bool options,
  zero-valued new Result fields).
- Snapshot parity precedent: ADR 0002 payload reuse (§3.3
  replaces files/volumes with the same payload via the same
  populate path) — no format change.
- AGENTS §3 sacredness: state-sync format, snapshot format,
  node identity unchanged ⇒ no migration note needed. Proxy
  routes are ADR 0022's established mechanism (new lines, same
  contract); summary endpoint mirrors ADR 0025/0028 summary
  shape. The one behaviour *fix* (tag-filtered latest,
  §3.3 step 0) only narrows an existing ambiguous lookup to
  its documented intent ("latest of that stack",
  `types.go:565-566` comment) — bugfix, not wire change.
- If a coder finds any of the above false in code (e.g. a
  payload change proves necessary), STOP: that becomes an
  ADR-gated deviation per planner contract, operator packet
  via PM — never silent.

### 3.8 Honesty arms (each must be visible, calm where precedented)

| Arm | Backend (measured today) | UI must show |
|---|---|---|
| Adopted stack | 409 `ErrAdopted` on run (`backup.go:465`); estimate/list: secret? No — estimate for adopted: files_bytes 0 + note "external stack — import into Ferriage to back up" (do NOT fabricate a walk of the checkout); list: calm 200 with empty snapshots + origin note OR proxy 409 passthrough — **decision: owner `GET /stacks/{name}/backups` returns 200 `{status, snapshots:[], adopted:true}`** (new omitempty field) so remote rows render calmly; jobs POST start → 409 ErrAdopted passthrough | Amber `IoUnavailableAlert`-pattern panel (C5/317 precedent, `StackDetail.tsx:50-64`): "This stack is external — import it into Ferriage first, then it can be backed up." BackupDialog row disabled with same copy. Never raw-red 409 dump. |
| Remote stack | Owner runs everything (D2); proxy passthrough status verbatim (ADR 0022) | Dialog rows labelled by host (shortPeerLabel pattern); failures name the peer. |
| Password-unset peer | Run/restore/jobs → 409 unconfigured (today); estimate/list answer honestly (`password_set:false` in status) | BackupStatus copy pattern (§2.6): actions disabled, "No password configured on that peer (FERRIAGE_RESTIC_PASSWORD) — backups are off until one is set." Global page row flag. |
| Repo uninitialized | `List` returns initialized:false + empty (today `:475-477`); estimate `has_snapshots:false` | "No backups yet — the first backup creates the repo." (BackupStatus `:56` wording precedent.) Note live dev peer is initialized:true with 0 snapshots (§2.9.1) — copy must key off snapshots count, not initialized. |
| Stack running during capture | Default (no stop): capture is copy-out of live volumes — same as today/migrate-without-stop; torn-read risk is the operator's opt-in | Dialog chip copy: "Pause the stack while backing up (recommended for databases) — it stops, backs up, then starts again." Unchecked = today's behaviour, labelled implicitly by absence. Never claim consistency when not stopped. |
| Snapshot has no volumes (files-only backup) restored with volumes | Payload lacks `volumes/` children — detectable (§3.3.4) | Confirm modal consequence line: "This snapshot was taken without data volumes — volumes stay as they are now." Restore proceeds files-only. |
| Wrong-stack snapshot id | 400 (§3.3 step 0) | Error text verbatim in calm red inline (not modal crash); tab stays. |
| Peer offline (global page / dialog) | Proxy 502 error_kind / summary reachable:false | Grey row "peer offline — backup status unknown"; dialog row "couldn't reach {host}". Never 0-as-data. |

## 4. Acceptance proof (per slice; tester owns the live legs)

Layer 1 (every slice): `scripts/test.sh --fast` → **7 passed,
0 failed**, EXIT 0 (quote the summary line). Type-touching
slices: `npm run gen` committed + `gen:check` clean (Layer 1.5
arm). Go slices: `scripts/dev refresh-go` then
`scripts/dev check` fresh for the dev peer (quote hashes).
UI slices: before/after PNGs 1920×1080, 1280×800, 412px in
`tests/baselines/` naming convention `<slice>-after-<surface>-
<width>.png`, diff described in chat, **operator visual
sign-off recorded per slice** (verbatim word).

Tester live arms (dev host, §3.5 provisioned p1):
1. Marker round-trip: throwaway stack+volume on p1, write
   marker-v1 → backup (job) → rewrite marker-v2 + edit compose
   → overwrite-restore snapshot → marker-v1 on disk, stack
   healthy (job result + `docker compose ps`).
2. Safety: pre-restore snapshot exists with `pre-restore` tag;
   restoring IT brings back marker-v2.
3. Files-only: backup with include_volumes=false → restore →
   files reverted, volume marker unchanged.
4. Stop option: running stack + stop_during_backup → job
   result shows restart; stack running after. Capture-fail arm
   may be unit-only (fake backend) — label honestly.
5. Adopted stack on p1: dialog row disabled/calm; direct API
   409 verbatim `is adopted only`.
6. Password-unset peer (p2, no pw file): global row shows
   backups-off; job start 409.
7. Offline peer (p5 stopped): global row unreachable+error.
8. Audit: exactly one `backup.run`/`backup.restore` entry on
   the OWNER per job; none extra on reporting peer for proxy
   forwards.
9. Regression: Settings BackupStatus card still works
   (node backup sync path untouched); MCP backup tools still
   answer; fresh-install restore (no overwrite field) still
   refuses existing stack (400) — unit + one live arm.

## 5. Scope fence (explicit OUT — do not touch, do not "helpfully" add)

**Product code OUT:** scheduling/cron/retention-policy UI;
repo replication/off-site copy; node-backup UI or node
overwrite restore (node snapshots stay API/CLI-only as today);
snapshot download/upload (portable export stays ADR 0002's
job); pruning UI beyond today's Settings card; per-stack
tag-based restore browsing beyond this stack's snapshots;
mesh-wide restore-to-other-peer (that's migrate, ADR 0025);
changes to restic payload/tags/repo layout; `internal/snapshot`
payload formats; `deploy` internals (inject fns only);
console/ServicesTable/ComposeEditor behaviour; BFF auth;
prod hosts (AGENTS §5/§6 — dev only, no push/tag/release).
**Files OUT:** `HANDOVER.md`, `docs/work-packages/STATUS.md`,
`.openhands/memory/*` (scribe's, later); `tests/baselines/*`
regeneration outside this WP's new surfaces; `scripts/test-
peers.sh` beyond the §3.5 conditional echo block (tester
slice, PM-approved fence widening noted here explicitly).
Existing behaviour frozen: sync `POST /backup/run|restore|
forget` shapes (additive only), `BackupStatus` card, MCP
tools, keep-last semantics, password discipline.

## 6. Contract with next WP

After Scribe closes WP-7-stack-backup, the next slice may
assume: per-stack backup estimate/list/run/restore exist on
every owner peer (sync local + async jobbed owner routes +
proxy + mesh summary); overwrite restore with safety snapshot
is the only overwrite path; sizes are honest-or-unknown per
§3.1 (no source now reports fabricated bytes); jobs are
in-memory peer-local (restart = lost job, re-run); global
Backups page reflects password/offline truth per peer.
Scheduling (if ever) builds on the job routes, not on new
run endpoints. Repo replication remains an ADR-level decision
(repo format untouched here deliberately enables it later).

---

## Appendix A — Exact new/changed wire surface (for the coder's checklist)

Types (`internal/api/types.go`, generated TS follows):
- `BackupRunRequest`: + `IncludeVolumes *bool`, `StopDuringBackup *bool`
- `BackupRestoreRequest`: + `Overwrite *bool`, `IncludeVolumes *bool`
- `BackupResult`: + `Phase string`, `SafetySnapshot string`,
  `DataAddedBytes int64`, `TotalBytesProcessed int64`, `StagedKept bool`
- `BackupSnapshot`: + `DataAddedBytes int64 omitempty`,
  `TotalBytesProcessed int64 omitempty` (populated only when
  known — from run capture sidecar… **correction: v1 populates
  these on the run RESULT only; list rows leave 0/omitted
  unless Slice A proves a cheap source. `Size` stays as-is
  (0 on 0.16.4) — UI must treat 0 as unknown, §3.1.**)
- New: `BackupEstimateRequest/Response` (§3.1),
  `BackupJob`/`BackupJobAccepted` (mirror `DeployJob*` types),
  `BackupPeerSummary`/`BackupSummaryResponse` (§3.4),
  `BackupList.Adopted bool omitempty`.
Endpoints: owner `POST /stacks/{name}/backup-estimate`,
`GET /stacks/{name}/backups`, `POST /stacks/{name}/backup-jobs`,
`GET …/backup-jobs/{id}`, `POST …/backup-jobs/{id}/cancel`;
proxy ×5 (§3.4); reporting `GET /peer/mesh/backups/summary`.
Audit: estimate/list/summary exempt (documented in
`middleware.go` comments); job start/cancel audited on owner
as `backup.run`/`backup.restore` by kind (cancel →
`backup.run`? **decision: cancel audited as the job's kind
action too — simplest honest rule: start and cancel both
record the kind action with job id in target detail where
supported; if the middleware target can't carry it, cancel
records kind action on `backup` target like `/backup/run`
today**). OpenAPI: every path + schema + operationId
(`getStackBackups`, `estimateStackBackup`, `startBackupJob`,
`getBackupJob`, `cancelBackupJob`, `getMeshBackupSummary`).

## Appendix B — Planner evidence index (rerunnable)

`/tmp/wp7-evidence/stackbackup-planner/`: `SUMMARY.md`
(measured numbers), `measureB.log` + `raw/snapsB.json`
(incremental sequence), `backup-json.log` (`--json` summary
fields B1/B2), `df-arm2.log` (df 3.92s + UsageData null),
`measure2.log`/`raw/snaps_after_forget.json` (keep-last
empirical). All throwaway volumes/repos deleted; `docker
volume ls | grep wp7probe` empty at close.
