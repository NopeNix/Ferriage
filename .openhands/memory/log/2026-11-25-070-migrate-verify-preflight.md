---
date: 2026-11-25
session: 070
slug: migrate-verify-preflight
topics: [migrate, verify, pull, preflight, adr-0031, dind]
---

## ADR 0031 verify preflight (built)

Dead `PullImages` is live now: `verify-render`
(`config --format json`) + `verify-pull`
(`compose pull`) on the target after import, before
start, both default ON, failure fails stack + blocks
cleanup via `remove_source_only_if_healthy`. New
routes `POST /stacks/{name}/render|pull` (409/404/200/
502 discipline via `stackCompose`), mesh-proxy twins,
`PeerClient.Render/Pull` LongTimeout.

## Lessons

- **The orchestrator IS the reporting peer.** Upgrading
  DinD test peers alone does nothing — the first live
  attempt ran on the stale dev peer (:18080 wip-068)
  and silently produced a "done" migration with zero
  verify steps. Rebuild the dev stack FIRST, then run
  the proof. Binary skew in the mesh is a real
  hazard; only import-merge has a version preflight.
- **Failed migration leaves the target import in
  place** (by design — source cleanup is what's
  gated). Retry hits name-conflict → skipped. For
  re-tests you must delete the target state dir
  yourself (`rm -rf` in the DinD container).
- `verify_render` is **optional** in the generated
  TS types (not in openapi `required`) — same
  precedent as `overwrite_volumes`. The drift test
  only checks property sets, so this is free.
- DinD containers have no `curl` — `wget -qO-` works.
  Chrome CDP: `cdp-interact.mjs` positional args are
  `<port> <url> <out.png> <waitText> <expr...>` —
  the row-click + tab-click pattern lives in the
  handover.
- Layer 1 6/0 (twice), web 166, gen:check green,
  live proof both fail modes + success, dev stack
  at `wip-069` on :8435.
