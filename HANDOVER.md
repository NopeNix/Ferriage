# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-26, session 515 close (**WP-7 STACK-BACKUP CLOSED**: 485 planner spec 1023l -> 486 A / 487 B / 488 C -> 489 UI-1 signed (490 ensureRepo+DinD-restic fix, 490b dev-pw overlay) -> 491 E2E PASS -> 492 adopted amendment -> 493 D1 / 494 D2+ADR0056 -> 495 UI-1.5 signed -> 496 destination spec -> 497 E1+ADR0057 / 498 E2 -> 499 UI-1.6 -> 500 UI-2 v1 SUPERSEDED by 502 redo signed (501 skip-safety + 501b managed-vol fix) -> 503 UI-3 v1 SUPERSEDED by 508 Dash2 signed (504 controls backend -> 505 designer signed; 506 dashboard spec -> 507 Dash1) -> 509 schedule spec -> 510 S1 prune lanes -> 511 S2 scope + 511b dest tags -> 512 S3 scheduler -> 513 S4 settings signed -> 514 FINAL TESTER PASS arms A-I -> 515 this close: 2 local commits (C1 backend+specs+ADRs+scripts, C2 web+53 baselines+records) of the already-tested 485-514 diff; NO push/tag/release, `main` untouched).

**Next session: 516 — none queued (push packet to operator).** Labels 485-515 in STATUS; history not renumbered.

**Done chain (telegraphic):** ... -> EXTERNAL-MIGRATE-MESSAGE CLOSED (484) -> **WP-7 STACK-BACKUP CLOSED** (485-514). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-515 live, quoted verbatim):** `timeout 60 scripts/dev check` EXIT:0 — `bindir: peer=e4f8aa0e45b57af39b549688de4245fc iroh=d47a05341e8ee0d3f9ad00b53e186ee9` / `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `dev healthz: OK` / `mesh: 9/9 reachable`. Estate: **45** `.test-peers-bin/*.rollback` (count only).

**Push state:** PUSH PENDING OPERATOR WORD — ahead1 BEFORE these commits (HEAD `e77e583`, 484); ahead3 AFTER (C1+C2 local-only). No tag/release, `main` untouched, branch `orchestrator-work`.

**Baselines (53 WP-7 PNGs, sha256 measured by scribe; full list in evidence):** anchors — `stackbackup-489-after-backup-open-1920.png` `7f5b6c95...`; `backuptab-502-after-wide-tab2-1920x1080.png` `a4d31178...`; `backupcontrols-505-after-postdelete-1920.png` `78785e79...`; `backups-dashboard-after-1920.png` `0c7d683c...`; `backuptab-513-wp7s4-saved-1920.png` `b77f7e15...`.

**OPENs carried (updated):** meshread carrier ContentLength latent bug (E1 workaround in-fence); local forget grouping for NODE lane counts + repo growth from unique staging paths (S1 fixed stack lanes; node lane + dest-grouping residual per destination-spec §1.4); export/E2-payload manifest scope_services omission (511b OPEN#1, 2-line follow-up); routed-only peers not enumerated in summary/list (snake-b/c/d invisible on dashboard); p1->dev bare-id routing gap (mesh config); estimate per-service volume attribution field absent (flat list in picker); sidecar growth/rotation (no prune v1); scheduler sequential-tick blocking on long jobs (catch-up covers); stale restic lock sighting (514 Arm E delete cleared dead-PID lock — restic lock hygiene candidate); 412px footer-meta wrap cosmetic (502/513); dashboard done-line settle-window visibility (502); push pending operator word; rest unchanged from 484 list (mesh degradation watch, routed Jump re-probe, PeerList.tsx:1479 em-dash, L5 real-device rotate, logviewer warts, PeerList CardTitle, compose_override old-target hazard 415, synthesised-offline 341, ls-cap 341, warmup 335, buildPerHostGraph 357, roster, walk-semaphore, dev-check frozen-annotation, mesh-gating, handler.go:228, generator candidates, detail-view truncation, perf 393, preserved-old-mtime, D6 skew, Save&Deploy as-is).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** 516 none queued — push packet to operator.

**Specs:** frozen (`WP-7-stack-backup-spec.md` 1023l, `-adopted-spec.md` 764l, `-destination-spec.md` 688l + ADRs 0056/0057, `-dashboard-spec.md` 906l, `-schedule-spec.md` 1026l); STATUS rows 485-515 govern.

**Evidence:** `/tmp/wp7-evidence/stackbackup-*/` (+ `stackbackup-scribe515/` hooks/logs).

**Next free session: 516** (none queued — push packet to operator; highest used label 515).
