# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-30, session 608 WP-7 D6 TOMBSTONE STAMP CODER (ADR 0060 accepted operator 2026-12-30 "a"; local commit `572d7f5` on `97aa0cc`, NO push/tag): spec §§1-5 + ADR Decision implemented exactly under §3.1 fence — three API writers stamp `max(lineage, deletion wall-time)` (migrate +`BlobHash: e.BlobHash`), pull.go absent-local Option C any-bytes time-strict backstop only (ADR equal-stamp tie-break), `publish.go` BYTE-IDENTICAL (empty diff quoted). RED-first (integrated gb2f-shape arm + C arm + deploy/migrate writer arms fail on HEAD; exact-max fake arm pins unchanged predicate) -> GREEN; §3.2 deploy contract amended with ADR-0060 cite (test comment + commit body, not a weakening). Regressions R-246/239/C2/second-delete/origin-first-row/235/first-emission/chain all green unweakened; full sync pkg green. Layer1 own `7 passed, 0 failed`, gen:check clean. Live Tier-1 (bindir `1031c939`): G-B2' PASS (marker + deleted:true@delete-time by +35s, held +90s, p1/p2 gone), G-B' PASS (post-flip delete p1 gone 30.7s), G-residue PASS (stack-remove propagation, compose 409 EXPECTED quoted, residue 0/0/0). Detail: `handover/2026-12-30-608-d6tombstone-coder.md`; evidence `/tmp/wp7-evidence/d6-coder608/SUMMARY.txt` (01-19 + run608.py). Prior chain: 605 planner -> 606 ADR 0060 draft -> 607 (operator accept, PM packet) -> 608 coder.

**Next session: 609 — tester independent re-proof of 608 (G-B2'/G-B'/G-residue + regressions).** No push/tag without operator word.

**Fleet / estate (coder-608 live, quoted):** `timeout 60 scripts/dev check` **EXIT:0** — `bindir:      peer=1031c93993909a384f9b25420b755287 iroh=715487c562f862faafd769cff1102e91` / `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `dev healthz: OK` / `mesh: 9/9 reachable`. Estate: 69 `.test-peers-bin/*.rollback` (counted; was 68 at 604).

**Push state:** HEAD `572d7f5` vs origin `97aa0cc` -> ahead1 (local-only **NO PUSH** — push/tag pending operator word). No tag/release, `main` untouched, branch `orchestrator-work`, rollback tag `pre-orchestrator-2026-12-05` preserved.

**Baselines:** unchanged (no UI change in 608; publish-origin 603 PNGs stand).

**OPENs carried (new first):** (1) **Tester 609 re-proof** of D6 stamp gates. (2) Clock-skew margin (spec §6 OPEN-1) — fallback Option B only on skew-shaped evidence. (3) Pre-fix stuck rows heal by re-delete; legacy BlobHash-empty rows unchanged. (4) Set-stamp deep fix R6 (Rust+wire) still open. (5) Fixture residue wp7pub598/602/603 compose.yaml on p1/p2 (pre-fix rows; heals by re-delete post-fix, no rm). (6) iroh sidecar spin-wedge hunt still OPEN since 590. (7) Push/tag/image operator-gated.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF); dev peer `http://127.0.0.1:18080`.

**Done chain (telegraphic):** ... -> WP-7 PUBLISH-ORIGIN CLOSED (595-604) -> WP-7 D6 planner 605 + ADR 0060 draft 606 + operator accept -> **608 coder `572d7f5` local** (gates PASS per above, tester 609 owed). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Evidence:** `/tmp/wp7-evidence/d6-coder608/` (SUMMARY.txt + 01-19 logs + run608.py/state.json); planner `/tmp/wp7-evidence/d6-planner/`; prior `/tmp/wp7-evidence/publishorigin-scribe604/`.

**Next free session: 609** (tester re-proof; highest used label 608).
