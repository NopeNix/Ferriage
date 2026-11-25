---
date: 2026-11-25
session: 068
slug: known-stack-detail
topics: [stacks, detail, stopped]
---

## Done

- Shared `state.IsKnownStack` (ADR 0030 amended): services +
  stats answer [] for known-but-container-less stacks
  (was 404); logs/exec/console say "is stopped";
  UI ServicesTable/StatsPanel stopped wording, no polling.
- Unit tests: state IsKnownStack, services, stats, logs
  wording, web ServicesTable + StatsPanel. Layer 1 6/0.
- Live DinD + browser proof on :8435 (wip-068): zz68
  0/0 detail clean, proxy [] verified, cleaned up.

## State

- DinD P1-P4 + dev peer/UI on session-068 build.
- Nothing pushed. Baselines from 060 still pending sign-off.

## Next

- ROADMAP 5.2 #6 Settings -> Defaults (unchanged).
- Watch: same "known vs daemon" class of bug in future
  handlers — always ask IsKnownStack.
