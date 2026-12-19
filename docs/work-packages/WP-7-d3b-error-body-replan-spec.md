# D3 RE-PLAN — Failed deploy/start/pull shows its reason to every client, wget included (ex-F13)

> Planner re-plan, session 261, after Step-0 Branch B + operator veto
> (2026-12-19, PM v2 plain packet). Supersedes the fix half of
> `WP-7-d3-deploy-error-body-spec.md` (session-261 first spec); its
> §1/§2 evidence stands, its "no shape/status change" §0 promise and
> Branch-A drain fix are dead per the matrix below. Written against
> HEAD `3c4f856` (branch `orchestrator-work`), every target re-read
> this session. Coder implements; tester proves live. No product code
> touched by planner.

## 0. Operator Packet (updated with your veto outcome — plain words first)

- **What you'll see now:** when a deploy, start, or pull fails
  because an image can't be pulled (wrong name, doesn't exist, no
  permission), the answer carries the actual reason — for the wget
  way too. The exact failure that came back empty in the dogfood
  campaign ("error but no gonna tell u what") now prints the full
  message, e.g. `pull access denied for wp7-nonexistent-image …
  may require 'docker login'`, whichever tool asked.
- **Demo proof:** tester triggers that failure on the dev box three
  ways — wget, curl, and through the web address the screen uses —
  and quotes all three full messages verbatim. All three must carry
  the reason.
- **If it breaks:** anything (script or tool) that judged success
  purely by the answer's status code must now also look at the
  message in the answer — on these three operations a failure now
  arrives disguised as a success status with the reason in the body.
  Our own screen, command-line tool, agent tool, and host-to-host
  move code get updated in this same slice so none of them can
  mistake a failure for success. What deploys do, what succeeds,
  and what the screen shows on success do not change. Wrong-name /
  no-such-stack style refusals keep their old status codes exactly.
- **Tradeoff:** a little plumbing now (server answer + every
  in-house reader of it) so the message reaches every client class,
  instead of telling wget users to use a different tool forever.
  The cost is permanent: these answers must be read by their
  message from now on — recorded in the contract (§6) so no future
  slice reintroduces status-only reading.
- **My call (your veto, my design):** keep every answer body
  byte-for-byte identical, change only the status on the handful of
  "the operation ran and failed" answers from error-code to
  success-with-the-reason-in-the-body, and teach every in-house
  reader to treat that body as failure. No special-casing by which
  tool called, no new message fields, no retiring the direct
  deploy path.
- **Reversible?** Yes — the status change and reader checks revert
  as one commit; bodies never changed, so reverting restores
  today's behaviour exactly. Reverting does re-blind wget (that is
  the bug returning, not a data risk).
- **Gates:** none new — your veto already approved this consequence
  at packet level. Push/tag/release stays operator-gated (§4).

## 1. Why — Step 0 landed Branch B, and you vetoed Branch B's advice

Session-261 Step 0 ran the four-way matrix pre-fix on the dev peer
(evidence `/tmp/wp7-evidence/d3/step0-matrix.txt`, read in full this
session; stack `d3-badimg`, image
`wp7-nonexistent-image:doesnotexist12345`, PUT sha `5d28ea86`
identical to DG-45):

| # | Client (POST `/stacks/d3-badimg/deploy`) | Status | Body | Exit |
|---|---|---|---|---|
| 1 | curl plain | 500 | 305B full `{"error":"docker compose up: … pull access denied …"}` | 0 |
| 2 | BusyBox wget `--post-data=''` | 500 | **0B** (stderr: status line only) | 1 |
| 3 | curl `Expect: 100-continue` + body | 500 | 305B full, byte-identical to (1) | 0 |
| 4 | BusyBox wget `--post-file` | 500 | **0B** | 1 |
| P | BusyBox wget POST `…/pull` | 502 | **0B** | 1 |
| Pc/Sc | curl POST `…/pull` (plain / Expect) | 502 | 307B full | 0 |
| — | GNU wget `--content-on-error` | 500 | 305B, identical body | 8 |
| — | GNU wget plain | 500 | 0B | 8 |

Verdict encoded in the matrix: **Branch B (wget-only)**. The server
sends the body on every arm (curl plain, curl+Expect, and GNU
`--content-on-error` all receive byte-identical bodies); `Expect`
is exonerated (row 3 delivers), so the first spec's drain-the-body
fix would change nothing for wget. BusyBox wget (and plain GNU
wget) **discard the body of any HTTP ≥400 response by design** —
there is no flag available in the DG-45 `docker exec wget -qO-`
method family that changes this. The only server-controlled lever
left is the status class itself.

The first spec's Branch-B advice — accept the server as correct,
document that wget-class clients should steer to the async job
endpoint — was put to the operator as a plain packet and **vetoed**
(2026-12-19): *"errormessage needs to be present — 'error but no
gonna tell u what' is not acceptable"*, journey 5 (`PRODUCT.md`):
"Something fails, the message tells me what + what to do. Never an
empty error, never a bare code, never silence." This re-plan makes
the message actually reach wget-class clients. Scope locked by the
veto: sync deploy/start/pull failure class, pull-failure at minimum,
scope assessed by evidence (§3).

## 2. Input snapshot (verified at `3c4f856`, session 261)

### 2.1 Server arms — every error body already exists; only status hides it

| # | Location (verified) | Current behaviour |
|---|---|---|
| 1 | `internal/deploy/handler.go` `deploy` err arm (~`:1068–1079`): `res != nil` → `WriteHeader(502)` + `api.DeployResponse` (`res.Detail = err.Error()`); `res == nil` → `writeErr(w, statusFor(err), …)` 500 (502 if `bad_request`) | Both bodies complete. Pull failure is `res == nil` (`DeployProject` returns `nil, internal("docker compose up: … pull access denied …")`, `deploy.go:240/246`) — DG-45's arm. |
| 2 | `start` (`:454`, arms `:482–492`) | Byte-identical arm structure to deploy (`DeployProject` same call). Same mechanism, same fix. |
| 3 | `pull` (`:604`, arm `:615–617`) | `writeErr(w, 502, err.Error())`, body `{"error": "docker compose pull: … pull access denied …"}` — matrix rows P/Pc. |
| 4 | `finishDirect` (`:413–421`, err arm) — daemon-direct fallback shared by start/stop/restart/update (callers `:463`, `:519`, `:641`, `:1038`) | `writeErr(w, 502, …)`. Adopted-checkout-unreachable sub-path of start/deploy; included by scope logic in §3. |
| 5 | Pre-flight arms (all three handlers + `writeResolveErr :200–216`): bad name 400, body-parse 400, scoped-service 400, no-such-stack 404, adopted-only 409 | **Not** execution failures — the operation never ran. **Unchanged** (§3 fence rationale). |
| 6 | `statusFor` (`:1415–1420`) only called from arms 1–2; `writeErr` (`:1422–1426`) encodes `api.ErrorResponse{Error}` | After this slice `statusFor` has no callers in this file — coder removes it (backup/snapshot `statusFor` are separate files, untouched). |
| 7 | Success arms: deploy/start 200 `DeployResponse` via `toResponse` (`:1397`); `gateProject` (`deploy.go:556–576`) returns `(res, nil)` only when healthy, `(res{Healthy:false}, badRequest)` on gate timeout — so the `res != nil` err arm is in practice the gate-timeout arm, and its `Healthy` is already false; coder still sets it explicitly (§5). | OpenAPI already documents deploy 200 as *"200 even when the health gate failed; see healthy"* (`openapi.go:411`) — precedent for body-carried outcome. |

Shapes frozen, bodies byte-identical is the design's core:
`ErrorResponse{error}` (`types.go:243`) and
`DeployResponse{stack, services, healthy, detail}` (`types.go:144`)
do not change; `types.go` is **not touched**.

### 2.2 In-repo consumers — who judges by status today (all read this session)

| Consumer | Judges by | Breaks under naive 200? | Fix in this slice |
|---|---|---|---|
| Web `request()` (`web/src/api/client.ts:66–79`): throws only on `!res.ok` | status | **Yes** — `api.deploy` (`:238`) would silently succeed → `AddStackDialog.tsx:184` prints "created + deployed" (**fake success**) | Per-method body check (§3) in `deploy`, `deployServices` (`:244`, own fetch copy), `stackAction` (`:294`). **Not** in generic `request()`: `GET /deploy-jobs/{id}` legitimately returns 200 snapshots with `error` set on failed jobs — a generic check would break the async path's verify-only contract. |
| Web callers: `ComposeEditor.tsx:109/135` (sync fallback only when `onDeploy` absent; `StackDetail.tsx:138` always passes the job path), `StacksTable.tsx:256` (`stackAction("start"\|"stop")`, collects throws into `lifecycleError`) | throw from client | Covered by client fix; **zero component edits** — all three already catch and surface `err.message` | None (test via client tests, §5) |
| Migrate `PeerClient.Deploy` (`peer.go:1011`) + `CarrierPeerClient.Deploy` (`carrier_client.go:758`): `status==200 → (resp.Healthy, resp.Detail, nil)`; non-200 + `Detail` → `(false, Detail, nil)`; else `errBody` | status+body | Partially: 200+`DeployResponse{healthy:false}` happens to preserve semantics today; 200+`{"error":…}` (res==nil arm) → `(false, "", nil)` — **reason lost** | Body check on 200: non-empty `error` field → `(false, errMsg, nil)` (mirrors the documented 502 intent at `peer.go:1009`) |
| Migrate `PeerClient.Pull` (`peer.go:1049`) + carrier twin (`carrier_client.go:781`): `status != 200 → peerError{errBody}`; caller `orchestrate.go:528` fails the job on error | status `==200` | **Yes** — 200+`{"error"}` returns nil (pull "succeeded"); verify-pull step (`orchestrate.go:526–532`) passes falsely, migration proceeds into a doomed deploy | Body check on 200: `error` non-empty → same `peerError`/error as today |
| CLI `ferriage deploy` (`cmd/ferriage/main.go:220`, via `postJSON→doRaw :1209` non-2xx→`ErrorResponse` parse) | status | **Yes** — 200+`{"error"}` unmarshals to zero `DeployResponse` (prints `: UNHEALTHY`, exit 0); 200+unhealthy prints detail but exits 0 | Deploy case only: raw-fetch (§3), error-body → return its message; `healthy==false` → print outcome **and** return error (non-zero exit, detail in message). No CLI start/pull commands exist (grep verified) |
| MCP `deploy_stack`/`start_stack`/`stop_stack`/`restart_stack` (`tools.go:70/715/732/749`) replay in-process; `toolResult` (`mcp.go:298`) sets `isError` on non-2xx only, text = body verbatim | status | **Yes (degraded)** — agent sees the body text but `isError:false` misreports failure to agents keying on it | `toolResult` gains body-failure detection (§3); tool set/order/descriptions frozen otherwise |
| BFF + mesh stack proxy (`meshread.go:2995` `serve`, routes `:2967–2975`; comment `:2949` "status, body pass through verbatim") | pass-through | No — forwards new status/body untouched. This is also why option (b) below fails: direct wget hits the peer, never the BFF | None (live BFF proof in §5) |
| Async job path (`startDeployJob`/`runDeployJob`, `jobs.go` settle) | job `error`/`result` fields | No — untouched, verify-only | None |

No other Go/BFF/MCP/peerCall consumers of sync deploy/start/pull
exist (grep over `internal/`, `cmd/`, `web/src/` at `3c4f856`:
migrate ×2 clients, CLI deploy, MCP ×4 tools, web ×3 methods above;
`deployServices` web method has **no component caller** at HEAD —
still a public client surface, updated for contract honesty).

### 2.3 Existing tests (verified)

`handler_test.go` fake-docker pattern (`:84`, `:331`, `:372`);
`TestRenderPullSurfaceComposeErrors:331` asserts pull **502** (must
split render/pull expectations); `TestDeployScoped:143` tolerates
gate-error status; `jobs_test.go` untouched; migrate fakes bypass
HTTP (`migrate_test.go:909/953` error strings) so client tests need
new `httptest` coverage (fake-server pattern exists,
`peer_timeout_test.go:31`); CLI fake-peer pattern exists
(`main_test.go:27`); MCP `toolResult` table tests (`mcp_test.go:542`)
unchanged expectations for legacy codes; **no** `web/src/api/*.test.*`
exists — client tests are new (fetch-stub pattern:
`web/src/hooks/useContainerStats.test.ts:12` `vi.stubGlobal`).

## 3. Decision

### 3.1 Chosen design — same bodies, success status, failure in body

For exactly the **execution-failure arms** (§2.1 rows 1–4: deploy
both sub-arms, start both sub-arms, pull, `finishDirect`):
**status becomes 200; the body bytes are unchanged.** Then every
in-repo reader is taught to judge these responses by body:

- **Server** (`internal/deploy/handler.go` only): `res != nil` arms
  keep 502→200 with `DeployResponse` + set `Healthy=false`
  explicitly before encode; `res == nil` arms keep `writeErr` body
  at 200 (drop `statusFor` there; remove the now-unused helper);
  pull likewise; `finishDirect` err arm likewise. Notifications
  (`EventDeployFailed`), bus publishes, markers, timeouts: untouched.
- **Web** (`web/src/api/client.ts`): one small helper used only by
  `deploy`, `deployServices`, `stackAction` — throw `Error(body.error)`
  if top-level `error` non-empty; throw `Error(body.detail || "…unhealthy")`
  if `healthy === false` (deploy-shaped) or `ok === false`
  (action-shaped). Success bodies (`healthy:true`, `ok:true`) pass.
  AddStackDialog/ComposeEditor/StacksTable need **no edits** — their
  existing catches turn the throw into the failure surface. This is
  the anti-fake-success guarantee; without it this slice is wrong.
- **Migrate** (`peer.go`, `carrier_client.go`): on 200, if the body
  carries a non-empty top-level `error`, treat exactly as today's
  non-200 path (Deploy → `(false, errMsg, nil)`; Pull → error
  carrying that message). Unhealthy-200 `DeployResponse` already
  flows correctly; keep.
- **CLI** (`cmd/ferriage/main.go`, deploy case only): fetch raw;
  non-2xx → today's error path verbatim (400/404/409 preserved);
  2xx with `error` field → return `Error` with that message;
  2xx `DeployResponse` → print as today, then non-zero return
  (`…unhealthy… <detail>`) when `healthy == false`.
- **MCP** (`internal/mcp/mcp.go` `toolResult`): a 2xx JSON body with
  non-empty top-level `error`, or `healthy === false`, yields
  `isError:true` (text still verbatim body). Legacy non-2xx rules
  unchanged. (Coder may scope the `healthy` half by tool name if
  placement requires; the `error`-field half is generic-safe —
  no HEAD tool returns 200 success bodies with non-empty `error`.)
- **Docs** (`internal/api/openapi.go`): deploy/start/pull operation
  text updated — 200 explicitly covers execution failure with
  body-carried reason (`healthy:false`+`detail`, or `{"error":…}`),
  400/404/409 remain pre-flight; drop the now-unemitted 502 from
  these three operations (mesh-proxy dead-peer 502 is the proxy's,
  not described here). Description-only: no schema/type changes, so
  generated `web/src/api/types.ts` stays identical (`gen:check`).

**Scope assessment (evidence-based):** deploy res==nil proven by
matrix rows 1–4; pull proven by P/Pc; start shares deploy's arm
code verbatim (§2.1#2) — included, tester proves live; `finishDirect`
is one shared function — changing only start's direct sub-path
would require splitting the function, so its err arm (start/stop/
restart/update adopted-direct failures) changes with it; web
`stackAction` already covers stop/restart with the same helper.
Pre-flight 400/404/409 stay status-errors (wget-blind there is a
recorded limitation, §6 — "stack not found" via wget remains
status-only; that class is routing, not the vetoed failure class).

**Remedy sentence: rejected for this slice.** The pull daemon text
already self-contains image name + "may require 'docker login'"
(matrix REMEDY quote) — the what-to-do is in the message. A
synthetic "check the image name/tag…" append cannot be classified
reliably on the deploy res==nil arm (timeout/up-conflict share it)
without substring sniffing, and would break the byte-identical-body
property. Recorded OPEN (§7) for a future slice if journey-5
wording is judged short.

### 3.2 Options considered

| Option | Verdict |
|---|---|
| **(a) 200 + unchanged bodies + reader updates** | **CHOSEN.** Only lever wget-feasible (any ≥400 body is discarded — proven). Bodies unchanged ⇒ body-parsing external clients (jq `.error`/`.detail`) keep working; only status-judgers change, all in-repo ones updated here. Precedent: openapi's own "200 even when the health gate failed". |
| **(a′) 207 Multi-Status, same bodies** (runner-up, §3.3 table) | Rejected: WebDAV semantics abused for a single-resource op; two outcome contracts (existing documented 200-unhealthy vs 207); migrate's exact-`200` preservation is accidental fallthrough, not design. Saves ~10 lines in migrate, costs a weird status forever. Sustainable-default test fails. |
| (b) BFF/UI-path-only status change | **Rejected — wrong layer.** DG-45/matrix wget hits peer `:18080` **directly**; BFF change leaves direct wget blind and forks two contracts for one endpoint. Stack proxy passes owner status verbatim anyway (`meshread.go:2949`). |
| (c) UA-conditional status (200 only for wget UAs) | **Rejected.** UA sniffing is fragile (BusyBox/GNU/custom agents, spoofable), creates two contracts keyed on a string, and fails the "prove no sustainable alternative" burden — (a) exists and updates every in-repo reader. Not the only way, so not permitted. |
| (d) Retire sync endpoint, async (`/deploy-jobs`) only | **Rejected.** Breaks `api.deploy` callers (AddStackDialog always-sync, ComposeEditor fallback), CLI deploy, MCP `deploy_stack`, migrate clients — a far larger break than (a), for no message benefit (async already worked; the veto is about sync clients). |
| Header mirror (`X-Error:` with reason, keep ≥400) | **Rejected.** Plain `wget -qO-` (DG-45 method) never prints headers; only `-S` (stderr) would show it, truncated/encoded. Doesn't satisfy the locked outcome for the actual method family. |

**Sustainable alternative exists and is chosen — no UA hack needed.**
There is no design that both keeps ≥400 and delivers the body to
BusyBox wget (matrix rows 2/4/P vs GNU `--content-on-error` prove
the discard is client-side and flag-independent in that family);
200-with-body is the smallest honest contract change, which is why
the packet named status-judging scripts as the tradeoff.

### 3.3 Per-client impact — chosen (200) vs runner-up (207)

| Client | Chosen: 200 + same body | Runner-up: 207 + same body |
|---|---|---|
| Browser UI (fetch `res.ok`) | `res.ok` true → updated client throws on `error`/`healthy:false` → failure surfaces (AddStack wording preserved). No component edits. | Identical client helper needed (`res.ok` true for all 2xx). |
| curl scripts (`curl -f`/`set -e` + `$?`) | `-f` now **passes** (200) and prints body; script continues unless it checks body. `jq .error` parsers unaffected. | Identical: `-f` passes any 2xx; body printed. |
| curl scripts checking `== 200` explicitly | **Silently pass** on failure (must add body check) — the accepted tradeoff | Fail loudly (207 ≠ 200) — the one genuine 207 advantage |
| BusyBox wget (DG-45 method) | Body printed to stdout ✓ (exit 0, was exit 1 + 0B) — veto satisfied | Same ✓ |
| GNU wget (plain / `--content-on-error`) | Body printed either way ✓ (exit 0, was exit 8) | Same ✓ |
| In-repo Go: migrate Peer+Carrier | Updated body-check; semantics preserved incl. orchestrate verify-pull fail | **No change needed** (exact-200 fallthrough: Deploy→Detail/errBody, Pull→peerError) — accidental, fragile |
| In-repo Go: CLI `ferriage deploy` | Updated (error-body + unhealthy non-zero) | Same update needed (207 parses as success in `doRaw`) |
| In-repo MCP | `toolResult` body-check → `isError:true` | Same update needed (207 < 300) |
| BFF / stack proxy | Verbatim pass-through, no change | Same |
| Audit log | Records 200 for these failures (known downgrade, §7 OPEN; `EventDeployFailed` notify unchanged) | Records 207 — distinguishable in logs (minor plus, not decisive) |
| External HTTP tooling generally | `200` = documented deploy-outcome precedent | `207` surprises validators, monitors, future readers |

### 3.4 Slicing — one deliverable slice (261), endpoint-split only as fallback

One slice = one session, walking skeleton first. **Recommended:
single slice D3** (handler arms + web client + migrate + CLI + MCP
+ openapi docs + tests). Rationale: coder work is uncommitted until
scribe, so the slice is judged at the tester gate — a Go-only slice
leaves the UI in fake-success at that gate, which is unacceptable
even uncommitted; conversely every consumer fix is small and each
is testable in the same Layer-1 run. Within the slice the coder
lands the deploy arm first (proven matrix arm) and proves it with
unit tests before start/pull/finishDirect, but no tester gate runs
mid-slice.

**Fallback split (only if the coder's Step-1 proves it cannot fit):**
split by **endpoint**, never by layer — D3a = deploy + pull arms
with **all** their consumers (web deploy methods, migrate
Deploy/Pull ×2, CLI deploy, MCP deploy_stack, openapi deploy/pull);
D3b = start + `finishDirect` arms with theirs (`stackAction`, MCP
start/stop/restart, openapi start). D3a alone already delivers the
operator-observable outcome (named failing deploy via wget prints
the reason, UI failure still surfaces). A layer split (Go now, web
later) is forbidden at any split point.

## 4. Scope fence

**May touch (only these):**

- `internal/deploy/handler.go` — the four execution-failure arms
  (§2.1 rows 1–4), explicit `Healthy=false` in res!=nil arms,
  remove now-unused `statusFor` in this file. Nothing else.
- `internal/deploy/handler_test.go` (or new `internal/deploy/*_test.go`)
  — §5 tests; update `TestRenderPullSurfaceComposeErrors` pull
  expectation (render stays 502).
- `internal/migrate/peer.go`, `internal/migrate/carrier_client.go` —
  Deploy/Pull 200-body checks only; tests in
  `peer_timeout_test.go` or a new `*_test.go` in-package.
- `cmd/ferriage/main.go` — `deploy` case + its raw-fetch only;
  `cmd/ferriage/main_test.go` — deploy failure tests.
- `internal/mcp/mcp.go` — `toolResult` body-failure detection only
  (+ `mcp_test.go`). Tool names, order, count, descriptions frozen.
- `web/src/api/client.ts` — helper + `deploy`/`deployServices`/
  `stackAction` only; **new** `web/src/api/client.test.ts`.
- `internal/api/openapi.go` — deploy/start/pull operation
  descriptions/responses text only (no schemas).

**Must NOT touch:**

- `internal/api/types.go`, generated `web/src/api/types.ts` — shapes
  frozen; bodies byte-identical is a requirement, not a preference.
- `internal/deploy/deploy.go` (`DeployProject`/`PullProject`/
  `errText`/timeouts), `jobs.go` + async path (verify-only),
  pre-flight 400/404/409 arms everywhere, `writeResolveErr`.
- `web/src/components/*` (AddStackDialog, ComposeEditor,
  StacksTable, StackDetail) — catches already surface throws;
  any component edit means the design went wrong: stop and report.
- `internal/meshread/*` (proxy verified pass-through), `internal/audit/*`,
  `internal/sync/*`, `internal/snapshot/*`, `internal/migrate/orchestrate.go`
  (caller semantics preserved by client fixes), `internal/backup/*`,
  `internal/adoptstate/*` (their own `statusFor` untouched).
- Wire/sync/snapshot formats, Zone-1, timeouts, notify semantics;
  prod hosts; push/tag/release/image push (§6 of AGENTS.md).

## 5. Acceptance proof

**Unit tests (coder):**

1. **Handler arms** (`go test ./internal/deploy/ -count=1`, fake-docker
   `handler_test.go:331/372` pattern through the real mux):
   deploy res==nil failure → **200**, body `{"error":…}` containing
   the fake stderr substring; pull failure → **200** same shape
   (split from render's unchanged 502 in
   `TestRenderPullSurfaceComposeErrors`); start res==nil failure →
   200 + error body; scoped deploy body still parses
   (`TestDeployScoped` green). Success arms unchanged (existing
   tests). The res!=nil gate-timeout arm needs a daemon to reach
   end-to-end (gate expiry path, `deploy.go:568`) — if no unit
   vehicle exists without a seam refactor, coder says so plainly in
   the summary and relies on §5-live + migrate fake-server coverage
   of that exact body shape; **no seam refactor in this slice**.
   `finishDirect` err arm: cover by unit test only if the existing
   adopted pattern reaches it without a daemon; else same plain
   statement (one-line arm, identical to tested arms).
2. **Migrate clients**: `httptest` fake peer returning
   200+`{"error":"pull denied …"}` → `Deploy` =
   `(false, "pull denied …", nil)`, `Pull` = error containing it,
   for **both** PeerClient and CarrierPeerClient; 200+`DeployResponse{healthy:false,detail:"gate"}` →
   `(false, "gate", nil)`; 200 healthy → unchanged. Existing
   migrate tests unmodified-green.
3. **CLI**: fake peer 200+error-body → `deploy` returns error
   containing the message; 200+`healthy:false`+detail → non-zero
   with detail surfaced; 200 healthy → nil + today's output.
4. **MCP**: `deploy_stack` against fake peer 200+`{"error":…}` →
   `isError:true`, text contains reason; 200+`healthy:false` →
   `isError:true`; healthy 200 → `isError:false`. Existing
   `toolResult` table (`mcp_test.go:542`) unmodified-green.
5. **Web** (new `client.test.ts`, `vi.stubGlobal("fetch")` pattern):
   session stub + deploy 200+`{"error":"pull denied"}` → rejects
   with that text; deploy 200+`healthy:false`+detail → rejects with
   detail; deploy 200 healthy:true → resolves; `deployServices`
   error-body → rejects; `stackAction("start")` 200+error → rejects;
   `stackAction("stop")` 200+`{ok:true}` resolves, 200+`{error}` →
   rejects. Assert no component files changed (`git diff --stat`).
6. **Layer 1:** `scripts/test.sh --fast` → **6 passed, 0 failed**.
   `web` types regen check: no shape change ⇒ `types.ts` untouched
   (coder confirms `gen:check` clean if openapi text touched).

**Live proof (tester, dev host only, gate for PASS-D3):**

1. Tier 1 both halves (web touched): `scripts/dev refresh-go` **and**
   `refresh-ui`; `scripts/dev check` hash table quoted pre/post
   (bindir + container md5 per session-260 lesson), healthz 200.
2. Recreate the Step-0 failure verbatim (fresh `d3-badimg`, PUT sha
   quoted), then:
   - **BusyBox wget** POST `/deploy` → quote stdout verbatim:
     must be the full `{"error":"docker compose up: … pull access
     denied …"}` body, status 200. **This is the veto gate.**
   - **curl** POST `/deploy` → same body quoted, status 200.
   - BusyBox wget POST `/pull` → 200 + full error body quoted.
   - BusyBox wget POST `/start` → 200 + full error body quoted
     (start arm; stack must exist stopped — reuse same throwaway).
   - `/deploy` success regression: healthy cached-image stack (or
     existing live stack) → 200 `healthy:true` via curl quoted.
3. **UI-path regression (how tester proves it):** web changed, so
   (a) vitest client tests above are the primary proof that the
   throw happens, and AddStackDialog's existing catch
   (`detail: created, deploy failed: ${err.message}`, no component
   diff) is the surfacing path — tester quotes both; (b) live BFF
   curl: POST the bad-image deploy through the UI address
   (`:8435/api/stacks/d3-badimg/deploy`) → 200 + error body quoted
   verbatim (proves BFF/proxy pass-through of the new contract);
   (c) browser attempt: open the dev UI, screenshot AddStackDialog
   failure state if reachable without heroics — record outcome
   either way; a flaky UI path does not fail the gate if (a)+(b)
   quote clean, but the attempt/result must be reported honestly.
   Pixel-identical success screens ⇒ no baseline regen expected;
   if any screenshot differs, screenshot wins per AGENTS.md §2 and
   tester flags it, not silently regenerates.
4. Mechanics: compose retained (sha == PUT sha), `container_count 0`,
   no partial containers; async `/deploy-jobs` pull-failure still
   settles failed-with-message (verify-only quote);
   `GET /healthz` + `GET /peer/mesh` 200; Layer 1 re-run 6/0.
   DELETE throwaway stack; `0 d3-* remains` quoted.
5. `git diff --stat` fenced to §4 files only, quoted in summary.

## 6. Contract with next WP

After D3 PASS-D3, D4 (ex-F11 partition-cut honesty) may assume:

- Sync deploy/start/pull (incl. `finishDirect` adopted-direct)
  **execution failures answer 200 with the reason in the body**:
  `{"error":…}` (res==nil/pull/finishDirect arms),
  `DeployResponse{healthy:false, detail:…}` (res!=nil gate arm).
  Bodies are byte-identical to the pre-D3 error bodies — only the
  status on these arms changed (500/502 retired there). This
  status-code contract change is **permanent and recorded**: any
  future consumer of these endpoints must judge by body, never by
  status alone. Pre-flight 400/404/409 remain status errors
  (wget-body-blind there — known limitation, not this contract).
- Every in-repo consumer (web client ×3 methods, migrate ×2 clients
  ×2 ops, CLI deploy, MCP `toolResult`) implements that body
  judgement; external scripts must too (operator-accepted tradeoff).
- Async job contract unchanged; deploy-jobs remain the path for
  long-running/progress needs, sync remains supported for all
  client classes including BusyBox wget.
- Audit rows for these arms now record status 200 (see OPEN).

## 7. Open / risks (named, not hidden)

- **Audit truthfulness:** audit middleware records the status code;
  failed deploys now log 200. `EventDeployFailed` notify still
  fires with the message. Fixing audit semantics (e.g. body-aware
  recording) is out of fence — candidate follow-up, does not block.
- **Pre-flight wget blindness:** 400/404/409 bodies still discarded
  by wget. Deliberate (routing ≠ execution failure); revisit only
  if journey-5 evidence demands.
- **Remedy wording:** no synthetic "check image name…" append (§3.1);
  daemon pull text carries its own hint. Revisit if operator demo
  reads short.
- **res!=nil / finishDirect unit reachability:** gate-timeout and
  daemon-direct arms may lack a no-daemon unit vehicle (§5.1) —
  coder states plainly if so; live proof covers res==nil/pull/start
  compose arms, migrate fake-server covers the unhealthy body shape.
- **External status-only scripts:** silently succeed on failure
  unless body-checked — accepted by operator veto packet; in-repo
  fleet is the reachable set, external scripts are unknowable.

---

OUTCOME_SEEN: pending coder 261 + tester live proof — a failed sync deploy/start/pull (nonexistent image) now returns 200 with the full reason in the unchanged body to BusyBox wget, curl, GNU wget, and the BFF/UI path, quoted verbatim; until then D3 is re-specified, not seen.
CHANGED_FILES: docs/work-packages/WP-7-d3b-error-body-replan-spec.md (this re-plan spec only; no product code touched by planner)
TESTS: none (planner)
LIVE_PROOF: none, tester proof required
OPEN: audit-200 truthfulness (§7); pre-flight 400/404/409 wget blindness by design; remedy sentence deferred; res!=nil/finishDirect unit-vehicle caveat (§5.1); fallback endpoint split D3a/D3b only if coder proves fit fails (§3.4)
NEXT: coder session 261 D3 (single slice per §3.4; D3a endpoint-split fallback only on proven misfit)
