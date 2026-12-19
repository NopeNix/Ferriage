# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-19, session 263 (**PM-CALLBACK rollout done — PASS**). Next free: **264**.

**Current state — PM-CB loop is standard:** spawn worker → create safety automation (deadline) → worker finishes by firing `scripts/pm-callback.py` → PM wakes in seconds → PM deletes safety automation. Replaces 2–10min timer polling (fire→wake ~5s measured).

**Mechanism (paths only):** `scripts/pm-callback.py` (setup/fire/status, stdlib, 396 lines) + `.agents/orchestrator.md` loop rewrite; key file `~/.config/owui-phil-api-key` on ai (600, never print value); hook files `~/.config/pm-cb-hook-<id8>.txt` (600). Spec: `docs/work-packages/PM-CALLBACK-rollout-spec.md`; record: STATUS row 263.

**Proof (PM-verified):** coder `31cd173f…` finished 11:12:28Z; tester `bc978c85…` PASS all 7 steps, live fire 2026-12-19T11:15:21Z http_status=202. PM live proof: worker `da366ff9…` spawned 11:20:18Z, fired_at 11:20:22.191233Z, automation last_run_at 11:20:22.267Z, PM processing 11:20:27Z; safety automation (deadline 11:28:00Z) deleted ~11:20:2xZ, never fired; callback+safety automations deleted after proof.

**Tester quirks:** automation delete route is `DELETE /{id}/delete` (not POST); `GET /{id}/runs` empty for webhook fires — use embedded `last_run`.

**Rollback:** rm `scripts/pm-callback.py` + hook files + delete PM-CB automations → timer loop. No push/tag; `main` untouched.

Prev (262, done): D4 partition-cut honesty PASS-D4 (labelling). **D1–D4 queue COMPLETE (259–262);** carryovers C1–C6 unchanged (C1 planner packet first, per STATUS): roster-flap flicker; same-bytes revive refusal; `scripts/dev check` snake B/C/D blind spot; meshread local-head stale view; adopted "api" 409 pane; test UIs :8436/:8444 old image. D3 OPENs carry: audit-200 follow-up; pre-flight wget-blind; external status-only scripts.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. No push/tag/release; `main` untouched.

**Next free session: 264** (C1 planner packet first).
