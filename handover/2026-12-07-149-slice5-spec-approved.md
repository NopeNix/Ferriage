---
date: 2026-12-07
session: 149
slug: slice5-spec-approved
topics: [mesh, s4-partition-heal, orchestrator, spec-v2, handoff]
---

# Session 149 — WP-6 Slice 5 spec v2 APPROVED (coder pending handoff)

Dev host only. Branch `orchestrator-work` HEAD `d4f3c59` at start.
Scribe-only session: no product code touched, no container
restart/rebuild, no push/tag/release. Planning + operator
approval consumed session 149; **no Slice 5 coder spawned**.
Single local commit: spec (AS-IS) + `STATUS.md` + `HANDOVER.md`
+ memory row/log + this detail file.

## Approval record

- Operator APPROVED spec v2 at **22:42Z 2026-12-07** in the PM
  chat, verbatim: *"already approved ... wrap it up here our
  context is full next session is going to take over"*.
- Spec file: `docs/work-packages/WP-6-slice-5-s4-partition-heal.md`
  (spec v2, REVISED), committed AS-IS in this commit.
- Slice 4 closed at session 148 (commit `d4f3c59`, tester PASS).

## v1 rejection + v2 redesign summary

- **v1 rejected:** cut the B↔C link on the live snake a–d
  fleet (live-snake partition experiment). Operator rejected
  the snake-cut design.
- **v2 redesign (approved):** harness-first + test-fleet
  confirmation, snake frozen/read-only:
  - **5a (coder first):** harness tests — new intersection
    test in `internal/sync/mesh_test.go` (two-sided split +
    origin delete on far side while cut in force, then heal;
    intersection of `TestThreePeerPartitionHeals` and
    `TestThreePeerDeletePropagatesToAll`), test-only changes.
  - **5b (tester, operator-gated window):** test-fleet p1–p5
    confirmation run — re-pin subset via new
    `scripts/test-partition.sh` (mirrors
    `scripts/test-peers.sh:wire_mesh`, fails closed on any
    `ferriage-snake-*` / `deploy-peer-*` name), writes on
    both sides, heal, converge check. **Needs separate
    operator confirm before tester runs it.**
  - Snake a–d is a **read-only witness at most** (frozen
    input, one depth-16 walk spot-check after any fix).
    The snake-cut gate from v1 is removed and recorded as
    rejected-by-operator; the v1 cut helper
    (`scripts/snake-partition.sh`) is not to be written.
  - 5b is waivable only on published grounds; never waived
    by running it on the snake instead.

## Resume instructions (fresh PM, session 150)

1. Spawn the Slice 5 coder per approved spec v2 —
   **5a harness tests first**, snake untouched.
2. Pattern per `.agents/orchestrator.md` (planner → coder
   → tester → scribe); timers scaled to task, and the
   pm-watch flag does NOT wake the PM — only timer/user
   message does.
3. Server `max_iterations` default 500 — **never override
   to 60** (caused 2 coder deaths in session 148).
4. 5b test-fleet window needs separate operator confirm
   before tester runs it; coder does not touch the snake.

## Carry-overs (open, not blocking Slice 5 start)

1. **P6 follow-up:** `/peer/mesh/stacks` fan-out to B/C/D
   stays an honest unreachable row (direct carrier dial,
   `ip_addrs` absent) — Slice 4 open item, spec § Scope
   fence (Q6).
2. **Via logging:** per-hop `Via` header values are not
   logged in production `meshread` (test-only visibility).
3. **Flaky tests:** `internal/sync
   TestPublishWithTracker_RejoinsPeriodically` known-flaky
   (Layer 1 5/1 at session 148, passes on re-run); if the
   pre-commit hook hits it, re-run once, never bypass hooks.
4. **Snake A GOMEMLIMIT gap** (spec § Known OPEN).
5. **B/C/D `ip_addrs=[]`** (Slice 3 root cause context:
   connect timeouts, STREAM_TIMEOUT never fired).
6. Cargo has no host toolchain — Rust checks run via
   `rust:1.91-alpine` container.
