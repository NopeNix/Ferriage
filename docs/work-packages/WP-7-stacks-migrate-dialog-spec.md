---
date: 2026-12-22
session: 409
slug: stacks-migrate-dialog
topics: [migrate, dialog, preview, compose-override, ui]
---

# WP-7 — Stacks ▸ Migrate dialog: wide current-vs-target + editable target compose

Planner session **409** (read-only; parallel-safe with coder 407 log viewer).
This spec is session-proof for a coder who was not in this conversation.
Every `file:line` below was opened and verified by the planner on
2026-12-22 at HEAD `94331c9` (tree also carries 407's uncommitted
log-viewer files — untouched here).

---

## §0 Operator packet (plain language — you only need this section)

**What you asked for:** the "Migrate stack" popup should use much more of
the page width, show on the **left what is here now** (the source stack,
as-is) and on the **right what will land on the target** (after the move),
for everything that moves — volumes, env files, files, and anything else —
with nice icons; and while migrating you want to **edit the target's
compose file in the same popup**, seeing the target version (already
adjusted by the migration, if it adjusts anything) before you change it.

**What the planner found (the honest headline):**

- Today the popup is a narrow single column (`max-w-2xl`, about 672px)
  full of checkboxes. It never shows what will actually move — no volumes,
  no files, no compose text. You pick a target host and press Start blind.
- **The migration itself does not rewrite your compose at all today.**
  The compose file is copied byte-for-byte, host paths and all — the
  popup even warns you about that ("Host paths in compose files are
  copied verbatim — fix them on the target if they point at the source
  host", `MigrateDialog.tsx:298-301`). So the "adjusted target compose"
  you imagined is, today, simply the same compose — which makes the
  edit-in-the-same-step feature straightforward and honest: the right
  pane will show the exact text that will be deployed, and whatever you
  type there is what lands on the target.
- There is **no preview/doing-the-math-beforehand feature** in the
  backend today, and the migrate request **cannot carry an edited
  compose** today. Both need a small, purely additive backend addition
  (new request field + new read-only preview call). Nothing about how a
  migration behaves changes: same volumes, same files, same checks —
  you only gain "see it before, tweak the compose, then go".

**What you'll see after:** a wide popup (nearly full page width on a
desktop screen). Left column headed with the source host, right column
with the target host. Rows with icons for compose file, services,
volumes (with their contents' names), env files and other stack files —
rows that will differ are highlighted, identical rows stay muted. Below
or beside that, the target compose in the normal compose editor: you can
fix a host path or tweak anything, and exactly your edited text is what
gets deployed. Cancel changes nothing. If a stack exists on the target
already, the existing overwrite protection gets a proper, readable
checkbox in this dialog (it existed in the backend but never got a
checkbox — a known loose end this slice closes).

**If it breaks:** migrations still work exactly as before if nobody opens
the preview (the old request shape keeps working unchanged). The new
preview is read-only — it moves no data. The edited compose is validated
before anything is sent, and a bad file is refused with the same render
error the compose editor already shows. Worst case rollback = revert the
slice; no data formats change.

**Tradeoff:** showing volumes/files honestly needs the source peer to
list what *would* move. For state stacks we can compute that list
without copying gigabytes (we read the file list + volume names only).
For adopted (external) stacks on a remote peer, volume *contents* cannot
be listed over the wire today — the dialog will honestly say "compose
only — volumes stay on the source host" for those rows instead of
pretending. No fake data.

**Reversible?** Yes — additive only, no wire/format change to existing
behaviour (see §2.3 reasoning). Decision needed from you? **No veto
needed by default** — this proceeds on the sustainable default per
AGENTS.md §7. The one thing flagged for your awareness: if a future
slice ever wants the migration to *rewrite* compose paths automatically,
that would be a new decision — out of scope here, and the dialog is
built so that day shows the rewritten text (because the preview reuses
the migration's own transform code, whatever it becomes).

**Split verdict (planner decision, stated plainly):** backend preview +
compose-override and the wide dialog are two coder slices (409a backend,
409b dialog), because the backend seam (3 transfer arms: tar, blob-set,
adopted) is the risky half and deserves its own proof before the pretty
part is built on top of it. Details §2/§3.

---

## §1 Input snapshot (file:line, verified)

### 1.1 Current dialog — `web/src/components/MigrateDialog.tsx` (328 lines)

| Fact | Evidence |
|---|---|
| Component + props | `MigrateDialog.tsx:67-79` — `open, rows: MeshStackRow[], mesh: PeerMeshStacks, onClose, onStarted(id)` |
| Width today | `:117` `DialogContent className="max-h-[85dvh] max-w-2xl overflow-y-auto"` — shadcn default is `max-w-lg` (`ui/dialog.tsx:33`), overridden to `max-w-2xl` (672px). Single column `grid gap-4` `:126`. |
| Only imports | `:1-9` — `ArrowRight, Loader2` from lucide-react. No editor, no preview fetch. |
| Rows shown | `:127-137` — stack name + source host → target label + `external` badge. Nothing about volumes/files/env/compose. |
| Target picker | `:17-28` `migrateTargets()` (self excluded only when no remote peer, ADR 0025 note `:23-25`); radios `:139-158`, offline badge `:154`. |
| Settings sections | Capture `:160-176`, Source actions (copy/move-stop/move-full) `:178-221` + move-full destructive confirm `:201-213`, Target (start modes `:225-245`, verify_render `:246-252`, pull_images `:253-259`, overwrite_volumes `:260-280` + confirm), Safety & visibility `:283-302`. Defaults `:30-41` mirror `migrate.DefaultSettings()`. Verbatim-host-path warning `:298-301`. |
| Submit payload | `:97-113` → `api.startMigration(rows.map({stack, peer, origin}), target, settings)`; client `web/src/api/client.ts:135-152` POSTs `{items, target, settings}` to `/api/peer/mesh/migrate` with CSRF header. |
| `overwrite_stack` in UI | **Absent.** `grep overwrite_stack web/src` → only the generated type `web/src/api/types.ts:471`. Backend + MCP have it (F4, §1.3); the dialog checkbox is the documented UI follow-up (`migrate.go:94-96`, STATUS row 218). |
| Error/loading | `error` paragraph `:304-308`, busy spinner `:316-319`. No loading state for any data fetch (there is none). |
| Tests today | `MigrateDialog.test.tsx` (83 lines) — 3 tests, ADR 0031 verify preflight only: defaults ON `:44`, flip verify off `:58`, flip pull off `:72`. Mocks `api.startMigration` `:4-10`; asserts `mock.calls[0][2]` settings `:32-36`. **No layout/payload-shape tests beyond settings.** |
| Caller | `StacksTable.tsx:13,415` imports/renders it. |

Concrete UX shortcomings (quotable): (a) 672px single column on a
1920px page; (b) zero visibility of migrated contents — operator cannot
see volumes/env/files/compose before committing; (c) cannot adjust the
compose that will deploy (host paths copied verbatim, warning text is
the only remedy; remedy = migrate first, then go fix it on the target);
(d) `overwrite_stack` (F4) unreachable from UI despite backend support.

### 1.2 Migrate backend — what actually moves, step by step

Orchestration: `internal/migrate/orchestrate.go:265` `runStack` —
1. `resolve-source` `:310-331` (FindStack; **D2 omitted-peer wording**
   `:320`: `not found on %s — source peer omitted, so %s was searched by
   default; specify "peer" to migrate from another peer`, via
   `displayPeer` `:237-242` — must be preserved verbatim by preview, §2.2).
2. `preflight-target` `:349-370` — name conflict → skip unless
   `Settings.OverwriteStack` (F4 `:352-356`; comment `:335-348`);
   then target-version gate `MergeSyncedDir` `:362-369`.
3. `preflight-source` `:383-395` — render check (state) or compose read
   (adopted).
4. `backup-source` (opt) `:398-404`; `stop-source` (opt) `:407-413`.
5. `snapshot-transfer` `:419-505` → `transfer()` `:827`.
6. `verify-render`/`verify-pull` on target `:516-535` (ADR 0031).
7. `start-target` per `start_mode` `:540-580`.
8. `cleanup-source` per `source_action` `:583-598`.
Job plumbing: `handler.go:42-46` routes; `start` `:67-158` (1 MiB body
cap `:73`, enum validation `:88-99`, `ValidateResolved` `:101`, job
persist + goroutine `:144-154`). `MigrateRequest` `:49-55` =
`{items, target, settings}` — **no compose/preview field anywhere**.

**What moves (the dialog's comparison categories) — proven:**

| Category | State stacks | Adopted stacks | Evidence |
|---|---|---|---|
| Stack dir files (`compose.yaml`, `.env`, any other files: configs, certs, scripts) | **All** regular files under stack dir, verbatim (`planStack`/`walkFiles`, symlinks skipped) | Only the labelled compose (see below) | `snapshot.go:194-234` (`walkFiles` `:194`, `planStack` `:224`), Export `:268,352-360`; blob-set same list `blobset.go:135,162-166` |
| Named volumes **contents** | Captured per named volume via daemon copy-out; restore recreates volume under its **full original daemon name** (`Voldesc.Full`, ADR 0026) else `<stack>_<name>`; contents populated | Local self source: captured in-process; **remote source: NOT captured over HTTP** (compose-only snapshot) | `snapshot.go:143-190` resolve (mounts-primary `:157`, label fallback `:165`, skipped-never-silent `:181-185`), Export capture `:291-317`, Restore volume create `:656-684`; adopted remote `orchestrate.go:1438-1453`, local `adopted.go:31-64` |
| Skipped volumes | Surfaced, never silent (manifest `skipped_volumes`, step detail) | n/a | `snapshot.go:89-92,338`; `orchestrate.go:490-496` |
| Bind mounts / host paths | **Not data** — paths inside compose copied verbatim; nothing read/written at those paths by migrate | same | Dialog warning `MigrateDialog.tsx:300`; no rewrite code exists (grep §1.4) |
| Env vars / `env_file` / `.env` | Env *files* ride along as stack-dir files (above). Inline `environment:` lives in compose text → verbatim. | same (compose text) | as above |
| Networks, secrets, configs (compose top-level) | Text only — copied verbatim inside compose.yaml; Docker networks/secrets objects are **not** migrated as objects (compose recreates networks on up; `secrets:` with `external: true` stays external) — planner marks the networks/secrets-objects reading **unverified-by-design-absence**: no code references them in migrate/snapshot (grep found none) | same | absence in `internal/migrate/*`, `internal/snapshot/*` (grep `secret\|network` → only compose-text pass-through at `snapshot.go:352-360`) |
| `include_volumes=false` | `volumes/` entries stripped in flight (v1 `filterVolumes` `orchestrate.go:1477`; v2 `stripBlobSetVolumes` `:1224`, used `:1005-1010`); fresh empty volumes on target | compose-only | `orchestrate.go:863-870, 1001-1010` |
| Compose **adjustments** | **NONE.** Service/image/label/volume-name text is never rewritten. The only compose-touching transforms are archive-level: manifest rewrite when stripping volumes (above), and `rebuildPushedArchive` blob-push repackaging (manifest preserved byte-identical, `:1177-1181`). Adopted: `buildComposeSnapshot` wraps the labelled compose verbatim (`:1578-1622`). | same | grep `rewrite\|rename\|adjust\|transform` over migrate+snapshot → only archive/manifest hits (§1.4) |

Restore semantics that matter for preview honesty: existing stack dir
on target → files **merge** (`mergeStackDir`, identical bytes keep
mtime) `snapshot.go:689-701`; volume name exists → refuse unless
`overwrite_volumes` (`:664-673`).

### 1.3 F4 `overwrite_stack` (backend present, UI absent)

`Settings.OverwriteStack` `migrate.go:86-98` (comment explicitly: *"API-only
in this slice; the MigrateDialog checkbox + destructive confirm is a UI
follow-up"*); gate `orchestrate.go:352-356,470-485`; API type
`internal/api/types.go:975-980` (`toAPISettings` `handler.go:268`);
OpenAPI `openapi.go:2402`; MCP `internal/mcp/tools.go:627-628,659,677`.
Tests: `TestMigrateOverwriteStackProceeds` (`migrate_test.go:368`),
`TestMigrateOverwriteStackImportConflictFails` (`:439`),
`TestToAPISettingsCarriesOverwriteStack` (`:1013`). STATUS rows 216-218.

### 1.4 Preview capability today: **none**

- No dry-run/preview/plan endpoint for migrate (grep `dry.?run|preview|plan`
  over `internal/migrate`, `internal/snapshot`, `openapi.go` → only
  `planStack` internal helper `snapshot.go:224` and the unrelated
  adopt-plan ADR 0032). Routes are exactly the 4 in `handler.go:42-45`.
- Existing reusable read surfaces (verified live, §1.5): source compose
  via `GET /stacks/{name}/compose` (`compose.go:90,248-291`; proxied
  `GET /peer/mesh/stacks/{name}/compose`, `openapi.go:238`,
  `meshread.go:3620`); stack services via `GET /stacks/{name}/services`
  (`services.go:79`); the mesh stacks aggregate already carries
  name/origin/services/running per row (`api.Stack`, `types.go:24-36`).
- **What does NOT exist as a read surface:** a "manifest without export"
  (file list + volume descs + sizes). `Export`/`ExportBlobSet`
  (`snapshot.go:259`, `blobset.go:126`) compute exactly that manifest
  *while* streaming the full archive (volume tars captured to temp,
  `:292-317`) — far too heavy and mutating-ish (daemon copy-out) to call
  for a dialog preview on every open/target change. A preview must be a
  new lightweight computation reusing `walkFiles`/`planStack` +
  `resolveVolumes` (both already pure-ish reads: dir walk + daemon
  volume list) **without** `VolumeCopyOut`. Note `PeerOps`
  (`peer.go:1144-1163`) has no ListVolumes/manifest op today — preview
  needs one new source-side read (see §2.2 for the smallest shape).
- Target-side preview facts (name exists?, volume names exist?) are
  already computable: `FindStack` (`peer.go:274` area / carrier `:210`)
  and volume existence is daemon-local to target — preview runs those
  checks on the target peer via the same `PeerOps` the executor uses.

### 1.5 Editor reuse + live API proof (planner-measured, read-only GETs)

- **Monaco compose editor exists twice over:** `ComposeEditor.tsx:239-262`
  (`@monaco-editor/react` Editor, `language="yaml"`, theme via
  `useTheme` `:44`, `beforeMount={beforeMountComposeMonaco}` `:252`,
  path-per-peer model `:242`, readOnly option `:260`) and the lighter
  in-dialog precedent `AddStackDialog.tsx:2,284` (same Editor +
  beforeMount + `useTheme`, no save/deploy chrome). `lib/composeMonaco.ts:17`
  `beforeMountComposeMonaco` (monaco-yaml schema). Coder must reuse the
  AddStackDialog pattern (owned `value`/`onChange`, no fetch/save) — NOT
  embed `ComposeEditor` (it fetches `api.compose(stack, peer)` itself
  `:55-57` and saves `:97` — wrong ownership for a pre-migration edit).
- Icons: installed `lucide-react@^1.77.0` (`web/package.json`); verified
  at runtime via `node -e require('lucide-react')` — **Database,
  HardDrive, KeyRound, Settings2, FileText, Network, FileCode,
  FileCode2, Container, Folder, Files, Globe, Boxes, Layers** all
  `object` (present). `FileCode2` already used `ComposeEditor.tsx:3`;
  `KeyRound` already used `AdoptDialog.tsx:2`; `DatabaseBackup` used
  `BackupStatus.tsx:2`.
- Live read-only probes against dev peer `http://127.0.0.1:8435`
  (2026-12-22, planner): `GET /healthz` → 200 `{"status":"ok",...}`;
  `GET /api/peer/mesh/stacks` → 200, 19,330 B, `self.peer_id`,
  13 self stacks, 10 peers (shape: stack rows carry
  `name/origin/compose_file/working_dir/services[]/running_count`
  exactly as `api.Stack`); `GET /api/peer/mesh/stacks/donly/compose?peer=<test-p1 peer_id>`
  → 200 `ComposeResponse{content:"services:\n  webd:\n    image: nginx:alpine\n…" source:"state"}`;
  `GET /api/peer/mesh/migrations` → 200 (record incl. `overwrite_stack:false`).
  Evidence JSON: `/tmp/wp7-evidence/stacks-migrate-planner/probe-mesh-stacks.json`.

### 1.6 Compose write validation ceiling

`internal/compose/compose.go:29-30` `MaxBytes = 4<<20` (4 MiB) — the
repo's compose-size ceiling; `servePut` validates via scratch-dir
`docker compose config` render before rename (`:347-350,429-466`),
hard-400 only on proven render failure. Migrate request body cap today
is 1 MiB (`handler.go:73`) — the override field must fit under a raised
cap or the 4 MiB ceiling; §2.4 picks numbers.

---

## §2 Decision

### 2.1 Principle (single source of truth)

**The dialog never re-derives adjustments client-side.** Whatever the
migration would deploy is computed by server code that the executor
itself uses. Today the transform is "verbatim copy" (§1.2) — so preview
compose == execution compose by construction, and if a future slice adds
real rewrites, they land in the shared transform first and the dialog
inherits them free. This is the AGENTS.md §3 "state is files" +
"adopt, don't rewrite" reading: one transform, two callers (preview +
execute), zero client-side YAML surgery.

### 2.2 Slice 409a — backend: preview endpoint + compose override

**Preview route (new, additive): `POST /peer/mesh/migrate/preview`**

- Why POST + body (ADR 0033): the request carries data (stack, source
  peer, target peer, and the include_volumes/overwrite flags that change
  the answer) — payload data never in a GET query string. Precedent:
  `POST /peer/mesh/expand`, `POST /peer/stats/range` (client comment
  `client.ts:153-157`), `POST /update/check`. Audit-exempt like those
  read-only POSTs (no `ActionMigrate` row — it mutates nothing; coder
  verifies the exemption list in `internal/audit/middleware.go` beside
  the `/peer/mesh/migrate` case `:186` and adds the preview path there
  as explicitly-not-audited, mirroring `/update/check`).
- Request body — reuse `MigrateRequest` minus settings that don't affect
  the plan:
  ```json
  { "items": [{"stack":"web","peer":"<source peer url or peer_id or \"\">","origin":"state|adopted"}],
    "target": "<target peer or \"\">",
    "include_volumes": true }
  ```
  Validation: reuse `ValidateResolved` (`migrate.go:302`) + the
  target==every-source refusal (`handler.go:107-119`) verbatim — extract
  a shared `validateRequest` helper if needed, behaviour identical.
  Unknown peer → same 400s as start. This is the **D2/ADR-0051 gate**:
  routed (next-hop) peers must resolve exactly as migrate start does —
  preview goes through `Orchestrator.clientFor` (`orchestrate.go:86`),
  never a new dial path.
- Response (per item, mirroring executor facts):
  ```json
  { "stack": "web", "peer": "<source as given>",
    "origin": "state|adopted", "running_count": 2, "container_count": 2,
    "target_exists": false,
    "compose": "<exact text that would be deployed>",
    "compose_sha256": "<hex of compose bytes>",
    "files": ["compose.yaml", ".env", "conf/app.conf"],
    "volumes": [{"name":"data","full":"web_data","bytes":12345,"action":"create|overwrite|skip-conflict|skip-excluded"}],
    "skipped_volumes": [{"name":"bare","reason":"…"}],
    "notes": ["adopted-remote: volume contents are not captured over HTTP — compose only"] }
  ```
  Field rules:
  - `compose` = output of the **shared transform** (§2.4). Today:
    source compose bytes verbatim. `compose_sha256` lets the tester
    prove preview==deployed (§4) without eyeballing YAML.
  - `files` = stack-dir relative file list (state) — from the *same*
    listing `planStack` uses (`snapshot.go:224-234`); for adopted =
    `["compose.yaml"]` (labelled file lands as compose.yaml, cf.
    `buildComposeSnapshot` `:1581`). **Never file contents** except
    compose (env values must not be echoed into a dialog by default —
    filenames only; Zone-1 hygiene, and the operator asked for env
    *files* visibility, not secret display).
  - `volumes[].action` computed against the **target**: `create`
    (absent), `overwrite` (exists + overwrite_volumes semantics —
    preview takes `include_volumes`; coder adds `overwrite_volumes`
    bool to the preview request for exactly this), `skip-conflict`
    (exists, no overwrite — execution would refuse that volume),
    `skip-excluded` (include_volumes=false). `bytes` = source volume
    size when cheaply known (archive listing), else `0`=unknown —
    **planner OPEN: exact size source** (daemon `VolumeInspect` size?
    `du`? — coder measures; 0 is acceptable v1, never fabricated).
  - `target_exists` = `tgt.FindStack` result — drives the overwrite_stack
    row highlight + checkbox enablement (§2.5).
  - Missing stack on source → per-item error entry, **not** a failed
    whole preview: `{stack, peer, error:"<D2 verbatim message when
    peer omitted, else 'not found on source'>"}`. D2 wording lives at
    `orchestrate.go:320` — coder extracts it to one shared helper used
    by both `runStack` and preview (single source; test pins both).
  - Unreadable adopted compose (409 path `compose.go:275-277` /
    `orchestrate.go:1433-1435`) → per-item error naming the labelled
    path, same text family as `ErrAdoptedUnreachable`.
- Server computation (no new dial paths): preview handler lives in
  `internal/migrate/handler.go` beside `start`; it builds
  `src`/`tgt` via `Orchestrator.clientFor` and calls **new PeerOps
  methods**:
  - `PlanSource(ctx, name) (*SourcePlan, error)` — one new op on both
    `PeerClient` and `CarrierPeerClient` (the `carrierPeerOps` adapter
    `peer.go:1173` gets it free). Implementation: a new source-side
    endpoint `GET /stacks/{name}/migration-plan`? **No — smaller:**
    the reporting peer already can (a) `Compose()` get compose text
    (`peer.go:289`), (b) `FindStack()` get origin/running. Missing only:
    file list + volume descs. Spec the minimal addition as a **new
    source-local read**: `POST /stacks/{name}/plan`? Decide in code
    review against ADR 0033 (body-carried = POST; but a pure
    stack-name-addressed read has precedent as GET:
    `/stacks/{name}/compose`, `/services`). **Planner decision:
    `GET /stacks/{name}/migration-plan`** returning
    `{files:[…], volumes:[{name,full}], skipped_volumes:[{name,reason}], origin}`
    reusing `walkFiles`+`resolveVolumes` **without** `VolumeCopyOut`
    (state) and compose-label-only response (adopted, volumes empty +
    note). It is proxied to remote sources by the same stack-proxy
    machinery if the UI ever calls it directly — but the preview
    endpoint calls it peer-to-peer via PeerOps, so UI proxying is NOT
    required in this slice (keep fence). Routed sources ride
    `clientFor`'s relay arms automatically.
  - Target volume existence: `VolumeInspect` already exists in the
    snapshot `Backend` (`snapshot.go:664` use) but not in `PeerOps`.
    Add `VolumeExists(ctx, full) (bool, error)` op → endpoint
    `GET /volumes/{name}/exists`? **Planner OPEN for coder:**
    check whether a mesh-safe existing route suffices (e.g. volumes
    list endpoint — none found in openapi grep §1.4); if a new tiny
    GET is needed, name it `GET /volumes/{name}` (inspect-shaped,
    200/404) in `internal/snapshot` or a peer-local volumes handler —
    coder picks the home that already owns volume ops. Do NOT invent a
    second volume registry.
- Auth/proxy behaviour: preview is called by the **reporting peer only**
  (same as migrate start — the UI talks to its own BFF peer,
  `client.ts:142` pattern `/api/peer/mesh/migrate`). Zone-1 unchanged:
  session+CSRF via the existing `/api` BFF plumbing; the preview handler
  inherits the mux's auth middleware exactly as `start` does. No new
  unauthenticated surface. Remote target/source access stays behind
  `clientFor` + `ValidateResolved` SSRF gate (ADR 0022/0051).

**Wire verdict (AGENTS.md §3): ADDITIVE — planner decision, no ADR.**
New POST route + new GET route + one new optional request field (§2.4).
Existing `POST /peer/mesh/migrate` semantics for requests *without* the
new field are byte-identical ( §2.4 acceptance proves it). No sync wire
format, snapshot format, or node-identity change (snapshot `FormatVersion`
untouched — override is applied *inside* the archive rebuild, §2.4).
Precedent for additive migrate fields without new ADR: `overwrite_stack`
(F4) shipped exactly this way (`migrate.go:86-98`). **If the coder finds
the override cannot be applied without changing archive/manifest
semantics on the wire between peers, STOP and flag NEEDS-ADR** — that
would cross the §3 line; current code reading says it does not
(rebuild replaces one entry's bytes; manifest checksums recomputed by
existing helpers).

### 2.3 (numbering note) — §2.2 covers preview; §2.4 covers override.

### 2.4 Compose override — additive field on migrate start

- Field: **`compose_override`** (string, optional) on `MigrateRequest`
  (`handler.go:49-55`) **per item**, i.e. `Item.ComposeOverride string
  \`json:"compose_override,omitempty"\`` (`migrate.go:116-124`). Per-item
  (not top-level) because one job migrates many stacks and each dialog
  row edits its own stack. Empty/absent = today's verbatim behaviour.
- Validation (fail fast, before any job): non-empty override must
  (a) fit the cap below, (b) pass the same scratch-render validation
  `compose.validate` uses (`compose.go:429-466`) — reuse that function
  (export or share via the `Handler.Validate` hook pattern `:48,430`),
  (c) be valid UTF-8 YAML-renders — same check. On failure: 400 with the
  render error text, **no job created** (mirrors `servePut :347-350`).
  Validation runs on the reporting peer pre-queue; the target's own
  `verify_render` step (`orchestrate.go:516-525`) remains the backstop.
- Size limits: raise the migrate body cap from 1 MiB (`handler.go:73`)
  to **`MaxMigrateBodyBytes = 8<<20`** (8 MiB) defined beside the handler
  — accommodates one 4 MiB compose override (`compose.go:30` ceiling)
  plus JSON/item overhead, still bounded. Per-item override cap =
  `compose.MaxBytes` (4 MiB): `len > cap` → 413-style 400
  (`compose too large`, mirror `compose.go:305-307` wording/status:
  use 400 to stay inside migrate's existing error family — coder keeps
  `writeErr` shape `{error}`). Multi-item jobs: each item capped
  individually; total bounded by body cap.
- Where it enters orchestration (the crucial seam — **all three
  transfer arms**, or override silently no-ops on one arm):
  1. **v1 tar arm** (`transfer` `:854-877`): archive is streamed; the
     override must replace `stack/compose.yaml` entry bytes + fix its
     manifest checksum/size/total. Smallest sustainable shape: a
     `replaceComposeEntry(r, override) (io.Reader, error)` transformer
     beside `filterVolumes` (`:1477`) re-emitting the archive (compose
     entries are small; volume entries stream copy-through — reuse the
     `filterVolumes` loop shape). Apply **before** `stripVolumes`
     composition order: override-replace → strip (order irrelevant to
     correctness; pick replace-then-strip, document in code).
  2. **v2 blob-set arm** (`transferBlobSet` `:887`): compose is a blob
     (`blob_files` entry `stack/compose.yaml`, `blobset.go:156`).
     Instead of fetching the source compose blob, the orchestrator
     imports the override as a new blob and rewrites that entry's
     `blob_hash`/`sha256`/`size` in the manifest — the same
     manifest-rewrite family as `stripBlobSetVolumes` (`:1224`) /
     `rebuildPushedArchive` (`:1181`). Routed-push sub-arm
     (`handleRoutedBlobSet`, `:1082`) must use the rewritten archive —
     coder threads the override through all three sub-arms
     (direct, routed-source-header, orchestrator-push) and the tar
     **fallback** (`:1031-1046`) — acceptance §4 pins each arm the
     existing fake-transport tests can reach.
  3. **Adopted arm** (`transferAdopted` `:1430`): trivial —
     `buildComposeSnapshot(name, peerID, []byte(overrideOrContent), nil)`
     (`:1449,1578`); local-capture sub-arm: write override instead of
     `content` into the temp compose (`adopted.go:42`).
  - Shared-transform rule (§2.1): preview's `compose` and execution's
    deployed compose both come from one function. Concretely: coder
    introduces `func (o *Orchestrator) plannedCompose(ctx, src PeerOps,
    name, origin string) (string, error)` used by preview; execution
    arms above consume `override ?? plannedCompose` — wait, execution
    must NOT re-fetch compose solely for override-absent case (streaming
    arms never materialise it today). Honest formulation: the
    *transform* is the identity today; preview returns `plannedCompose`
    (today = source bytes); execution substitutes the entry bytes with
    `override` when set, else streams untouched. The §4 test
    "preview transform == execution transform" pins this at the archive
    level: export-fixture → apply override path → extracted
    `stack/compose.yaml` == override byte-for-byte, and == preview
    `compose` when no override.
  - **Byte-fidelity contract:** deployed `compose.yaml` == edited text
    **byte-for-byte** (no reformatting, no newline normalisation, no
    label injection). Manifest `files` list unchanged (same path);
    per-entry sha256 (v1 PAX `ferriage.sha256`, `snapshot.go` write path)
    and `blob_files` sha256/blob_hash/size (v2) recomputed from the new
    bytes. `total_bytes` adjusted by the byte delta.
- Job record: `Job.Settings` unchanged; the override is per-item
  request data — coder decides persistence: **spec = do not persist
  compose text into `migrations.jsonl`** (it bloats the journal and
  duplicates state-files-as-truth); persist only
  `compose_override_sha256` per item in the job record so the Migrations
  detail can show "compose was edited (sha …)". If `parseJobItems`
  (`orchestrate.go:199`) encoding can't carry it without format change,
  keep override in-memory on the `Job` struct with `json:"-"` + the sha
  persisted — coder's call, but **no compose text in the journal**.
  (Existing `encodeItem` peer\x00name format stays untouched.)
- MCP: `migrate_stack` tool (`tools.go:627ff`) — additive optional
  `compose_override` param mirroring the HTTP field; defaults/absent =
  unchanged. Include in fence §3 (one tool-schema block) so MCP and UI
  never drift.

### 2.5 Slice 409b — the wide dialog (`web/src/components/MigrateDialog.tsx`)

Layout decision (exact):
- `DialogContent`: `className="max-h-[92dvh] w-[96vw] max-w-6xl overflow-y-auto"`
  (96vw capped at 72rem/1152px; shadcn base `max-w-lg` overridden —
  same override mechanism as today's `max-w-2xl` `:117`). Responsive
  fallback: below `lg` the two columns stack (`grid lg:grid-cols-2`,
  CURRENT above TARGET) and stacks list remains full-width; editor
  height 320px small / 420px large (reuse `ComposeEditor` 420px `:240`).
- Header row: title `Migrate N stack(s)` (keep `:119` wording) +
  description kept (`:120-123`, peer-to-peer note stays true).
- **Left column — CURRENT** (`data-testid="migrate-current"`):
  source peer label (hostname-or-url, existing `migrateTargets` label
  logic `:20`), then per selected stack a `Card`-less bordered section
  (use existing `rounded-md border p-3` idiom from `:143,202` — no new
  component archeology) with category rows (§2.5 table). CURRENT values
  come from: mesh rows already in hand (`rows[].stack` services/
  running/origin, `StacksTable` row shape) + preview `files`/`volumes`.
- **Right column — TARGET** (`data-testid="migrate-target"`): target
  peer label, same category rows with post-plan values; changed rows
  highlighted (`border-amber-500/50 bg-amber-500/10` — the exact tokens
  already used for `compose-deploy-confirm`, `ComposeEditor.tsx:222`),
  unchanged rows `text-muted-foreground`. Below the rows: the compose
  editor pane (Monaco, AddStackDialog pattern §1.5) bound to the
  preview `compose`, with an `edited` badge when dirty (mirror
  `ComposeEditor.tsx:175,180` badge idiom) and a **Reset to planned**
  ghost button restoring preview text.
- Category rows (icon · label · current → target rendering; icons all
  verified present §1.5 — coder confirms against installed set before
  import, §4):
  | Row | Icon | CURRENT | TARGET | Changed when |
  |---|---|---|---|---|
  | Compose file | `FileCode2` (in-use `ComposeEditor.tsx:3`) | `compose.yaml` · origin badge (state/adopted-external) | same name; editor below | never auto-changed today (verbatim) — highlight only after operator edits |
  | Services | `Container` | `web, db` (from `stack.services[].name`) | identical list | never (preview doesn't change services) — muted |
  | Volumes | `Database` | names + full daemon names from preview; `skip-excluded` greyed when `include_volumes=false` | `create X` / `overwrite X` (amber+destructive hint) / `conflict — will refuse` (destructive) | action != create-fresh |
  | Skipped volumes | `AlertTriangle` (in-use) | name + reason | name + reason: "won't move" | always amber (informational, matches `orchestrate.go:495` wording) |
  | Stack files | `Files` (or `Folder`) | preview `files` minus `compose.yaml` (`.env`, configs…) — **names only** | same names (nothing renamed today) | never today — muted; `.env` row gets `KeyRound` sub-icon treatment: if `.env` in files, its own row `KeyRound` ".env file — moves as-is (contents not shown)" |
  | Target stack | `Server` | — (source side: "not on source" n/a) | `target_exists ? "already exists on <host>" : "new stack"` | exists → amber + enables overwrite_stack checkbox |
  | Networks/secrets | `Network` / `KeyRound` | **No row** — compose text only (§1.2 proven absence); do not invent rows for things that don't move as objects. Compose editor shows any `networks:`/`secrets:` blocks as text. | | |
- Controls placement: target-host radios (§1.1 `:139-158` logic kept,
  `migrateTargets` unchanged) move to a top strip above the columns —
  **changing target re-fetches preview** (debounced/effect on
  `[target, settings.include_volumes, overwrite_volumes,
  overwrite_stack? no—overwrite_stack doesn't change plan content,
  only gating]`, rows identity). Capture/Source/Target/Safety sections
  (`:160-302`) collapse into a bottom `Details` group (native
  `<details>` or shadcn Collapsible if already vendored — coder checks
  `components/ui/`; do not hand-roll if Collapsible exists) so the
  comparison+editor owns the visual weight the operator asked for.
  All existing `data-testid`s preserved (`migrate-include-volumes`,
  `migrate-stop-before`, `migrate-source-*`, `migrate-confirm-full`,
  `migrate-only-if-healthy`, `migrate-start-*`, `migrate-verify-render`,
  `migrate-pull-images`, `migrate-overwrite-volumes`,
  `migrate-confirm-overwrite`, `migrate-backup-first`,
  `migrate-notify`, `migrate-error`, `migrate-submit` — the ADR 0031
  tests depend on several).
- **F4 overwrite_stack checkbox (new, closes the documented follow-up):**
  in Target section, `Check` label "Overwrite existing stack on target",
  hint "Off = skip this stack if the name exists on the target. On = merge
  into it (same as the F4 API flag)." Shown always; **amber warning +
  required confirm** (`migrate-overwrite-stack-confirm` block mirroring
  `:267-280` destructive pattern, testid `migrate-confirm-overwrite-stack`)
  when preview says `target_exists`. `canSubmit` gains the same gate as
  `wantsOverwrite` (`:91-95` pattern). Settings object gains
  `overwrite_stack` (type already generated `types.ts:471`; DEFAULTS
  `:30-41` add `overwrite_stack: false`).
- Submit: `api.startMigration` extended (§3 fence: `client.ts:135`
  gains optional per-item `compose_override` — pass only when editor
  dirty; clean = absent field = byte-identical legacy request).
  Multi-stack: editor pane is per-stack — a stack switcher
  (`<select>`/tabs-lite using existing `Badge`+button idiom; coder
  picks from vendored ui/) when `rows.length > 1`; preview fetched for
  all items in one call (items array), editor edits the selected
  stack's entry. Single-stack (the common case) shows no switcher.
- States (all required):
  - *Loading preview:* columns render skeleton/text "Loading plan from
    peers…" (`Loader2` spin, existing idiom `:316`); submit disabled
    while preview for current target is stale/loading.
  - *Preview error (whole):* red bordered box (`:305` idiom,
    `data-testid="migrate-preview-error"`) with server message; submit
    disabled; **Retry** button re-fetches. Never fall back to blind
    submit.
  - *Preview item error:* that stack's sections show the error text
    (D2 verbatim preserved, §2.2) in CURRENT column; right column
    shows "—"; submit disabled for the job (any item error blocks —
    simplest honest rule; coder states it in test).
  - *Empty:* `rows` empty cannot happen from StacksTable (dialog opens
    with ≥1 row) — if it does, render "No stacks selected" and disable
    submit (defensive, mirrors `Validate` "at least one stack").
  - *Adopted-remote volumes:* CURRENT volumes row shows
    "volumes stay on source host (compose-only move)" from preview
    `notes` — honest absence, no fabricated names.
  - *Cancel:* `onClose` only (`:312`); editor edits are component
    state — closing discards them, **zero API writes on cancel**
    (preview is read-only; no save calls exist in this dialog).
  - *Reset editor:* "Reset to planned compose" restores preview text,
    clears dirty.
- A11y: columns are `<section aria-label="Current stack on <host>">` /
  `…Target stack on <host>`; changed rows carry text (not colour-only):
  suffix `(changed)` sr + visible short tag, mirroring badge idiom.

### 2.6 What explicitly does NOT change

Migration execution semantics (§1.2 steps 1-8), snapshot formats,
`overwrite_volumes`/`move-full` confirms, ADR 0031 verify preflight,
D2 message text, F4 gate logic, MCP tool behaviour absent the new
optional param. The dialog is the only visual change; the backend
changes are additive read + one substitution seam.

---

## §3 Scope fence (exact file targets)

**Split required: 409a (backend) then 409b (dialog).** Rationale:
409a touches 3 transfer arms + 2 new PeerOps ops + handler + OpenAPI —
its own proof (archive-level byte-fidelity) must land before UI builds
on the seam. 409b is a full dialog rewrite (328 → ~700 lines) that
would be unreviewable stacked on the backend diff. Seam between them =
the frozen §2.2/§2.4 wire shapes; 409b coder mocks preview responses
from §2.2 JSON exactly.

### 409a — backend preview + override (coder A)

IN:
- `internal/migrate/handler.go` — preview route+handler, body cap
  constant, `compose_override` validation wiring, audit exemption note.
- `internal/migrate/migrate.go` — `Item.ComposeOverride`,
  `compose_override_sha256` job field (shape per §2.4), preview
  request/response types (or in handler.go — coder keeps API types in
  `internal/api/types.go` per repo convention).
- `internal/migrate/orchestrate.go` — shared planned-compose +
  D2-message helper extraction, override substitution in v1 arm
  (`replaceComposeEntry` beside `filterVolumes:1477`), v2 manifest
  rewrite beside `stripBlobSetVolumes:1224`, adopted arm (`:1449`),
  blob-push threading (`:1082` arm), `PlanSource`/`VolumeExists`
  consumers for preview.
- `internal/migrate/peer.go` + `internal/migrate/carrier_client.go` —
  `PeerOps` +2 ops on both clients (`peer.go:1144` interface,
  `:1173` adapter).
- `internal/snapshot/snapshot.go` (+`blobset.go` if manifest-rewrite
  helper belongs there) — `GET /stacks/{name}/migration-plan` handler
  reusing `walkFiles:194`/`resolveVolumes:143` sans copy-out; volume
  exists/inspect read if coder's OPEN resolution lands there
  (§2.2 — exactly one home, named in commit).
- `internal/api/types.go` — preview req/resp + `compose_override` +
  `MigrationStack.compose_override_sha256` (if persisted per §2.4)
  types.
- `internal/api/openapi.go` — `POST /peer/mesh/migrate/preview`,
  `GET /stacks/{name}/migration-plan`, volume-exists route,
  `MigrateItem.compose_override`, new schemas. (`openapi.go:161` area
  for migrate paths; `:2388` settings schema untouched except nothing.)
- `internal/audit/middleware.go` — preview path explicitly exempt
  (beside `:186`).
- `internal/mcp/tools.go` — `migrate_stack` optional
  `compose_override` (`:627ff` block).
- `cmd/peer/main.go` — only if new snapshot route needs registration
  wiring (`:414-450` migrate wiring is the neighbour; snapshot
  `RegisterWithBlobs` call site) — flag in commit if touched.
- Tests: `internal/migrate/migrate_test.go` (or new
  `preview_test.go` in-package — coder's choice, one new file max),
  `internal/snapshot/*_test.go` for migration-plan handler,
  `internal/api` openapi shape test if one exists for migrate paths
  (coder greps; mirror existing).
- `web/src/api/types.ts` — **regen only** via
  `cd web && npm run gen` (check `web/package.json` gen script; §4)
  — coder commits the regenerated file, never hand-edits.
  `web/src/api/client.ts` preview method may land in 409a (tiny,
  typed) or 409b — planner: 409a, so 409b is pure component work.
  If client lands in 409a its test (`client.test.ts` — exists per
  STATUS 261) gains one case.

OUT (409a): any `.tsx` component; `MigrateDialog.tsx` untouched;
execution semantics; snapshot format versions.

### 409b — dialog (coder B, after 409a tester PASS)

IN:
- `web/src/components/MigrateDialog.tsx` — rewrite per §2.5 (keep
  `migrateTargets` `:17-28`, `Check` `:43-65`, all testids §2.5).
- `web/src/components/MigrateDialog.test.tsx` — extend (keep the 3
  ADR 0031 tests passing verbatim where testids survive; mock gains
  `api.migratePreview`).
- `web/src/api/client.ts` — only if preview method deferred from 409a.
- Possibly one new small component file
  `web/src/components/MigratePlanRows.tsx` **only if** dialog exceeds
  ~800 lines (single-file-per-slice preference: default = stay in
  `MigrateDialog.tsx`; extraction needs planner-visible justification
  in commit message).
- Baselines: tester-owned (§4), not coder.

OUT (409b): backend, log viewer (407 in flight), nav/help (408
planner), `StacksTable.tsx` caller (props unchanged — dialog keeps
the same 5 props; no caller edit needed), `ComposeEditor.tsx`
(read-only reuse of its Monaco *pattern*, file untouched).

Global OUT: migration execution semantics, wire formats of snapshot/
sync, ADR 0031/0051 behaviour, D2 text change, push/tag/release.

---

## §4 Acceptance

### 409a (coder A → tester)

Go tests (named; RED first where new):
1. `TestMigratePreviewMatchesExecutionCompose` — fixture stack (state,
   `.env` + extra file + one named volume): preview `compose` ==
   bytes extracted from the archive the executor's v1 path builds;
   preview `files` == manifest `files` minus `volumes/`; volumes
   actions correct vs fake target (absent→create, present→
   skip-conflict / overwrite per flag).
2. `TestMigratePreviewBlobSetArm` — same assertions through the v2
   fake transport used by existing blob-set tests in
   `internal/migrate` (grep `transferBlobSet` tests; reuse harness,
   no new fake stack).
3. `TestMigrateComposeOverrideByteFidelity` (all reachable arms):
   deployed `stack/compose.yaml` extracted from target archive ==
   override bytes exactly (`bytes.Equal`); manifest sha256/blob_hash
   match new bytes; no-override control == source bytes (regression
   pin vs pre-slice behaviour).
4. `TestMigrateComposeOverrideValidation` — invalid YAML render →
   400, no job persisted (store empty); oversize (>4 MiB item) → 400;
   body >8 MiB → decode error 400 (existing `MaxBytesReader` family).
5. `TestMigratePreviewErrors` — omitted-peer missing stack → item
   error == D2 verbatim (`orchestrate.go:320` text); explicit-peer
   missing → `not found on source`; unknown target peer → 400 (SSRF
   gate, `ValidateResolved`); adopted-unreadable → labelled-path error.
6. `TestMigratePreviewAdoptedRemote` — volumes empty + note present;
   files == `[compose.yaml]`.
7. Regression: existing `TestMigrate*` suite green incl.
   `TestResolveSource*` (`migrate_test.go:1111,1166,1217`),
   `TestMigrateOverwriteStack*` (`:368,439`), ADR 0031 verify tests.
8. `gen:check`: `cd web && npm run gen:check` EXIT0 (types regen
   committed in 409a — `web/src/api/types.ts` IS expected to change:
   new preview types + `compose_override`; regen command is the
   repo's `scripts/gen-types.mjs` via package.json scripts — coder
   runs the documented `npm run gen` equivalent and proves
   `gen:check` green; hand-edits to `types.ts` = FAIL).
9. Gates: `go test ./internal/migrate/ ./internal/snapshot/
   ./internal/api/ ./internal/mcp/ -count=1` EXIT0;
   `scripts/test.sh --fast` → `7 passed, 0 failed` EXIT0 (7-bucket
   era, session 399+) before commit (pre-commit hook re-runs).

### 409b (coder B → tester)

Web tests (`MigrateDialog.test.tsx`, jsdom; Monaco stubbed exactly as
`ComposeEditor.test.tsx:9` / AddStackDialog tests do):
1. Two-pane render from fixture: mock `api.migratePreview` returns
   §2.2 shape (state stack, `.env` file, one create volume, one
   skip-conflict volume) → `migrate-current` shows `.env` row +
   volume names; `migrate-target` shows conflict row with changed
   highlight testid/class; identical files muted.
2. Edited compose in payload: flip Monaco stub content (stub exposes
   onChange — mirror `ComposeEditor.test.tsx:127` pattern), submit →
   `startMigration` called with item `compose_override` == edited
   text; untouched submit → field **absent** (legacy byte-shape).
3. Target switch re-fetches preview (mock call count/args on radio
   change); preview error → `migrate-preview-error` visible + submit
   disabled; item error → submit disabled.
4. F4 checkbox: `target_exists` fixture → checking
   `migrate-overwrite-stack` reveals confirm; submit blocked until
   `migrate-confirm-overwrite-stack`; settings sent carry
   `overwrite_stack:true`. (The 3 ADR 0031 tests stay green.)
5. Cancel: click Cancel → `onClose` called, `startMigration` never
   called, `api.saveCompose` never called.
Gates: `npx vitest run src/components/MigrateDialog.test.tsx` EXIT0;
`npm run` tsc bucket via Layer1; `scripts/test.sh --fast` →
`7 passed, 0 failed` EXIT0.

### Live proof (tester, after 409b; Tier-1 fast loop per AGENTS.md §5)

1. `scripts/dev refresh-go` + `scripts/dev refresh-ui`, then
   `scripts/dev check` EXIT:0 (hashes recorded). **No fleet mutation
   beyond the test migration below; test peer only as target.**
2. CDP/browser at 1920px on the dev UI (`127.0.0.1:8435` via BFF):
   **before** PNG (current narrow dialog on a real stack) →
   **after** PNG (wide two-pane dialog, same stack, CURRENT vs TARGET
   visible incl. volumes/files rows). PNG-diff the pair; diff confined
   to the dialog.
3. Edit target compose in-dialog (change a visible value, e.g. an env
   var or image tag on a throwaway test stack): visible dirty badge +
   changed-row highlight in screenshot.
4. Run migration to the test peer; poll `GET /peer/mesh/migrations/{id}`
   to done; then on target: `GET /peer/mesh/stacks/{name}/compose?peer=…`
   sha256 == edited text sha256 (== preview `compose_sha256` mutated
   only by the edit — tester hashes the exact submitted string);
   volume contents present (target stack has the volume; spot-check a
   marker file via existing stacks/services surfaces); `.env` file
   arrived (files list via migration-plan GET == preview list).
5. Error arm live: open dialog for a stack, pick target where name
   exists → conflict highlight + overwrite_stack confirm flow visible
   (screenshot); cancel-with-edits → target unchanged (compose hash
   before == after).
6. Baselines: tester writes `tests/baselines/ui-migrate-dialog-409-after-1920.png`
   only on operator sign-off (AGENTS.md §2/§10); before-PNG stays in
   evidence dir `/tmp/wp7-evidence/stacks-migrate-409/`.

---

## §5 Contract & rollback

- **Contract preserved:** state-is-files (override replaces file bytes
  inside the existing snapshot archive — no DB, no new state owner);
  peers-are-peers (preview orchestrated by reporting peer via existing
  `clientFor` transports incl. routed/carrier; UI container remains a
  dumb consumer of the reporting peer's API); wire compat (additive
  routes/fields only, §2.2 verdict; snapshot formats v1/v2 untouched;
  old binaries: preview 404s → dialog shows preview-error and blocks
  submit — honest degradation, and mixed-version fleets keep working
  through the legacy no-override path because the field is optional
  and ignored by old handlers… coder verifies old-handler tolerance:
  Go `json.Decoder` ignores unknown fields by default — `handler.go:73`
  uses plain `Decode`, so an old peer receiving `compose_override`
  silently ignores it and migrates verbatim. **That silent-ignore is a
  hazard the tester must name in evidence**: edited compose on an old
  target = verbatim deploy. Mitigation in-slice: preview endpoint
  absence (404) already blocks the UI flow on old reporting peers; the
  reporting peer is the one running preview+start, so a *new* reporting
  peer provably only talks to targets it probed. MCP direct-to-old-peer
  misuse = OPEN watch, not a gate.)
- **Rollback:** revert 409b commit (dialog) → legacy dialog returns,
  backend preview/override inert (no caller). Revert 409a → routes
  vanish; no on-disk format changed, `migrations.jsonl` new fields are
  additive JSON (old code ignores unknown keys on read — coder proves
  with the existing torn-line-tolerant loader `migrate.go:198-210`
  reasoning in commit notes).
- **OPENs:**
  1. `volumes[].bytes` exact cheap source — coder measures
     (`VolumeInspect` size fields vs archive listing); `0`=unknown
     acceptable v1. (§2.2)
  2. Volume-exists read home: new tiny GET route location
     (snapshot-owned vs peer-local volumes handler) — coder grep-proves
     no existing route suffices, picks the owning package. (§2.2)
  3. `MigratePreview` naming vs repo conventions (`plan` verb family:
     adopt-plan precedent `openapi.go:627`) — wire name frozen in §2.2
     unless coder surfaces a stronger local convention *before* coding.
  4. Persisted `compose_override_sha256` placement (Job vs StackResult)
     — coder decision within §2.4 bounds (no compose text in journal).
  5. Old-target silent-ignore hazard (above) — record in tester
     evidence; MCP-to-old-peer guard is a follow-up candidate, not
     this slice.
  6. Adopted stacks on routed remote sources: preview volumes honesty
     (compose-only note) — live-proof-able only if a routed adopted
     test stack exists on the test estate; else unit-proven + OPEN
     carried (mirror F4's "routed live" OPEN pattern, STATUS 218).

**Planner evidence:** `/tmp/wp7-evidence/stacks-migrate-planner/`
(this spec's probes: `probe-mesh-stacks.json`, `probe-donly-compose.txt`,
lucide icon check output, grep logs).
