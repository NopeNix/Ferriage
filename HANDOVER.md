# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-20, session 323 wrap-up (**records only — no product/fleet change beyond records; BACKLOG 292-322 COMPLETE; PM-CALLBACK restored+proven; PUSH PENDING OPERATOR DECISION**). Local commits only on `orchestrator-work`; ahead 9 after this commit — **do not push** without operator word; no tag/release, `main` untouched.

**Next session: 324 — no queued slice.** Starts with push decision (operator), then planner 324 (PM recommended first item after push decision: gen:check skew). PM recommended order 2026-12-20 chat — push decision first, then gen:check → join_test race → snake-d hunt → smalls — PM recommendation for next session, NOT started work.

**Done chain (telegraphic):** 291 records `a6dbc90`; WS race fix 292-296 `c9cea9d`; snake B/C/D upgrade 297-300 `cca911a`; sync_status honesty 301-304 `ea1a80c`; refresh-snake fold 305-308 `e4e5114` (PM-reprioritized fold between 304/308); error_kind 309-312 `e518b5b`; dev-check exit-code 313-316 `20ea425`; snapshot parity 317-322 `967ccff` (+ operator visual sign-off granted 2026-12-20, renewed after visibility retry 320/321). Every slice tester-PASS + PM-independent verification.

**PM-CALLBACK (paths only):** automation `PM-CB-Ferriage-callback` id `13366c50-f6d1-404b-9aea-ade74ee63f7e` bound to PM chat `ed90d27c-c695-4b1c-a0fa-d61e25ebde95`, `webhook_on=true`; hook `~/.config/pm-cb-hook-13366c50.txt` (600, explicit `--hook-file` required — ~28 legacy hook files also in `~/.config`); fire via `scripts/pm-callback.py fire <conversation_id> finished --hook-file /home/user/.config/pm-cb-hook-13366c50.txt` as LAST action; pattern: every worker prompt carries the fire instruction + PM injects the real conversation_id after spawn (spawn returns id, `POST /api/conversations/{id}/events` run:true, inject_http 200); native timer = safety net only, scaled to expected duration (stale safety wakes fire+ignore correctly). Proof: test fire `2026-12-20T15:14:28Z` http 202, coder 318 self-fired `15:14:29Z`, tester 319/321 + coder-retry 320 + scribe 322 self-fired via injected ids; root cause was old C2-C6 automations bound to previous PM chat `4259f984-f750-4759-bef0-3427751b06d8` (zero callbacks 292-318).

**Fleet / estate:** scribe-run dev check for the record: `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `c0be4253922f05fe9b26bb2559a29532` (tester 321 final + PM spots 16:12Z same shape; no new bindir invented). Estate: 322/PM line FIVE `.rollback` artefacts incl `680a0092…` intact; scribe measured SIX md5-verified files in gitignored `.test-peers-bin/` (`680a0092…`, `c4f94eb2…`, `1c5278e4…`, `ae58ab95…`, `2be1b666…`, `32dae3e7…`, each md5==filename) — five-vs-six discrepancy carried OPEN for PM recount; NEVER commit. `dev check` exits 1 on stale/unknown — PM gates must read EXIT.

**Push state:** ahead 8 before this wrap commit (`a6dbc90` + `c9cea9d` + `cca911a` + `ea1a80c` + `e4e5114` + `e518b5b` + `20ea425` + `967ccff`), ahead 9 after — **PUSH PENDING OPERATOR DECISION** (packet presented in chat text, ask_user timed out unanswered; operator said 'ok wrap it up for this session' WITHOUT a push word). No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` + tarball unchanged.

**OPENs carried (STATUS 322 list, unchanged by wrap):** join_test `-race` pre-existing, gen:check skew, snake-d routed timeout (not hit 299/307/311/315/319/321), preserved-old-mtime by design, D6 skew unmeasured, merged-row damping, roster wording, walk-semaphore, UI version-skew, Save&Deploy visual accepted-as-is, dev-check frozen-annotation cleanup candidate, mesh-gating future candidate, `handler.go:228` comment candidate; plus estate five-vs-six recount (above).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**BACKLOG COMPLETE:** 292-322 all done; no auto-queued slice remains.

**Next free session: 324** (no queued slice — next session starts planner 324).
