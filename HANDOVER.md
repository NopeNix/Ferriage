# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-20, session 322 snapshot-parity close (**snapshot parity DONE — PASS + operator visual sign-off ACCEPTED 2026-12-20, renewed after visibility retry; exit-code done (313-316); error_kind done (309-312); refresh-snake fold done (305-308); sync_status honesty done (301-304); snake upgrade done (297-300); WS race fix done (292-296); next free 323, no queued slice**). Local commits only on `orchestrator-work`; push local-only ahead 8 after this commit — **PUSH PENDING OPERATOR DECISION** (do not push); no tag/release, `main` untouched.

**Next session: 323 — no auto-queued slice (BACKLOG COMPLETE).** PM presents backlog/push packet to operator.

**Done list:** D1-D4 + C1-C6 COMPLETE (259-290); WS race 292-296 DONE; snake B/C/D upgrade 297-300 DONE; sync_status honesty 301-304 DONE; refresh-snake fold 305-308 DONE; error_kind classification 309-312 DONE; exit-code semantics 313-316 DONE; snapshot parity 317-322 DONE (spec `WP-7-snapshot-parity-spec.md` §0-5, 538 lines, frozen as-is; adopted export: (b)/(c) 404→409 aligned to documented OpenAPI contract, (b2) 404→200 via four-channel read, ghost 404 byte-identical; UI amber warning box after operator feedback).

**Proof (telegraphic):** Planner 317: false-ghost 404 classes (b)/(b2)/(c) vs (d) ghost; OpenAPI already documents 409 (`openapi.go:593`) + ADR 0045 → PM ruling NO ADR. Coder 318: `adopt.ReadLabelledCompose` four-channel helper (`labelled.go` NEW, 64MiB cap) + handler three honest outcomes + `conflict()` ctor; PM spots api/svc16 409 verbatim, ghost 404, costs 200. Tester 319 **PASS** §4: Layer1 `== Summary: 6 passed, 0 failed ==` run1, per-class live table, PNGs `wp7-before-api-export-1920.png` sha `ee4cccc1…` (red raw 404, stated CDP free-intercept deviation), `wp7-after…` sha `4caac333…`; **sign-off WITHHELD** (muted paragraph not visible). Coder-retry 320: `IoUnavailableAlert` amber box (`border-amber-500/50 bg-amber-500/10`) + AlertTriangle + `role="alert"` both rails, backend byte-identical, vitest 11/11 PASS. Tester-retry 321 **PASS**: wide PNG sha `f4bc3dad…`, 1280-tabs sha `79ef6801…`, red ghost intact, Layer1 run1 6/0, fence exact, backend hashes == coder. **Operator visual sign-off GRANTED 2026-12-20** in PM chat after re-look on 321 PNGs (ask_user "Looks good, sign off"; first attempt timed out unanswered ~15:22Z, re-asked at operator request "ask again" → granted).

**Closed OPENs:** snapshot parity **CLOSED-BY-SNAPSHOTPARITY** (317-322, spec §5); exit-code CLOSED-BY-EXITCODE (313-316); error_kind CLOSED-BY-ERRORKIND (309-312); refresh-snake fold CLOSED-BY-FOLD (305-308); sync_status CLOSED-BY-SYNCSTATUS (301-304); WS-race/C1-C4 CLOSED-BY-WSRACE (292-296); C2/C4/C3-frozen CLOSED-BY-SNAKEUPGRADE (297-300).

**Fleet / estate:** Tester 321 final dev check: `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `c0be4253922f05fe9b26bb2559a29532` (2be1b666-era rolled); PM spots dev check EXIT:0 10/0 mesh9/9, svc16 409. Estate FIVE rollback artefacts unchanged incl `680a` intact (gitignored, NEVER commit). **Note: `dev check` exits 1 on stale/unknown — PM gates must read EXIT.**

**OPENs carried (STATUS 322):** join_test `-race` pre-existing, gen:check skew, snake-d routed timeout (not hit 299/307/311/315/319/321), preserved-old-mtime by design, D6 skew, merged-row damping, roster wording, walk-semaphore, UI version-skew, Save&Deploy visual accepted-as-is (C5), dev-check frozen-annotation cleanup candidate, mesh-gating future candidate (exit-code §2.2.1), `handler.go:228` v1/v2 comment mismatch candidate (spec §3 recorded, not fixed).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**BACKLOG COMPLETE:** 291-order items 1-6 + STATUS-304 priority fold all done (292-322); no auto-queued slice remains. Push local-only ahead 8 after this commit — PUSH PENDING OPERATOR DECISION; no tag/release, `main` untouched.

**Next free session: 323** (no queued slice).
