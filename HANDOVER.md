# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-10, session 189 (**F3 recovery close —
tester 188 PASS, needs_visual_signoff**): PM chat f5aa5611 died
on 187-check wake ~00:31Z; recovery ran pending step only (no
F2 coder), then close.
Detail: `.openhands/memory/log/2026-12-10-189-f3-recovery-close.md`.

F3: 182 coder → 183 FAIL snake-d 404 → 184 retry1 → 185 FAIL
2-hop loop → 186 ERROR tree red → 187 cross-edge fix de2a19c8
→ 188 PASS abcd558c 08:19:50Z (PM-verified 08:22Z): harness ok,
Layer 1 6/0, stacks 4 distinct (a 02f8 18/b c765 18/c 386c
18/d eb04 19), B->D snake-d 200, depth-16 9/9, PNG bf793e64...
1920x937 153013B, fleet abcd558c/iroh d47a0534, 0 stale, 9/9.
Diff: meshread.go/test, cmd/peer/main.go; no web/, no wire
change, baselines untouched.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume (session 190):** (1) operator F3 visual sign-off on PNG
bf793e64cc4dbcd2abb6d342829a1ec1500d5d50ced12cd083c8013cffea3195
(`/tmp/wp7-evidence/F3-retry2/ui-migrate-dialog-after-1920.png`),
(2) F2-A coder per ADR-0051 D1(b)+D2 — gate approved
(operator full-go 2026-12-09), (3) F10-F13, (4) F1/F4/F5/F6.
DG-37 vault job: restic password file 0600 at
~/.config/ferriage/restic-password (outside repo) — move to
vault; never print/store password.

Frozen: tester 188 `/tmp/wp7-evidence/F3-retry2/`; rollback tag
`pre-orchestrator-2026-12-05` @ `5587a80`; specs
`docs/work-packages/WP-7-{f2-adr-spec,f10-f13-slice-specs,
f1-f4-f5-f6-slice-specs,f3-dg37-plan}.md`; ADR
`docs/decisions/0051-migrate-validate-next-hop.md`.

Fleet now: peer abcd558c / iroh d47a0534, 0 stale, 9/9. No
tag/release/push; `main` untouched.

**Next free session: 190.**

**Previous:** session 175 (**push executed 7054c93, WP-7
closed, F2 ADR deferred**):
`.openhands/memory/log/2026-12-09-175-push-wrap.md`.
