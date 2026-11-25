---
date: 2026-11-25
session: 067
slug: known-stacks-from-state-dir
topics: [stacks, migrate, stopped]
---

## Done

- ADR 0030: GET /stacks + LocalStacks merge on-disk state dirs
  (synthetic 0/0 state rows) with daemon labels. Stopped/down/
  import-only stacks are now known everywhere, matching
  "state is files".
- Preserve-stopped local-target marker + deleteLocalState
  real marker clear.
- Tests: stacks merge test (incl. .ferriage/.restore/empty-dir
  exclusion), migrate preserve-stopped marker test,
  deleteLocalState marker test. scripts/test.sh --fast 6/0.
- Live DinD proof: zz-stopped-mig P1->P2 copy+preserve done,
  0/0 visible on all peers, proxy start healthy 1/1. Cleaned up.

## State

- DinD P1-P4 on session-067 binary (CGO static). Dev peer still
  on session-065 image — redeploy pending below.
- Nothing pushed. Baselines from 060 still pending sign-off.

## Next

- ROADMAP 5.2 #6 Settings -> Defaults (unchanged).
- Watch: 0/0 synced rows in UI — confirm operator likes the
  "known stacks" density (4 smoke dirs per peer appear).
