# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-26, session 521 close (**WP-7 BACKUP-DASHBOARD AMENDMENT CLOSED locally**: 516 operator layout ask "stats all in one box max 1/3, 2/3 list on desktop" (>=2xl split, 1280 stacks disclosed) -> 517 forget-all backend (explicit-id restic forget; bare --prune is no-policy NO-OP) -> 518 per-peer defaults backend (retention/destination/include layering) -> 518b scheduler pw-gate on EFFECTIVE destination -> 519 tab-restructure (SUPERSEDES 516 wide shape: wide stats pinned left + Backups|Pruning|Defaults right; narrow/mobile Stats(default)|Backups|Pruning|Defaults), operator `go on` in PM chat eb0b3521 (recovered via 8c646b69) = 519 sign-off -> 520 tester PASS-WITH-DEVIATION per PM ruling (A-E,G PASS; F literal 9/9 failed only on mesh denominator shrink 9->6, all 6 reachable EXIT0 10/10, snake-a expand carrier dial TimeoutError 15s, diff touches NO meshread, 341 precedent) -> 521 this close: 2 local commits (C1 backend internal/**, C2 web+13 baselines+records) of the already-tested 516-520 diff; NO push/tag/release, `main` untouched).

**Next session: 522 — none queued (push packet to operator).** Labels 516-521 in STATUS; history not renumbered.

**Done chain (telegraphic):** ... -> WP-7 STACK-BACKUP CLOSED (515) -> **WP-7 BACKUP-DASHBOARD AMENDMENT CLOSED** (516-520). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-521 live, quoted verbatim):** `timeout 60 scripts/dev check` EXIT:0 — `bindir: peer=eb2a4f5fca51ecba8509d5217ccf7b48 iroh=d47a05341e8ee0d3f9ad00b53e186ee9` / `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `dev healthz: OK` / `mesh: 6/6 reachable` (quoted exactly, NOT 9/9). Estate: **48** `.test-peers-bin/*.rollback` (count only).

**Push state:** PUSH PENDING OPERATOR WORD — ahead0 BEFORE these commits (HEAD `6597372` == origin/orchestrator-work, WP-7 485-515 already pushed by prior PM); ahead2 AFTER (C1+C2 local-only). No tag/release, `main` untouched, branch `orchestrator-work`.

**Baselines (13 new amendment PNGs, sha256 measured by scribe-521; full list in scribe evidence):** `backups-dashboard-layout-1920.png` `e1b74f26...`; `backups-dashboard-tabs-1920.png` `f706a3f0...`; `backups-dashboard-tabs-defaults-1920.png` `8b58504c...`; `backups-dashboard-tabs-deleteall-1920.png` `a19ccfb0...`; `dashlayout-pruneconfirm-1920.png` `d7e4004e...`. (Plus layout-{1280,412,869}, tabs-{1280,412,869}, tabs-pruning-{1280,1920} — see evidence file for all 13 full shas.)

**OPENs carried (updated):** NEW mesh denominator shrink 9->6 / snake-a expand carrier dial TimeoutError 15s hunt (520 F deviation, NOT amendment regression); routed-only peers snake-b/c/d in backups summary/list still OPEN; per-service volume attribution still OPEN; node-lane forget grouping residual; meshread carrier ContentLength latent; export/E2 manifest scope_services 2-line; sidecar rotation; scheduler sequential-tick blocking; restic lock hygiene; 412px footer wrap cosmetic; p1->dev bare-id routing gap (518b/520D live class); dashboard done-line settle-window visibility (502); push pending operator word (amendment commits); rest unchanged from 515 list.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** 522 none queued — push packet to operator.

**Specs:** STATUS rows 516-521 govern (amendment; no new spec files in this diff).

**Evidence:** `/tmp/wp7-evidence/stackbackup-{dashlayout,forgetall,defaults,schedpw,dash3,amendtester520}/` (+ `stackbackup-scribe521/` hooks/logs).

**Next free session: 522** (none queued — push packet to operator; highest used label 521).
