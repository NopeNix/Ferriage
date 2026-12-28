# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-28, session 565 close (**WP-7 SNAKE-BACKUP ENUMERATION CLOSED locally**: 559 planner Option A routed enumeration via next-hop PeerCall mirroring StacksHandler, NO ADR (0046 precedent), spec 404 lines, live 7-row invisibility measured -> 560 coder `ab1e9b4` 6f +591/-63 (fanOutPeers+routed budget both probes, meshread accessors additive only, snakeenum 4 tests + routedpeers 3 tests NEW, openapi/types comments only), hook Layer1 7/0, gen:check clean, live 10 rows/10 sections bindir cf0d4a13 -> 563 pm-watch patch `211fb18` interlude self-fire fix -> 564 tester PASS arms 1-6 (Arm2 PASS-with-d-error-row spec 5.3; x3 polls 10 rows every poll, b/c reachable pw=false, d present 502 never absent) -> 565 this close (records only + spec 559 frozen + baseline; PM reruns agreed 21:56Z + 22:13Z curls 10 rows, dev check EXIT:0); NO push/tag/release, main untouched).

**Next session: 566 — snake-d routed loop hunt planner (first priority).** Planner 21:18Z pre-change routed probe to d HTTP200 ~20ms vs EVERY post-change sample 21:37Z+ (coder+PM+tester, backup AND untouched stacks path) 502 mesh-route-loop; mesh expand 9/9 unaffected — discriminate fan-out/EnsureRoutes/Routes-learning interaction vs fleet-state coincidence with quiet-window stacks-only probes; do not overclaim coder causation. Then small-fix batch planner. Labels 559-565 in STATUS; 561/562 reserved-renumbered no spawns; history not renumbered.

**Done chain (telegraphic):** ... -> WP-7 STACK-BACKUP (515) -> BACKUP-DASHBOARD AMENDMENT (516-521) -> FORECAST+BBD+LINGO+GRANULAR+PREDEPLOY CHAIN (522-553) -> MESH DEGRADATION (555-558) -> **SNAKE-BACKUP ENUMERATION CLOSED** (559-565) + **PM-WATCH CALLBACK FIX** (563, `211fb18`). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-565 live, quoted verbatim AS-IS):** `timeout 60 scripts/dev check` **EXIT:0** — `bindir:      peer=cf0d4a13c39d31118423786d56360103 iroh=d47a05341e8ee0d3f9ad00b53e186ee9` / `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `dev healthz: OK` / `mesh: 9/9 reachable` / `62da33ad reachable` (all 9 reachable quoted in evidence devcheck.txt). Estate: **57** `.test-peers-bin/*.rollback` (count only, ls measured).

**Push state:** PUSH PENDING OPERATOR WORD — ahead8 BEFORE (HEAD `211fb18`, rev-list `8`); ahead9 AFTER (this close commit, local-only). No tag/release, `main` untouched, branch `orchestrator-work`.

**Baselines:** NEW `snakebackupenum-564-after-backups-1920.png` sha256 `446b3e72e9ed6412d3204c7c2a077d5fec39dfe3459f75de63be3737a224ed67` (scribe-measured copy, matches tester564; all 10 peer rows visible, "stored on 6 of 10 peers — 4 unknown"). Prior scribe-554 shas unchanged (forecast-stats/pruning, restore-parts full/filesonly, predeploy-549 note/settings) in `stackbackup-scribe554/baseline-shas.txt`. **DEVIATION recorded:** no before-PNG — tester captured after-only; before state evidenced by planner 7-row `dev-summary.json`; spec 5.5 before/diff not computable post-hoc, backend-only slice, no sign-off gate — PM presented after-PNG to operator for record.

**OPENs carried (updated):** snake-d routed loop hunt = NEW priority OPEN (first next, 566 planner; see Next above); enumeration REMOVED (closed 559-564); pm-watch 563 closed/recorded; plain-else attach-drop ordering = separate future slice ONLY if it recurs (556 attach held, not reproduced); truncated-timeout lesson (never wrap refresh-go in 60s, use >=180s); per-volume selection v2 (`volumes:<name>` seam; 543 bare+file:/volume: shipped); per-snapshot retained-bytes recording v3.1 candidate; aOldestapprox; f recency decay (flat n/span); dashboard skip-safety parity (537 OPEN-4); mixed-fleet restore_parts caveat (537 OPEN-2 pre-538 widens subset); sidecar backup-sizes.jsonl CLOSED-BY-543 (other sidecars stand); note-lag minor; wp7dum5 Exited(255) pre-existing ghost dummy; push pending operator word (559-565 + prior chain); rest from 521 list (per-service attribution, node-lane forget grouping, meshread ContentLength, export/E2 2-line, scheduler sequential-tick, restic lock hygiene + p1 stale lock166388, 412 footer cosmetic, p1->dev bare-id gap, done-line settle502).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** 566 snake-d route-loop hunt planner (first), then small-fix batch planner.

**Specs:** STATUS rows 559-565 govern. Specs: snake-backup-enum(559) — frozen in this commit; prior mesh-degradation(555) forecast-pruning(522) forecast-v2(525) forecast-v3(527f) before-deploy(530) lingo(535 SUPERSEDED) one-word(537) granular(542) predeploy(547) stand.

**Evidence:** `/tmp/wp7-evidence/snakebackupenum-{planner,coder,tester,scribe}/` + `/tmp/wp7-evidence/pmwatch-callback/` (scribe: SUMMARY.txt + devcheck.txt; planner wrote NO SUMMARY.txt — JSONs only).

**Next free session: 566** (snake-d route-loop hunt planner; highest used label 565).
