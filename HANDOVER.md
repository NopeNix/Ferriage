# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-28, session 569 close (**WP-7 SNAKE-D ROUTE-LOOP RELEARN CLOSED locally**: 566 planner verdicts — 560 DISPROVEN by Q1 quiet/Q2 sequence/Q4 correlation, restart-coincidence proximate, 394-lineage root (cyclic Routes[d] learned at cold boot, nothing evicts it); cure = loop-triggered relearn in peerCall routed arm (+conditional re-report skipRoute parity ONLY if RED proves); NO ADR (0046 precedent, wire untouched); spec 386 lines -> 567 coder `0c25f1a` 2 files (`meshread.go` evictRoute+relearnAfterLoop in peerCall routed arm only +78/-1, `routeloop_test.go` NEW 4 tests), RED verbatim (peerCall trail [deploy,aa] loop error + ccExpands=0), GREEN 4/4, secondary arm NOT applied toggle-proven (skipRoute predicate already at meshread.go:1570 above re-report write), hook Layer1 7/0, gen n/a, live bindir cf0d4a13->d61bc9ba808907920fd6e328e785dd6e, stacks x5 no loop-502, range 502-timeout x2 then 200 (convergence, reported as-is), backup d reachable pw=false -> 568 tester PASS arms 1-7 (RED independent temp worktree c841c1f verbatim + GREEN/race + cleanup; stacks x5 owner-404 identical d/b/c; range x3 200 0.089-0.187s; dev check EXIT:0 mesh 9/9 d probe_ms=92; log window since 22:37:52Z route-loop=0 stacks-62da502=0 all containers, expand residual last snake-a 22:44:13Z zero after tester start 22:52:46Z; Layer1 7/0; rollback cf0d md5 verified NOT executed) -> 569 this close (records only + spec 566 frozen); NO push/tag/release, main untouched).

**Next session: 570 — small-fix batch planner (first priority).** Then carried OPENs below as packeted. Labels 566-569 in STATUS; no renumbered gaps this slice.

**Done chain (telegraphic):** ... -> WP-7 STACK-BACKUP (515) -> BACKUP-DASHBOARD AMENDMENT (516-521) -> FORECAST+BBD+LINGO+GRANULAR+PREDEPLOY CHAIN (522-553) -> MESH DEGRADATION (555-558) -> SNAKE-BACKUP ENUMERATION (559-565) + PM-WATCH CALLBACK FIX (563, `211fb18`) -> **SNAKE-D ROUTE-LOOP RELEARN CLOSED** (566-568). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-569 live, quoted verbatim AS-IS):** `timeout 60 scripts/dev check` **EXIT:0** — `bindir:      peer=d61bc9ba808907920fd6e328e785dd6e iroh=d47a05341e8ee0d3f9ad00b53e186ee9` / `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `dev healthz: OK` / `mesh: 9/9 reachable` / `62da33ad reachable` (all 9 reachable quoted in evidence devcheck.txt). Estate: **58** `.test-peers-bin/*.rollback` (count only, ls measured).

**Push state:** PUSH PENDING OPERATOR WORD — ahead10 BEFORE (HEAD `0c25f1a`, rev-list `10` vs origin/orchestrator-work); ahead11 AFTER (this close commit, local-only). No tag/release, `main` untouched, branch `orchestrator-work`.

**Baselines:** unchanged — no web/UI change this slice, none written (stated honestly; prior snakebackupenum-564 after-PNG sha256 `446b3e72…` + scribe-554 shas stand in their evidence dirs).

**OPENs carried (updated):** route-loop REMOVED (closed 566-568); expand-to-d boot-convergence 502 residual (relayedMeshFetcher site, last snake-a 22:44:13Z / snake-b 22:38:35Z, stopped before tester window — hunt only if recurs); range first-converge carrier-timeout class (coder window 2x timeout-502 then instant 200; tester window clean — watch); plain-else attach-drop ordering = separate future slice ONLY if it recurs (556 attach held, not reproduced); truncated-timeout lesson (never wrap refresh-go in 60s, use >=180s); per-volume selection v2 (`volumes:<name>` seam; 543 bare+file:/volume: shipped); per-snapshot retained-bytes recording v3.1 candidate; aOldestapprox; f recency decay (flat n/span); dashboard skip-safety parity (537 OPEN-4); mixed-fleet restore_parts caveat (537 OPEN-2 pre-538 widens subset); sidecar backup-sizes.jsonl CLOSED-BY-543 (other sidecars stand); note-lag minor; wp7dum5 Exited(255) pre-existing ghost dummy; push pending operator word (566-569 + prior chain); rest from 521 list (per-service attribution, node-lane forget grouping, meshread ContentLength, export/E2 2-line, scheduler sequential-tick, restic lock hygiene + p1 stale lock166388, 412 footer cosmetic, p1->dev bare-id gap, done-line settle502).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** 570 small-fix batch planner (first).

**Specs:** STATUS rows 566-569 govern. Specs: snaked-routeloop(566) — frozen in this commit; prior snake-backup-enum(559) mesh-degradation(555) forecast-pruning(522) forecast-v2(525) forecast-v3(527f) before-deploy(530) lingo(535 SUPERSEDED) one-word(537) granular(542) predeploy(547) stand.

**Evidence:** `/tmp/wp7-evidence/snakedrouteloop-{planner,coder,tester,scribe}/` (scribe: SUMMARY.txt + devcheck.txt; planner SUMMARY.txt verified present on disk by scribe 569 — as-measured).

**Next free session: 570** (small-fix batch planner; highest used label 569).
