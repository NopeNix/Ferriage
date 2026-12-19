# PM-CALLBACK rollout — spec (session 263)

## Why
Measured live 2026-12-19: OpenHands worker POST to OWUI automation
webhook (`/api/v1/automations/hooks/{id}/{token}`) injected a templated
prompt into the PM chat; PM wake latency fire→processing = 7s (vs
2–10 min timer polling). This slice makes that the standard loop.

## Input snapshot (verified, do not re-investigate)
- OWUI hosting instance: `https://oi.nopenix.de`, version family
  `open-webui:main` (0.13.x). Webhooks enabled (proven live).
- Hook handler (source-verified): POST JSON `{"variables":{...}}` →
  `fill_variables` into automation prompt (`{{name}}` syntax) →
  target chat append (`new_chat=false` + `chat_id`) → completion.
  Returns 202 `{"status":"accepted"}`. Token in URL is the credential.
- API (OpenAPI-verified): `GET /api/v1/automations/{id}` →
  AutomationResponse incl. `data{prompt,model_id,rrule,machine,target,
  webhook{token,allow_get}}`; `POST /api/v1/automations/{id}/update`
  takes AutomationForm `{name, folder_id, data, meta, is_active}`.
  `auth.api_key.endpoint_restrictions=false` (key unrestricted).
- Phil's API key: `/home/user/.config/owui-phil-api-key` (600, as user).
  Acts as Phil (admin); automations list = owner's, owner-scoped.
- `manage_automation` tool creates automations auto-bound to the
  current chat (model `ferriage-pm`, target chat_id set) but cannot
  set webhook — the script below bridges that gap via API update.
- OpenHands workers run on ai host as `user` (agent-server), reach
  `https://oi.nopenix.de` (proven: worker curl → 202).

## Decision
One reusable webhook automation per PM chat (created via tool by PM,
webhook enabled by script). Per dispatch: PM sets one-shot safety
automation via tool; worker's LAST action before its summary block is
curl POST of the hook URL (from 600-perm hook file) with variables
`conversation_id/status/fired_at`; PM wakes within seconds, FIRST
deletes the safety automation, then verifies gates as before.
Safety fires (worker dead/silent) → same wake as today's timer loop.

## Files
- NEW `scripts/pm-callback.py` (coder implements, stdlib only)
- EDIT `.agents/orchestrator.md` — spawn/wait section: replace
  timer-poll loop with callback+safety loop (keep pm-watch as
  witness/backup; keep kill/gate rules unchanged)
- Scribe only: `docs/work-packages/STATUS.md` row (session 263),
  `HANDOVER.md` top rewrite. Coder/tester must NOT edit these.

## Script contract (`scripts/pm-callback.py`)
Python 3 stdlib only. Key file default `~/.config/owui-phil-api-key`
(`--key-file` override). Base `https://oi.nopenix.de`
(`PM_CB_BASE` env override). HTTP timeout 15s. NEVER print key,
token, or hook URL. Errors → nonzero exit, stderr without secrets.

- `setup <automation_id> [--hook-file PATH] [--rotate]`
  GET automation → if `data.webhook.token` already set and no
  `--rotate`: exit 2 ("already configured"). Else generate token
  (`secrets.token_urlsafe(32)`), POST update with AutomationForm
  preserving name/folder_id/meta/is_active and ALL data fields
  (prompt/model_id/rrule/machine/target) exactly, replacing only
  `data.webhook={token, allow_get:false}`. Re-GET → assert webhook
  token present (bool) AND prompt/target/model_id unchanged vs
  before (exit 3 on diff). Write hook URL
  `{base}/api/v1/automations/hooks/{id}/{token}` to hook file
  (default `~/.config/pm-cb-hook-<id8>.txt`, mode 600).
  Print only: automation_id, target chat_id, hook_file, mode,
  webhook_on=true.
- `fire <conversation_id> <status> [--hook-file PATH]`
  Read hook file; POST `{"variables":{"conversation_id":..,
  "status":..,"fired_at":<now UTC ISO>}}` (timeout 10).
  Print http status, fired_at, response body (safe: accepted JSON).
- `status [automation_id]`
  GET one or list; print id/name/active/webhook(bool)/last_run_at.
  No secrets.
- `--help` works; `py_compile` clean.

## Acceptance proof (tester, then PM live proof)
1. `python3 -m py_compile scripts/pm-callback.py`, `--help` exits 0.
2. Source: no print/log of key/token/URL variables (grep review);
   token only flows script→API/update and script→hook file.
3. Live setup on a tool-created PM-CB automation bound to the PM
   chat: fields preserved (tester diffs GET before/after minus
   webhook), webhook bool true, hook file 600 + URL shape
   (host/path/id match, token length ≥ 40) — values never printed.
4. Real OpenHands worker curls hook file → 202 `{"status":
   "accepted"}`; PM wakes in chat from the templated prompt
   (latency measured by PM, target <60s vs minutes today).
5. Safety automation deleted by PM on wake, before its deadline;
   tester confirms via list (absent) + callback run recorded.
6. Coder/tester diff: only the two Files above (+ scribe records);
   no product code, no OWUI config change, no push/tag.

## Fences / rollback
- Automations named `PM-CB-*` only; delete test ones after proof.
- Key file read-only; never copy/print/commit it. Hook files 600,
  gitignored locations only (`~/.config/`), never in repo.
- Rollback: `rm scripts/pm-callback.py` + hook files, delete PM-CB
  automations → back to timer loop. Orchestrator branch disposable.
