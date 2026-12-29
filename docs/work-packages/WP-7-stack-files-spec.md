---
date: 2026-12-29
session: 584
slug: stack-files
topics: [wp7, stack-files, file-explorer, editor-tabs, upload, compose-override, adopted-fence]
status: frozen-planner-spec (untracked; coder slices 585+ not started)
---

# WP-7 Stack Files — file explorer + multi-file editor (planner spec, session 584)

> Frozen spec. Evidence: `/tmp/wp7-evidence/stackfiles-planner/` (`SUMMARY.txt` + `m1-*`..`m9-*`).
> No product code changed by this session. Operator amendments (2026-12-29) govern:
> **A1** no new menu/nav leaf, integration only into existing surfaces (stack detail at minimum);
> **A2** drag-drop upload into a managed stack is IN v1 properly (caps, atomic, collision, audit) + picker button.

## §0 Operator packet (plain words)

**What you will see.** In a stack editor, the `compose.yaml` label on top becomes a clickable
button. Clicking opens a small file list for that stack (popover, not a new page): every file
with size + last-changed, badged `synced` (shared mesh-wide) or `this host only`. Clicking a
file opens it in a small tab above the editor beside the compose tab. Tabs stay open when you
switch — switching files never loses compose edits. Compose tab keeps **Save & Deploy** with
backup-before-deploy; other tabs are **Save only**. Drop a file onto the stack or tap *Add file*
on a phone to upload into a managed stack. **No new menu entry, no Files page (A1).**

**What breaks.** Worst realistic: a file saved over a newer version arrived from another peer
while editing — §2.6 refuses with "changed on host, reload first", writes nothing. A broken
extra file (e.g. bad `compose.override.yaml`) fails deploys like a broken compose today:
visible error, last-good containers keep running, file is there to fix/delete. Nothing can
touch files outside the stack folder; adopted stacks gain no writability beyond today's one
compose file.

**Tradeoff.** Uploads capped (§2.5): configs upload fully; bigger refused plainly rather than
half-transferring (mesh carrier has the hard ceiling measured §1.9). Raising cap later = one
constant.

**PM call.** Five slices (§5), each reversible: read API → read-only explorer → write+upload+
deploy-`-f` → tabs workspace → cross-cutting tester. No ADR (§2.1), no sync wire change, no DB.
One deploy behaviour change: present `compose.override.yaml` on a managed stack now actually
passed to Compose (§2.2) — additive, stacks without it byte-identical.

**Reversible?** Yes every slice. **OUT v1 (operator-gated futures):** adopted arbitrary
browsing/writing; host-dir browsing outside a stack; Files page/nav; rename/move; binary editing.

## §1 Measured ground truth

Fleet: `scripts/dev check` EXIT 0, bindir `peer=cc5db36dd8710d98874fd2c20ba3d9c1`, 10/10 fresh,
mesh 9/9 (`devcheck.txt`). HEAD `51dd231` (scribe 583).

### 1.1 Live trees (dev peer + test-p1)
Root `/stacks` both (`FERRIAGE_STATE_DIR=/stacks`); per-stack dir with exactly `compose.yaml`
today; peer state under `/stacks/.ferriage/` never walked by sync (§1.5); no symlinks in stack dirs.
Dev (`m1-dev-trees.txt`): 9 managed — donly 87B, onlyond 21B, s3probe 36B, s3probe2 4098B,
slice4probe 24B, slice4probe2 25B, wp7bk1 189B, wp7dum1 175B, wp7test438 266B — **1 file each**.
Plus transient `.restore-blob-1617362644/` scratch (compose 153B, marker 18B, blob.bin 3,000,000B).
P1 (`m1-p1-trees.txt`): 9 stacks (donly, onlyond, s3probe2, slice4probe, slice4probe2, web,
wp7bk1, wp7dum1, wp7test438) — **1 file each**, 21–4098B. **Stacks with >1 file today: zero.**
Feature is purely additive; tester (§5.5) creates fixtures. Sets differ dev vs p1 — per-file
convergence, hence §2.6.

### 1.2 Compose override experiment (Compose 2.40.3, `/tmp/wp7-override-scratch`)
Base: `SHARED=base`, svc app. Override: `SHARED=override`, `EXTRA=1`, svc side
(`m2-explicit-*.txt`, `m2-no-flag.txt`).
- `-f compose.yaml` alone → **override NOT merged** (`SHARED: base`, no EXTRA, no side).
  Explicit `-f` disables auto `compose.override.yaml`.
- `-f compose.yaml -f compose.override.yaml` → merged in order (`SHARED: override`, EXTRA, side;
  base keys retained).
- No `-f` → identical to both-`-f` (auto-discovery merges).
Ferriage explicit single `-f` means an override in a managed stack today is **silently ignored
by every deploy** — §2.2 fix required.

### 1.3 Deploy `-f` in code (corrects brief premise)
Managed: `composeCmd` hardcodes `compose.yaml` (`internal/deploy/deploy.go:68-72`);
`composeCmdProject` = `compose -f <file> -p <project>` (`deploy.go:77-83`, ctx twin `:88-94`).
Adopted: `composeRun`→`adoptedDir`/`composeBase` single file (`internal/deploy/handler.go:164-183`).
**Correction:** adopted deploys do NOT pass all `config_files` today — `adopt.List` keeps only
first via `firstConfigFile` (`internal/adopt/adopt.go:77,103-109`); `adoptstate` copies only the
labelled compose into state. §2.2/§2.3 design around measured reality.

### 1.4 Adopted inventory (labels `m3-labels-dedup.txt`; API `m3-api-dev.txt`: 17 stacks, 10 adopted)
`api` 1×compose.yaml(/stacks/api); `costs` 1×docker-compose.yml; `svc16` 1×compose.yaml;
`donly` 1; `owui-tooling` 1×docker-compose.test.yml; `wp7dash1`/`wp7test438` 1.
Multi-file only Ferriage dev stacks: `deploy` 2–4 (docker-compose.yml, dev/docker-compose.fast.yml,
/tmp/ferriage-dev-*-overlay.*.yml, /tmp/ferriage-dev-snake-map.*.yml); `scripts` 2 (test-peers.yml +
/tmp overlay); `snake` 2–3 (/tmp overlays/maps). Real operator adopted stacks are single-file;
extras are ephemeral `/tmp` launch artefacts — §2.3 fence applies. Deploy uses first file only (§1.3).

### 1.5 Sync manifest + guards
Paths root-relative slash (`web/compose.yaml` in tests); disk `<Root>/<name>/<rel>`; Root env
`FERRIAGE_STATE_DIR` else `./stacks` (`cmd/peer/main.go:64-66`). `Store.Resolve` (`internal/sync/sync.go:160-186`):
ValidatePath (`:140-157`, rejects abs/unclean/`..`/`.ferriage` segment) + join + deepest-ancestor
EvalSymlinks escape refusal. `BuildManifest` (`sync.go:194-240`) walks **whole root**, skips
identity dir (`identity.DirName=".ferriage"` `internal/identity/identity.go:22`, skip `:211-216`),
skips dirs+**symlinks** (`:218-220`), hashes rest (sha256+blake3). **Any extra file in
`stacks/<name>/` already syncs with zero sync changes**, incl. subdirs. Snapshot `walkFiles`
(`internal/snapshot/snapshot.go:194-214`) same symlink skip. Sync blob cap `MaxBlobBytes=64<<20`
(`sync.go:25`, enforced `:294,301`).

### 1.6 Routed arms (compose GET/PUT)
Owner `GET|PUT /stacks/{name}/compose` (`internal/compose/compose.go:90-91`, handlers `:447/:493`).
Proxy `GET|PUT /peer/mesh/stacks/{name}/compose` on StackProxyHandler (`internal/meshread/meshread.go:3766-3767`
in `RegisterStackProxy :3764-3824`), wired `cmd/peer/main.go:414`. Rewrites `/peer/mesh/stacks`→`/stacks`
(`rewritePath :4236-4238`), requires configured `?peer=` (404 SSRF guard), owner status/body verbatim.
Budgets: `Timeout=10s` (`:47`); non-GET 180s floor (`serve :3855-3859`); GET routed = `routedCallBudget`
10+30+5=**45s** (`fetchTimeoutFloor :3268-3273`, consts `:3261,3265`).
BFF (`web/bff/index.mjs`): no `/stacks/*` route table — `proxyApi :218-238` strips `/api`, streams req
body (`duplex:half`), **no body cap on /api arm** (only 64KiB cap is BFF-local console-pins kill `:336`).
New `/stacks/{name}/files...` needs **no BFF change**. Client (`web/src/api/client.ts`): `compose()` GET
`:723`, `saveCompose()` PUT `:724-737` (CSRF+JSON) via `stackPath :116-121`; `importStack :757-770`
raw-body precedent (POST gzip Blob).

### 1.7 Web editor
`web/src/components/ComposeEditor.tsx` 880 lines; test 711 lines, **33 `it(`** (3 describes).
Props `:19-36` (stack, peer?, onSaved?, fill?, onDeploy?, deploying?); mounted `StackDetail.tsx:203`
(Services/Compose/Backups tabs `:123,191-203`), stays mounted-hidden across tabs (`:315-330`).
Load `api.compose :136-172`; `ComposeResponse` `internal/api/types.go:351-367` (state writable; adopted
only if peer says so, ADR0045). `runSave :179-198`→`saveCompose(overwrite=true)`; `saveDeploy :224-228`
=runSave then deploy half (parent job ADR0044 else sync `api.deploy`). BBD (backup-before-deploy) wraps
Save&Deploy: predeploy fetch `:265-330`, dialog render `:732+`, `dispatchSaveDeploy :464-475` — belongs
to compose tab only (§4). Header static `<FileCode2/> compose.yaml :583-592` = the chip to replace.
Monaco `<Editor language=yaml path=compose-${peer}-${stack}.yaml value=content onChange>` (`:680-690`)
controlled, one model per path. Monaco `^0.57.0`, react `^4.7.0`, monaco-yaml `^5.5.1`
(`web/package.json:18,27,28`); vendored min via postbuild `web/scripts/copy-monaco.mjs` ships **only**
`language/{css,html,json,typescript}` (`m6-monaco-langs.txt`) — **no built-in yaml/sql/shell tokenizers**;
yaml comes solely from monaco-yaml (`web/src/lib/composeMonaco.ts:17-33`, fileMatch compose only,
schemaRequest false). `ConfirmDestructive` (`web/src/components/ConfirmDestructive.tsx:7-64`): open/testId/
title/consequences[]/irreversible?/acknowledge*/confirm*/cancelTestId?/extra?/confirmDisabled?/onConfirm/onCancel;
Radix Dialog, ack gates confirm, focus Cancel. No popover primitive in `ui/` (sheet/dialog/dropdown/tabs exist).

### 1.8 Audit
Compose PUT **does** audit: `classify()` `internal/audit/middleware.go:143-430` maps
`PUT /stacks/{name}/compose`→`ActionComposeSave="compose.save"` target=name (`:392-396`). Closed set
`internal/audit/audit.go:36-63`. GETs exempt (`:156-158`); proxy backup family exempt reporting-side
(`:168-184`), owner records once. Unknown mutating routes generic `Action(p)` (`:425-428`) — new writes
cannot escape log even pre-classify, but spec requires named actions (§3.3).

### 1.9 OpenAPI/gen + upload/carrier limits
OpenAPI hand-written Go map `internal/api/openapi.go` (144KB): `/stacks/{name}/compose :993-1042`
(GET 200 ComposeFile; PUT 200/400/404/409/413 ComposeSave), schemas `:2573,2583`, Go types
`internal/api/types.go:351,370`, TS `web/src/api/types.ts:490`, proxy twin `openapi.go:279`.
Regen `npm run gen` (`web/scripts/gen-types.mjs`, live peer `/openapi.json` or argv doc → commits types.ts);
`npm run gen:check` (`gen-check.mjs`, drift-fail; needs peer `FERRIAGE_PEER_URL` default :18080).
Uploads: **zero multipart anywhere** (`m9-multipart.txt`). Precedent raw-body POST snapshot import
(`internal/snapshot/handler.go:287-306` MaxBytesReader 64GiB; client `application/gzip` Blob `:762`).
Carrier: buffered relay arms cap **64MiB** via `LimitReader` (`meshread.go` RouteViaGate ~`:2427`,
peerCall next-hop ~`:2755`; note LimitReader **truncates silently** — §2.5 refuses by length first);
IPC line `ipcLineLimit=22<<20` (`internal/carrier/carrier.go:187`); streaming `frameMax=16<<20`
chunk 64KiB (`internal/carrier/stream.go:32-34`) full-duplex unbounded (idle watchdog). Direct HTTP
streams modulo owner caps. Prior proof: backend-batch arm B **3,000,171B** routed b→c→d + direct,
hashes identical (`STATUS.md:424`); honest scope: rode *streaming* import arm (wrapped reader);
no slice proves >22MiB buffered routed PUT. Hence §2.5 caps + tester must live-prove routed upload.
BFF streams uncapped (§1.6), browser→reporter leg not the constraint.

## §2 Decisions

### 2.1 ADR verdict: NO new ADR — additive on ADR 0022/0046
Same shape as backup Slice C / snapshot controls / deploy-jobs: owner routes `/stacks/{name}/...`,
explicit proxy routes, additive types, audit cases. ADR0022 decided proxied family + verbatim owner
status + SSRF `?peer=`; ADR0046 next-hop routing. Nothing changes sync wire (files sync verbatim §1.5),
identity, proxy contract. Deploy `-f` (§2.2) is the one behaviour change, argued here; if PM upgrades
it to ADR at 587 review it is §6 OPEN, slices do not block. No MCP (§3.4) so no ADR0010 question.

### 2.2 Deploy `-f` (managed)
Deterministic §1.2: `-f compose.yaml [-f compose.override.yaml]` iff regular file exactly
`compose.override.yaml` exists in stack dir at deploy time. No other auto-merge/`compose.<x>.yaml`
profiles v1. All managed invocations via `composeCmdProject/composeCmd` (`deploy.go:68-94`) — change
those + validate `compose.go:653` + render `deploy.go:399,496`, `handler.go:807,844` via one shared
helper `stackComposeFiles(dir) []string` in `internal/deploy`. Absent override ⇒ byte-identical argv.
Invalid override ⇒ config fails ⇒ deploy fails honestly (last-good keeps running; file fixable in explorer).

### 2.3 Adopted fence
Explorer shows **only labelled `config_files`** parsed fully (split `,`, all entries — not
`firstConfigFile`), basename shown, full path title. Labelled compose stays writable per ADR0045
today's path; **every other labelled file read-only v1** (`writable:false`); unlabelled invisible
(no checkout browsing). Measured §1.4: real adopted single-file; multi-file = `/tmp` dev overlays.
Adopted deploy keeps single-`-f` v1 (changing it alters scripts/snake/deploy today; tester verifies
unchanged §5.5) — all-files deploy is §6 future. Reads via existing classified channels generalised
by path (`adopt.ReadLabelledCompose` order, 64MiB cap); unreadable ⇒ per-file honest unavailable row
with miss reason, never fabricated empty.

### 2.4 Integration points (A1)
Exactly: (1) ComposeEditor filename chip → explorer (§4.1) primary; (2) no other new surface
(backup file lists keep existing copy). No nav/AppSidebar/StackDetail-tab change. Editor tabs (§4.2)
inside ComposeEditor only.

### 2.5 Upload (A2)
Managed only (adopted 409 "adopted stacks are read-only here — adopt into Ferriage to add files").
Caps: per-file **16MiB** hard (`MaxBytesReader` 16MiB+1 →413 before write); text PUT **4MiB** (compose
parity). 16MiB < 22MiB IPC line < 64MiB sync cap (§1.9); >cap ⇒413, nothing written/synced. Coder states
relay arm (buffered vs `X-Ferriage-Stream` streaming) in summary; tester proves >4MiB routed dev→p1 (§5.5)
— planner does not claim >22MiB buffered routed PUT proven (§1.9).
Transport **raw body not multipart** (import precedent §1.9): filename in path (ADR0033 routing),
Content-Type ignored. Atomic: stream `<name>.tmp-<rand>` in target dir, fsync, verify count, rename
(compose PUT discipline `compose.go:570-585`); temp removed on every error; explorer hides `.*.tmp-*`.
Collision default **refuse** 409 `{error:file exists, sha256,size,mtime of existing}`; UI ConfirmDestructive
then retry `?overwrite=true` (import `overwrite_volumes` shape `snapshot/handler.go:312-314`).
Root-only v1 drop (multi-file sequential, each checked); subdir creation UI OUT (browsing synced subdirs works).
Binary allowed storage (≤cap syncs §1.5), never Monaco-opened (§2.6). Audit `stackfile.upload` (§3.3).

### 2.6 Text/binary, read cap, base-hash 409
Server detection single truth: `kind:text|binary` — binary iff NUL in first 8192B or exceeds text cap;
extension never trusted. Text editor cap **1MiB** (read); write cap 4MiB. >1MiB text lists text-too-large
with download offer, never truncated buffer (truncated save would destroy tail); 1–4MiB downloadable/
replace-by-upload, not in-place-editable v1. **Base-hash:** reads return `sha256` hex of served bytes;
PUT requires `base_sha256` == current disk hash else **409** `{error:"file changed on <host> since you
opened it — reload before saving", current_sha256}` writes nothing; create requires absent/empty +
nonexistent else 409 exists. Sync can change file under open editor (30s interval) — today's compose PUT
has no guard (`overwrite:true` blind, `client.ts:731`); compose tab keeps legacy behaviour v1 (§3.2),
new file tabs hash-guarded, clean-tab hash change on refetch ⇒ auto-reload prompt (§4.3). Hashes not mtimes.

### 2.7 `.env` posture
Zone-2 trusted operators (AGENTS §4): `.env` displayed/editable like any text (compose env already inline
here) — masking is theatre + breaks edit use. Guards: explorer `secrets` chip on `.env`/`*.env`;
audit records action+target (`name/.env`) never content. Reads unaudited. Logged PM-v2 default, reversible (UI masking later).

## §3 Backend API design
New `internal/stackfiles`, registered beside `compose.RegisterWith` (`cmd/peer/main.go:188`). Stack name
via compose rule (`[A-Za-z0-9._-]`, no `.`/`..`, `compose.go:680-692`). File path stack-relative slash,
validated by `sync.ValidatePath("<name>/<rel>")` on `sync.Store{Root:stateDir}` — reuse (§1.5), also bans
`.ferriage`. Symlink refusal: list skips; read/write/delete refuse any symlink component (Lstat) 400
`symlinked paths are not editable` (sync-invisible trap §1.5 must not become write-through).

### 3.1 Endpoints
| # | Route | Shape | Codes |
|---|---|---|---|
| L1 | `GET /stacks/{name}/files` | recursive sorted `{name,source:state\|adopted,files:[{path,size,mtime,kind:text\|binary\|text-too-large,sha256?,writable,synced}]}`; synced=true state / false adopted; sha for text≤1MiB+compose, omitted binary; dirs implicit; cap 1000 files else 400 `too many files to list` | 200/404/409 adopted-unreachable |
| L2 | `POST /stacks/{name}/files/read` | ADR0033 POST-read body `{path}` → `{name,path,kind,content?(text≤1MiB UTF8; invalid→binary),size,mtime,sha256,writable}`; audit-exempt (`middleware.go:164` family) | 200/400/404/409 |
| L3 | `GET /stacks/{name}/files/download/{file...}` | raw bytes, attachment base filename, Content-Length; cap 64MiB else 413 | 200/400/404/413 |
| W1 | `PUT /stacks/{name}/files/{file...}` | JSON `{content,base_sha256}` §2.6; mkdir parents; atomic rename; refuses root compose.yaml 409 (§3.2); other yaml no render-validate v1 | 200 `{path,size,sha256,mtime}`/400/404/409/413>4MiB |
| W2 | `POST /stacks/{name}/files/{file...}/upload` | raw body §2.5, `?overwrite=true`; refuses root compose.yaml | 200/400/409/413>16MiB |
| W3 | `DELETE /stacks/{name}/files/{file...}` | remove (ledger tombstone propagates); refuses root compose.yaml 409; dirs left | 204/400/404/409 |
Mutations: MaxBytesReader before decode/stream; `Bus.Publish(TopicStacks)` on success (compose precedent
`compose.go:567`); house `writeErr`. Existence: state=dir under Root; adopted=label lookup §2.3. Unknown 404.

### 3.2 Compose ownership
Root `compose.yaml` (state) owned by legacy compose arm (render-validated, ADR0045 adopted) — W1/W2/W3
refuse 409 `use the compose editor`. Explorer lists it (`writable:true` state); UI opens pinned compose
tab via legacy arm (§4.2). Adopted labelled compose read via L2 (hash), writes refuse 409 same copy.
One validated writer per compose file; zero `internal/compose` changes in 585.

### 3.3 Proxy + audit
Explicit routes in `RegisterStackProxy` (`meshread.go:3764`): GET files, POST files/read, GET download/...,
PUT files/..., POST files/.../upload, DELETE files/... — wildcard tail survives `rewritePath` prefix replace.
Budgets inherit serve(): non-GET 180s, GET routed 45s (§1.6). No BFF change (§1.6). Audit owner-only
(backup shape `middleware.go:168-184`): new closed actions `stackfile.write|upload|delete` (`audit.go`),
target `"<stack>/<path>"`; proxy prefix `/peer/mesh/stacks/.../files` exempt before `/stacks/` switch;
owner `case "files"` by method. Reads unaudited.

### 3.4 OUT (backend)
No dir create/delete, rename/move/copy; no adopted writes beyond legacy compose; no host browse
(path always stack-relative); no multipart; no MCP tools (existing `get_compose/save_compose`
`internal/mcp/tools.go:244,260` untouched); no `/compose` shape change; no sync change; override special-casing only in deploy resolution §2.2.

## §4 UI design (design-first; coders capture before/after baselines)
Viewports 1920x1080, 1280x800, 412x869. One-page fit in Compose pane (`fill` StackDetail:203), no
page scroll. Targets >=40px coarse (`max-md:h-10 [@media(pointer:coarse)]:h-10` discipline).

### 4.1 Explorer popover replaces chip
Static span (`ComposeEditor.tsx:583-592`) -> ghost Button chip: icon + ACTIVE file name + chevron,
`data-testid=stack-files-chip`, aria-haspopup=dialog, >=40px. Click -> popover
(`stack-files-popover`, `w-[min(92vw,380px)]`, internal scroll):
header (stack name + badge synced emerald-outline / `this host only` secondary + close X 40px);
search input (`stack-files-search`, substring filter, empty copy `No files match '<q>'`);
tree rows (`stack-files-row-{path}`, indent depth, dir labels non-button derived, file icon by kind
yaml FileCode2 / text FileText / binary FileBox / `.env` KeyRound+`secrets` chip, name, size via
`web/src/lib/sizes.ts`, mtime absolute title); badges (synced/this-host-only, dirty dot if open-dirty,
read-only if writable:false); footer Add file (§4.5) + count (`3 files - synced to all peers` /
adopted `this host only`). Adopted: badge `external - this host only`, labelled rows only, NO Add
button, footer `External stacks show their compose files only. Adopt the stack to manage its files.`
Data L1, refetch on open; changed hash for open clean tab -> §4.3. Coder picks primitive (no popover in
ui/ today §1.7 — DropdownMenu/Dialog/Sheet shape), behaviour/testids are the spec.

### 4.2 Tabs + keep-alive models
Strip above Monaco (`stack-file-tabs`, Radix ui/tabs restyled file tabs, role=tablist minimum):
- PINNED compose tab first: compose basename label, pin icon, NOT closable, always present. Actions =
today's exactly: Save & Deploy (`compose-save-deploy`, BBD chain byte-identical), overflow menu
(Save/Full backup & Save & Deploy/Deploy), fullscreen. BBD/predeploy (`:230-575`) moves WITH compose
tab in 588 refactor, testids preserved, 33 tests green first.
- Other tabs: basename (+path tooltip), dirty dot (`stack-file-dirty-{path}`, sr text unsaved),
close X 40px (`stack-file-close-{path}`), active-tab **Save only** (`stack-file-save`, no deploy ever:
copy `Deploy runs the compose file`). Ctrl+S = active tab (compose legacy path; other W1).
Overflow horizontal scroll+fade, pinned sticky-left never scrolls away.
- Close dirty -> ConfirmDestructive (`stack-file-close-confirm`, ack `Discard my changes to <path>`,
consequences name path+not saved). Clean closes silent. Compose no X.
- Keep-alive: one Monaco model per `(peer,stack,path)` (generalise today's path
`compose-${peer}-${stack}.yaml` -> `stackfile-${peer}-${stack}-${path}`), cached ref Map, setModel on
switch, never disposed while open (cursor/scroll/undo survive = "must NOT lose compose editor").
Compose tab keeps controlled flow in 588 (BBD-coupled); observable keep-alive is spec, mechanism coder's,
proved in tests.
- Binary -> download pane (icon,name,size,`Binary file - download to view`, Download via L3, no Monaco).
Text-too-large (>1MiB) -> same pane `Too large to edit here (<size>) - download it, or replace by upload`.
Adopted non-compose read-only models + note copy.

### 4.3 Status strip + changed-elsewhere
Line above tabs (`stack-file-status`): active path . size . synced/this-host-only . saved/unsaved .
short sha on title. Save success done-line `Saved <path> - synced within ~30s`. 409 -> alert
(`stack-file-conflict`): `<path> changed on <peer> since you opened it...` + [Reload file] (discard,
refetch, replace model) + [Keep editing]. L1 refetch on open/focus: clean open tab hash changed ->
auto-reload + note `<path> updated on <peer> - reloaded`; dirty -> pre-emptive conflict copy.

### 4.4 Language mapping (vendored min §1.7)
`.yaml/.yml`->yaml (monaco-yaml, schema stays compose-only; other yamls syntax-only, schema-less
registration in `composeMonaco.ts`, no network); `.json`->json; `.md`->plaintext; `.sql/.sh/.env/.ini/
.conf/.txt/.toml`/unknown->plaintext. No new npm lang deps v1. Coder records table + dist listing proof.

### 4.5 Drag-drop + picker
Pane drop zone managed-only; dragover overlay (`stack-files-drop-overlay`, dashed, `Drop to add to
<stack> - files sync to all peers`, children pointer-events none, dragleave counter). Drop -> sequential
W2 root uploads; collision 409 -> ConfirmDestructive (`stack-file-overwrite-confirm`, name+existing
size/mtime, `replaces it on all peers`, ack `Replace <name>`) retry overwrite. Result lines in status
strip (added + queued / refusal reason, 413 names 16MiB cap). Picker: hidden input multiple via popover
Add file + header icon (`stack-file-upload-btn` 40px, managed only) for touch. Adopted: overlay never arms.

### 4.6 Mobile 412x869
Popover -> bottom sheet (`ui/sheet`) full-width max-h 70dvh rows >=44px. Strip scrolls, pinned sticky,
buttons 40px, editor `min-h-[60dvh]` kept; strip+status fit above without pushing Save&Deploy offscreen
(baselines prove).

### 4.7 A11y
role tablist/tab/tabpanel + arrow roving (Radix), chip aria-haspopup/expanded, dirty dot+sr text (never
colour-only), focus back to chip on close, ConfirmDestructive focus-Cancel inherited, download controls
named by filename.

## §5 Slices (one/session, 585+)
Gates: L1x7=`scripts/test.sh --fast` "7 passed, 0 failed"; VISUAL=before/after PNG 1920/1280/412 in
`tests/baselines/`, sign-off before regen; GEN=`npm run gen:check` in web/ vs live :18080; TSC=`tsc -b`.
Tier-1 `scripts/dev refresh-go|refresh-ui` micro-loop; Tier-2 only tester/close.

### 5.1 585 BE-read (L1 list/read/download; no writes/UI)
Fence: new `internal/stackfiles/`; `internal/api/types.go`+`openapi.go` (L1-L3, schemas StackFileInfo/
StackFilesList/StackFileRead); `internal/meshread/meshread.go` proxy reads; audit POST-read exempt
(`middleware.go`); `cmd/peer/main.go` beside :188; `web/src/api/types.ts` regen only.
RED-first arms: escape `../`, `.ferriage/x`, symlink file+dir refused, adopted 2-file fake-lister,
NUL binary, >1MiB too-large, download 413, 404, proxy verbatim 409. Gates L1x7+GEN+vet. Live seeded
2-file stack dev + routed via p1. Rollback: drop additive package.

### 5.2 586 UI explorer read-only (chip+popover; editor unchanged)
Fence: `ComposeEditor.tsx` chip swap ONLY (`:583-592`; BBD/save untouched); new
`StackFilesExplorer.tsx`(+test); `client.ts` stackFiles/read/download via stackPath. Click = selection/
status only (tabs are 588). Gates L1x7 (explorer tests >=8: search,badges,adopted footer,binary row),
TSC, GEN, VISUAL 3 viewports (closed/open/adopted).

### 5.3 587 BE-write+upload+deploy-f
Fence: `internal/stackfiles/` W1-W3 + `audit.go/middleware.go` actions; `api/{types,openapi}.go` write
schemas; `internal/deploy/deploy.go` stackComposeFiles+builders + callers `:399,496`, `handler.go:807,844`;
`internal/compose/compose.go:653`; meshread write routes; types.ts regen; client.ts write methods only
(no drag UI). Arms: base-hash matrix, compose.yaml refusal, upload 413/collision/overwrite, atomicity
(kill-mid-upload: no change residue), delete tombstone unit, deploy argv present/absent + live render
(§1.2 shape). Gates L1x7+GEN. State relay arm in summary (§2.5).

### 5.4 588 UI tabs workspace + upload UX
Fence: `ComposeEditor.tsx` (tabs/models/BBD-to-compose-tab, testids preserved; 33 tests green before
new >=10: keep-alive,cursor/undo,dirty-close-confirm,Ctrl+S routing,BBD compose-only,binary pane,
409 strip,drop collision,adopted read-only); `StackFilesExplorer.tsx` (Add/drop); `StackDetail.tsx`
only if height plumbing forces (minimal); `composeMonaco.ts` schema-less yaml. Gates L1x7+TSC+GEN+
VISUAL 3vp x states (tabs,dirty,overlay,binary,conflict,sheet).

### 5.5 589 tester cross-cutting (read-only, zero product edits)
(a) init.sql+compose.override.yaml on dev -> p1 sync <=60s, open both, override deploys (render marker §1.2),
edit on p1 -> dev converges; (b) delete init.sql dev -> gone p1 no residue; (c) adopted costs/api labelled-
only, writes refuse, checkout hashes unchanged; (d) live escapes: `..`, `.ferriage/identity.json`, planted
symlink refused read+write; (e) second-tab save after external edit ->409 strip; (f) 5MiB routed dev->p1
upload proof + 17MiB refusal; (g) compose regression spot-check + override-less deploy argv unchanged (log grep).
PASS/FAIL per arm + evidence, fixtures cleaned.

### 5.6 590 close (scribe)
STATUS/HANDOVER/memory 584-589, baselines committed (586/588), deviations list, dev-instance verify,
push only operator word (AGENTS §6).

## §6 Close + OPEN
Close requires: 589 PASS a-g; L1x7 at 586/587/588; GEN green 585/587; VISUAL sign-off 586+588;
no adopted byte changed (589c hashes); override-less argv unchanged (589g). Coder deviations recorded
in session rows, never silently absorbed.
OPEN (non-blocking): 1 adopted all-files `-f` deploy future gate; 2 adopted arbitrary write/browse
own spec/ADR; 3 subdir-create UI + rename/move; 4 >22MiB streaming arm if cap raised; 5 compose-tab
base-hash hardening own slice; 6 MCP file tools OUT v1; 7 PM may ADR §2.2 at 587; 8 prior HANDOVER-583
carry unchanged (item-4 watch, dest-spool, 41 lock fragments, etc.).
