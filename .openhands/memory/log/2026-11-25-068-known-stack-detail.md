---
date: 2026-11-25
session: 068
slug: known-stack-detail
topics: [stacks, detail, stopped, known-stack]
---

## What shipped (ADR 0030 amended)

- `state.IsKnownStack(stateDir, name)` is now THE single
  "known stack" definition (non-dot dir + compose.yaml),
  asked by mergeStateDirs, services, stats, logs/exec/console.
  One definition, no drift.
- GET /stacks/{name}/services + /stats answer [] for a
  known stack with no containers (was 404 — StackDetail
  red-errored on every stopped stack, e.g. P4 web after a
  copy/remove). Unknown stack still 404s.
  Inspect/per-service actions keep 404 on the service.
- logs/exec/console resolveKnown: known stack -> 'stack "X"
  is stopped (no containers)'; ghost -> service-not-found.
- UI: ServicesTable/StatsPanel get containerCount from the
  row; 0 renders honest stopped wording, StatsPanel stops
  polling (was "Collecting stats..." forever).

## Expensive learnings

- Inode trap (again): `go build -o .test-peers-bin/...` +
  `docker restart` is required — replacing the bind-mounted
  file alone leaves the running process on the old inode.
  First live check after restart still 404'd because the
  DEV peer (not DinD) was serving :18080 — restart order:
  DinD peers first, then dev stack build+up.
- Operator's P4 "copy" was actually DELETE remove (audit
  shows remove web 200) — the stack dir + tombstone are
  gone by design; that's why mesh had no web row. Not a bug.
- Stale CDP profile hangs: fresh --user-data-dir per run.
  cdp-interact clicks a row via eval (last-child click)
  to screenshot detail panels.

## Live proof

- zz68 container-less on P1: /services [] /stats [] via
  direct + mesh proxy; ghost stays 404; logs stopped wording.
- Browser: zz68 0/0 on test-p4 row opens clean detail with
  Start/Deploy/Export — no services/stats errors. Cleaned up.
- scripts/test.sh --fast 6/0.
