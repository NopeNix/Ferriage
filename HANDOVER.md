# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-19, session 261 (**D3 done** — ex-F13 deploy error body PASS-D3). Detail: `.openhands/memory/log/2026-12-19-261-d3-error-body-200.md` (prev 260: `.openhands/memory/log/2026-12-19-260-d2-peer-omission-message.md`).

**What you'll see:** a failed deploy now shows the actual reason, whichever tool asked — including the plain wget way that used to come back empty. Verbatim live body (BusyBox wget deploy, exit 0, HTTP 200, 305B): `{"error":"docker compose up: exit status 18: app Pulling \n app Error pull access denied for wp7-nonexistent-image, repository does not exist or may require 'docker login'\nError response from daemon: pull access denied for wp7-nonexistent-image, repository does not exist or may require 'docker login'"}`

**Contract change in plain words:** failed deploys now answer success-status with the reason inside — our own screen/CLI/agent/move code updated to read the message; scripts that only check status must be updated to read the message. Bodies are byte-identical to before; only the status on these ran-and-failed answers changed. Wrong-name/no-such-stack refusals keep their old status codes.

**Veto recorded (2026-12-19, operator):** "errormessage needs to be present — 'error but no gonna tell u what' is not acceptable" — after Step-0 Branch B (curl plain 500/305B, curl+Expect 500/305B, BusyBox wget 500/0B, GNU --content-on-error 305B) and the PM Branch-B-accept packet. Re-plan → coder → PASS-D3.

Landed 261: tester 7567f020 PASS-D3. Layer1 6 passed 0 failed; go deploy 7.691s / migrate 11.057s / mcp / cmd/ferriage ok; web vitest client.test.ts 6 passed. Live dev peer Tier1 refresh-go+refresh-ui: wget deploy/pull/start + BFF :8435/api all 200 with reason in body (cmp wget==curl identical); success d3-okimg healthy:true; async job job-79d153dd21edd9a1 settled failed WITH message; mechanics retained/clean. Browser attempt blocked by Monaco automation, no submit, no baseline regen (gate passed via vitest+BFF per spec 5.3c). PM independent verification agreed. Evidence `/tmp/wp7-evidence/d3/`.

**Permanent contract:** sync deploy/start/pull + finishDirect EXECUTION failures answer HTTP 200 with reason in unchanged body (`{"error":...}` or DeployResponse healthy:false+detail); pre-flight 400/404/409 unchanged (wget-blind there = known limitation). Any future consumer must judge by body, never status alone, on these arms.

Prev (260, done): D2 peer-omission message PASS-D2.

**Next (262):** D4 (ex-F11 partition-cut honesty, planner plain packet first).

OPEN carryovers (STATUS C1–C6): roster-flap flicker; same-bytes revive refusal; `scripts/dev check` snake B/C/D blind spot (+ sidecar-only hash, C3-adjacent; + final devcheck mesh OFFLINE probe lines at D3 close — transient, healthz OK/0 stale throughout, folded honestly); meshread local-head stale view; adopted "api" 409 pane (observe only in 257, investigate-first); test UIs :8436/:8444 old image. D3 OPENs: audit rows for the 200 arms record 200 (EventDeployFailed notify unchanged — follow-up candidate, not a gate); pre-flight wget-blind; external status-only scripts.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Fleet: dev Tier1 bindir peer `5ca95c89ffd84c3e7fb59b2d93beb391` commit `3c4f856`, iroh `d47a05341e8ee0d3f9ad00b53e186ee9` unchanged; test peers 5 running 0 stale; devcheck post-go mesh 9 reachable, devcheck-final after refresh-ui showed mesh lines OFFLINE (transient probe lines, healthz OK/0 stale throughout — no fresh 9/9 claimed at close). No push/tag/release; `main` untouched.

**Next free session: 262** (D4 planner per STATUS v2 queue).
