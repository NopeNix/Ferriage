# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-20, session 300 snake upgrade close (**Snake upgrade DONE — PASS; WS race fix done (296); next free 301, no queued slice**). Local commits only on `orchestrator-work`; no tag/release, `main` untouched.

**Next session: backlog item 3 — sync_status honesty (planner 301 specs it first; no queued slice until then). WS race fix done (296); snake B/C/D upgrade DONE (297-300, operator approved 2026-12-20 after plain packet).**

**Current state — snake upgrade DONE:** fleet current; D1-D4 + C1-C6 COMPLETE (259-290); WS race 292-296 DONE; snake upgrade 297-300 DONE (spec `WP-7-snake-upgrade-spec.md` §0-5). **Rollback correction (spec §1.4):** old binary `680a0092…` was built from an uncommitted tree (stamp `7bb7655` + F1-retry5 code) so NO git commit rebuilds it byte-identical; exact bytes survive only via Step-0 extraction from the running process — PM's earlier packet wording "reversible by rebuilding the previous build" is corrected to saved-binary restore (functional fallback rebuild = `5922e4d`, not byte-identical).

**Proof (telegraphic):** Tester 299 PASS §4.0-4.7: dev check 10 fresh/0 stale/0 unknown mesh 9/9 exit0 (PM reran agreed x2); §4.2 six polls 9/9; §4.3 stacks equal all 10 + B/D own-view commit `c9cea9d` (was `7bb7655`); §4.4 identical-revive 10/10 present→absent→revive→second-delete absent hold90 zero resurrections→B-put `38fe9b5f…`==B→cleanup 0/10 (tooling artifact `44_3_origin_stamp_ge_restorePUT=False` string-vs-truncated-PUT, verbatim, not hidden); §4.5 Layer1 run1 `== Summary: 6 passed, 0 failed ==` exit0; §4.6 fence clean + partition demo PASS; §4.7 rollback proven, none executed. Coder 298: sb/sc/sd recreated chain order (`233921d5`/`f50098fe`/`0790a83e` @2026-12-20T10:29:43Z/10:30:49Z/10:31:54Z). Evidence `/tmp/wp7-evidence/snake-upgrade-{planner,coder,tester}/`.

**Closed OPENs (per spec §5):** C2 snake-B/C/D identical-revive frozen OPEN; C4 transitive-frontier frozen-binary OPEN; C3 frozen-stale reporting state — all CLOSED-BY-SNAKEUPGRADE with 299 evidence (incl §4.4 tooling-artifact note verbatim). WS-race/C1-C4 waiver debt CLOSED-BY-WSRACE (296).

**OPENs carried (WS race + snake-frozen items REMOVED):** sync_status honesty (next backlog item 3); error_kind classification; exit-code semantics; snapshot wording parity; snake-d routed-hop intermittent timeout (NOT hit in 299, stays open); preserved-old-mtime fail-safe (by design); publish D6 skew unmeasured; merged-row damping; session-256 roster wording; walk-semaphore degrade; UI version-skew display; Save & Deploy dark-when-disabled minor visual (accepted as-is in C5).

**Fleet note:** dev check 10 fresh/0 stale/0 unknown mesh 9/9; bindir peer `c4f94eb2…` iroh `d47a0534…`; fleet commit stamp `c9cea9d`; rollback artefact `.test-peers-bin/ferriage-peer-680a0092.rollback` (17535160B md5 `680a0092…` sha256 `aaa70a78…`, gitignored local only — NEVER commit).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Push state: local commits only (`orchestrator-work` ahead of origin by local session commits); no tag/release; `main` untouched.

**Next free session: 301** (no queued slice until planner 301 specs sync_status honesty).
