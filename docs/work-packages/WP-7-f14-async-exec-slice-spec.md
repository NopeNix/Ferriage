# WP-7 F14 — Async exec: start + poll for long commands (ADR-gated slice spec)

> Parent: `docs/work-packages/WP-7-dogfood-migration-campaign.md` (WP-7, closed session 174).
> Family: **F14** (operator backlog 2026-12-11; whole migration package F2+F4+F10+F6 DONE session 226; **not**
> F2/F4/F10/F6, **not** F3 visual, **not** DG-37 — see § Scope fence).
> Branch: `orchestrator-work`. Status: **spec v1, uncommitted, for operator review**.
> Next free session: **228** (`docs/work-packages/STATUS.md`). Planner: read-only. This file is the
> planner's only write. **No product code ships in session 227.**
> Template: `docs/work-packages/WP-7-f2-adr-spec.md`
> (Why / Input snapshot / Decision / Scope fence / Acceptance proof / Contract).
> Supersedes untracked draft `docs/work-packages/WP-7-f14-async-exec-spec.md` (no `-slice-`); that file
> is not touched by this session and is **not** the spec of record.

## Why (measured F14 symptom, not a guess)

Exec today is **synchronous and blocking with hard ceilings**. `POST
/stacks/{name}/services/{svc}/exec` (`internal/exec/exec.go`, `Handler.serve` :172) resolves the
container via adoption (`resolveKnown` :119) and runs `Run()` (:45: Docker exec create → attach →
start → `io.Copy`/`stdcopy.StdCopy` → inspect) inside a **request-scoped
`context.WithTimeout(r.Context(), 120s)`** (:206; default `Timeout: 120 * time.Second` at
`RegisterWithStateDir` :157). Output goes through `limitedWriter` capped at
`maxOutput = 1 << 20` (1 MB, :42), `Truncated=true` past the cap. The 200 body is
`api.ExecResponse{exec_id, running, exit_code, output, truncated}`
(`internal/api/types.go:286`); the request is `api.ExecRequest{cmd, tty}` (`:280`). Wired at
`cmd/peer/main.go:186` as `exec.RegisterWithStateDir(mux, stateDir)`. OpenAPI: `execInService`
(`internal/api/openapi.go` around :804).

Consequences, measured by code read (HEAD `2dcbf09`):

1. **Any command outliving 120 s cannot run at all.** The HTTP connection is held for the whole
   command; on deadline the client gets a context error and **nothing is saved server-side**. No
   way to place an exec, disconnect, and collect the result later — the operator backlog item
   (2026-12-11): *async exec — place exec, get results later as two separate commands; the result
   must be held/saved server-side with a lifecycle so it cannot overflow (TTL, size caps,
   cleanup).*
2. **MCP is sync too.** `exec_in_service` (`internal/mcp/tools.go:212`) is a one-shot sync tool
   ("Returns exit code and captured output, capped at 1MB", `ReadOnly: false, Destructive: true`)
   replayed in-process through the peer mux (ADR 0010 dispatch) to the same blocking route. An AI
   client cannot run a long command either.
3. **There is no job store, goroutine, or persistence in `internal/exec/`** (two files: `exec.go`,
   `exec_test.go`). `internal/exec` is sync-only by construction.

The async shape already exists twice — **reuse it, do not invent it**:

- **Deploy jobs (ADR 0044, `internal/deploy/jobs.go` + `internal/deploy/handler.go`).**
  In-memory `JobStore` (`jobs.go:126`: mutex-guarded `map[string]*Job`, `snapshot()` deep copies,
  `pruneLocked()` keeps settled jobs **20 min** (:135), `newJobID()` = `job-<16 hex>` (:167)),
  `POST /stacks/{name}/deploy-jobs` → **202 `{id}`** with the worker on a **detached
  `context.WithCancel(context.Background())`** (`handler.go:1160`) — closing the browser/HTTP
  connection cancels nothing (migrations precedent ADR 0025), `GET …/deploy-jobs/{id}` snapshot
  poll, `POST …/deploy-jobs/{id}/cancel` (settled = no-op 200, :1199). Audit: `deploy-jobs`
  classifies as `ActionDeploy` for start/cancel (`internal/audit/middleware.go:226`); polling GET
  is exempt by the blanket GET rule (`middleware.go:125`). One active job per stack → 409
  (`activeFor`, `jobs.go:156`). Types `DeployJobAccepted`/`DeployJob`/`DeployJobCancel`
  (`internal/api/types.go:151`) and OpenAPI paths (`internal/api/openapi.go:425,455,473`).
- **Migrate jobs (ADR 0025, `internal/migrate/handler.go` + `internal/migrate/migrate.go:159`).**
  `POST /peer/mesh/migrate` → 202 `{id}`, `GET /peer/mesh/migrations/{id}` poll; store is a
  persisted JSONL (`migrations.jsonl`), jobs found `running`/`queued` at open are marked
  `interrupted` (`migrate.go:188` `Open`). Audit `ActionMigrate`.
  The two precedents differ on exactly one axis — **persistence** (in-memory vs JSONL) — which is
  an ADR point (§ Decision D2), not a coder guess.

**Slice goal, one sentence:** add an async exec job family **beside the untouched sync route** —
start (POST, returns job id immediately) + poll (GET job, `running`/`done`/`failed` + output) for
long commands, server holds the capped result under TTL + count + byte caps with cleanup so it
cannot overflow, exposed to AI clients as MCP `start_exec` / `get_exec_result` (`Destructive: true`
on start, reusing ADR-0052 dispatch/audit).

## Input snapshot (frozen, do not re-derive)

Exact values below are the operator/PM-frozen snapshot for this spec. **Do not re-derive.** Fresh
measurement wins only if it disagrees, and then both are recorded in the evidence.

- **HEAD `2dcbf09`** (`orchestrator-work`; `git --no-pager log --oneline -3` verified this session;
  `main` untouched; no tag/release).
- **Fleet `cb5e286d`** (peer) / iroh `d47a0534`, **0 stale, 9/9 reachable** (`HANDOVER.md` session
  226). Whole package DONE (F2 A+B+C, F4, F10, F6; F3 visual approved; ADR-0052 accepted
  2026-12-12). F14 is the next queued backlog row (STATUS queue, planner-first scope).
- **Next free session 228** (`docs/work-packages/STATUS.md`; HANDOVER "Next free session: 227" =
  this planner session, so coder starts at 228).
- **Rollback anchor:** tag `pre-orchestrator-2026-12-05` @ `5587a80` (+ tarball, per F2 spec).
- **Sync exec frozen values:** timeout **120 s** (`internal/exec/exec.go:157,206`), output cap
  **1 MB** (`:42`), route + bodies (`internal/api/types.go:280,286`,
  `internal/api/openapi.go` `execInService`), wired `cmd/peer/main.go:186`.
- **MCP catalog 35** after ADR-0052 (27 → 35; `internal/mcp/tools.go`, exact-set test
  `internal/mcp/mcp_test.go` `TestToolsList` :75). `exec_in_service` row at `tools.go:212`.
- **No UI baseline change:** `web/` untouched by this slice (F14 is API+MCP only; any UI follow-up
  is separate, full `AGENTS.md` §2 procedure).

## Decision (proposed ADR scope — NOT yet an ADR)

This spec proposes the **scope the ADR must decide**. It does not decide it. No coder runs until
the operator approves the ADR (see Operator gates — implementation is **BLOCKED**), exactly as
F2/F6. The ADR (next free number, `docs/decisions/NNNN-*.md`) must cover **five inseparable
decisions** — splitting them produces either a job store with no lifecycle (the operator's
explicit overflow fear) or MCP tools with no REST under them.

### D1 — API job endpoints (new routes = wire change; NEEDS-ADR fence)

- `POST /stacks/{name}/services/{svc}/exec-jobs` — body = existing `api.ExecRequest` (`cmd`,
  `tty`); validation **mirrors sync exec exactly** (400 bad names / empty cmd, 404 unknown or
  stopped stack/service via `resolveKnown` :119); on success **202 `{id}`** (ADR 0044 shape). The
  worker runs on a **detached context** (`context.Background()` + cancel + deadline — see D3),
  never on the request context: closing the HTTP connection cancels nothing.
- `GET /stacks/{name}/services/{svc}/exec-jobs/{id}` — snapshot: `id`, `status`
  (`running|done|failed|cancelled`), `exec_id?`, `exit_code?`, `output?`, `truncated?`,
  `started_at`, `finished_at?`, `error?`. Unknown id **or** id belonging to another
  stack/service → 404 (deploy `getDeployJob` stack-scoping precedent). Path-id GET is legal
  (path ids are routing keys, not payload — ADR 0033; deploy-jobs precedent); audit-exempt by
  the blanket GET rule (`middleware.go:125`).
- `POST /stacks/{name}/services/{svc}/exec-jobs/{id}/cancel` — cancels the job context;
  running → `cancelled`, settled → no-op 200 (ADR 0044 shape).

**Wire impact — stated with proof (planner must state it; coder does not invent it):**

- **New peer-local REST endpoints: YES, this is a wire change beyond the existing exec route and
  is fenced behind the ADR.** Proof: three new route patterns + three new typed bodies
  (`ExecJobAccepted{id}`, `ExecJob` snapshot, `ExecJobCancel{id,status,cancelled}` — mirroring
  `DeployJob*`, `internal/api/types.go:151`) + OpenAPI paths + one audit-classify branch. That is
  exactly the ADR 0044 precedent (deploy-jobs added the same shape beside sync deploy), and ADR-0052
  gate analysis applies: new surface the operator must see before code. The coder must not
  register any exec-jobs route before ADR acceptance.
- **NOT a mesh/state-sync/snapshot wire change.** No sync format, snapshot format, or node-identity
  change (`AGENTS.md` §3 sacred framing): job state is peer-local in-memory, never synced, never
  in the ledger; sync `POST …/exec`, `ExecRequest`/`ExecResponse`, `Run()` semantics, output cap,
  and timeout default are frozen byte-identical. Old peers answer the new routes honestly (404 —
  no route registered). If the ADR picks D2-persisted instead, a migration note for the new
  state file becomes owed — the ADR must say so explicitly.
- **Audit wiring is part of the wire decision.** Start + cancel must classify as `ActionExec`
  (mirror `deploy-jobs → ActionDeploy`, `middleware.go:226`; existing exec classify is
  `middleware.go:242` — `services …/exec → ActionExec`). Without a new classify branch the new
  mutating routes fall through to the generic `Action(p)` catch-all (`middleware.go:269`) and lose
  the `stack/svc` target shape. The tester asserts the branch (Gate 1.7). Poll GET records
  nothing (blanket GET exemption).

### D2 — Job store: memory vs disk, persistence, TTL, concurrency (the overflow decision)

Planner recommendation (ADR must ratify, coder must not invent numbers):

1. **In-memory, peer-local, never synced — the deploy shape** (`jobs.go:126`). Exec output is
   transient operator scratch, not state; the state-on-disk contract (`AGENTS.md` §3) says compose
   files own state, and a persisted `executions.jsonl` would be a new durable store needing its
   own retention story. The migrate JSONL shape (`migrate.go:159`, `Open` marks `running` →
   `interrupted`) is the **rejected alternative** to record in the ADR: it survives restarts but
   grows unboundedly unless the same TTL/cap machinery is built anyway — at which point
   persistence buys nothing for a 20-minute-TTL scratch result.
2. **Persistence across peer restart: none, by design.** A restart drops all jobs (deploy
   precedent: "Jobs are peer-local and in-memory only: a peer restart drops them, like SSE revs
   (ADR 0013)", `jobs.go` header). Poll after restart → 404 (honest: the job never existed here).
   No `interrupted` marking, no JSONL, no resume. The ADR states this sentence verbatim so a
   future "where did my job go" is answered by the record, not rediscovered.
3. **Settled TTL: 20 min** — mirror `pruneLocked()` keep = 20 min (`jobs.go:135`): settled jobs
   older than TTL are evicted on every start/get; **running jobs are never evicted**.
4. **Retained-count cap: 200 jobs** — hard ceiling on the map; when exceeded, evict the **oldest
   settled** job first (never a running one). Worst-case server-side hold is then bounded
   arithmetic: **200 × 1 MB** (typically far less; most outputs are small). TTL + count + byte
   caps together are the operator's "cannot overflow" requirement made concrete.
5. **Concurrency: no per-stack single-active limit and no global running cap in v1.**
   Deploy's one-active-per-stack 409 (`activeFor`, `handler.go` 409) does **not** carry over:
   exec jobs are cheap and independent. The count cap bounds growth; every job still carries the
   job deadline (D3) so no job is infinite. The ADR may instead pick a global running cap
   (e.g. 50) — either is shippable, but the ADR must pick one and the coder implements exactly it.
6. **Output truncation: 1 MB retained, final-only.** Reuse the existing `maxOutput` /
   `limitedWriter` (:42) — `truncated:true` past the cap, no new constant. **Streamed vs
   final-only: final-only.** A `running` poll returns status only (no partial output, no live
   buffer, no SSE). Output appears exactly once, at settle, already capped. Streaming would need a
   new transport and live-buffer lifecycle — out of scope.

### D3 — Cancel/kill semantics + job deadline

- **Cancel = stop collecting, stated honestly.** `POST …/exec-jobs/{id}/cancel` cancels the job
  context; the record settles `cancelled`. Honest limitation (ADR must state it): the current
  `Client` interface (`internal/exec/exec.go:25`) has no exec-kill call, so cancel ends the
  hijacked attach + inspect unwind while the daemon-side exec **may run to completion
  server-side**. The job settles `cancelled` truthfully ("we stopped collecting", not "the
  process died"). True kill is a `Client` interface growth (Docker API) — fenced as an ADR option,
  not coder scope; if chosen, it needs its own gate.
- **Job deadline = `Handler.Timeout` (120 s default), always applied** as the detached-context
  deadline. The 120 s moves from *request deadline* (sync) to *job deadline* (async): a client
  polling past 120 s sees `failed` (timeout), not a hang. Every job therefore settles; no
  goroutine + 1 MB hold is unbounded. The ADR states the timeout-semantics change; Gate 1.3's
  blocking fake covers the settle path.

### D4 — Routed exec on a far peer: direct peer only in this slice (narrow default)

- **Scope: direct peer only.** Exec is peer-local: `resolveKnown` resolves a container from the
  **local** adoption list and `Run()` dials the **local** Docker daemon. The async job lives and
  runs on the owning peer; this slice's start/poll/cancel serve the owning peer directly. No
  next-hop work, no `meshread` seam, no `RouteViaGate` consideration.
- **Evidence for narrow, with the routed door left open by name.** Sync exec *does* have a mesh
  stack-proxy route — `POST /peer/mesh/stacks/{name}/services/{svc}/exec` is registered in
  `RegisterStackProxy` (`internal/meshread/meshread.go`, alongside deploy-jobs
  `POST/GET/POST …/deploy-jobs …/cancel`) and `rewritePath` is proven for `/exec`
  (`internal/meshread/stackproxy_test.go`, `TestRewritePath`). But the proxy is an **explicit
  per-route allowlist** (`mux.HandleFunc` per route in `RegisterStackProxy`): new
  `exec-jobs` routes are **not** forwarded until the coder registers three more proxy routes —
  that registration widening *is itself a mesh-surface decision* needing ADR approval, not a
  drive-by. And a routed async exec would need the forwarding to ride `peerCall`'s next-hop
  recursion (ADR 0046, `MaxRouteHops=16`, `internal/meshread/meshread.go:2014`) for far peers —
  viable (deploy-jobs ride it) but unneeded for the slice goal (long commands on the *local*
  peer). **Default stands: direct-only unless routed is proven needed**, and "proven needed"
  means either the operator asks for routed async, or a live case shows the direct-only shape
  cannot serve a real workflow. Routed async is then its own follow-up slice (ADR amendment +
  proxy registrations + deploy-jobs-style test). The coder must not widen the proxy ad-hoc.

### D5 — MCP surface + sync exec stays

- **Sync stays, async is new.** `exec_in_service` (`tools.go:212`, sync, "Returns exit code and
  captured output, capped at 1MB") is **kept byte-identical** for short commands — the same
  back-compat rule as sync deploy beside deploy-jobs (ADR 0044) and sync exec beside the console
  (ADR 0005). Replacing it would break every existing AI workflow for no gain; async exists
  precisely for the commands sync cannot run. The coder must not touch the sync row, the sync
  handler, or `Run()`.
- **New MCP rows (spec names), appended after the current 35 in table order** (`tools.go` table
  order is the `tools/list` order; existing order untouched — ADR-0052 rule):
  - `start_exec` — `ReadOnly: false, Destructive: true`. Args: `stack`, `service` (required),
    `cmd` (required argv array), `tty` (optional). Builder → `POST
    /stacks/{name}/services/{svc}/exec-jobs` with the `ExecRequest` body; returns the 202
    `{id}` as the tool result.
  - `get_exec_result` — `ReadOnly: true` (the poll companion, exactly as `get_migration` /
    `get_deploy` companions work). Args: `stack`, `service`, `id` (all required — stack/service
    scope the id, mirroring the REST 404 scoping). Builder → `GET
    …/exec-jobs/{id}`; returns the snapshot (`running|done|failed|cancelled` + `exit_code`,
    `output`, `truncated` when settled).
  - `cancel_exec` is an **ADR option** (third row, `Destructive: true` → `POST
    …/exec-jobs/{id}/cancel`). If the ADR includes it, catalog is 35 → 38; if not, 35 → 37.
    Either way the coder adds rows only after acceptance (tester pre-acceptance verdict:
    `BLOCKED-ADR`, ADR-0052 precedent).
- **Dispatch/audit reuse (unchanged from ADR 0010 + ADR-0052).** `tools/call` replays through the
  peer mux in-process: same handlers, same validation, same error bodies, same actor header
  (`X-Ferriage-Actor`, `mcp` default). `internal/mcp` stays protocol-only (no Docker, no state
  dir). The `POST /mcp` envelope is never audited; the inner `start_exec` call is (actor `mcp`,
  `ActionExec` via the new classify branch); `get_exec_result` is a GET and is not audited. No
  new audit actions beyond the `ActionExec` classification of the REST routes. Peer errors
  (4xx/5xx) become `isError: true` tool errors, never JSON-RPC protocol errors; unknown tools stay
  `-32602` (dispatcher and list cannot drift — one table).

**Alternatives considered and rejected:**

- **Extend the sync route (`?async` flag / streaming body): rejected.** Mixes two contracts on one
  route; breaks the ADR 0044 "next to, never replacing" precedent. New route family, old route
  frozen.
- **Persist results to disk (migrations.jsonl shape): rejected as default** — see D2. It is the
  ADR's rejected alternative, not a coder shortcut.
- **SSE/push instead of poll: rejected.** Deploy/migrate both poll; inventing a streaming
  transport is a new wire, out of scope. Final-only output (D2) makes this explicit.
- **Reuse deploy's `JobStore` directly: rejected.** It is deploy-shaped (phase/pull/result,
  one-per-stack). The *pattern* is reused (mutex map + snapshot + prune + detached ctx) in the
  owning package `internal/exec` — no cross-package coupling.
- **Kill the daemon exec on cancel: rejected for v1** — see D3 honest limitation. ADR option only.
- **Routed async in the same slice (proxy registrations): rejected as default** — see D4.
  Direct-only ships the operator's long-command need without widening the mesh surface; routed is
  a named follow-up with its own ADR amendment if proven needed.

## Operator gates (implementation BLOCKED until the ADR is approved)

| Gate | Trigger | Status |
|---|---|---|
| **Operator ADR for the async exec family** (`docs/decisions/NNNN-*.md`, accepted) | **This slice.** New route family (D1) + lifecycle/policy numbers (D2) + MCP rows (D5) are product-surface choices with overflow and blast-radius consequences. Precedents ADR 0025/0044/0052 all required an ADR for exactly this shape; F2/F6 both stopped at NEEDS-ADR. **No coder runs before acceptance.** | **REQUIRED — this spec is the input to the ADR, not approval.** |
| **NEEDS-ADR stop — coder inventing wire** | Coder registering any `exec-jobs` route, proxy route, persistence file, TTL/count number, or MCP row not fixed by the accepted ADR | **STOP.** Wire beyond the existing exec route is ADR-owned (§7); the coder does not invent it. |
| Operator ADR for any Zone-1 (pre-login) change (§7) | Exec is Zone 2 (trusted operators, ADR 0010 actor model); new routes add no pre-login surface | **Not triggered** — stated so the record shows it was checked. |
| **Zone-2 blast radius (stated, mitigated, not removed)** | `start_exec` lets an AI client run arbitrary commands async — same trust as `exec_in_service` (logged-in = trusted, `AGENTS.md` §4, no RBAC) | Mitigation: `destructiveHint` annotation for client-side confirmation + audit actor `mcp` for observability. This is precisely what needs operator sign-off in the ADR. |
| Fleet rebuild/redeploy (Tier 1 `refresh-go`) | live proof | Required — operator confirms the window. Go-only slice: **no Rust, no cargo run** (record "no Rust touched"). |
| Operator visual judgement | only if `web/` touched | **Not required** — F14 is API+MCP only (`web/` untouched, F4/F6 precedent). Any UI follow-up re-opens the full `AGENTS.md` §2 procedure (before/after PNGs + approval). |
| Explicit confirmation for push / tag / release (§6) | release side | **Not in this slice.** Scribe commits locally only. |

## Scope fence (exact verified file targets + exclusions + split)

**Exact targets a future coder may touch** (every line verified at HEAD `2dcbf09` this session):

| # | File (verified) | What |
|---|---|---|
| 1 | `internal/exec/jobs.go` (new) | `ExecJob` record + in-memory `JobStore` (mutex map, `snapshot()`, `pruneLocked()` TTL+count eviction, `newJobID()`) — deploy `internal/deploy/jobs.go:126` pattern, exec-shaped |
| 2 | `internal/exec/exec.go` | `Handler` (:141) gains the store; `RegisterWithStateDir` (:155) registers the 3 new routes; start/poll/cancel handlers; detached worker calling existing `Run()` (:45); **sync `serve` (:172), `Run()`, `limitedWriter`/`maxOutput` (:42) untouched** |
| 3 | `internal/api/types.go` | `ExecJobAccepted`, `ExecJob`, `ExecJobCancel` (mirror `DeployJob*`, :151) |
| 4 | `internal/api/openapi.go` | 3 new paths (mirror deploy-jobs entries, :425/:455/:473); exec path `execInService` stays |
| 5 | `internal/audit/middleware.go` | `exec-jobs` classify branch → `ActionExec` (start/cancel; poll GET exempt by blanket rule :125); mirror `deploy-jobs` :226 / exec :242 |
| 6 | `internal/mcp/tools.go`, `internal/mcp/mcp_test.go` | **Only if the ADR approves D5-MCP:** `start_exec` + `get_exec_result` (+ optional `cancel_exec`) rows appended after the 35; `TestToolsList` exact set 35 → 37/38 (mirror ADR-0052 test update) |
| 7 | Tests: `internal/exec/*_test.go`, `internal/audit/*_test.go`, `internal/mcp/*_test.go` | Harness (Gate 1 files below) |

**Explicit exclusions (must NOT touch):**

- **Sync exec semantics** — timeout, 1 MB cap, request/response bodies, error text, `exec_in_service`
  description/contract frozen. Any drift = stop + re-plan.
- **`web/`** — UI follow-up, needs the §2 baseline/screenshot/sign-off procedure. The UI keeps
  calling sync exec; async becomes available to API/MCP clients first (F4/F6 API-only precedent).
- **Console Ask C** (ADR-0052 exclusion, restated) — no WS-over-JSON-RPC tunnel, no exec-loop
  relabelled as console parity. Deferred pending an MCP streaming transport (ADR 0010 SSE future
  option). This slice is poll-based, not interactive.
- **`internal/deploy/`, `internal/migrate/`** — verify-only regressions; no edits (read precedents only).
- **`internal/sync/`, `iroh/`, gossip/sync-policy** — out. **Rust** — out (no sidecar/IPC change;
  Go-only slice).
- **Pins / snake topology / mesh-surface widening** (proxy registrations for `exec-jobs`) —
  fenced (D4). Any step needing a topology change is dropped, not escalated.
- **F2/F4/F10/F6** — done; do not re-fix. **F3 visual / DG-37** — operator items, unrelated.
- **Image tags / push / tag / release** (`AGENTS.md` §6) — scribe local commit only, no push/tag.
- **Non-dev hosts** (PROD/VPS/LAN).

**Vertical split — one slice is NOT one session if the ADR splits MCP:**

- **F14-A (REST async exec + MCP eligibility in the ADR):** D1–D4 + D5-REST. Smallest shippable
  slice: start/poll/cancel REST + audit + harness + live REST proof. MCP rows may ship inside
  F14-A **only if** the accepted ADR includes D5-MCP and the operator's ADR approval covers them.
- **F14-B (MCP tools):** D5 rows only (if the ADR split MCP out of F14-A). Its own tester PASS
  (tools/list exact order, `start_exec`/`get_exec_result` dispatch smoke via the F6 gate shape).
- **F14-C (UI):** web client + drill-in/poll UI for async exec; full §2 visual procedure with
  baselines. Only if the operator wants it; not required for F14-A/B to close.

Recommended order: **A → B → C** (the ADR decides B's shape before A starts, so A does not paint
itself into a corner — A must not pre-build MCP rows or client hooks).

## Acceptance proof (tester gates — evidence, not prose)

A future tester runs **all** of these and attaches evidence files per case. PASS/FAIL is defined per
case. "Evidence" means command output + file hashes/dumps, not a verdict sentence. Any FAIL = slice
does not close.

### Gate 0 — ADR approved (precondition, not a test)

- PASS: operator has approved a decided ADR (`docs/decisions/NNNN-*.md`, accepted status) covering
  D1–D5 (routes, store shape + TTL/count numbers, cancel honesty, direct-only routed rule, MCP
  rows yes/no/names), and the PM has recorded it in the slice spec. FAIL: no ADR (or draft-only)
  → **tester refuses to run; coder must not have run.** This spec is not that ADR.

### Gate 1 — Harness (`go test ./internal/exec/`, `go test ./internal/audit/`, `go test ./internal/mcp/`)

*(If F14-A ships REST-only, Gate 1.7/MCP cases apply in F14-B; the REST cases still run in F14-A.)*

1. **Start → poll → done:** `POST exec-jobs` with a fast fake-client command → **202 `{id}`**;
   poll shows `running` then `done` with `exec_id`, `exit_code:0`, output bytes,
   `truncated:false`, `started_at`/`finished_at` populated. FAIL: 200 sync answer, or done
   without output.
2. **Validation parity:** bad stack/service name → 400; empty cmd → 400; unknown/stopped
   stack/service → 404 — identical status to sync exec for the same input. Start-time errors
   settle **no job** (poll of any id → 404). FAIL: a job created for an invalid start.
3. **Cancel:** blocking fake-client command (never returns); start → poll `running` → `POST
   cancel` → poll `cancelled`; cancel again → no-op 200 `cancelled:false`. Unknown id cancel →
   404. FAIL: hang, or cancel leaves status `running`.
4. **TTL + count caps (D2):** with an injected short TTL, settled jobs evict after TTL while
   running jobs survive; with the count cap injected small, oldest-settled evicts first and a
   running job is never evicted under pressure. FAIL: unbounded map growth, or a running job
   evicted.
5. **Output cap:** fake client emitting >1 MB → job `done`, `len(output) == 1MB`,
   `truncated:true`. FAIL: unbounded output or missing flag.
6. **Job deadline:** blocking fake-client command with a short injected `Timeout` → job settles
   `failed` (timeout), not a hang. FAIL: unsettled job past the deadline.
7. **Audit classify:** start and cancel record `ActionExec` with `stack/svc` target; poll GET
   records **nothing** (exempt). FAIL: generic `Action(p)` entry, or a poll entry in the log.
8. **Job scoping:** poll/cancel with an id from another stack/service → 404. FAIL: cross-scope hit.
9. **Sync regression:** sync `POST …/exec` byte-identical response for the same fake command
   (same fields, same cap behaviour). FAIL: any sync-shape drift.
10. **Restart drop (D2):** jobs are in-memory only — a fresh handler/store instance has no jobs
    from the prior instance (no JSONL read path exists: assert no store file is opened). FAIL: a
    persistence file appears, or a job survives restart.
11. **(F14-B only) MCP rows:** `tools/list` exact order 35 → 37/38 (names, table order);
    `start_exec` annotations `readOnly:false destructive:true`, `get_exec_result`
    `readOnly:true`; unknown tool still `-32602`. FAIL: order/count/annotation drift.

### Gate 2 — Layer 1 (every change, `AGENTS.md` §9)

- `scripts/test.sh --fast` → **6/0** (`go test ./...`, frontend lint/tests; known-flaky pair
  recorded, not hidden: `internal/sync TestPublishWithTracker_RejoinsPeriodically` +
  `TestServeWSQuicRoundTrip` — a failure that does not pass on re-run is a regression).
- `go test ./...` green. **No cargo run** (Go-only slice; record "no Rust touched"). Any Rust
  implication = stop + re-plan.

### Gate 3 — Live proof (tester, singleton; dev host only)

Precondition: Gate 2 green, ADR approved, Tier-1 `scripts/dev refresh-go` window confirmed. Fresh
`scripts/dev check` hashes recorded **before** rebuild (stale-binary trap). Fixture: a
`wp7-exec-*` alpine service on the dev peer (marker file + `sleep` available), DELETEd after,
counts restored to the input snapshot, 0-`wp7-*` assertion before close.

| Case | Steps (evidence per case) | PASS | FAIL |
|---|---|---|---|
| L1 — async long exec via MCP | MCP `start_exec` `cmd:["sleep","20"]` → tool returns `{id}` in <2 s (no 20 s hold); MCP `get_exec_result` polls show `running` (≥2 polls), then `done`, `exit_code:0`. Then `start_exec` `["sh","-c","cat /data/marker.txt"]` → poll `done`, `output` == marker contents (sha recorded). | Start returns immediately; result collected correctly | Start blocks ~20 s (async not wired) or output/sha wrong |
| L2 — live cancel | `start_exec` `["sleep","60"]` → poll `running` → REST `POST …/exec-jobs/{id}/cancel` → poll `cancelled`. Peer stays responsive (healthz 200; a second exec starts fine). | `cancelled` within ~5 s; no stuck goroutine (second exec unaffected) | Cancel hangs, or worker keeps the peer wedged |
| L3 — short sync regression | Sync `POST …/exec` `cat marker` (local) → 200, output == marker; MCP `exec_in_service` `cat marker` → same output. | Byte-identical to pre-slice behaviour | Any sync drift |
| L4 — routed scope (per D4 decision) | Direct-only scope: **no routed case required**; tester records "routed async out of scope per D4, sync routed untouched". If the ADR instead approved routed async, this case becomes the proxy start/poll/cancel case (202 immediate, poll rides proxy, `done`). | Scope recorded; no proxy widening observed (`RegisterStackProxy` unchanged in the diff) | Proxy widening without ADR, or a routed case silently skipped when the ADR required it |
| L5 — TTL/cleanup spot-check | Start ≥3 short jobs; job count bounded (API poll of the newest jobs + RSS spot-check during L1/L2). Live TTL wait only if the ADR TTL is short enough to observe — else harness Gate 1.4 is the TTL proof and L5 records "TTL covered by harness, live TTL not waited". `docker stats` RSS during L1/L2. | No RSS growth shape; job count bounded ≤ cap | Leak-shaped growth, or >cap jobs retained |

- **Mesh Map parity:** one CDP screenshot at 1920px to a **temp path, NOT a baseline** (expected
  9/9 delivered). `web/` untouched ⇒ **no operator visual sign-off required** (Go-only slice).
  If `web/` was touched against this spec, `AGENTS.md` §2 re-opens and the slice cannot close.

### Gate 4 — Freshness

- `scripts/dev check` after live proof: new binary hash recorded, **0 stale, 9/9 reachable**.
  FAIL: any peer stale or unreachable. Evidence = full `scripts/dev check` output.

## Contract

- **Coder (session 228, one slice — F14-A REST (+ MCP rows only if the accepted ADR includes
  D5-MCP); never UI in the same session):** implements exactly the ADR's D-decisions within the
  file table above; adds/updates tests in the harness files (Gate 1); runs Gate 1–2; **does not
  run live fleet proof** (tester owns the fleet); leaves the tree **uncommitted**; ends with a
  structured summary block:
  `CHANGED_FILES: <list> / TESTS: <commands + results> / LIVE_PROOF: none / OPEN: <residuals> / NEXT: <gate>`.
- **Tester (fresh, never the coder):** runs Gates 1–4 and nothing else; returns **PASS/FAIL with
  evidence file paths** (harness logs, job records, sha dumps, `docker stats`,
  `scripts/dev check` output, Mesh Map temp PNG hash). **Never fixes code** — a FAIL is recorded
  and returned to the PM.
- **Scribe:** local commit on `orchestrator-work` **only** — spec, ADR, code, tests, evidence
  index, `STATUS.md` + `HANDOVER.md` updates in the same commit. **No push, no tag, no release**
  (`AGENTS.md` §6).
- **PM:** creates the ADR draft from § Decision, obtains operator approval, then spawns coder →
  tester → scribe sequentially (one slice per session; live fleet is a singleton — no parallel
  testers).

## Risks / rollback / Open questions for the operator

- **Risks:**
  - **Overflow by construction error** — the operator's core fear. Mitigation: D2's three caps
    are ADR-fixed and Gate 1.4/1.5 prove eviction + truncation; worst case is bounded arithmetic
    (200 × 1 MB), stated in the ADR.
  - **Cancel-that-doesn't-kill** — daemon exec outlives cancel (D3 honest limitation). Mitigation:
    job settles `cancelled` (collection stopped); ADR records it; true kill is a fenced option.
  - **Detached-context leak** — a worker that never settles holds a goroutine + up to 1 MB.
    Mitigation: job deadline = `Handler.Timeout` (120 s default) always applied, so every job
    settles; running jobs are never pruned but never infinite either.
  - **Audit slip** — new routes missing the classify branch fall to generic `Action(p)`.
    Mitigation: Gate 1.7 asserts both the positive (start/cancel = `ActionExec`) and the
    negative (poll = nothing).
  - **Timeout-semantics confusion** — 120 s moves from request deadline to job deadline; a
    client polling past 120 s sees `failed` (timeout), not a hang. ADR states it; Gate 1.6's
    blocking fake covers the settle path.
  - **Proxy-widening creep** — adding `exec-jobs` proxy registrations "for convenience" would
    widen the mesh surface without ADR. Mitigation: D4 tests the proxy is unchanged (Gate 3 L4).
- **Rollback:** tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**; tarball
  **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`** (verified present, F2 spec).
  F14 is additive and **uncommitted until scribe records it** — `git checkout -- .` /
  `git clean` on touched files reverts. **No format migration exists to roll back**: the job
  store is in-memory (restart wipes it), sync exec is untouched, and a pre-slice peer answers
  the new routes honestly (404). If the ADR picks D2-persisted instead, rollback additionally
  means deleting the new state file — the ADR's migration note must say so.
- **Open questions for the operator:**
  1. Approve the **ADR scope** (D1–D5 above) as specified, or split differently? Recommended
     cut: F14-A (REST) first, F14-B (MCP) / F14-C (UI) as follow-ups.
  2. D2 numbers: TTL 20 min + count 200 + output 1 MB (all mirroring existing constants) —
     approve or adjust? Concurrency: no running cap in v1 (recommendation) vs a global cap?
  3. D4: direct-only v1 (recommendation) vs routed async in this slice (proxy registrations +
     ADR amendment)?
  4. D5-MCP: approve `start_exec` + `get_exec_result` (+ optional `cancel_exec`) rows now, or
     ship REST-only and defer MCP to F14-B? (Either way the coder adds no rows before acceptance.)
  5. Cancel semantics: accept "collection stops, daemon exec may finish" (v1), or require true
     exec-kill (`Client` interface growth) in the ADR?
  6. Confirm the live-proof window for Tier-1 `refresh-go` (dev host only, `wp7-exec-*` fixtures
     with DELETE cleanup).

---

### Verification appendix (planner-read evidence — every file target above was read this session)

- Sync exec: `internal/exec/exec.go` full file (`Client` :25, `maxOutput` :42, `Run` :45,
  `resolveKnown` :119, `Handler` :141, `Register` :149, `RegisterWithStateDir` :155 with
  `Timeout: 120s` :157, `serve` :172, `WithTimeout(r.Context())` :206); `internal/api/types.go:280,286`;
  `internal/api/openapi.go` `execInService` (~:804); `cmd/peer/main.go:186` (grep).
- MCP exec: `internal/mcp/tools.go:212` (`exec_in_service` row, full block :212-242);
  `internal/mcp/mcp_test.go` `TestToolsList` :75 (exact 35-name set after ADR-0052).
- Async precedents: `internal/deploy/jobs.go` (`JobStore` :126, `pruneLocked` 20 min :135,
  `newJobID` `job-<16 hex>` :167, `activeFor` :156); `internal/deploy/handler.go` (202 start,
  `context.WithCancel(context.Background())` :1160, get/poll, cancel :1199, `runDeployJob`
  detached ctx); `internal/migrate/handler.go` (202 `{id}` + poll); `internal/migrate/migrate.go:159`
  (`Job`), :188 (`Open` marks `running`/`queued` → `interrupted`), JSONL store.
- ADR tool/dispatch/audit rules: `docs/decisions/0010-mcp-server.md` (dispatch = in-process replay
  through mux, actor `mcp`, envelope never audited, `Destructive` annotations, `/sync/*` excluded);
  `docs/decisions/0052-mcp-tool-expansion.md` (27 → 35, mutating rows `Destructive: true`, Ask C
  console OUT, NEEDS-ADR gate for new rows, `BLOCKED-ADR` tester verdict); `AGENTS.md` §§6–7
  (release contract; wire/Zone-1/concurrency questions always asked before code).
- Audit: `internal/audit/middleware.go` (GET exemption :125, `deploy-jobs → ActionDeploy` :226,
  `services …/exec → ActionExec` :242, generic catch-all :269); `internal/api/types.go:151`
  (`DeployJob*`).
- Routed/proxy evidence: `internal/meshread/meshread.go` (`RegisterStackProxy` explicit per-route
  allowlist incl. `POST /peer/mesh/stacks/{name}/services/{svc}/exec` and deploy-jobs trio;
  `peerCall` next-hop recursion :2014, `MaxRouteHops=16`); `internal/meshread/stackproxy_test.go`
  (`TestRewritePath` exec case). Direct-only default (D4) follows from the allowlist + peer-local
  resolve being verified above.
- Snapshot/template: `HANDOVER.md` (top, session 226: whole package DONE, fleet `cb5e286d`, next
  227), `docs/work-packages/STATUS.md` (WP-7 tail queue: 226 F6 close, F14 planner-first backlog,
  next session 227 → 228 for coder), `docs/work-packages/WP-7-f2-adr-spec.md` (structure + §§),
  ADR-0033 (path ids = routing keys; payload in body). HEAD `2dcbf09` verified via git
  (`git --no-pager log --oneline -3`, `git --no-pager status --short` shows only the superseded
  untracked draft `WP-7-f14-async-exec-spec.md`).

---

CHANGED_FILES: docs/work-packages/WP-7-f14-async-exec-slice-spec.md / TESTS: none (planner read-only) / LIVE_PROOF: none / OPEN: ADR number + D1–D5 approval (routes, TTL 20min/count 200/caps, concurrency cap, cancel honesty, direct-only routed default, MCP start_exec/get_exec_result names + cancel row, sync-stays), operator Tier-1 window / NEXT: operator review of F14 spec, then coder per spec
