---
date: 2026-12-01
session: 102
slug: mixed-bag-lifecycle
topics: [lifecycle, bulk, proxy, carrier, health-gate]
---

# Mixed-bag bulk start/stop: stop lied, start 502'd (102)

- Operator played with a mixed bag (adopted/state × on/off,
  incl. partial 1/2 and synthetic 0/0) and found start/stop
  sometimes "did nothing" with no error. Reproduced against
  6 stacks via the mesh proxy with state verification.
- **Root causes (all three real):**
  1. **Stop lied**: `compose stop` only touches compose-managed
     containers (`<svc>-1`); seeded/hand-created containers of
     the same project survive — and the stack list counts them,
     so "stopped" answers 200 while running stays >0.
  2. **Start 502'd late**: duplicate containers per service
     (seed + compose) poisoned the health gate (an exited dup
     reads as a sick service → full 120s timeout). The proxy's
     carrier budget was 30s, so the caller saw 502 *after* the
     far peer had already run `up -d` — a failure for a change
     that went through.
  3. **Ghost adopted stack** (p18 `bigdata`): labels point at
     `/stacks/bigdata`, whose state dir no longer exists —
     honest 409, but indistinguishable from "action broken".
- **Fixes:**
  - `up -d --remove-orphans` (project converges to the compose
    model); health gate collapses duplicates per service
    (newest wins — `listHealth` dedupe, unit-tested with a
    fake Engine socket).
  - `stop`/`restart` also stop orphan project containers
    daemon-direct (`stopProjectRemainder`), so stopped = 0/0.
  - Carrier `RoundTripBudget` + stack-proxy mutation budget
    65s→**180s** (covers the 120s gate); probes/sync keep 30s.
  - Adopted 409 now **names the missing checkout dir**.
  - UI: `isStopped` = live count only (the `stopped_by` marker
    alone put partial stacks in BOTH Start and Stop subsets,
    and badged running stacks as stopped); StackDetail badge
    only when 0 running.
  - Fleet artifact: restored `/stacks/bigdata/compose.yaml`
    on p18 (was deleted by seed cleanup).
- **Verified**: API matrix 6/6 start + 6/6 stop converge;
  UI bulk Start on all 24 → 44/51 running, no lifecyle
  error; layer 1 6/0; live :8435 screenshot. Note: one UI
  bulk-Stop run was truncated by the dev peer container
  exiting mid-run (unrelated to this fix; it restarted and
  the API matrix re-ran clean).
