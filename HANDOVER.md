# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-10, session 199 (**F2-A re-slice PASS,
F3 visual approved**): tester 198 VERDICT PASS, DG-11 done
8/8, DG-13/Gate1/Gate2 PASS, Layer 1 6/0. Scribe close only.
Detail: `.openhands/memory/log/2026-12-10-199-f2a-reslice-close.md`.

F2-A re-slice: 191/193/195 FAIL chain → planner 196
re-slice approval (operator 2026-12-10, spec
`docs/work-packages/WP-7-f2a-routed-source-reslice.md`) →
197 coder coordinator-push-buffered (9 product files:
cmd/peer/main.go, internal/meshread/{meshread,
nexthopstream_test}.go, internal/migrate/{carrier_client,
f2_validate_routed_test,handler,migrate,orchestrate,peer}.go)
→ 198 PASS: DG-11 job 72c31c0542c7fc2a1de87623 done 8/8
sha eefad4c0a2cd77146580c81a753ece199d5b29c280cf6efd34de02aff7693e97,
DG-13 PASS, Gate1/2 PASS Layer 1 6/0, fleet peer
86f195019d5d9b9b71fb281d40ba0e09 / iroh
d47a05341e8ee0d3f9ad00b53e186ee9, 0 stale, 9/9.
Evidence `/tmp/wp7-evidence/F2-A-reslice/`.

F3: visual sign-off APPROVED by operator 2026-12-10 (dialog
looks right, PNG bf793e64cc4dbcd2abb6d342829a1ec1500d5d50ced12cd083c8013cffea3195
`/tmp/wp7-evidence/F3-retry2/ui-migrate-dialog-after-1920.png`).
F3 closed, no baseline minted.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume (session 200):** coder F2-B per ADR-0051 D3.
Then F2-C, F4/F10/F6, F14 backlog. DG-37 vault job still
open: restic password file 0600 at
~/.config/ferriage/restic-password (outside repo) — move to
vault; never print/store password.

Frozen: tester 198 `/tmp/wp7-evidence/F2-A-reslice/`;
rollback tag `pre-orchestrator-2026-12-05` @ `5587a80`;
specs `docs/work-packages/WP-7-{f2-adr-spec,f10-f13-slice-specs,
f1-f4-f5-f6-slice-specs,f3-dg37-plan,f2a-routed-source-reslice}.md`;
ADR `docs/decisions/0051-migrate-validate-next-hop.md`.

Fleet now: peer 86f19501 / iroh d47a0534, 0 stale, 9/9. No
tag/release/push; `main` untouched.

**Next free session: 200.**

**Previous:** session 189 (**F3 recovery close, tester 188
PASS needs_visual_signoff**):
`.openhands/memory/log/2026-12-10-189-f3-recovery-close.md`.
