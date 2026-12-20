---
date: 2026-12-20
session: 317
slug: snapshot-parity
topics: [WP-7, snapshot, export, adopted, parity, C5-followup]
---

# WP-7 — Snapshot export wording parity (C5-carried OPEN, investigate-first spec)

> **Planner session 317, read-only.** No product code changed. One new
> spec file (this one). Evidence: code reads at HEAD `20ea425` (below),
> GET-only live probes against the dev peer `:18080` and dev BFF
> `:8435`, `docker inspect`/`docker exec ls` reads. **No POST was sent
> to any export/import endpoint** — export is POST-only (`POST
> /stacks/{name}/export`, `internal/snapshot/handler.go:56,69`), so
> there is no GET equivalent; the planner sent the non-mutating GET
> method-check only (§1.3) and left every real export to tester proof
> (§4). Evidence copies: `/tmp/wp7-evidence/snapshotparity-planner/`.

## 0. Operator packet (first — the only shape the operator sees)

**What you'll see:** Exporting a snapshot of a stack that was
installed outside Ferriage (an "adopted"/external stack) stops saying
"stack not found" when Ferriage actually knows the stack but cannot
reach its compose file. Instead it tells you where that file was
expected and what to do first: put the file back on that computer, or
import a snapshot to manage the stack here. Two upgrades ride along,
both found by measurement, not assumption:

- For external stacks whose compose file *can* be reached the way the
  compose pane reaches it (e.g. `costs` today), Export will now
  actually download the snapshot instead of falsely saying "not
  found" — today the export path only looks in one place, so those
  exports fail even though the pane shows the file fine.
- In the stack pane, that export failure will appear as one calm
  plain line (same style as the compose pane fix in C5), not a red
  technical error with codes and API paths.

**If it breaks:** worst case is the export button for external stacks
shows the old confusing wording again, or an export that should work
stops working — the export button only, nothing is deleted, no stack
content changes, and reverting this one change restores today's
behaviour exactly. Ghost stacks (names that don't exist at all) keep
saying "not found" exactly as today.

**Screenshot sign-off (visual gate):** because the pane line changes,
this slice **cannot close on API evidence alone**. The tester will
show you before/after screenshots of the Export button being clicked
on an unreachable external stack (`api`): before = red raw error
line, after = calm plain line. You eyeball both and say it looks
right, same gate as C5.

**Tradeoff:** honest words + one shared read path instead of a
quick text-only patch. A text-only patch would make `costs`-class
exports honestly say "can't reach it" while the compose pane is
showing the file on the same screen — a worse contradiction.

**My call (PM default, reversible):** fix the read path *and* the
wording/status together, calm pane line in the UI. Quality over
speed, reversible, no new formats.

**Reversible:** yes — revert restores today's wording, status, and
export behaviour bit-for-bit. Nothing to migrate.

> **Hypothesis verdict (measured, §1):** the header hypothesis is
> **proven, and worse than stated**. Snapshot export for an adopted
> stack whose labelled compose is unreadable returns
> `404 {"error":"stack not found"}` — the ghost wording — and for
> adopted stacks readable only via the host-root/daemon channels it
> *also* returns that 404 even though the compose pane reads the
> file fine. This is not measurement-close; there is a real fix.

## 1. Why / input snapshot

### 1.1 Provenance

- C5 spec (`WP-7-c5-adopted-stack-409-spec.md`) §4 table row for
  snapshot export: *"Coder checks whether it reuses
  `ErrAdopted`-family wording; align to the new helper **only** if
  it's the same one-line reuse, else leave + OPEN"*; §7 carried OPEN:
  *"Snapshot export-on-unreachable wording (`handler.go:185`): coder
  aligns only if trivial reuse; otherwise OPEN for a follow-up
  message-parity pass"*.
- STATUS rows 283–286 are the C5 citation point; row 284 (coder)
  verbatim: *"snapshot export left untouched (own notFound family,
  spec section 4 OPEN)"*; row 286 (close) carries *"snapshot export
  wording parity follow-up"* as OPEN. HANDOVER (session 316) names
  this slice NEXT for 317.
- C5 shipped: `state.ErrAdoptedUnreachable`
  (`internal/state/stacks.go:131`, keeps the `is adopted only`
  substring, names the labelled path, restore-or-import, no
  adopt-state prescription; empty path falls back to `ErrAdopted`
  verbatim at `:119`), used by compose `serveGet`
  (`internal/compose/compose.go:425`) and `servePut` (`:479`) only
  when a label path is known; adoptstate tail restore-first-or-import
  at 400 unchanged (`internal/adoptstate/adoptstate.go:95`); web
  `ComposeEditor` calm unavailable pane classified on
  `409 + is adopted only` (`web/src/components/ComposeEditor.tsx:78`).
  **Every other `ErrAdopted` caller still uses the verbatim helper**:
  `backup/backup.go:465`, `services/services.go:273`,
  `update/handler.go:112`, `deploy/handler.go:202,787`,
  `compose.go:102` (`noStateErr` no-label arm).

### 1.2 Code map (HEAD `20ea425eb0c1dc565840b2f85d5d35109489744e`, clean, ahead 7)

Candidate-file hashes (planner evidence `hashes.txt`):

```
8f04428d… internal/snapshot/handler.go      1396189f… internal/state/stacks.go
dc062667… internal/snapshot/snapshot.go     a953b3a5… internal/compose/compose.go
d7b44ad1… internal/snapshot/blobset.go      29829234… internal/adopt/hostread.go
d24cc25f… internal/snapshot/handler_test.go e64827d8… internal/adoptstate/adoptstate.go
f4485bdb… internal/api/openapi.go           73d0481a… internal/migrate/peer.go
85c56149… internal/migrate/orchestrate.go   0e4344ea… web/src/components/StackDetail.tsx
4c19a4da… web/src/api/client.ts
```

Served paths — every snapshot export/import surface:

| surface | route / entry | file:line |
|---|---|---|
| owner export | `POST /stacks/{name}/export` → `Handler.export` | `internal/snapshot/handler.go:56,69,121` |
| owner import | `POST /stacks/{name}/import` → `importSnapshot` | `handler.go:57,262` |
| adopted arm gate | `isAdopted(ctx,name)` (lister/daemon) + `ExportMissingDir(stateDir,name)` | `handler.go:91-119,138-145`; `snapshot.go:251` |
| adopted compose read | `adoptedComposeContent` | `handler.go:185-223` |
| adopted export staging | `exportAdopted`: temp dir `.export-adopted-<name>`, writes `compose.yaml`, calls v1 `Export` | `handler.go:232-260` |
| state export v1 | `Export` → dir missing ⇒ `notFound("stack not found")` | `snapshot.go:258-262` |
| state export v2 | `ExportBlobSet` → same `notFound` | `blobset.go:126-130` |
| error taxonomy | `Error{Code,Msg}`; `notFound`/`badRequest` only; `statusFor` maps `conflict`→409 but **no `conflict` constructor exists and nothing produces code `conflict`** | `snapshot.go:95-103`; `handler.go:424-436` |
| mesh proxy export/import | `POST /peer/mesh/stacks/{name}/export|import` → `serve` (owner status/body verbatim) | `internal/meshread/meshread.go:3185-3186` |
| migrate clients | `PeerClient.Export` (`peer.go:330`), `CarrierPeerClient.Export` (`carrier_client.go:255`) → `peerError{Status,Msg}` on non-200 | `peer.go:69-74,368` |
| migrate orchestrator adopted arm | `transfer()` bypasses Export for adopted origin → `transferAdopted` via Compose GET; `captureAdoptedLocal` calls `snapshot.Export` in-process on a temp dir | `orchestrate.go:~828`, `adopted.go:27-51` |
| MCP | `export_stack` tool → `POST /stacks/{name}/export`, `ReadOnly:true`, propagates result | `internal/mcp/tools.go:99` |
| CLI | `ferriage export <name>` → `postBinary(.../export)` | `cmd/ferriage/main.go:300` |
| in-process | update backup arm calls `snapshot.Export` on a state stack | `internal/update/prod.go:147` |

The defect, precisely: `adoptedComposeContent`
(`handler.go:185-223`) claims in its comment to resolve *"through
the same read order as the compose handler (same-fs, /host-root,
daemon copy, HostRead)"* — but the body tries **only** same-fs
`os.ReadFile(stack.ComposeFile)` (`:219-222`). Every failure exit
(list error, client error, stack nil, `ComposeFile==""`, read
failure) collapses to the identical `notFound("stack not found")`
(`:190,201,206,216,222`), which `statusFor` maps to **404**. The
four-channel order exists three times elsewhere and is *not* shared:
compose `adoptedCompose` (`compose.go:125-182`: same-fs →
`readHostRoot` suffix-strip `:200` → `daemonRead` CopyFromContainer
`:341` → `adopt.HostRead`), adoptstate `readLabelled`
(`adoptstate.go:66-95`, same order, 64MiB cap), and decompose
`hostread.go:25` (`adopt.HostRead`, one-shot docker-run cat).
Snapshot is the odd one out: one channel, ghost wording.

Also measured, flagged OUT (§3): `exportAdopted` always runs the v1
tar `Export` (`handler.go:256`) even when blobs are available —
its comment (`:228`) claims "same v1/v2 negotiation as managed",
the code does not negotiate. Format selection is not wording; this
slice must not change archive formats.

### 1.3 Live truth table (planner probes, GET-only, dev peer `:18080` + BFF `:8435`)

Self peer `c3e30701…15ffc4`, 14 self stacks (mesh-stacks.json):
adopted `api` (`/stacks/api/compose.yaml`), `svc16`
(`/stacks/svc16/compose.yaml`), `costs`
(`/home/user/costs/docker-compose.yml`), `deploy`
(`/home/user/Ferriage/deploy/docker-compose.yml`), `owui-tooling`,
`scripts`, `snake`; state `donly`, `onlyond`, `s3probe`,
`s3probe2`, `slice4probe`, `slice4probe2` (+`f2c-vol` was state in
C5, does not appear in the self list today — names re-derived live,
not trusted from C5). Peer fs (measured): `/home/user` **absent**
inside the peer container, `/host-root` = host `/home/user` mount,
`/stacks/` contains only state dirs — no `api`/`svc16`/`costs`
dirs. `docker inspect api-web-1` labels:
`com.docker.compose.project.config_files=/stacks/api/compose.yaml`.

Verbatim GET probes (evidence `live-gets.txt`, `live-bff.txt`,
`peer-fs.txt`):

```
GET :18080/stacks/api/compose    -> 409 {"error":"stack \"api\" is adopted only (no Ferriage state dir) and its compose file /stacks/api/compose.yaml can't be reached from this peer — restore that file on this host, or import a snapshot (POST /stacks/{name}/import) to manage it here. Services, logs and stats still work."}
GET :18080/stacks/svc16/compose  -> 409 (identical shape, name/path substituted)
GET :18080/stacks/costs/compose  -> 200 {source:"adopted", writable:true, file:"docker-compose.yml", content:…}   (readable ONLY via /host-root channel)
GET :18080/stacks/deploy/compose -> 200 {source:"adopted", writable:true, …}                                    (same /host-root-only class)
GET :18080/stacks/donly/compose  -> 200 {source:"state", writable:true, …}
GET :18080/stacks/ghost317/compose -> 404 {"error":"compose file not found"}
GET :18080/stacks/api/adopt-plan -> 400 {"error":"compose file /stacks/api/compose.yaml is not readable — restore the checkout file on this host first, then adopt — or import a snapshot instead"}
GET :18080/stacks/costs/adopt-plan -> 200 (full inventory — adoptstate reads via /host-root)
GET :18080/stacks/ghost317/adopt-plan -> 404 {"error":"stack \"ghost317\" not found"}
GET :8435/api/stacks/api/compose -> 409 (BFF mirror, byte-identical body)
GET :18080/stacks/<any>/export   -> 404 "page not found" (mux: POST-only pattern; no GET equivalent exists — all four classes identical, proves nothing about POST bodies)
```

Per-class truth for `POST /stacks/{name}/export` — **code-derived**
(planner sent no POST; tester §4 pins these live):

| class | definition | today (code) | parity target (§2) |
|---|---|---|---|
| (a) own state stack | state dir exists (`donly`) | 200 archive (v1/v2) | unchanged 200 |
| (b) adopted, labelled, unreachable on all channels (`api`, `svc16`) | label known, no channel reads | **404 `stack not found`** (`handler.go:222`) | **409 `ErrAdoptedUnreachable(name,path)`** |
| (b2) adopted, labelled, readable only via `/host-root`/daemon/HostRead (`costs`, `deploy`, … on containerised peers) | compose GET 200, export same-fs-only fails | **404 `stack not found`** (false ghost) | **200 archive** (ADR 0045 intent) |
| (b3) adopted, labelled, readable same-fs | host peer / bind-visible path | 200 archive | unchanged 200 |
| (c) adopted, no label (`ComposeFile==""`) | label-adopted, no path to name | **404 `stack not found`** (`handler.go:216`) | **409 `ErrAdopted` verbatim** (compose no-label parity) |
| (d) ghost / never-existed | not adopted, no state dir | 404 `stack not found` (`snapshot.go:261`, `blobset.go:129`) | **byte-identical 404** |
| (e) state dir exists, snapshot-relevant content missing/corrupt | dir present, e.g. no `compose.yaml` inside | `Export` walks whatever files exist; no compose-presence check ⇒ archives as-is. "Corrupt" is an import-arm concept (400s), not export | unchanged (indistinguishable by design; OUT) |
| — | recheck list/client error inside `adoptedComposeContent`; bad name → 400 (`handler.go:127`) | 404 `stack not found` / 400 | unchanged (OUT, §3) |

### 1.4 Consumers (grep-verified)

| consumer | path | today | impact of §2 |
|---|---|---|---|
| web `StackDetail.doExport` (`StackDetail.tsx:50-66`) → `api.exportStack` (`client.ts:439-450`) | POST export (local or mesh-proxy) | catch → `ioError` rendered **raw red** `text-destructive` at both rail sites (`StackDetail.tsx:236-241` wide, `:300-305` tabs): `/stacks/<n>/export: 404 stack not found` | calm `stack-io-unavailable` classification for 409+adopted (§2.3); all other errors keep red `stack-io-error` |
| web import button | hidden for adopted (`!adopted` gate, `StackDetail.tsx:221,285`) | — | import arm untouched |
| mesh proxy (`meshread.go:3185`) | POST export via owner | verbatim pass-through | inherits 409/200 automatically; no proxy change |
| migrate `PeerClient`/`CarrierPeerClient.Export` | source capture for **state-origin** transfers | non-200 → `peerError{Status,Msg}` into job detail; 409 special-cases exist only on **import/compose** arms (`peer.go:778,828,885,927`; `carrier_client.go:512,550,606,652`), never on export | status+text flow into job detail honestly; **no caller branches on export-404-for-adopted** (adopted transfers bypass Export entirely — `orchestrate.go` `transferAdopted` + `adopted.go`) |
| migrate `captureAdoptedLocal` | in-process `snapshot.Export` on temp dir | unaffected (dir exists) | unchanged |
| MCP `export_stack` (`tools.go:99`) | POST export, ReadOnly | propagates status+body | wording improves free; no code change |
| CLI `ferriage export` (`main.go:300`) | POST export binary | surfaces error | same |
| update/prod backup (`update/prod.go:147`) | in-process `snapshot.Export` (state stack) | unaffected | unchanged |
| tests/goldens pinning export errors | `handler_test.go:75` `TestHandlerExportAdoptedIs409Not404` (asserts readable→200 named `labelonly` same-fs file, ghost→404 status only; its comment *"one without a readable compose is 404"* is **stale vs its own assertions** — no unreadable subtest exists); `handler_test.go:39-41` missing→404. No golden/web test pins the adopted-unreachable export body | — | extend, don't rewrite (§4) |

## 2. Decision

**Fix the read + the wording + the status together, and the pane
rendering. No wire-shape change, no format change, no new helper
in `internal/state`. Conditional ADR gate applies (§5).**

### 2.1 Backend — shared four-channel read, honest 409

1. **Extract/supply one shared labelled-compose reader** the
   snapshot handler can call. Preferred locus (coder confirms by
   import check, §3 fence): a small exported helper beside the
   existing readers — acceptable forms in preference order:
   (i) `internal/adopt.ReadLabelledCompose(ctx, stack, maxBytes)`
   returning `(path, data, ok)` implementing same-fs →
   `/host-root` suffix-strip → daemon CopyFromContainer →
   `adopt.HostRead`, with snapshot/compose/adoptstate delegating
   where their caps/signatures allow; or (ii) a snapshot-local
   reader reusing `adopt.HostRead` + a copied `readHostRoot`
   suffix-strip + CopyFromContainer via `adopt.NewClient`,
   mirroring `compose.adoptedCompose` (`compose.go:125-182`) and
   `daemonRead/copyFromContainer` (`:341-390`). Either way the
   snapshot path must try **all four channels** — that is the
   parity. Caps: snapshot may read up to its existing behaviour;
   if a cap is introduced it must be ≥ compose's 4MiB and named in
   the test. Do **not** import `internal/compose` from
   `internal/snapshot` (check the cycle first: compose imports
   adopt/api/events/state; snapshot importing compose risks a
   cycle via handlers/tests — the adopt-package helper (i) is the
   clean locus and also kills the triplication).
2. **`adoptedComposeContent` stops collapsing to ghost.** Return
   three honest outcomes:
   - stack not found in the lister / lister-or-client error →
     keep `notFound("stack not found")` (404) — unchanged, OUT of
     wording change (a daemon-list failure is not dressed up as
     "unreachable"; it was 404 before and no evidence says
     otherwise);
   - stack found, `ComposeFile==""` → **409** `state.ErrAdopted(name)`
     verbatim (compose no-label parity; the helper's empty-path
     fallback makes `ErrAdoptedUnreachable(name,"")` equivalent —
     call the plain helper to make the no-label class explicit);
   - stack found, label path known, all channels fail →
     **409** `state.ErrAdoptedUnreachable(name, path)` verbatim
     (keeps `is adopted only`, names the path, restore-or-import,
     services/logs still work — byte-identical to compose C5).
   Implementation: add the missing `conflict(msg)` constructor
   beside `notFound`/`badRequest` (`snapshot.go:102-103`,
   code `"conflict"`) so the existing `statusFor`
   `conflict→409` arm (`handler.go:431-432`, currently dead)
   carries it. `{error}` body shape unchanged.
3. **`exportAdopted` staging/Export call unchanged** (v1 tar,
   temp dir, removed on return). Archive format selection is OUT
   (§3) — the stale comment at `handler.go:228` claiming v1/v2
   negotiation may be corrected **only** if the coder touches that
   comment anyway; no behaviour change.

### 2.2 Status-code verdict (contract proof)

**Classes (b) and (c) change 404 → 409. Class (b2) changes
404 → 200 (it starts working). Class (d) ghost stays 404
byte-identical. This is a status change on the export arm only,
and it needs the ADR-0018-style check before coding — see the
gate in §5. The evidence that it is safe:**

- **OpenAPI already documents 409 for this exact route.**
  `POST /stacks/{name}/export` lists `400/404/409/502`
  (`internal/api/openapi.go:593`); the 409 `$ref` is
  `Conflict: "label-adopted stack (no Ferriage state dir)"`,
  `openapi.go:1407-1408`). The route's contract *already promises*
  409 for adopted stacks — the code answering 404 is the deviation,
  not the fix. No OpenAPI edit needed (§3 OUT pin).
- **ADR 0045 intent:** read-only export for external stacks via
  the *same* read order (`0045-external-in-place-edit-export.md`
  Decision "Read-only export for external"). (b2) failing 404 is
  an implementation gap against an accepted ADR — fixing the read
  is ADR-conformant, not ADR-changing.
- **ADR 0040 matrix:** file-backed actions on adopted stacks are
  409 pre-flight (`internal/state/stacks.go:100-104` comment lists
  export among them: *"file-backed actions (deploy, export,
  compose, …) refuse with 409"* — stale since ADR 0045 made export
  work, but the 409-for-adopted-shaped-failure convention stands).
- **D3 permanent contract is deploy-arms only and is NOT imported
  here:** `openapi.go:411` — *"200 also covers execution failure
  … 400/404/409 remain pre-flight errors"* governs
  deploy/start/pull. Export has no 200-with-error shape today
  (errors are `{error}` at 4xx/5xx) and this slice adds none.
  Pre-flight 409 is the correct family for "stack known, definition
  unreachable" — exactly as C5 kept compose at 409.
- **No client parses export status-only for the adopted classes:**
  web throws `` `${path}: ${status} ${body.error}` `` and renders
  the body (`client.ts:448`); migrate wraps any non-200 in
  `peerError{Status,Msg}` generically on export and branches on
  409 only on import/compose arms; MCP/CLI propagate. Adopted
  transfers never call owner Export (orchestrator bypass,
  §1.4). A ghost stays 404, so any status-only ghost check keeps
  working.
- **ADR 0018 shape:** additive/message-only in body shape
  (`{error:string}` unchanged, `is adopted only` substring kept so
  existing matchers fire); the only contract-visible change is the
  status on two sub-classes plus (b2) succeeding. Per C5 §6
  precedent (*"any coder proposal to change the 409 status … exits
  into an ADR decision first"*), §5 carries the explicit gate:
  PM presents the consequence packet; if the operator/PM judges
  the status change needs it, a one-page ADR recording
  "export 404→409 for adopted-unreachable/no-label, ghost 404
  kept, openapi already documented" ships **before** coder work.
  This spec's recommendation is *no ADR needed* (documented
  contract + accepted ADR 0045 already cover it) — but the gate
  is named, not silent.

### 2.3 UI — calm pane line for the export failure

`StackDetail.doExport` catches into `ioError` rendered raw red at
two sites. Classify like C5's ComposeEditor (`:78`): if the thrown
message matches `\b409\b` **and** contains `is adopted only`,
render a calm unavailable line instead — new
`data-testid="stack-io-unavailable"` at both rail sites, plain
text e.g. *"This stack's compose file can't be reached from this
computer, so it can't be exported here. Restore the file on this
host, or import a snapshot, to manage it here — its services,
logs and stats still work."* (path named when the message carries
`its compose file <path> can't be reached`, same regex as
ComposeEditor). Raw `/stacks/…: 409 …` prefix must not show.
All other export/import errors (404 ghost, 500, network) keep the
red `stack-io-error` rendering unchanged. Import errors are in
the same `ioError` slot — classification is by message match, so
an import 409-adopted (should not occur; import is managed-only
and the button is hidden for adopted) would also calm — acceptable
and stated here so the tester pins it (§4), not a silent branch.

**Visual sign-off gate (named, §0):** web is touched → before/after
PNGs of the `api` pane export failure are mandatory and C5-style
operator sign-off gates close. API-only evidence cannot close.

### 2.4 Alternatives rejected

- **Text-only patch (keep 404, honest body):** leaves (b2) false-
  ghost exports broken — `costs` pane shows the file, Export says
  not-found/unreachable. Contradiction on one screen; rejected.
- **Generalize C5 helper blindly (call
  `ErrAdoptedUnreachable` from snapshot without the read fix):**
  same (b2) failure, now with confident wording. Rejected — the
  helper is reused (§2.1.2) but only *after* the read parity.
- **Keep 404 + change only the body to the unreachable text:**
  breaks the documented 409-for-conflict contract and the
  409-vs-404 distinction every other adopted arm keeps
  (`TestAdoptedComposeIs409Not404` precedent); rejected.
- **200 + `{error}` body (D3 import):** D3 is deploy-arms-only
  (§2.2); export clients treat 200 as archive bytes (CLI writes
  the body to a file!). Rejected — would corrupt downloads.
- **Synthesize compose from container inspect/labels to make
  export succeed for (b):** labels carry only a config hash;
  file absent from container too (C5 §2.1). Invented content;
  rejected.
- **Measurement-close / no-op:** disproven by §1.2–1.3. Rejected.

## 3. Scope fence (exact files)

In fence:

- `internal/snapshot/handler.go` — `adoptedComposeContent`
  (`:185-223`): four-channel read (§2.1.1), three honest outcomes
  (§2.1.2); comment corrected to match code. `export` gate
  (`:138-145`) and `exportAdopted` staging untouched except the
  error they now receive.
- `internal/snapshot/snapshot.go` — add `conflict(msg)`
  constructor beside `notFound`/`badRequest` (`:102-103`). Nothing
  else (`Export`, `ExportBlobSet`, `ExportMissingDir`,
  `statusFor` already maps `conflict`→409).
- `internal/adopt/` — **only if** option (i) is taken:
  `internal/adopt/hostread.go` or a new `internal/adopt/labelled.go`
  exporting the shared reader; compose/adoptstate delegation is
  optional and only where behaviour-identical (otherwise leave
  them; triplication-reduction is a means, not the goal). If
  option (ii) is taken instead, this file is OUT and the reader
  lives in `internal/snapshot/handler.go` (or a new
  `internal/snapshot/adopted.go`). Coder picks one, states it in
  the commit; mixing both is out of fence.
- `internal/snapshot/handler_test.go` — extend
  `TestHandlerExportAdoptedIs409Not404` (`:75`): new subtests for
  (b) labelled-unreadable ⇒ 409 + `is adopted only` + path named +
  no adopt-state prescription; (b2) readable-via-fallback ⇒ 200
  (host-root/daemon fake per the chosen reader); (c) no-label ⇒
  409 `ErrAdopted` verbatim. Existing assertions (readable→200,
  ghost→404, temp dir cleaned `:108-110`) unchanged and green.
  Rename the test only if the name would lie (it says 409Not404 —
  after this slice it becomes *true* for adopted; keep the name).
- `web/src/components/StackDetail.tsx` — `doExport`/`doImportFile`
  classification (§2.3) at **both** rail sites
  (`stack-io-error` `:237` wide, `:301` tabs): new
  `stack-io-unavailable` calm rendering for 409+adopted; red
  rendering byte-identical for everything else.
- `web/src/components/StackDetail.test.tsx` — new case: export
  rejects 409 adopted ⇒ `stack-io-unavailable` present with plain
  text, no raw `/stacks/` prefix, `stack-io-error` absent;
  existing cases (adopted rail `:242-264`, 404 rendering) green.

Out of fence (do not touch):

- **Byte-identical classes:** ghost export 404
  `{"error":"stack not found"}` (`snapshot.go:261`,
  `blobset.go:129`, lister/client-error arm
  `handler.go:190,201,206`); bad-name 400 (`handler.go:127`);
  state-stack export 200 archive bytes (v1 and v2 arms);
  same-fs-readable adopted export 200.
- `internal/state/stacks.go` (`ErrAdopted`/
  `ErrAdoptedUnreachable` reused verbatim — no new helper, no text
  edit), `internal/compose/*`, `internal/adoptstate/*`,
  `internal/backup|deploy|services|update/*` (their `ErrAdopted`
  arms unchanged).
- `internal/api/openapi.go` + `internal/api/types.go` +
  `web/src/api/types.ts` (no shape change; export 409 already
  documented at `openapi.go:593`), `web/src/api/client.ts`
  (keep the `` `${path}: ${status} …` `` throw format —
  classification happens in the component, C5 precedent),
  `internal/meshread/*`, `internal/migrate/*`, `internal/mcp/*`,
  `cmd/ferriage/main.go`.
- **Archive formats:** v1/v2 negotiation, `exportAdopted`'s
  v1-only staging (`handler.go:256`) — the `:228` comment/code
  mismatch is recorded here as measured (§1.2) and explicitly
  **not** fixed in this slice; it is its own OPEN candidate, not
  smuggled in.
- Import arm (`importSnapshot`, all `badRequest`/restore errors),
  blob serve/has arms, audit middleware classification.

## 4. Acceptance proof (tester, session-proof)

Pre-conditions: Tier-1 refresh (`scripts/dev refresh-go` +
`refresh-ui`) on the dev host; fleet settled; re-derive the live
classes with the §1.3 GET sweep first (`api`/`svc16`
unreachable-labelled, `costs`/`deploy` host-root-readable,
`donly` state, ghost name) — if a class moved (file restored,
stack adopted), pin that class by unit test and quote the sweep
as the live-arm substitution, per C5 tester precedent. **Tester
POSTs are read-only downloads** (export never writes checkout or
state; temp dir removed on return) — safe live. No import POST.

1. **Unit arms:** `go test ./internal/snapshot/ ./internal/adopt/
   ./internal/state/ -count=1` green incl. new (b)/(b2)/(c)
   subtests; existing ghost-404, missing-404, readable-200,
   temp-cleaned assertions green.
   `npx vitest run web/src/components/StackDetail.test.tsx
   web/src/components/ComposeEditor.test.tsx` green incl. new
   unavailable case + unchanged 404-red case.
   `scripts/test.sh --fast` → Layer 1 6/0.
2. **Live API table (verbatim status+body quoted in tester log),
   `:18080` then BFF `:8435` mirror:**
   - `POST /stacks/api/export` — 409,
     `stack "api" is adopted only … its compose file
     /stacks/api/compose.yaml can't be reached …` (byte-identical
     text to GET compose's 409 body), **no** adopt-state
     prescription, body is JSON not gzip.
   - `POST /stacks/svc16/export` — same shape after.
   - `POST /stacks/costs/export` — **200** `application/gzip`,
     non-empty archive whose manifest lists
     `stack/docker-compose.yml` (the formerly-false-ghost class
     now downloads). Discard bytes; note size/hash only.
   - `POST /stacks/donly/export` — 200 archive (control unchanged).
   - `POST /stacks/ghost317/export` — **404
     `{"error":"stack not found"}` byte-identical** to today.
   - Mesh-proxy spot: `POST :8435/api/peer/mesh/stacks/<state-stack>/export?peer=<test-p1 id>`
     still 200 (proxy untouched); owner-409 pass-through pinned
     by existing proxy tests green, not by a second live POST arm.
3. **Browser before/after (visual gate — §0/§2.3):** screenshots
   at 1920px of (a) `api` pane export failure **before** (red raw
   `/stacks/api/export: 404 stack not found` in
   `stack-io-error`), (b) **after** (calm `stack-io-unavailable`
   plain line, no raw prefix/code, services table intact),
   (c) `costs` pane after a successful Export click (no error
   line; download fires — tester may block the download and say
   so). Paste all into the tester report. **Operator visual
   sign-off required before close — `needs_visual_signoff` gate.**
   If the operator cannot eyeball, the slice stays open at tester
   PASS-PENDING-SIGNOFF, wording of C5 close.
4. **Regression spots:** compose GETs unchanged (`api` 409 text
   identical, `costs` 200, ghost 404); adopt-plan unchanged;
   `scripts/dev check` green under new exit semantics (exit 0);
   fence check `git --no-pager diff --stat` shows only §3 files.

Coder mechanics: Tier-1 fast loop only; never commit/push between
micro-iterations; after-action checklist (§10) at close incl.
push to **dev instance only** (no tag/release/image push).

## 5. Contract / risks / rollback

- **Closes:** the C5-carried snapshot-parity OPEN (C5 spec §7,
  STATUS 286 carry; planner 317). Citation point for the close
  row: this spec (§§1.2–1.4 measurement + §2 decision) + tester
  §4 table. Frozen STATUS rows 283–286 are not rewritten.
- **Contract:** status changes on (b) 404→409, (c) 404→409,
  (b2) 404→200 — export arm only. Body shape `{error}` unchanged;
  `is adopted only` substring preserved; ghost 404 byte-identical.
  OpenAPI already documents 409 on this route
  (`openapi.go:593`, Conflict ref `:1407-1408`) — **gate:** before
  coder work, PM states the §2.2 packet; recommendation is *no
  ADR* (documented contract + ADR 0045). If PM/operator judges a
  status change needs its own record, a one-page ADR
  (`docs/decisions/00NN-snapshot-export-adopted-409.md`: context
  C5-carried OPEN, decision 409 for (b)/(c) + 200 for (b2),
  ghost 404 kept, consequences = migrate/MCP/CLI inherit wording,
  no format change) is written **first** and this spec amended to
  cite it. Either way the coder never silently changes the status.
- **Consumers risk:** any external script branching on
  "export 404 ⇒ stack doesn't exist" for adopted stacks would now
  see 409 (or 200 for (b2)). In-repo consumers verified
  status-generic on export (§1.4). Rollback covers this.
- **Risks:** shared-reader extraction touching compose/adoptstate
  (mitigated: delegation optional, behaviour-identical tests);
  HostRead spawns `docker run` (already the compose last resort —
  same blast radius, bounded, `FERRIAGE_HOST_READ_DISABLE`
  honoured); mesh-proxy streaming of a 409 JSON body (proxy
  passes status/body verbatim; tester spot-checks).
- **Rollback:** revert the single coder commit (snapshot handler/
  snapshot.go/adopt-helper + StackDetail + tests). Restores 404
  ghost wording and same-fs-only read exactly. No data migration,
  no format change, nothing to unpick.
- **Carried OPENs unaffected:** `exportAdopted` v1-only staging
  vs its `:228` comment (measured §1.2, own future slice if
  wanted); join_test -race; gen:check skew; snake-d timeout;
  D6 skew; UI version-skew; mesh-gating future candidate.
