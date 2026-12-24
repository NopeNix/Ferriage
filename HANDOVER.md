# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-24, session 484 close (**EXTERNAL-MIGRATE-MESSAGE CLOSED per spec sections 5-6**: 481 planner spec `WP-7-external-migrate-message-spec.md` 1188l frozen (fence §4 ~9 product + tests + 1 new web lib, explicit OUT list; wire string-only/no-ADR; ONE slice; root-peer trap: dev peer uid=0 -> chmod-000 fixture invalid, §5 redesigned host-native non-root arm); 482 coder 24 files +880/-114, Layer1 run1 6/1 (lint unused shims) -> rerun 7/0, targeted Go+vitest+tsc EXIT0, OUT pins equal §6, PM reran migrate ok + eyeballed PNGs; deviations (i) stacks_test.go PM-ruling acceptable, (ii) classifier also accepts §3.5 preview-form (§3.6 pins cover all three), (iii) volumes note both cards kept; 483 tester PASS §5 Layer1 7/0 gen:check EXIT0, arm(i) api restored by mesh sync 13:55Z -> wp7fx fallback proven, arm(ii) not-accessible LIVE hostnat :18099 (job e5601ba3…, sha 8a98225d…) dialog PNG unit-backed only, arm(iii) costs preview byte-equal, arm(iv) ghost 404/donly 200, fixtures cleaned; **operator visual sign-off verbatim "Looks good" 2026-12-24 PM chat**); backend-flip incident: PM backend flipped to sandbox ~14:20Z after sign-off, scribe prompt prepared twice but ZERO scribe fires on dev host (HEAD stayed da38c66/480) — this 484 is first/only actual scribe fire, operator ordered wrap-up 22:47Z; prior HEAD `da38c66` + this records commit by scribe (ONE commit: 482 diff + spec + 4 baselines + records); NO push/tag/release, `main` untouched, rollback intact**).

**Next session: 485 — none queued (push packet to operator).** Labels 481-484 in STATUS; history not renumbered.

**Done chain (telegraphic):** ... -> CONSOLE SESSIONS SLICE3 CLOSED (480) -> **EXTERNAL-MIGRATE-MESSAGE CLOSED** (481 planner -> 482 coder -> 483 tester PASS -> 484 close). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-484 live, quoted verbatim):** `timeout 30 scripts/dev check` EXIT:0 — `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `dev healthz: OK` / `mesh: 9/9 reachable`, bindir peer=`c66a3cc643951044f1bf86e8b03d2d15` iroh=`d47a05341e8ee0d3f9ad00b53e186ee9` (fleet idled ~8.5h since tester 483 — quoted as measured, no refresh/rebuild). Estate: **20** `.test-peers-bin/*.rollback` (count only).

**Push state:** PUSH PENDING OPERATOR WORD — ahead0 BEFORE this commit (HEAD `da38c66`, PM measured 0 at 22:47Z, scribe verified); ahead1 AFTER this records commit (expected local-only — quote actual at emit). No tag/release, `main` untouched, branch `orchestrator-work`. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` preserved, never delete + tarball unchanged.

**Baselines (scribe-copied, sha256 measured):** `extmigrate-482-after-migrate-api-1920.png` `f1ddc790...0baf`; `extmigrate-482-after-migrate-api-1280.png` `d846b7f7...59a30`; `extmigrate-483-after-migrate-pasted-1920.png` `017ee7d0...6388`; `extmigrate-483-after-migrate-costs-1920.png` `3c42d12a...5bb` (full shas in STATUS 484; before-PNGs evidence-only).

**OPENs carried (updated):** slice items REMOVED (closed); NEW (a) not-accessible dialog-variant PNG unit-backed only (hostnat no UI) — live PNG owed if UI-bearing non-root peer exists; (b) PUT compose keeps fallback wording by design (§3.1); (c) backup_source_first=on + paste fails honestly at backup step (spec'd); rest unchanged from 480 list (mesh degradation watch, routed Jump re-probe, PeerList.tsx:1479 em-dash, L5 real-device rotate, logviewer warts, PeerList CardTitle, compose_override old-target hazard 415, synthesised-offline 341, ls-cap 341, warmup 335, buildPerHostGraph 357, roster, walk-semaphore, dev-check frozen-annotation, mesh-gating, handler.go:228, generator candidates, detail-view truncation, perf 393, preserved-old-mtime, D6 skew, Save&Deploy as-is).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** 485 none queued — push packet to operator.

**Specs:** frozen (`WP-7-console-pins-bff-spec.md` 809l, `WP-7-console-tabs-spec.md` 940l, `WP-7-console-sessions-spec.md` 1290l, `WP-7-external-migrate-message-spec.md` 1188l); STATUS rows 454-484 govern (incl. 482 deviations (i)-(iii) PM rulings).

**Evidence:** `/home/user/extmigrate-coder-pics/`, `/home/user/extmigrate-tester-pics/`.

**Next free session: 485** (none queued — push packet to operator; highest used label 484).
