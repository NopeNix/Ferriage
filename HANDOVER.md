# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-28, session 558 close (**WP-7 MESH DEGRADATION CLOSED locally**: 555 planner (Q1 route decay + Q2 truncated refresh-go; spec `WP-7-mesh-degradation-spec.md`) -> 556 coder ops-only heal (ZERO tracked product files; unwrapped `timeout 180 scripts/dev refresh-go` EXIT:0 20:40:21Z-20:43:04Z; bindir 094d0a49->cac9860c304f7d8bff1516fbdfbc5099; fold b/c/d recreated + rollback saved md5-verified; hedge NOT triggered, attach held 172.31.20.30; gate EXIT:0 10 fresh mesh 9/9; series 11/11 probe_ms 53-89; zero carrier since heal-end, 7 lines during heal only) -> 557 tester PASS arms 1-7 (gates x2 EXIT:0, series 11/11 probe_ms 54-86, zero post-heal-end carrier lines, fence unchanged) -> 558 this close (records only + mesh-degradation spec; PM reruns agreed 20:55Z + 21:06Z EXIT:0); NO push/tag/release, main untouched).

**Next session: 559 — snake-b/c/d backup enumeration planner.** (none queued beyond that). Labels 555-558 in STATUS; history not renumbered.

**Done chain (telegraphic):** ... -> WP-7 STACK-BACKUP (515) -> BACKUP-DASHBOARD AMENDMENT (516-521) -> WP-7 FORECAST+BBD+LINGO+GRANULAR+PREDEPLOY CHAIN CLOSED (522-553) -> **MESH DEGRADATION CLOSED** (555-558). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-558 live, quoted verbatim AS-IS):** `timeout 60 scripts/dev check` **EXIT:0** — `bindir:      peer=cac9860c304f7d8bff1516fbdfbc5099 iroh=d47a05341e8ee0d3f9ad00b53e186ee9` / `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `dev healthz: OK` / `mesh: 9/9 reachable` / `0a5525bd reachable` (all 9 reachable quoted in evidence devcheck.txt). Estate: **56** `.test-peers-bin/*.rollback` (count only, ls measured).

**Push state:** PUSH PENDING OPERATOR WORD — ahead5 BEFORE (HEAD `a72ca4e`, rev-list `5`); ahead6 AFTER (this close commit, local-only). No tag/release, `main` untouched, branch `orchestrator-work`.

**Baselines (scribe-554 sha256 measured; unchanged in 558 — no UI change):** `backups-forecast-stats-1920.png` `283b1ad2...`; `backups-forecast-pruning-1920.png` `3c71820e...`; `backup-restore-parts-full-1920.png` `162acfa1...`; `backup-restore-parts-filesonly-1920.png` `1f8e2bae...`; `predeploy-549-after-note-1920.png` `72907525...`; `predeploy-549-after-settings-1920.png` `f563cf4e...`. Full list in `stackbackup-scribe554/baseline-shas.txt`. NOTE 552b regen BLOCKED disclosed — baselines are pre-552b captures, sign-off needed before any regen; 553b did not regen either.

**OPENs carried (updated):** snake-b/c/d enumeration in backups summary/list (routed-only still OPEN; next 559 planner); plain-else attach-drop ordering = separate future slice ONLY if it recurs (556 attach held, not reproduced as code defect — do not overclaim); truncated-timeout lesson (never wrap refresh-go in 60s, use >=180s); mesh-degradation REMOVED (closed 555-557); per-volume selection v2 (`volumes:<name>` seam; 543 bare+file:/volume: shipped); per-snapshot retained-bytes recording v3.1 candidate; aOldestapprox; f recency decay (flat n/span); dashboard skip-safety parity (537 OPEN-4); mixed-fleet restore_parts caveat (537 OPEN-2 pre-538 widens subset); sidecar backup-sizes.jsonl CLOSED-BY-543 (prod `sidecarRotateAfterBytes=8<<20` >8MiB keep last1000 — other sidecars stand); note-lag minor (note stale till dispatch/focus, dispatch refetches proven 553b-R1); wp7dum5 Exited(255) pre-existing ghost dummy (p2-p5 adopted-only labels); push pending operator word (555-557 mesh-degradation + prior chain); rest from 521 list (per-service attribution, node-lane forget grouping, meshread ContentLength, export/E2 2-line, scheduler sequential-tick, restic lock hygiene + p1 stale lock166388, 412 footer cosmetic, p1->dev bare-id gap, done-line settle502).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** 559 snake-b/c/d backup enumeration planner (none queued beyond that).

**Specs:** STATUS rows 555-558 govern. Specs: mesh-degradation(555) — frozen in this commit; prior forecast-pruning(522) forecast-v2(525) forecast-v3(527f) before-deploy(530) lingo(535 SUPERSEDED) one-word(537) granular(542) predeploy(547) stand.

**Evidence:** `/tmp/wp7-evidence/meshdegradation-{planner,coder,tester,scribe}/` (scribe: SUMMARY.txt + devcheck.txt).

**Next free session: 559** (snake-b/c/d backup enumeration planner; highest used label 558).
