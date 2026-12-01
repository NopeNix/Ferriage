---
date: 2026-12-01
session: 102
slug: mixed-bag-lifecycle
topics: [lifecycle, bulk, proxy, carrier, health-gate]
---

# Session 102 — mixed-bag lifecycle: stop lied, start 502'd

## What the operator found

Bulk-selecting a mixed bag (adopted + state, running +
stopped, incl. partial 1/2 and synthetic 0/0) and pressing
Start/Stop: some stacks silently did not change state and
no error was shown. Reproduction (API matrix, state
verified after each call) confirmed three distinct bugs:

| Case | Before | After fix |
|---|---|---|
| adopted/on (p18 bigdata) start/stop | 409 (ghost checkout) | works (dir restored) + 409 now names the missing dir |
| state/off (p8 svc8) start | 502 after 30s (change applied anyway) | 200 healthy |
| state/partial (p3 cache) start | 502 after 30s | 200 healthy |
| any stop w/ seed containers | 200 but still running | 200 and 0 running |

## Root causes

1. **Stop answered ok without stopping**: `docker compose
   stop` only stops containers it manages (`<svc>-1`).
   Hand-seeded/original containers of the same project
   survive, and the stack list counts them — so the row
   kept showing running while the UI said done.
2. **Start 502'd while succeeding**: two containers per
   service (seed + compose) → the health gate saw an
   exited duplicate as a sick service and waited the full
   120s; the proxy/carrier budget was 30s, so the caller
   got 502 *after* the far peer had already started.
3. **Ghost labels**: p18 `bigdata`'s labels point at
   `/stacks/bigdata`, deleted by seed cleanup — lifecycle
   409'd with a message that didn't say the checkout
   was missing.

## Fixes

- `deploy`: `up -d --remove-orphans`; `listHealth`
  collapses duplicates per service (newest wins);
  `stop`/`restart` also stop orphan project containers
  daemon-direct (`stopProjectRemainder`) — stopped now
  really means 0 running.
- `carrier`: `RoundTripBudget` (explicit budget) +
  stack-proxy mutation budget 65s → **180s** (covers the
  far peer's 120s health gate); sync/probes keep 30s.
- Adopted 409 names the missing checkout dir.
- UI: `isStopped` = live count only (the `stopped_by`
  marker put partial stacks in BOTH Start and Stop and
  badged running stacks as stopped); StackDetail badge
  only when 0 running.
- Fleet: restored `/stacks/bigdata/compose.yaml` on p18.

## Verification

- API matrix (6 stacks, every origin×on/off cell):
  **6/6 start → healthy, 6/6 stop → 0 running**.
- UI (live :8435): select-all → Start offered only for
  the stopped subset, Stop only for the running subset;
  bulk Start on all 24 → 44/51 running, no lifecycle
  error. (One UI bulk-Stop run was truncated by the dev
  peer container exiting mid-run — unrelated to this
  fix; the peer was restarted and the API stop matrix
  re-ran clean.)
- Layer 1 **6/0**; new `TestListHealthCollapsesDuplicatesPerService`
  (fake Engine socket).

## Notes / carry-overs

- Dev peer container binary is stale (image not rebuilt —
  Rust stage too slow to wait out in-session); test peers
  carry the new Go binary via `.test-peers-bin`. The dev
  peer's proxy change (RoundTripBudget, 180s budget) is
  **not live until the peer image is rebuilt**.
- Not pushed (release side stays operator-gated).

## Next session

1) #6 Defaults (needs operator decisions first);
2) #6b Notifications (needs operator decision);
3) #4 gap-check, #5.
