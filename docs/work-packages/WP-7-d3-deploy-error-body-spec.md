# D3 — Failed deploy shows the reason and what to do, never an empty error (ex-F13)

> Planner spec, session 261. PM v2 queue row D3 (STATUS.md). Written
> against HEAD `3c4f856` (session 260, branch `orchestrator-work`),
> re-verified by reading code — old F13 line numbers/mechanism were
> treated as hypotheses, not facts (deltas in §2). Coder implements;
> tester proves live. No shape change is specified as approved.

## 0. Operator Packet (plain words — read this first)

- **What you'll see:** if a deploy fails because an image can't be
  pulled (wrong name, doesn't exist, no permission), the answer you
  get back now includes the actual reason and a nudge ("check the
  image name/tag and registry access, then retry") — never a bare
  error code with an empty message.
- **Demo proof:** tester triggers exactly that failure on the dev
  box two ways — the plain curl way and the wget way that used to
  come back empty — and quotes both full messages verbatim. Both
  must carry the reason.
- **If it breaks:** a failed deploy might show its message in a
  slightly different sentence than before. Nothing about what
  deploys do, what succeeds, or what the screen shows changes.
- **Tradeoff:** a little careful plumbing now so every future
  deploy/start/pull failure on this path is readable, instead of
  patching one endpoint and leaving its siblings blind.
- **My call (sustainable default, logged):** fix it once, centrally,
  where these requests enter — no message-format change, no status
  code change, fully reversible by reverting the commit.
- **Reversible?** Yes — one Go commit; revert restores today's
  behaviour exactly.
- **Gates:** none expected. A plain packet to you happens *only* if
  the first diagnostic step proves the readable message cannot be
  delivered without changing the message format or forcing
  everything async (see the stop branches in §3). The coder stops
  and reports instead of deciding that silently.

## 1. Why

Journey 5 (`PRODUCT.md`): "Something fails, the message tells me
what + what to do. Never an empty error, never a bare code, never
silence."

Measured symptom (dogfood campaign, DG-45, evidence still on disk
at `/tmp/wp7-evidence/DG-45/verdict.txt`, re-read this session):

- Compose referencing `wp7-nonexistent-image:doesnotexist12345`;
  `PUT /stacks/wp7-badimg/compose` → 200 (sha `5d28ea86`).
- `POST /stacks/wp7-badimg/deploy` → **500 with EMPTY body**
  (BusyBox wget showed status only, no JSON). Mechanics were safe:
  compose retained, 0 containers, nothing partial. The operator
  surface was blind — the pull-failure detail existed only in peer
  logs.

Contrasts from the same campaign (both re-read this session):

- **DG-46** (`/tmp/wp7-evidence/DG-46/verdict.txt`): port-clash
  deploy → full error body `"docker compose up: exit status 1: …
  Bind for 0.0.0.0:18765 failed: port is already allocated"`.
- **DG-23** (`/tmp/wp7-evidence/DG-23/deploy.txt`): adopted
  name-conflict deploy → `HTTP:500` **with** full
  `{"error":"docker compose up: … Conflict. The container name …"}`
  body.

Same handler, same `writeErr` helper — one failure mode surfaces
its body, the other (pull failure via wget) arrives empty. That
asymmetry is the bug D3 kills. Historical spec: F13 section of
`WP-7-f10-f13-slice-specs.md` lines 676–920 (superseded by this
spec where they disagree; deltas in §2).

## 2. Input snapshot (verified at `3c4f856`, session 261)

### 2.1 Code facts (each read this session, not inherited)

| # | Location (verified) | Finding |
|---|---|---|
| 1 | `internal/deploy/handler.go:1011` `deploy` (error arms `:1070–1079`); `:454` `start` (arms `:482–492`); `:604` `pull` (arm `:615–617`) | All three blocking sync handlers emit a body on **every** error arm: `res != nil` → 502 + `api.DeployResponse` with `Detail = err.Error()`; `res == nil` → `writeErr(w, statusFor(err), err.Error())`; pull → `writeErr(w, 502, err.Error())`. `writeErr` (`:1422–1426`) sets JSON content type, `WriteHeader(status)`, encodes `api.ErrorResponse{Error: msg}`. `statusFor` (`:1415–1420`): `bad_request` → 502, else 500. **No missing-write bug exists.** |
| 2 | `internal/api/types.go:243–245` `ErrorResponse{Error string}`; `:144–149` `DeployResponse{Stack, Services, Healthy, Detail}` | Shapes are frozen for this slice. The pull detail already rides inside the `error`/`detail` string — no new field is needed or permitted. |
| 3 | `internal/deploy/deploy.go:180` `DeployProject` (runUp `:209–248`); `:144` `DeployServices`; `:475` `PullProject`; `:98` `errText` (500-char cap) | `docker compose up` pulls first; pull failure returns `internal("docker compose up: %v: %s", err, errText(stderr))` at `:240`/`:246` with `res == nil`. **The reason string is complete in the peer; it is lost reaching the client.** `upCtx` timeout 120s default (`:185`, handler `:1048–1050`). Side observation (out of scope, §4): `PullProject`/`PullServices` run `cmd.Run()` with no context timeout at all — noted, not this slice. |
| 4 | `deploy` reads its body before blocking: `parseDeployRequest` (`handler.go:979–1009`) does `io.ReadAll` at `:983`. `start`/`pull`/`stop`/`restart`/`render`/`downV` **never read the request body** before their blocking calls (`:478`, `:615`, `:527`, `:647`, `:588`, `:557`). | This asymmetry matters for the mechanism (§2.2): the Go stdlib only sends `100 Continue` automatically on the **first body read**. |
| 5 | `cmd/peer/main.go:481–486`: `handler := audit.Middleware(auditStore, meshread.RouteViaGate(meshAgg, mux))`; `http.Server{Addr, Handler, ReadHeaderTimeout: 5s}` — no `WriteTimeout`, no other wrapper. | `RouteViaGate` (`internal/meshread/meshread.go:1719+`) passes through untouched when no `X-Ferriage-RouteVia` header is present — not a suspect for direct wget traffic, but Step 0 (§3) rules the whole chain in/out empirically. The audit `statusRecorder` (`internal/audit/middleware.go:69–95`) records the **first** `WriteHeader` status and forwards every call — relevant to fix Form B (§3). |
| 6 | Job path: `startDeployJob` (`handler.go:1099`), `runDeployJob` settle at `:1280` area (`j.settle(JobFailed, nil, err.Error())`); `internal/deploy/jobs.go:107–115` `settle` stores `errMsg` into `j.Error`. | The async path already surfaces pull errors. Verify-only (§4). |
| 7 | D2 pattern check (session 260 finding: migrate's `fail(detail)` discards its argument, `StackResult` has no message field) | **Checked on this surface; not present.** Every deploy/start/pull error arm consumes `err.Error()`; job `settle` persists it. The only `_ =` discards nearby are JSON `Encode` errors and best-effort `Notify`/`Close` — none can eat an operator message. Do not force a D2-style fix here. |
| 8 | Existing tests: `internal/deploy/handler_test.go` (`TestDeployMissingStack:16`, `TestDeployAdoptedIs409Not404:38`, `TestAdoptedLifecycleRunsInCheckout:84` fake-docker pattern, `TestDeployScoped:143`, `TestRenderPullUnit:372` fake-docker script pattern); `jobs_test.go` (`TestDeployJobStartPollCancel:135` etc.); `f7repro_test.go`. No `cmd/peer/*_test.go` exists. No test anywhere sends `Expect: 100-continue` (grep: zero hits in `internal/`, `cmd/`, `web/src/`). | The fake-docker-script pattern is the coder's test vehicle (§5). The missing `Expect` coverage is exactly the hole DG-45 fell through. |

### 2.2 Mechanism (refined against Go 1.25 stdlib source, read this session)

Toolchain at HEAD: `go 1.25.5` locally, `go.mod` says `go 1.25.0`
(old F13 said Go 1.24 — superseded). Stdlib `net/http` server
source (`server.go:159–161`): *"The server will automatically
send a 100 (Continue) header on the first read from the request
body if the request has an `Expect: 100-continue` header"* — sent
by the connection layer (`expectContinueReader`), bypassing any
`ResponseWriter` middleware. Two consequences the coder must
respect:

- A handler that **never reads the body** before a long blocking
  call (`start`, `pull` at HEAD) never triggers the auto-100; a
  client that withholds its body pending 100 (BusyBox wget on
  POST) can give up on the connection while the handler is still
  inside `docker compose up`'s pull window — the later
  `WriteHeader(500)` + JSON land on a dead connection →
  **client-visible bare 500, empty body**. This matches DG-45.
- `deploy` already reads its body first (`parseDeployRequest`),
  which should trigger auto-100 early — yet DG-45's empty body
  came through `deploy`. Whether that pre-read actually saves
  deploy at HEAD (different body size? CL=0? wget behaviour?) is
  **unproven**. That is precisely what Step 0 (§3) settles
  empirically before any fix is written. The old F13 spec's
  mechanism is therefore treated as the leading hypothesis with
  one known loose end (deploy's early read), not as established
  fact.

### 2.3 Deltas vs the historical F13 spec (fcfc1a1 → 3c4f856)

1. **UI claim corrected.** Old F13 finding 5 said "the UI never
   calls sync `POST /deploy`". At HEAD that is false:
   `web/src/api/client.ts:238–239` `api.deploy()` POSTs sync
   `/deploy`; callers are `ComposeEditor.tsx:109` and `:135`
   (only when the `onDeploy` prop is absent — but `StackDetail.tsx:138`
   always passes `onDeploy={() => void deployJob.start(undefined)}`,
   so the editor in the real app uses the job path) and
   `AddStackDialog.tsx:184` (always sync; its failures surface as
   `` `created, deploy failed: ${err.message}` ``, and `request()`
   at `client.ts:66–79` builds that message from `body.error`).
   Browsers' `fetch` does not send `Expect: 100-continue`, so the
   browser path was never the empty-body victim — but the sync
   surface is genuinely UI-adjacent. **Consequence: no `web/`
   change is spec'd** (the Go fix automatically benefits
   AddStackDialog), and the old "split if UI hits sync" trigger is
   replaced by the precise rule in §4.
2. Line numbers mostly stable (deploy `:1011`, `statusFor :1415`,
   `writeErr :1422` unchanged); server construction moved
   `main.go:415` → `:481–486` and gained the `RouteViaGate`
   layer. `errText` is at `deploy.go:98`.
3. Old fallback (synthesize 502 `DeployResponse` on the nil-res
   arm, changing status 500→502) is **no longer pre-approved**:
   under PM v2 a status change is an operator-visible contract
   change → packet gate (§3 stop branch), not a coder choice.
4. DG-45/46/23 evidence re-read verbatim this session (paths in
   §1); still the measurement base.

## 3. Decision

**Step 0 (coder, before writing any fix — confirm, don't assume).**
On the dev host with the current (pre-fix) Tier-1 peer, recreate
DG-45 (throwaway stack, nonexistent image; §5 names it) and run
the **same failing deploy four ways**, recording status, body
bytes, and elapsed for each in `/tmp/wp7-evidence/d3/step0-matrix.txt`:

1. `curl` plain POST `/stacks/{name}/deploy` (expect: 500 + JSON
   body — the DG-23/DG-46 behaviour).
2. BusyBox `wget` POST, DG-45's method (exact command recorded;
   expect: 500 empty — the bug).
3. `curl -H 'Expect: 100-continue' --data-binary '{}'`
   (isolates the Expect handshake from wget quirks).
4. BusyBox `wget` with an explicit body file/`--post-file`
   (distinguishes Expect-with-body from Content-Length: 0).

Also repeat (2) against `POST /stacks/{name}/pull` (no-read
handler) and note the result. The coder's summary **must quote
the matrix verbatim**. Then exactly one branch applies:

- **Branch A — Expect implicated.** Curl-with-Expect (3) and/or
  wget (2)/(4) reproduce the empty body while plain curl (1)
  delivers it. → Implement the primary fix below (Form A; Form B
  only if the matrix shows Form A cannot work, e.g. deploy still
  empty despite its pre-read *and* drain doesn't change it —
  the coder demonstrates that with the matrix + a post-Form-A
  re-run quoted in the summary). No packet needed.
- **Branch B — wget-only, curl+Expect fine.** The handshake is
  not the mechanism; wget is abandoning the response wait
  itself. → **STOP.** Do not invent a fix. Report the matrix;
  planner specs the plain operator packet (likely options:
  document sync deploy as unsupported for wget-class clients and
  steer them to `/deploy-jobs`, or accept a format/status change
  — operator's call, PM v2).
- **Branch C — not reproducible at HEAD** (all four deliver the
  body). → **STOP.** Report; the defect may already be masked by
  `parseDeployRequest`'s read on the deploy route. Planner
  re-plans (possible reduced slice: harden `start`/`pull` only,
  or close as not-reproducing with the matrix as evidence).
  Do not fix air.
- **Branch D — plain curl also empty.** The loss is server-side,
  not client-handshake (suspects, in order: audit
  `statusRecorder`, `RouteViaGate`, BFF/proxy if in path). →
  **STOP** and re-plan with the matrix; this spec's fix forms do
  not apply.

**Primary fix (Branch A) — Form A, drain-at-the-mux (chosen):**
one middleware in `internal/deploy/handler.go`, applied in
`RegisterWithPeer` (`:43–56`) around the `deploy`, `start`, and
`pull` registrations — the three sync handlers whose blocking
call runs compose up/pull and can burn far past any client's
100-continue patience. The middleware fully reads the request
body (bounded `io.LimitReader(r.Body, 1<<20)`, matching
`parseDeployRequest`'s existing cap), replaces `r.Body` with the
buffered bytes (and sets `ContentLength`/`GetBody` consistently),
then delegates. Reading triggers the stdlib auto-100 immediately
(connection-layer, so the audit recorder never sees a 1xx and
audit statuses stay truthful), the client sends its body, the
handshake is closed before any blocking call, and the eventual
500/502 + JSON body arrive on a live connection. `stop` /
`restart` / `down-v` / `render` / `remove` join the wrapped set
**only** if the coder's Step-0 pull-arm evidence (or a quoted
extension probe) shows the same empty-body failure there —
enumerated in the summary, no additions beyond evidence.

**Form B (Branch A sub-case only) — explicit 100 outside audit:**
if the matrix proves drain insufficient (deploy empty even
though its body is read early), the coder instead wires an
explicit-100 middleware in `cmd/peer/main.go` **outside**
`audit.Middleware` (composition at `:481`), sending
`http.StatusContinue` when `Expect: 100-continue` is present
before delegating — so the audit `statusRecorder` never records
100 as the final status. If placement inside audit proves
unavoidable, `statusRecorder.WriteHeader` (`middleware.go:81–87`)
may be taught 1xx pass-through (record only the final status) —
pre-authorized in this branch only, with a unit test asserting
the recorded audit status stays 500. Form B is a fallback, not
a second design to implement speculatively: the summary must
show the Form-A change attempted and still empty. **Form B
instead of Form A**, never both stacked, unless the summary
shows why both are required.

**Remedy sentence (the "what to do" half of journey 5).** The
pull-failure string already names the image/registry inside the
compose stderr kept by `errText`. The handlers must not rewrite
the reason, but Branch A may append ONE fixed remedy clause —
`check the image name/tag and registry access, then retry` —
to the pull-failure arm only (deploy/start nil-res arm and pull
arm), *only if* Step 0's quoted bodies show the raw stderr lacks
an actionable instruction. Rationale, logged as a PM default
(reversible): journey 5 demands what+what-to-do, and DG-45's
detail lived only in peer logs; adding a static clause to an
existing string field is not a shape change (same JSON keys,
same status). If Step 0 shows the stderr already actionable,
append nothing and quote why. No other error strings change.

**Alternatives considered and rejected:**

- **Per-handler `WriteHeader(100)` sprinkling (old F13
  "preferred").** Rejected as primary: repeats the same
  handshake line in every blocking handler, is invisible to the
  next handler someone adds, and — placed inside a handler — a
  stray explicit 100 still travels through audit's recorder.
  Form A closes the handshake once, at the mux, by construction;
  Form B keeps the explicit-100 form but outside audit, only if
  evidence forces it. (Sustainable-over-quick default,
  `PRODUCT.md`.)
- **Synthesize 502 `DeployResponse` on the nil-res arm (old F13
  fallback).** Rejected as pre-approved: it changes status
  500→502 for API/wget clients — an operator-visible contract
  change that under PM v2 needs the plain packet first (§3 stop
  branches). Not needed if the body simply arrives.
- **New `Detail`/`Hint` field on `api.ErrorResponse`.**
  Rejected: shared-shape change for every endpoint to fix one
  path; the reason already rides in `error`/`detail`.
- **Lower the deploy timeout / fail fast.** Rejected: the pull
  takes the time; failing sooner with an empty body is still
  empty. `PullProject`'s missing timeout is noted (§2.1 #3) but
  is a separate concern — out of fence.
- **Force async (`/deploy-jobs` only).** Rejected: breaks the
  sync REST/CLI contract (`openapi.go:395` `deployStack`) and
  the UI's `api.deploy()` callers (§2.3 #1). Policy change, not
  an error-quality fix.

**Shape-change stop (STATUS gate note, binding):** if Step 0
lands on Branch B/C/D, or Branch A demonstrably cannot deliver
the body without (i) changing any JSON shape/status, (ii)
adding a field, or (iii) retiring the sync endpoint — the coder
**stops**, quotes the matrix, and the planner writes the plain
operator packet (what you'll see / if it breaks / tradeoff / my
call / reversible?) for a veto-or-proceed decision. This spec
does **not** approve any shape change.

## 4. Scope fence

**May touch (only these, Branch A only):**

- `internal/deploy/handler.go` — `RegisterWithPeer` (`:43–56`)
  wrap set (`deploy` `:45`, `start` `:49`, `pull` `:54`) + the
  one drain middleware; evidence-gated extensions per §3. The
  remedy clause (§3), if Step 0 justifies it, lives in the same
  file's error arms. No handler logic, timeout, or status
  changes.
- `internal/deploy/handler_test.go` (or a new
  `internal/deploy/*_test.go`) — §5 tests, following the
  fake-docker pattern at `handler_test.go:84`/`:372` or the
  `httptest.NewServer` pattern at `:16–36`.
- Form B only: `cmd/peer/main.go` composition at `:481` (one
  wrap line) and, only if placement forces it,
  `internal/audit/middleware.go` `statusRecorder.WriteHeader`
  1xx pass-through + its test — each justified in the summary
  with the Branch-A-sub-case evidence.

**Must NOT touch:**

- `internal/api/types.go`, `internal/api/openapi.go` — shapes
  and docs frozen; a doc/status change is the §3 packet gate.
- `internal/deploy/deploy.go` — `DeployProject` /
  `DeployServices` / `PullProject` / `errText` / timeouts /
  F7 retry verify-only; error strings correct as-is (remedy
  clause, if any, is appended handler-side per §3).
- `internal/deploy/jobs.go`, `startDeployJob`/`runDeployJob`
  (async path) — verify-only; it already surfaces errors
  (`jobs.go:107–115`).
- `web/*` — verified §2.3 #1: `StackDetail.tsx:138` passes
  `onDeploy` → editor uses the job path; `AddStackDialog.tsx:184`
  uses sync `api.deploy` but needs **no** web change (Go fix
  benefits it automatically; browser fetch never sends
  `Expect`). **Split trigger:** if the coder's Step 0 or tests
  prove a `web/` change is required for the message to display,
  stop and flag a D3b web split — do not do it in this slice.
- `internal/migrate/*`, `internal/sync/*`, `internal/meshread/*`,
  `internal/snapshot/*`, `iroh/` — frozen; the D2 discarded-arg
  pattern was checked here and is absent (§2.1 #7), do not
  re-litigate it.
- Any status-code, JSON-shape, or wire change; any Zone-1
  change; prod hosts; push/tag/release/image push (§6).

## 5. Acceptance proof

**Step 0 (coder, gate for everything below):** the four-way
matrix of §3 in `/tmp/wp7-evidence/d3/step0-matrix.txt`, quoted
verbatim in the coder summary, branch named. Branches B/C/D →
stop, no fix, no §5 fix-tests (planner re-plans / packets).

**Unit tests (coder, `go test ./internal/deploy/ -count=1`):**

1. **Expect variant delivers the body.** Through the real mux
   (`httptest.NewServer` + `RegisterWithPeer` wrap set, fake
   docker script exiting 1 on `up`/`pull` printing
   `pull access denied … not found` to stderr —
   `handler_test.go:372` pattern): POST `/deploy` with header
   `Expect: 100-continue` and a withheld/streamed body (custom
   `io.Reader` or raw TCP via `net.Dial` writing headers first,
   body after the 100 — recorder-only tests cannot exercise the
   handshake and do not count). Assert: status 500, body
   non-empty JSON, `error` contains the pull substring
   (`pull` + `not found`/`denied`) and, if the §3 remedy clause
   was added, the remedy words. Repeat for `/pull` (502 arm).
2. **Curl-equivalent unchanged.** Same failure without `Expect`:
   byte-identical status/body assertions as the pre-fix
   `writeErr` contract (500 `{"error":…}` deploy nil-res; 502
   pull). Scoped `{"services":[...]}` deploy body still parses
   through the drain (existing `TestDeployScoped:143` green,
   unmodified).
3. **Existing arms unchanged.** `res != nil` + err → 502 +
   `DeployResponse` shape; success → 200 + `toResponse`;
   `bad_request` → 502 via `statusFor` — assert via existing
   tests unmodified (`f7repro_test.go`, `handler_test.go`).
4. **Job path verify-only.** `jobs_test.go` unmodified and
   green (`TestDeployJobStartPollCancel:135` etc.).
5. **Form B only (if used):** audit recorded status for an
   Expect deploy failure is 500, never 100 (test in
   `internal/audit/` or `internal/deploy/` per placement).

**Layer 1:** `scripts/test.sh --fast` → **6 passed, 0 failed**
(gofmt/vet/lint/go test/web lint/web test). Cargo n/a.

**Live proof (tester, dev host only, gate for PASS-D3):**

1. Tier 1 `scripts/dev refresh-go` (peer only; `scripts/dev check`
   hash table quoted pre/post — bindir-vs-container md5, per the
   session-260 manual-md5 lesson; iroh unchanged, 0 stale).
2. Recreate DG-45 verbatim under a fresh throwaway name
   (`d3-badimg`): `PUT /stacks/d3-badimg/compose` with image
   `wp7-nonexistent-image:doesnotexist12345` (quote PUT sha),
   then sync `POST /stacks/d3-badimg/deploy` **both** ways —
   BusyBox `wget` (the unit that used to return empty) **and**
   `curl` — quoting **both verbatim bodies** in the tester
   summary + `/tmp/wp7-evidence/d3/`. PASS requires both
   non-empty, status 500, body containing the reason words
   (`pull`/`not found` or the daemon's equivalent for that
   image) and the remedy words if §3's clause was added.
   `POST /stacks/d3-badimg/pull` via wget quoted too (502 arm).
3. Mechanics unchanged: compose retained (sha == PUT sha),
   `container_count 0`, no partial containers. Then DELETE the
   throwaway stack; `0 d3-* remains` quoted.
4. Regressions: DG-46-shape port-clash body still full
   (optional if time-boxed — at minimum the healthy cached-image
   deploy 200 arm); `POST /deploy-jobs` pull-failure still
   settles `JobFailed` with message (job path verify-only);
   `GET /healthz` 200 and `GET /peer/mesh` 200 quoted;
   Layer 1 re-run 6/0.

**Gates (named plainly):** none expected on Branch A — no
shape/status/wire change, no UI change, no operator packet, no
ADR. Branch B/C/D → stop + plain packet / re-plan per §3 (the
STATUS gate note). Push/tag/release stays operator-gated (§6)
and is not part of this slice.

## 6. Contract with next WP

After D3 PASS-D3, the next slice may assume: every sync
deploy/start/pull failure body (reason, plus remedy clause if
Step-0-justified) reliably reaches curl, wget-class, and browser
clients — empty-body 500s on this surface are closed by
construction (handshake drained before blocking), not by
per-client luck. The async job path contract is unchanged and
verified. The §3 Branch B/C/D stop rules remain the template if
a future slice's mechanism guess fails its Step 0: prove the
matrix first, packet the shape question, never silently change
status/shape.

If D3 stops at Step 0 (B/C/D), the next thing is a planner
packet/re-plan carrying the quoted matrix — coder does not
proceed to fix or status games.

---

OUTCOME_SEEN: pending coder Step 0 + tester live proof — a failed sync deploy (nonexistent image) returns the full reason (+ remedy if justified) to both wget and curl clients on the dev peer, quoted verbatim; until then D3 is specified, not seen.
CHANGED_FILES: docs/work-packages/WP-7-d3-deploy-error-body-spec.md (this spec only; no product code touched by planner)
TESTS: none (planner)
LIVE_PROOF: none, tester proof required
OPEN: Step-0 branch unknown until coder runs the matrix (A expected; B/C/D = stop+packet/re-plan per spec §3); whether deploy's existing body pre-read already masks the bug at HEAD (Branch C possibility) is exactly what Step 0 settles; PullProject missing timeout noted §2.1#3, out of fence
NEXT: coder session 261 D3 (or operator packet if shape gate found)

...[truncated 6151 chars]