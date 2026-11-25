---
date: 2026-11-25
session: 067
slug: known-stacks-from-state-dir
topics: [stacks, migrate, stopped, visibility]
---

## What shipped (ADR 0030)

- `GET /stacks` now merges daemon labels with on-disk state dirs
  (`mergeStateDirs` in internal/stacks/handler.go): dirs holding
  compose.yaml with no containers are synthetic 0/0 state rows.
  Dot-dirs (`.ferriage`, `.restore-*`) excluded; dirs without
  compose.yaml excluded; list name-sorted; daemon error stays 502.
- Preserve-stopped migration on a local target now sets the
  target-own stopped-by marker (.ferriage/stacks.json). Remote
  targets set their own via /stop.
- `deleteLocalState` now clears the real stacks.json entry
  (was: removed only stacks.json.tmp — marker leaked).

## Expensive learnings

- Invisible-stack proof: dev /stacks held big/migtest/tools/web
  dirs; GET /stacks listed only data/deploy/scripts. compose stop
  shows (containers remain); compose down / import-only is invisible
  on old binary.
- Side effect: synced dirs on every peer now appear as 0/0 rows
  (e.g. P1 9 rows, P2 9, P3 10, P4 9). Intended per "state is files";
  UI renders 0/0 as stopped and Start is offered for actionable rows.
- Live proof: created zz-stopped-mig on P1 (no containers) ->
  visible via mesh; P1->P2 copy+preserve job done, 0/0 on P2/P3/P4
  via sync, direct start via mesh proxy healthy 1/1. Proof dirs removed.
- Migrate API body is {items:[{stack,peer,origin}], target, settings}
  — not {stacks:[...]}. 400 "at least one stack is required" otherwise.
- DinD refresh is CGO_ENABLED=0 go build to .test-peers-bin +
  docker restart (bind-mount inode trap). Note: test-peers script
  seeds stacks per-peer but sync heals dirs to all peers.
- TestProgressTicksThrottled is timing-sensitive (31 vs <=30) under
  parallel load; passes solo. Known flake, not this change.
