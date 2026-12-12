---
status: accepted
date: 2026-12-11
accepted_date: 2026-12-12
approved_by: operator
---

# 0052 — MCP tool expansion: migrate + stack/service lifecycle (F6 Asks A+B)

Supersedes the tool-set sentence of ADR 0010 ("Tool set (15 tools): a
curated, safe subset — ..."). ADR 0010's hub decisions (transport,
dispatch, errors, audit, exclusions) stand unchanged; this ADR only
replaces the tool list and reconciles the 15 → 27 drift (the catalog
grew without amendment — precedent, not authority — so this expansion
is the moment the record catches up).

## Context

WP-7 measured the gap from both sides (DG-05/DG-16, DG-19/21/25 in
`docs/work-packages/WP-7-f1-f4-f5-f6-slice-specs.md` F6):

- The MCP catalog has 27 tools (`internal/mcp/tools.go`, `grep -c
  'Name:'` = 27) and none drives migrate or stack/service lifecycle.
  `tools/call migrate_stack` answers `-32602 unknown tool
  "migrate_stack" (see tools/list for 27 tools)` (DG-16).
- The peer endpoints all exist; only the catalog rows are missing:
  `POST /peer/mesh/migrate` (`internal/migrate/handler.go:42`, async
  202 + job id), `POST /stacks/{name}/start|stop|restart`
  (`internal/deploy/handler.go:49-51`), `POST
  /stacks/{name}/services/{svc}/start|stop|restart`
  (`internal/services/services.go:81-83`).
- The interactive console (`GET .../console` WebSocket) cannot be a
  `tools/call` without a streaming transport. ADR 0010 excluded it
  on purpose; `exec_in_service` ("the TTY console is a WebSocket,
  not a tool") is its non-interactive substitute. The operator
  decision for F6 keeps Ask C (console) out — deferred pending an
  MCP streaming transport, not renamed "parity" via an exec loop.

Gate analysis (WP-7 F6 Decision): new tools are a **feature**, not a
bugfix (F10's export corruption was a bugfix to an existing tool and
needed no ADR). They change the operator surface — what an autonomous
AI client can do — which is the class of decision ADR 0010 exists to
record (AGENTS.md §7). The coder must not add rows before this ADR
is accepted; the tester verdict before acceptance is `BLOCKED-ADR`.

## Decision

Eight new rows in `internal/mcp/tools.go` (catalog 27 → 35). Table
order is the `tools/list` order — new rows append after
`remove_stack`, existing order untouched. Every mutating row:
`ReadOnly: false, Destructive: true` (the `readOnlyHint` /
`destructiveHint` annotations at `tools.go:18-21` are how clients
gate them). The read companion is `ReadOnly: true`.

### Ask A — migrate (2 tools)

- `migrate_stack` → `POST /peer/mesh/migrate` (`MigrateRequest`:
  `items[{stack, peer?, origin?}], target, settings`). Args:
  `stack` (string, required), `target` (string, required —
  destination peer URL; `""`/`"self"` = self, rejected by the
  handler when it equals every source peer), `source_peer`
  (string, optional — source URL, `""` = self; maps to
  `items[0].peer`), `source_action` (enum `copy|move-stop|move-full`,
  default `move-stop`), `start_mode` (enum `preserve|always|never`,
  default `preserve`), `include_volumes`, `overwrite_stack`,
  `overwrite_volumes` (booleans, default false). The builder sends
  an explicit settings object with the modal defaults
  (`DefaultSettings`: `include_volumes=true`,
  `stop_before_snapshot=true`, `remove_source_only_if_healthy=true`,
  `pull_images=true`, `verify_render=true`, `notify=true`,
  `backup_source_first=false`, `overwrite_volumes=false`,
  `overwrite_stack=false`) overridden by provided args — the handler
  fills only the enum defaults and booleans cannot be distinguished
  from explicit false (`handler.go:77-99`), so omitting
  `include_volumes` would silently skip volumes. Returns the 202
  body `{"id": <job-id>}` as the tool result.
- `get_migration` → `GET /peer/mesh/migrations/{id}`. Args: `id`
  (string, required). Returns the job: `id`, `status`
  (`queued|running|done|failed|skipped|interrupted`), `stacks`
  per-stack results, `error`. Read-only. This is the poll half of
  the async shape: the client polls until terminal status.

### Ask B — lifecycle (6 tools, DG-19 parity)

- `start_stack` / `stop_stack` / `restart_stack` → `POST
  /stacks/{name}/start|stop|restart` (`internal/deploy/handler.go:49-51`,
  ADR 0024/0041). Args: `stack` (string, required). No body.
  `stop_stack` persists the stopped-by marker; `start_stack`
  clears it on a healthy start. All Destructive.
- `start_service` / `stop_service` / `restart_service` → `POST
  /stacks/{name}/services/{svc}/start|stop|restart`
  (`internal/services/services.go:81-83`, ADR 0023). Args:
  `stack`, `service` (both string, required). No body. All
  Destructive. Both levels work on adopted stacks (ADR 0041
  checkout lifecycle / ADR 0023 daemon-direct) exactly as the API
  does — the rows add no new capability beyond parity.

### Dispatch, audit, errors (unchanged from ADR 0010)

- `tools/call` replays through the peer mux in-process: same
  handlers, same validation, same error bodies, same actor header
  (`X-Ferriage-Actor`, `mcp` default for direct peer traffic).
  `internal/mcp` stays protocol-only; handlers are read-only
  (touched only if a builder needs a handler fix, with evidence).
- The `POST /mcp` envelope is never audited; inner mutating calls
  are (actor `mcp`). No new audit actions, no audit-exempt additions
  (no new endpoint exists; `GET /migrations/{id}` is a read).
- Peer errors (HTTP 4xx/5xx) become `isError: true` tool errors,
  never JSON-RPC protocol errors. Unknown tools stay `-32602`
  (the dispatcher cannot drift from the list — one table).

### Exclusions (restated from ADR 0010, unchanged)

- **Ask C console: OUT.** No WS-over-JSON-RPC tunnel, no
  `exec`-loop relabelled as console parity. Deferred pending an MCP
  streaming transport (ADR 0010 lists SSE as a future option).
- `/sync/*` mesh wire, `/notify` env-only secrets, `/openapi.json`.
- No new UI card (ADR 0010 `MCPStatus` deferral stands).

## Consequences

- Catalog **27 → 35**; `tools/list` derives from the same table as
  the dispatcher, so list and call cannot drift. The error string
  `unknown tool %q (see tools/list for %d tools)`
  (`internal/mcp/mcp.go:250`) is computed from `len(tools)` — no
  hardcoded count to update.
- `TestToolsList` exact-set assertion (`mcp_test.go:75`) must be
  updated to the 35-name set; per-tool builder tests mirror
  `TestImportBuildsDecodedBody` / `TestRemoveStackBuildsDelete`;
  `TestToolsCallUnknownTool` keeps rejecting unknown names.
  Any docs citing "27 tools" update to 35 in the same commit.
- **Zone-2 blast radius (stated, mitigated, not removed):** an AI
  client now holds cross-peer move (with volumes) and stack/service
  start/stop/restart alongside the existing deploy/exec/onboard
  power. Per AGENTS.md §4 logged-in = trusted, so no RBAC layer is
  added — the mitigation is the `destructiveHint` annotation for
  client-side confirmation plus audit actor `mcp` for
  observability. This is precisely what needed an operator ADR
  before code.
- **Migration note:** none. No wire, ledger, or state-format change;
  no stored state; existing jobs and stacks are byte-identical.
- **Rollback:** revert the 8 rows in `tools.go` (+ the test updates)
  in one commit. Dispatcher and list move together; nothing to
  migrate or clean up.

## Acceptance (coder 224 / tester)

Coder implements Asks A+B only (8 rows + tests); Ask C fenced out.
Tester proves live per the F6 spec: `tools/list` exact set (35 names,
verbatim order); `migrate_stack` on a throwaway `f6-mig-*` stack →
202 + job id → poll `get_migration` to `done`, dest sha ==
source-before sha (DG-07 method); `start_stack`/`stop_stack` (and
service arms, DG-19 method) with container state following; unknown
tool still `-32602`; audit records the mutating calls with actor
`mcp`; Layer 1 6/0; cleanup to 0 `f6-*` remaining. Verdict
`PASS-F6`/`FAIL-F6` with tool count, job ids, shas. F10 sequencing
is satisfied (F10 closed session 222).

Operator approval of this ADR (status → accepted) is the hard gate
before coder 224 opens.
