---
date: 2026-11-23
session: 059
slug: stack-lifecycle-state
topics: [stackdetail, lifecycle, stopped-state, full-height, ui]
---

## Learnings (expensive to rediscover)

- **The recovery pattern for a dead session**: the work sat
  uncommitted while the *live* stack was already rebuilt. Order of
  operations that works: (1) confirm HANDOVER/memory state,
  (2) `git status` to see what's dirty vs HEAD, (3) probe the *live*
  peer's `/openapi.json` paths to learn which binary is actually
  running, (4) probe the live UI, (5) `scripts/test.sh --fast`,
  (6) commit, (7) redeploy via the §10 command, (8) round-trip the
  endpoints live, (9) PNG before/after. The running binary can be
  *newer* than HEAD — the deploy happened, only the commit didn't.
- **`h-full` and `flex-1` conflict** on the same element: `h-full`
  sizes to parent content-box, `flex-1` to flex free space; together
  the flex-basis wins inconsistently. For a fill chain, use
  `min-h-0 flex-1 flex-col` only, and give the *content* element
  `min-h-0 flex-1 overflow-auto` (one scroll owner, not two).
  `TabsContent` needs `mt-0` + `min-h-0` or it keeps its margin/
  content height and breaks the stretch.
- **Monaco height prop**: `height="100%"` only resolves if the
  wrapper has a definite height — the wrapper needs
  `min-h-0 flex-1` inside a flex column, else 100% collapses to
  content height (0 for an empty editor).
- **Screenshot vs DOM contradiction**: a screenshot showed the card
  ending mid-page while `getBoundingClientRect` said bottom=733/757.
  Both were true — the screenshot caught the page before the
  `useLiveTopic` refetch repainted (the "exited" row was stale).
  Lesson: take the PNG *after* the refs probe, not in parallel, and
  when they disagree, re-capture both sequentially. Never argue with
  pixels (AGENTS.md §2) — but pixels can be mid-tick stale; the DOM
  rect + pixel-scan (PIL center-column for the border line) settles
  it. PNG diff at the project's 2% threshold was the decider.
- **Marker-clear race**: `POST /start` returned 200 but the marker
  read still showed the old timestamp on the *first* GET; the file
  write landed a breath later. `SetStopped(name, zero)` runs after
  the deploy completes — a client that checks immediately can see
  the stale value. Not a bug; note the ordering if a probe fails.
  A GET right after start may need one refetch (the UI's 5s live
  interval covers it).
- **CDP screenshot tooling**: the Playwright MCP browser is
  sandbox-dead here (no userns). Use
  `/opt/google/chrome/chrome --headless=new --no-sandbox
  --remote-debugging-port=PORT --user-data-dir=/tmp/profile` +
  `node scripts/cdp-shot.mjs PORT URL OUT`. Fresh `--user-data-dir`
  per run — the shared profile accumulates dead targets and hangs
  CDP sessions (a `measure.mjs` looped forever on it).
- **DinD test peers from a dead session**: `.test-peers-bin/ferriage-peer`
  was 18:08 while the dev image was 18:44 — refresh is
  `scripts/test-peers.sh --stop`, `docker cp` from a created
  (not run) image container, then `scripts/test-peers.sh` (the script
  itself re-seeds + re-registers mesh config).
