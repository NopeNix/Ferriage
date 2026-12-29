# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-29, session 583 wrap-up (**WP-7 wrap records for PM chat sessions 579-582 + push, records-only, ZERO product-code edits**: backend batch 579-582 DONE locally in commit `4d17b44` (STATUS rows 579-582 govern, NOT rewritten), items 1-3 fixed+live-proven item4 watch-only NO ADR/no wire change, tester 581 PASS A-F; DOUBLE-SCRIBE RACE recorded (second scribe `5d0a6bcd` created 12:40:38Z ~45s before PM spawn `940b0f7c` 12:41:23Z, origin unproven, PM did not spawn it; git serialized to ONE commit `4d17b44` reflog `ff083e3->4d17b44`; bodies govern over stale prose + frozen subject shorthand "lock a449ef25 OPEN" wrong vs bodies, 402 precedent); PM-CALLBACK automation `1f1af9d9` bound to PM chat `7f3f3801`, workers 579-582 self-fired + pm-watch, stale safety timers dismissed x4, double-scribe the one anomaly).

**Next session: 584 — none queued, backlog OPENs only.** PM presents next-candidate packet in fresh chat (rebind PM-CB to that chat first). Labels 579-583 in STATUS. No tag/release, main untouched.

**Done chain (telegraphic):** ... -> WP-7 STACK-BACKUP (515) -> BACKUP-DASHBOARD AMENDMENT (516-521) -> FORECAST+BBD+LINGO+GRANULAR+PREDEPLOY CHAIN (522-553) -> MESH DEGRADATION (555-558) -> SNAKE-BACKUP ENUMERATION (559-565) + PM-WATCH CALLBACK FIX (563, `211fb18`) -> SNAKE-D ROUTE-LOOP RELEARN CLOSED (566-569) -> SMALL-FIX BATCH CLOSED (570-572 + operator "looks good") -> UI SMALLS CLOSED (575-577 + operator `ui singed off, wrap up this session`) + SESSION WRAP-UP (578) -> BACKEND BATCH CLOSED (579-581 + close 582 in `4d17b44`) -> **SESSION WRAP-UP + PUSH** (583, this close). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-583 live, quoted verbatim AS-IS):** `timeout 60 scripts/dev check` **EXIT:0** — `bindir:      peer=cc5db36dd8710d98874fd2c20ba3d9c1 iroh=d47a05341e8ee0d3f9ad00b53e186ee9` / `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `dev healthz: OK` / `mesh: 9/9 reachable` (full lines in evidence devcheck.txt). Estate: **60** `.test-peers-bin/*.rollback` (count only, ls measured).

**Push state:** PUSHED 2026-12-29 on explicit operator word ("Wrap up today's session, you can push. Make sure you don't leak any shit.") — PM pre-push leak audit origin..HEAD 16 commits 144 files +21371/-731: no sensitive tracked filenames, `.test-peers-bin` tracked 0, `.env` NONE, high-conf secret patterns NONE, `PASSWORD=` added 0, `restic.pw` 5 = path refs only, sole password hit `web/bff/auth.test.mjs` pre-existing at origin test dummies only; push `6597372..4d17b44` EXIT:0 verified ls-remote `4d17b44...`; wrap commit ahead1 AFTER (local-only by design, next operator push word covers it). No tag/release, `main` untouched, branch `orchestrator-work`, rollback tag `pre-orchestrator-2026-12-05` preserved.

**Baselines:** NONE written (records-only wrap, no UI change, stated).

**OPENs carried (= 582 list unchanged):** item-4 watch carried verbatim-class: "compose_override silent-ignore watch (579 §3.4): substitution is reporting-peer-side (`orchestrate.go:461`), so old *targets* are safe; residual hazard is only an external direct-API caller posting `compose_override` to a pre-409a *reporting* peer without preview (`handler.go:167` plain Decode drops it). UI (preview-gated) and MCP (same-binary) are honest today. Revisit only if an external caller appears — fix shape would be a capability marker + probe slice of its own."; dest-spool removal follow-up candidate NOT this slice (spec §6, needs own live dest-receive proof); restic lock hygiene candidate STAYS (a449ef25 resolved by PM unlock 45 locks + ba05c83c deleted HTTP200 p1=73 per rows 581/582; 41 `*-tmp-*` fragments remaining in p1 locks dir NOT deleted; prior `p1 stale lock166388` context); carried: expand-to-d residual (569); range first-converge watch (569); synthesised-offline 341; ls-cap 341; warmup 335; mesh-honesty/tooling/forecast/proof-only lists unchanged from HANDOVER 578/582 minus closed items (plain-else attach-drop future-slice-only-if-recurs; truncated-timeout lesson; per-volume v2 seam; per-snapshot retained-bytes v3.1; aOldestapprox; f recency decay; mixed-fleet restore_parts caveat 537 OPEN-2; sidecar backup-sizes.jsonl CLOSED-BY-543 other sidecars stand; wp7dum5 Exited(255) ghost); rest from 521 list (per-service attribution, node-lane forget grouping, scheduler sequential-tick, 412 footer cosmetic, p1->dev bare-id gap, done-line settle502).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** none queued — backlog OPENs only, PM presents next-candidate packet in a fresh chat (rebind PM-CB to that chat first) (`584` free).

**Specs:** STATUS rows 579-583 govern. Specs: backend-batch(579) frozen in `4d17b44`; prior ui-smalls(575) smallfix-batch(570) snaked-routeloop(566) snake-backup-enum(559) mesh-degradation(555) forecast-pruning(522) forecast-v2(525) forecast-v3(527f) before-deploy(530) lingo(535 SUPERSEDED) one-word(537) granular(542) predeploy(547) stand.

**Evidence:** `/tmp/wp7-evidence/wrap583-scribe/` (SUMMARY.txt + devcheck.txt); prior `/tmp/wp7-evidence/backendbatch-{planner,coder,tester,scribe}/`.

**Next free session: 584** (none queued; highest used label 583).
