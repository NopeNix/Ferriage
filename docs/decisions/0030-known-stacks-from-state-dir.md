---
status: accepted
date: 2026-11-25
---

# 0030 — Known stacks from the state dir (merge in GET /stacks)

## Context

`GET /stacks` listed only Docker-labelled containers.
A stack whose containers are gone — `compose down`,
never deployed, or restored/import-only after a
preserve-stopped migration (ADR 0025) — vanished
from the UI and was undeployable, even though its
compose.yaml on disk is Ferriage's source of truth.
Live proof: dev/DinD peers held `big`, `migtest`,
`tools`, `web` dirs that never appeared in
`GET /stacks` / `GET /peer/mesh/stacks`.

## Decision

- `GET /stacks` (and `LocalStacks`, the mesh self
  row) merges the daemon list with the on-disk
  state dirs. A dir holding `compose.yaml` with no
  daemon row is a synthetic row: `origin=state`,
  `running_count=0`, `container_count=0`,
  `services=[]`, `compose_file`/`working_dir` under
  the state dir, `stopped_by` overlay when marked.
- `.ferriage`, `.restore-*` and any dot-prefixed
  dir, plus dirs without `compose.yaml`, are never
  stacks. The merged list is name-sorted.
- Daemon errors stay 502: without a daemon the
  counts would be lies.
- Migration preserve-stopped, local target only:
  carry the stopped-by marker onto the target
  (best-effort, peer-local, never synced). Remote
  targets set their own marker via `/stop`.
- `deleteLocalState` clears the stack's
  `stacks.json` entry (the old code removed only
  `stacks.json.tmp` and leaked the marker).

## Consequences

- Seeded/synced-but-never-deployed dirs now appear
  (e.g. every mesh peer's synced copy) as 0/0 state
  rows. That is the intended "state is files" truth;
  the UI already renders 0/0 as stopped/degraded and
  offers Start for actionable rows.
- `FindStack` (migration source resolve + target
  conflict) reads `GET /stacks`, so it now sees
  container-less stacks on both sides.
