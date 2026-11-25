---
date: 2026-11-25
session: 072
slug: mesh-expand-post
topics: [mesh, wire, adr, perf]
---

# Session 072 — Mesh expand moves to POST with known-set (ADR 0033)

## Done

- **Fix**: transitive mesh walk 42s → **2.3s** at 14
  peers. New `POST /peer/mesh/expand` (`{depth,
  known:[peer_ids]}`) with the payload in the body;
  remote peer seeds dedupe and only walks to
  genuinely unknown peers. Parallel BFS frontier +
  early-exit on empty discovery + post-probe known
  check. GET kept (back-compat), fetcher falls back
  on 404/405. Expand is audit-exempt.
- **Docs**: ADR 0033 + index row; "payload data in
  the BODY, query = routing only" rule into
  AGENTS.md §3, CONCEPT.md, docs/architecture.md,
  docs/security.md (TLS doesn't protect logs).
- **Tests**: layer 1 **6/0**; meshread expand/known
  tests added; `TestTransitivePassesRemainingDepthToRemote`
  updated for the known suffix.
- **Live proof**: dev stack rebuilt+redeployed
  (`d86035c`) on :18080/:8435; test-peer binary
  refreshed into `.test-peers-bin/`, all 14 restarted;
  CDP screenshot of `/#/mesh-map` shows 14 online
  with "Expanding… 14 delivered · 0 pending".
  Public URL fronts the new stack (NetBird OAuth
  redirect, verified).

## Operator ask → decision

Operator asked for the known-set gossip so peers stop
re-querying known peers, and decided: payload data
belongs in the **body**, not a GET query string —
"wherever possible, GET-with-data becomes POST".
This session did the mesh-caller case (the hang);
the general migration is the next session's work
(below).

## Next session

1. **Migrate remaining GET-with-payload surfaces to
   POST** per ADR 0033: `/peer/stats/range` (since/
   until/step), `/stacks/{name}/services/{svc}/logs`
   (tail/since), audit others for payload-shaped query
   params. BFF must pass POST bodies through (remove
   the GET/HEAD body special case in
   `web/bff/index.mjs`). Keep `?peer=`/`?path=` —
   routing keys, not data. Each new read-only POST
   needs an audit exemption.
2. **Test the adopt dialog** on
   `ferriage-nbg.sec.nopenix.de` against
   `seed-legacy2` (from session 071 next-session)
   if it didn't happen yet.
3. ROADMAP Phase 5.2 #6 (Settings → Defaults).
   Baselines from session 060 still pending sign-off.

Detail: memory log
`.openhands/memory/log/2026-11-25-072-mesh-expand-post.md`.
