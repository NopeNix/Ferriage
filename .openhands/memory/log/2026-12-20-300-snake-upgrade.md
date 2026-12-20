---
date: 2026-12-20
session: 300
slug: snake-upgrade
topics: [snake-upgrade, fleet, rollback-artefact, identical-revive, transitive-frontier]
---

# 300 — Snake B/C/D upgrade close (fleet current 10/0; C2/C4/C3-frozen CLOSED-BY-SNAKEUPGRADE)

- Planner 297: spec `docs/work-packages/WP-7-snake-upgrade-spec.md` §0-5 (717 lines). Operator approved upgrade 2026-12-20 in PM chat after plain packet.
- Rollback archaeology CORRECTION (spec §1.4): old binary `680a00927722ef4f534ae4c5ec8b8674` was built from an uncommitted tree (stamp `7bb7655` + F1-retry5 code) so NO git commit rebuilds it byte-identical; exact bytes survive only via Step-0 extraction from the running process. PM's earlier packet wording "reversible by rebuilding the previous build" is corrected to saved-binary restore (functional fallback rebuild = `5922e4d`, not byte-identical).
- Coder 298: Step0 saved `.test-peers-bin/ferriage-peer-680a0092.rollback` (17535160 bytes, md5 `680a0092…`, sha256 `aaa70a78ee6cc6c8ae9afebec93bebecd1b208a4157f3031ddc7642fdb52acd6`, gitignored, NEVER commit); refresh-go (bindir peer now `c4f94eb24a772ddb1e562ade8f9b9d9b`, iroh `d47a0534…` unchanged); recreated sb/sc/sd chain order StartedAt `2026-12-20T10:29:43.310Z`/`10:30:49.317Z`/`10:31:54.860Z` (new Ids `233921d5`/`f50098fe`/`0790a83e`; was `0385e187`/`aa904891`/`6a4c1e81` @2026-12-18T11:40Z); snake-a control `1bcf0f8f` 10:29:23Z via refresh-go. No tracked repo changes.
- Tester 299 PASS §4.0-4.7: dev check 10 fresh/0 stale/0 unknown mesh 9/9 exit0 (PM reran agreed x2); §4.2 six polls 9/9 stable; §4.3 stacks equal all 10 + entries dev==direct + B/D own-view rows commit `c9cea9d` (was `7bb7655`), snake-ui healthz 200; §4.4 identical-revive live arm 10/10 present→absent→identical-revive present (origin+B deleted=false)→second-delete absent hold90 zero resurrections→B-put present 10/10 hashes `38fe9b5f…`==B→cleanup absent 0/10, probe occurrences 0.
- ONE documented tooling artifact (§4.4): script flag `44_3_origin_stamp_ge_restorePUT=False` is string-compare vs second-truncated PUT (stamp `2026-12-20T10:54:15.995423359Z` ≥ PUT `10:54:15Z` semantically), verbatim rows recorded — NOT hidden, tester verdict PASS stands.
- §4.5 Layer1 run1 `== Summary: 6 passed, 0 failed ==` exit0; §4.6 fence clean (only spec untracked) + partition demo PASS refusals; §4.7 rollback artefact+procedure proven, no rollback executed. Evidence `/tmp/wp7-evidence/snake-upgrade-{planner,coder,tester}/`.
- PM spots: rollback md5 re-verified, dev check 10/0/0 mesh 9/9 exit0 x2.
- Close 300: **Snake upgrade DONE — PASS**; spec citation STATUS 297-300. OPENs closed per spec §5: C2 snake-B/C/D identical-revive frozen OPEN, C4 transitive-frontier frozen-binary OPEN, C3 frozen-stale reporting state — all CLOSED-BY-SNAKEUPGRADE (with §4.4 tooling-artifact note verbatim). OPENs carried updated: snake-d routed timeout NOT hit in 299, stays open; preserved-old-mtime by design; publish D6 skew; sync_status honesty = next backlog item 3; error_kind; exit-code semantics; snapshot parity; merged-row damping; roster wording; walk-semaphore; UI version-skew; Save&Deploy dark accepted-as-is.
- This records commit is local only on `orchestrator-work`; no tag/release, `main` untouched. The `.rollback` binary is gitignored local-only, never committed.
- Next: 301 — planner specs sync_status honesty (no queued slice until then).
