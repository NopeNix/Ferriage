---
date: 2026-12-19
session: 283
slug: c5-adopted-stack-409
topics: [WP-7, C5, adopted, compose, 409, StackDetail, ComposeEditor, PM-v2]
---

# WP-7 C5 — Adopted-stack pane stops showing a confusing 409 (investigate-first spec)

> **Planner session 283, read-only.** No product code changed. One new
> spec file (this one). Live evidence: GET-only probes against the dev
> peer `:18080` and dev BFF `:8435`, `docker inspect`/`docker exec ls`
> reads, and one navigation-only browser pass on `http://127.0.0.1:8435`
> (opened the `api` stack pane; no form submitted, nothing clicked that
> mutates). Zero stack mutations — no PUT/POST/DELETE was sent to any
> stack endpoint (the triggering verb is a GET; see §2.2).
> Evidence copies: `/tmp/wp7-evidence/c5-planner/`.

## Operator Packet (first — the only shape the operator sees)

**Outcome you will see:** Opening a stack that Ferriage runs from
Docker labels only (an "external"/adopted stack, e.g. `api`) no longer
shows a red technical error in its pane. You will see either its real
compose file, as today for most external stacks, or — when the compose
file genuinely cannot be reached from that computer — one calm plain
message saying exactly that, where the file was expected, and what
you can still do (see its services/logs as usual; restore the file on
that host, or import a snapshot, to edit/manage it there). No bare
`409`, no API paths, no endpoint names in the pane.

**Demo proof:** Tester shows before/after screenshots of the `api`
pane on the dev UI (today's red `/stacks/api/compose: 409 …` line vs
the after pane), plus the `costs` external-stack pane unchanged
(readable, editable badge) as control, plus verbatim API
before/after for `api` (adopted, file unreachable), `svc16` (same
class), `costs` (adopted, reachable), `donly` (managed) — §5.

**Failure behaviour:** If anything in the fix misfires, the worst case
is today's behaviour (the confusing 409 line) — this slice changes no
stack content, no status codes, and no wire shapes (§4). The compose
file for `api`/`svc16` does not exist anywhere this peer can read (§2.1),
so no fix can display it; the honest outcome for those two is the
plain message, not invented content.

**Tradeoff:** Investigate-first with measured reproduction (done,
this spec). The fix is labelling/message honesty on two surfaces
(backend wording for the unreachable sub-case + pane rendering), not
making unreachable files magically readable. If the unreachable file
is restored on the host, today's existing readable path takes over
with no further change.

**My call (PM default, reversible):** Both surfaces, message-only on
the backend (status stays 409 — joins the D3 permanent contract,
§4), plain rendering in the pane. Quality over speed, sustainable,
reversible. Plain-message honesty over silent success: we do not
fake an empty editor or pretend the stack is managed.

**Reversible:** Yes. Message text + one UI rendering branch; revert
restores today's wording exactly. No migration, no format change.

> **Visual sign-off gate (PM v2):** this slice touches the web UI
> (`ComposeEditor`). It **cannot close** without the operator
> eyeballing before/after screenshots of the `api` pane and saying
> it looks right. The coder/tester must present both PNGs; API
> evidence alone does not close C5.

## 1. Why

STATUS 257 row verbatim (session 257, split-drag work): *"OPEN adopted
"api" 409 compose observed not investigated"*. STATUS backlog C5:
*"Adopted-stack pane stops showing a confusing error (was: adopted
"api" 409 observed 257, not investigated — investigate-first slice)"*.
PRODUCT.md journey 5: *"Something fails, the message tells me what +
what to do. Never an empty error, never a bare code, never silence."*
The `api` pane today shows a bare code + internal endpoints and
prescribes a remedy (adopt it first) that itself fails for this
stack (§2.3) — a direct journey-5 violation.

## 2. Input snapshot — measured reproduction + code trace

### 2.1 Which stacks, live today (dev peer, 2026-12-19 ~14:4xZ)

Self peer `c3e30701…15ffc4` (`GET /peer/mesh/stacks` HTTP 200,
`/tmp/wp7-evidence/c5-planner/mesh-stacks.json`): 14 self stacks, of
which **adopted**: `api`, `costs`, `deploy`, `owui-tooling`,
`scripts`, `snake`, `svc16`; **state**: `donly`, `f2c-vol`,
`onlyond`, `s3probe`, `s3probe2`, `slice4probe`, `slice4probe2`.
The `api` row verbatim:

```json
{"name":"api","origin":"adopted","compose_file":"/stacks/api/compose.yaml",
 "working_dir":"/stacks/api","services":[{"name":"web","container":"api-web-1",
 "image":"nginx:alpine","state":"running","running":true}],
 "running_count":1,"container_count":1}
```

Note the correction to the packet's framing: this `api` is adopted
**on the dev peer itself** (self row, host "this peer"/"self" in the
UI), not on a remote peer. (A different `api`, origin `state` on
test-p5 `3d95d98a…`, reads fine — §2.4.) The bug is not
remote-specific; it fires wherever an adopted stack's labelled
compose file is unreachable from the serving peer.

Compose GET sweep over all self stacks (`GET /stacks/{n}/compose`
on `:18080`, all read-only):

| stack | origin | result |
|---|---|---|
| `api` | adopted | **409** `stack "api" is adopted only (no Ferriage state dir) — adopt it into Ferriage first (POST /stacks/{name}/adopt-state) or import a snapshot (POST /stacks/{name}/import)` |
| `svc16` | adopted | **409** (identical shape, name substituted) |
| `costs`, `deploy`, `owui-tooling`, `scripts`, `snake` | adopted | 200 `{source:"adopted", writable:true, content:…}` |
| `donly`, `s3probe` (+ all state stacks) | state | 200 `{source:"state", writable:true, content:…}` |

The other pane reads are healthy for the 409 stacks — only compose
409s (`/tmp/wp7-evidence/c5-planner/repro-reads.txt`):

```
GET /stacks/api/services  -> HTTP:200  {"services":[{"name":"web","container":"api-web-1","image":"nginx:alpine",…,"state":"running",…}]}
GET /stacks/api/stats     -> HTTP:200  {"stats":[{"container":"/api-web-1","cpu_percent":0,…}]}
GET /stacks/donly/compose -> HTTP:200  {"name":"donly",…,"source":"state","writable":true}
GET :8435/api/stacks/api/compose -> HTTP:409  (same body verbatim through the BFF)
```

Why `api`/`svc16` are unreachable (all four read channels in
`adoptedCompose`, `internal/compose/compose.go:125`, measured):

1. Same-fs: label `com.docker.compose.project.config_files=/stacks/api/compose.yaml`
   (`docker inspect api-web-1`); no such file on host or in peer.
2. `/host-root`: peer mounts `/home/user` at `/host-root`
   (`docker exec deploy-peer-1 cat /proc/self/mountinfo`); `/host-root/stacks/api/`
   does not exist. (This channel is why `costs`/`deploy`/… succeed:
   their labels live under `/home/user/…`.)
3. Daemon copy: `docker exec api-web-1 ls /stacks/api/` → `No such file or directory`
   (the file is not inside its own container either).
4. `HostRead` (`internal/adopt/hostread.go:25`, one-shot `docker run cat /host<path>`):
   `/stacks/api/compose.yaml` does not exist on the host.
   Also: the peer's state volume `/stacks/` contains only
   `.ferriage, donly, f2c-vol, onlyond, s3probe, s3probe2,
   slice4probe, slice4probe2` — no `api`/`svc16` dirs (containers
   started 2026-12-04; the labelled files are simply gone).
   **Conclusion: there is no content to display. Any fix that
   "shows the compose" for `api` would have to invent it.**

### 2.2 Code trace — pane path

- `web/src/components/StackDetail.tsx:39,133-141` — `adopted =
  stack.origin === "adopted"`; `ComposeEditor` is **always mounted**
  (wide split pane, or `forceMount` tab content `:284-287`), so
  opening any stack pane fires the compose read immediately.
- `web/src/components/ComposeEditor.tsx:47-70` — `useEffect` →
  `api.compose(stack, peer)`; on rejection
  `:67 setError(err.message)`; render `:193-195` prints it raw in
  `<p data-testid="compose-error">`; `content===null` ⇒ no editor.
- `web/src/api/client.ts:424` — `compose: GET stackPath(name, peer,
  "/compose")`; `:105-113 stackPath` = `/stacks/{name}/compose`
  local, `/peer/mesh/stacks/{name}/compose?peer=<peerUrl>` remote
  (`peerUrl` = `peer.url` from mesh stacks, `StacksTable.tsx:71`;
  for carrier peers that is the bare peer_id — `resolvePeer`
  `internal/meshread/meshread.go:3537` accepts configured ids and
  expand-learned targets). Fetch goes `/api…` → dev BFF `:8435` →
  peer verbatim.
- `web/src/api/client.ts:73-82 request()` — non-OK throws
  `` `${path}: ${res.status} ${body?.error ?? res.statusText}` ``.
  Hence the pane's verbatim text (browser capture §2.5):
  `/stacks/api/compose: 409 stack "api" is adopted only …`.
- Backend owner: `internal/compose/compose.go:393 serveGet` —
  state-file read fails → `adoptedCompose()` (`:125`, channels in
  §2.1) fails → `:419 h.noStateErr` → `:100-105`: adopted ⇒
  `409 state.ErrAdopted(name)`. `ErrAdopted`:
  `internal/state/stacks.go:119-121` (shared wording constant).
  The 409 is **pre-flight by design** (ADR 0040 §"File-backed
  actions 409 on adopted stacks"; ADR 0045 kept it for
  non-writable/unreachable checkouts) and is pinned by
  `TestAdoptedComposeIs409Not404` (`internal/compose/compose_test.go:59-82`).
  `PUT /stacks/{name}/compose` on an unreachable adopted stack
  409s the same way (`compose.go:470`, `writablePath` false) —
  not probed live (write verb; planner fence) — unit tests cover it.
- Mesh proxy: `internal/meshread/meshread.go:3119` registers
  `GET|PUT /peer/mesh/stacks/{name}/compose`; `:3106-3113` comment:
  *"Bodies stream and the owning peer's status/body pass through
  verbatim, so an honest 409 from the owner stays a 409"* — remote
  panes inherit whatever the owner answers; no proxy change needed.

Auto-fired vs operator-fired in the pane: the **only** auto-fired
call that 409s is the compose GET above. Services
(`ServicesTable.tsx:201,260-270` poll) and stats
(`useContainerStats`) answer 200 for adopted stacks (measured).
Export (`StackDetail.tsx:51` button → operator-fired only) also
needs the labelled compose (`internal/snapshot/handler.go:185
adoptedComposeContent`); its unreachable wording is a coder check
(§3 fence), not part of the observed pane error.

### 2.3 The prescribed remedy is itself broken for this class

`GET /stacks/api/adopt-plan` → **400**
`{"error":"compose file /stacks/api/compose.yaml is not readable"}`
(`internal/adoptstate/adoptstate.go:95 readLabelled` — same four
channels, same absence; handler `statusFor` default 400,
`handler.go:55-65`). Control: `GET /stacks/costs/adopt-plan` → 200
with full inventory. So the 409's advice *"adopt it into Ferriage
first"* dead-ends for `api`/`svc16`: adopt-state cannot work until
the file exists again. Import remains viable. The honest message
must say so (see Decision).

### 2.4 Remote-peer control (proxy path healthy)

```
GET :18080/peer/mesh/stacks/donly/compose?peer=13258f4b…(test-p1)
  -> HTTP:200 {"name":"donly",…,"source":"state","writable":true}
GET :8435/api/peer/mesh/stacks/api/compose?peer=3d95d98a…(test-p5)
  -> HTTP:200 {"name":"api","file":"compose.yaml","content":"services:\n  web:\n    image: nginx:alpine…","source":"state","writable":true}
```

test-p5 `api` is origin `state` there — served from its own state
dir through the proxy verbatim. (A guessed URL peer returns the
proxy's SSRF-guard 404 `peer not in this peer's mesh config` —
expected, unrelated.)

### 2.5 Browser capture (read-only, dev UI `:8435`, auth-off BFF)

Navigated stacks list → clicked the `api` row (index 37, row text
`nginx / this peer`). Pane rendered: title `api`, `1/1 running`,
`workdir: /stacks/api`, `compose: /stacks/api/compose.yaml`,
`external` badge + adopted-note, services table with row
`web | nginx | 14d` and live stats — and in the compose pane,
verbatim:

```
/stacks/api/compose: 409 stack "api" is adopted only (no Ferriage state dir) — adopt it into Ferriage first (POST /stacks/{name}/adopt-state) or import a snapshot (POST /stacks/{name}/import)
```

with Save / Save & Deploy / Deploy buttons present but disabled
(`content===null`), no editor. This is exactly the "confusing
error" from session 257, reproduced as a GET — **the 409 is not
gone and not a stale-build artifact** (dev UI is current build;
the error is the owner's live answer).

## 3. Decision (smallest honest fix locus)

**Both surfaces, message/rendering only. No status-code change, no
wire-shape change, no ADR.**

1. **Backend — distinguish "adopted but unreachable" in the GET
   compose fall-through** (`internal/compose/compose.go:393-419`):
   when the stack is label-adopted **and** has a labelled compose
   path that none of the four channels could read, answer 409 with
   a new plain message (new helper next to `ErrAdopted`,
   `internal/state/stacks.go:116`), e.g.:
   `stack "api" is adopted only (no Ferriage state dir) and its compose file /stacks/api/compose.yaml can't be reached from this peer — restore that file on this host, or import a snapshot (POST /stacks/{name}/import) to manage it here. Services, logs and stats still work.`
   Requirements on the wording: keeps the `is adopted only`
   substring (existing tests/consumers match on it —
   `compose_test.go:74`, `backup_test.go:194`, `deploy` tests);
   names the labelled path (the coder must surface it — today
   `adoptedCompose` returns `""` on failure, so extend its return
   or add a labelled-path lookup); does **not** prescribe
   adopt-state (proven impossible while unreadable, §2.3);
   prescribes restore-the-file or import. The no-label adopted
   case (`TestAdoptedComposeIs409Not404`'s `labelonly` with no
   `ComposeFile`) keeps today's `ErrAdopted` message unchanged.
   Align `servePut`'s unreachable branch (`compose.go:470`) to the
   same helper when a label path is known (same honesty, one line).
2. **Adopt-plan wording** (`internal/adoptstate/adoptstate.go:95`):
   the `is not readable` error gains the same plain tail
   (*"…restore the checkout file on this host first, then adopt —
   or import a snapshot instead"*). Status stays 400 (unchanged
   contract). This makes the dialog the 409 used to point at tell
   the truth too. (Grep-verified: no test pins this string.)
3. **UI — render the unreachable case as a calm unavailable pane**
   (`web/src/components/ComposeEditor.tsx`): classify a compose-GET
   rejection matching the shared adopted wording (409 +
   `is adopted only`, the codebase's existing substring convention)
   into an unavailable state rendered as a neutral explanation —
   new `data-testid="compose-unavailable"`, e.g. "This stack's
   compose file can't be reached from this computer — it isn't in
   Ferriage state and the original file (<labelled path if the
   message carries it>) isn't readable here. Its services, logs and
   stats above still work. Restore the file on this host, or import
   a snapshot, to edit it here." — no raw `/stacks/…: 409` prefix,
   no red error styling, buttons stay disabled, no editor mounted.
   All other compose errors (404 ghost, network, 500) keep today's
   red `compose-error` rendering (existing
   `ComposeEditor.test.tsx:151-155` 404 expectation unchanged).
   Reachable-adopted read-only/writable rendering (ADR 0045
   badges/notes) unchanged.

Rejected alternatives:

- **Backend-only plain message:** the pane would still render
  `/stacks/api/compose: 409 …` in red with endpoint names — the
  confusing surface the operator actually sees. Insufficient for
  journey 5 / the packet outcome.
- **UI-only:** API/MCP/migrate consumers keep the misleading
  adopt-first prescription (§4 caller list). The pane could stay
  honest while every other surface lies.
- **Synthesize/display compose from container inspect:** labels
  carry only a config hash, not content; the file is absent from
  the container fs too (§2.1). Any rendering would be invented —
  violates "plain honest message" and mesh-first honesty.
- **Status change (e.g. GET→200 with empty content, or 404):**
  breaks the pinned 409-vs-404 contract
  (`TestAdoptedComposeIs409Not404`), migrate's status handling
  (§4), and D3. Would need an ADR + migration note — unjustified
  for a wording/rendering defect. Forbidden by this spec (§6).

PM defaults logged: quality > speed (measure first, §2 is the
measurement); sustainable (fix the message at the shared helper so
proxy/MCP/migrate/UI all inherit honesty); reversible (text +
rendering branch only); plain honesty over silent success (no
fake-empty editor). No operator question needed: no wire/status
change, no Zone-1 touch, no new image decision (§6 gate in spec).

## 4. Contract + caller analysis

**D3 permanent contract respected, consciously joined:** D3
(`internal/api/openapi.go:411` — *"200 also covers execution
failure with the reason in the body … 400/404/409 remain
pre-flight errors"*) governs deploy/start/pull execution
failures. This fix changes **no status anywhere**: GET compose on
unreachable-adopted stays pre-flight **409** (already documented
for this route, `openapi.go:911-926` 409 response), adopt-plan
stays 400, PUT compose stays 409. Only error *text* (sub-case) and
UI *rendering* change. No ADR required (no wire/status/format
change; message-only precedent = D2 session 260). If the coder
concludes a status change is needed, stop — that is an ADR gate,
out of this slice.

Every consumer of the affected paths (grep-verified):

| consumer | path | impact of fix |
|---|---|---|
| `web ComposeEditor` (`client.ts:424`) | GET compose | renders plain unavailable pane (decision 3) |
| `internal/meshread` stack proxy (`meshread.go:3119,3109`) | GET/PUT compose via owner | verbatim pass-through; remote panes inherit new wording automatically; existing `stackproxy_test.go:53-66` 409-verbatim test still valid |
| `internal/migrate` `PeerClient.Compose` (`peer.go:290-302`) + `CarrierPeerClient.Compose` (`carrier_client.go:224-236`) | GET compose (source capture) | non-200 → error with `errBody` text into the migration job detail. Unreachable-adopted source already cannot migrate for lack of content (orchestrate needs the compose string, `orchestrate.go:1433-1443`); new text makes the job's failure honest. Status handling unchanged — their 409 special-cases are on **import**, not this GET (`peer.go:778,828,885,927`) |
| `internal/mcp` `get_compose`/`save_compose` (`tools.go:256,278`) | GET/PUT compose | propagates status+body verbatim; wording improves for free; no code change |
| `internal/snapshot` export (`handler.go:138,185,232`) | POST export on adopted | `exportAdopted` resolves via `adoptedComposeContent`; unreachable ⇒ error surfaced in pane's `stack-io-error`. Coder checks whether it reuses `ErrAdopted`-family wording; align to the new helper **only** if it's the same one-line reuse, else leave + OPEN (do not expand the slice) |
| `internal/deploy`, `backup`, `services`, `update` | other verbs | untouched; they keep `ErrAdopted` for their own pre-flight 409s (unreachable-checkout wording already honest-ish there, e.g. `deploy/handler.go:209`) |

## 5. Scope fence (exact files)

In fence:

- `internal/state/stacks.go` — new unreachable-adopted message helper (beside `ErrAdopted:116-121`), keeps `is adopted only` substring.
- `internal/compose/compose.go` — `serveGet` fall-through (`:405-419`) uses it when a label path is known-but-unreadable (surface the path from `adoptedCompose` `:125` or a small lookup); `servePut` unreachable branch (`:470`) aligned when path known. No other branches touched.
- `internal/compose/compose_test.go` — new case: adopted **with** label path, all channels failing ⇒ 409 + new wording + path named; existing no-label case (`:59`) unchanged and green.
- `internal/adoptstate/adoptstate.go` — `readLabelled` error tail (`:95`) only (+ a test pin if a test file already covers `Plan` errors; do not restructure).
- `web/src/components/ComposeEditor.tsx` — unavailable-state classification + neutral rendering (`data-testid="compose-unavailable"`), buttons disabled, no editor; all other error rendering unchanged.
- `web/src/components/ComposeEditor.test.tsx` — new case: compose GET rejects 409 adopted ⇒ `compose-unavailable` present with plain text (no `/stacks/` raw prefix), `compose-error` absent, Save disabled; existing 404 case (`:151`) unchanged.

Out of fence (do not touch): `web/src/api/client.ts`
(keep the `` `${path}: ${status} …` `` error format — other
surfaces rely on it; classification happens in the component),
`internal/state/stacks.go` `ErrAdopted` itself, deploy/backup/
services/update handlers, `internal/meshread`, `internal/migrate`,
`internal/mcp`, `internal/api/openapi.go` (409 already documented
for GET compose; no shape change), `StackDetail.tsx` (already
renders the external badge/note correctly; `AdoptDialog` needs no
change — it displays whatever `adopt-plan` returns).

## 6. Acceptance proof (tester, session-proof)

Pre-conditions: Tier-1 refresh (`scripts/dev refresh-go` +
`refresh-ui`) on the dev host; fleet settled; `api`/`svc16` still
labelled-but-unreachable and `costs` reachable (re-verify with the
§2.1 sweep first — if `api`'s file has been restored meanwhile,
the tester instead pins the unreachable class with the unit test
and notes the live arm as N/A with the sweep quoted).

1. **API before/after (verbatim, quoted in tester log):**
   - `GET :18080/stacks/api/compose` — before: 409 generic
     adopt-first text (§2.1). After: 409, `is adopted only` +
     `/stacks/api/compose.yaml` named + restore-or-import guidance,
     **no** adopt-state prescription.
   - `GET :18080/stacks/svc16/compose` — same shape after.
   - Controls unchanged byte-for-byte in shape:
     `GET /stacks/costs/compose` 200 `source:"adopted",writable:true`;
     `GET /stacks/donly/compose` 200 `source:"state"`;
     `GET /stacks/ghost/compose` 404 (read-only probe, no creation).
   - `GET :8435/api/stacks/api/compose` mirrors `:18080` verbatim.
   - `GET :18080/stacks/api/adopt-plan` — 400 before and after;
     after-text carries restore-first guidance.
   - Remote arm: `GET :8435/api/peer/mesh/stacks/api/compose?peer=<test-p5 id>`
     still 200 state (proxy untouched); unit-level: existing
     `stackproxy` 409-verbatim test green.
   - **No PUT/POST/DELETE against any live stack.** PUT semantics
     pinned by unit tests only (httptest, temp dirs).
2. **Unit/web tests:** `go test ./internal/compose/ ./internal/adoptstate/ ./internal/state/ -count=1`
   green incl. new unreachable-labelled case;
   `npx vitest run web/src/components/ComposeEditor.test.tsx web/src/components/StackDetail.test.tsx`
   green incl. new unavailable case; `scripts/test.sh --fast` →
   Layer 1 6/0 (gofmt/vet/lint/go test/web lint/web test).
3. **Browser before/after (visual gate — §Operator Packet):**
   screenshots at 1920px of (a) `api` pane before (red 409 line,
   §2.5 capture is the before baseline — tester re-captures if the
   build changed), (b) `api` pane after (calm unavailable message,
   services table intact above, buttons disabled, no editor, no
   raw path/code), (c) `costs` pane after (unchanged readable
   external editor). Paste all into the tester report; **operator
   visual sign-off required before C5 closes.** Navigation/GETs
   only in the browser; no Adopt/Export/Import clicks that mutate
   (Export click is read-only download but still skip it live —
   unit-covered).
4. **Regression spots:** services/stats polling on the `api` pane
   still 200/live; stacks list flicker damping (C1) untouched;
   `scripts/dev check` green.

Coder mechanics note: Tier-1 fast loop only for iteration
(`AGENTS.md` §5); never commit/push between micro-iterations; the
usual after-action checklist (§10) at coder/tester close, incl.
pushing to the **dev instance** only (no tag/release/image push).

## 7. OPENs carried / flagged

- **Labelling-only outcome, stated plainly:** for `api`/`svc16` the
  fix cannot show compose content (the file exists nowhere
  reachable, §2.1) — behaviour change is honest labelling on the
  pane/API/adopt surfaces; stack content, lifecycle, sync all
  unchanged. Tradeoff accepted in the packet ("or one plain honest
  message"). If the operator instead wants the orphan labelled
  files restored on the host, that's an ops action outside C5.
- Snapshot export-on-unreachable wording (`handler.go:185`): coder
  aligns only if trivial reuse; otherwise OPEN for a follow-up
  message-parity pass (deploy/update already have honest
  unreachable variants; export/adopt-plan were the gaps).
- No ADR needed (no status/wire change, §4). **Flag:** any coder
  proposal to change the 409 status or the `{error}` shape exits
  this slice into an ADR decision first.
- Pre-existing carried OPENs unaffected: WS race fix slice
  (C1/C4 waiver), snake-d routed-hop timeout, transitive-frontier
  local-head until snake fleet upgrade, C6 test-UIs stale image.
