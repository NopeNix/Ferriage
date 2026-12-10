---
date: 2026-12-10
session: 189
slug: f3-recovery-close
topics: [mesh, f3, recovery, closeout]
---

# F3 recovery closeout — session 189 (scribe)

Recovery only. Failed OWUI PM chat f5aa5611 'F2 ADR Spec Planner'
(empty final assistant reply, died on 187-check wake 2026-12-10
~00:31Z). Recovery ran its pending step only, then closes. No F2
coder spawned in recovery.

## Chain 176-188 (PM-verified, verbatim)

- 176 F2 spec planner 59b0f964 finished
- 177 F10-F13 24a10f20
- 178 F1/F4/F5/F6 8c7814ca
- 179 F3/DG-37 plan 6da82a99
- 180 ADR-0051 e5eb2527 accepted, operator full-go 2026-12-09,
  D1(b) D2 stack-proxy D3 per-hop watchdog D4(b)+(c) Go-only
  no wire change
- 181 DG-37 tester e4e0eb8e PASS
- 182 F3 coder e05a85d8
- 183 tester 47519849 FAIL (snake-d 404)
- 184 coder bc449089 retry1
- 185 tester 64e8eaf0 FAIL (2-hop loop)
- 186 coder f54bd383 ERROR empty output, tree red
- 187 coder de2a19c8 finished (cross-edge fix, kept/completed
  186 diff)
- 188 tester 4d250d2e finished 2026-12-10T08:19:50Z PASS
  (PM-verified at 08:22Z)

## Coder 187 diff

internal/meshread/meshread.go,
internal/meshread/meshread_test.go, cmd/peer/main.go,
.openhands/memory/MEMORY.md,
.openhands/memory/log/2026-12-10-187-f3-crossedge-fix.md.
No web/, no wire change. PM spot: go test -count=1
./internal/meshread/ ok 1.062s pre-tester, ok 1.090s post-tester.

## Tester 188 PASS evidence

- harness go test meshread+migrate ok
- Layer 1 scripts/test.sh --fast 6/0
- Tier-1 refresh-go peer 19a1a0ce -> abcd558c; snake restart
  needed (refresh-go only restarts test+dev, per retry1
  precedent, pre-restart 502 recorded)
- stacks payload: 4 distinct lists — snake-a 02f8 18,
  snake-b c765 18, snake-c 386c 18, snake-d eb04 19
- B->D 200 snake-d, B->C snake-c, C->D snake-d
- depth-16 9/9, /peer/mesh 200
- PM independent verify 08:22Z:
  /tmp/wp7-evidence/F3-retry2/ui-migrate-dialog-after-1920.png
  sha256 bf793e64cc4dbcd2abb6d342829a1ec1500d5d50ced12cd083c8013cffea3195,
  1920x937 RGB, 153013B
- scripts/dev check peer abcd558c iroh d47a0534, 0 stale,
  9/9 reachable
- git status: exactly 3 product M + MEMORY M + 2 memory logs
  (184, 187) + 5 docs (WP-7-f2-adr-spec, WP-7-f10-f13,
  WP-7-f1-f4-f5-f6, WP-7-f3-dg37-plan, decisions/0051),
  no web/; baselines untouched (latest Dec 7)

Host at verify: load 3.81, max peer 182MiB, nothing killed.
Fleet now: peer abcd558c / iroh d47a0534, 0 stale, 9/9.

## Status

- F3 slice: needs_visual_signoff — operator must eyeball
  after-PNG, no auto-close, no signed MigrateDialog baseline
  minted.
- DG-37: PASS (181). Restic password file 0600 at
  ~/.config/ferriage/restic-password (outside repo) —
  operator morning job: move to vault. Never print/store
  password.

## Next

Session 190: (1) operator F3 visual sign-off on PNG
bf793e64..., (2) F2-A coder per ADR-0051 D1(b)+D2 — gate
already approved, (3) F10-F13, (4) F1/F4/F5/F6, DG-37 vault
job.
