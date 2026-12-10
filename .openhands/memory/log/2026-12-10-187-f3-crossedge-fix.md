---
date: 2026-12-10
session: 187
slug: f3-crossedge-fix
topics: [mesh, f3, routviagate, cross-edge]
---

# F3 session 187 (coder retry 2, re-dispatch after 186 worker death)

186 died mid-edit leaving the tree RED: TestRoutesCrossEdgeCycle
(new, incomplete) + TestRouteViaGateTwoHopDistinctHostnames (from
184) both FAIL — routes=map[] after the walk, gate 404 "target
unknown". The 186 diff was kept and completed, not reverted —
direction was sound, implementation was wrong in three places:

1. 186's cross-edge guard dropped the D-row outright, but it ran
   AFTER discovered[cand]=true, so the peer was marked discovered
   with no route and no later frontier could re-learn it. Fixed:
   skipRoute now SKIPS ONLY THE ROUTES WRITE (peer still merges,
   edge stays walkable) and the guard no longer drops rows naming
   the frontier itself (a genuine depth-1 row carries Via=frontier
   after the reporter's merge — dropping it amputated depth-2).
2. 186's self-route guard (hop==peer) rejected C's legit direct
   carrier route Routes[D]=D (D is in C's dial set), so C's gate
   404'd and D was never served. Fixed: only hop==Self is refused.
3. Additively (needed for both tests): peer_id dedupe (URL-only
   dedupe re-merged the same peer_id once per frontier and the
   first attribution won); already-discovered peer_ids re-reported
   through another frontier may still write Routes if their own Via
   does NOT name the caller; serve/serveExpand clones get a fresh
   Aggregate cache; gate refresh bypasses the cache
   (refreshRoutesUncached) — a cache hit never re-ran aggregate(),
   so Routes stayed empty and the gate 404'd; removed now-unused
   viaPeerID (golangci-lint).

Mutation check (live-faithful cross-edge cycle, new test):
pre-fix (186 code restored) both tests FAIL; post-fix both PASS.
Also: corrected the 186 cross-edge test's respC to carry Via=C
(live-faithful — genuine depth-1 rows carry it).

State: go test green, Layer 1 6/0. No live proof (coder) — tester
re-proof required (Tier-1 deploy + snake B->D + payload + PNG).
