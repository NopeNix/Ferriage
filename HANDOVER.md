# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-20, session 316 exit-code close (**exit-code semantics DONE — PASS; error_kind done (309-312); refresh-snake fold done (305-308); sync_status honesty done (301-304); snake upgrade done (297-300); WS race fix done (292-296); next free 317**). Local commits only on `orchestrator-work`; push local-only ahead 7 after this commit, no tag/release, `main` untouched.

**Next session: 317 planner — snapshot export wording parity (carried OPEN, next slice per STATUS 316).**

**Done list:** D1-D4 + C1-C6 COMPLETE (259-290); WS race 292-296 DONE; snake B/C/D upgrade 297-300 DONE; sync_status honesty 301-304 DONE; refresh-snake fold 305-308 DONE; error_kind classification 309-312 DONE; exit-code semantics 313-316 DONE (spec `WP-7-exit-code-spec.md` §0-5, 631 lines, frozen as-is; `check()` exits 1 iff stale/unknown/healthz NOT UP/docker absent, mesh prints-only, refresh arms return fold_rc alone).

**Proof (telegraphic):** Planner 313: rule §2.1 + caller inventory §1.3 zero rc dependence outside scripts/dev; C3 hand-off discharged. Coder 314: scripts/dev ONLY +16/-7, output lines byte-identical, `bash -n` OK. Tester 315 **PASS** §4.0-4.6 run1-no-rerun: healthy EXIT=0 (bindir `32dae3e7…`); unknown arm (stop test-p3) 9fresh/1unknown EXIT=1; refresh-go p3-down EXIT=0 (fallback recorded: restart_fleet healed p3 before closing check, non-fold-failure diff-proven + 4.2 standalone); restore EXIT=0; stale arm ADAPTED (rename-stage estate `ae58`, recreate ONLY sb) 9fresh/1stale EXIT=1 mesh9/9, heal EXIT=0 final 10/0 EXIT=0; Layer1 `== Summary: 6 passed, 0 failed ==`.

**Closed OPENs:** exit-code semantics **CLOSED-BY-EXITCODE** (313-316, spec §5; mesh-not-gating + historical "exit 0" proof lines note); error_kind CLOSED-BY-ERRORKIND (309-312); refresh-snake fold CLOSED-BY-FOLD (305-308); sync_status CLOSED-BY-SYNCSTATUS (301-304); WS-race/C1-C4 CLOSED-BY-WSRACE (292-296); C2/C4/C3-frozen CLOSED-BY-SNAKEUPGRADE (297-300).

**Fleet / estate:** PM spots healthy check EXIT:0 10/0 mesh9/9 (bindir `32dae3e73a265a2986ab295952b4abac`); estate FIVE rollback artefacts in `.test-peers-bin/ferriage-peer-<md5>.rollback` (gitignored, NEVER commit): `680a0092…` first (prefix-name, intact md5-verified), `c4f94eb2…`, `1c5278e4…`, `ae58ab95…`, `2be1b666…` (full-md5). **Note: `dev check` now exits 1 on stale/unknown — PM gates must read EXIT, not just output.**

**OPENs carried (STATUS 316):** snapshot export wording parity (NEXT 317 planner), join_test -race pre-existing, gen:check skew, snake-d routed timeout (not hit 299/307/311/315), preserved-old-mtime by design, D6 skew, merged-row damping, roster wording, walk-semaphore, UI version-skew, Save&Deploy visual accepted, dev-check frozen-annotation cleanup candidate, mesh-gating future candidate (spec §2.2.1, settle-aware design if ever).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Push local-only ahead 7 after this commit, no tag/release, `main` untouched.

**Next free session: 317** (snapshot export wording parity planner first).
