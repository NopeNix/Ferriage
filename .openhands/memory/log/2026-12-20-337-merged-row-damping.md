---
date: 2026-12-20
session: 337
slug: merged-row-damping
topics: [meshread, merged-row-damping, WP-7]
---
# 337 merged-row damping (coder, commit 275c671)

- Extended existing last-good store to merged rows at merge landing: reachable merged row remembered as served (post Via/history/LoadStatus); offline merged row serves verbatim within meshFlapGrace 60s else honest. One canonical dampingKey (PeerID else URL) at BOTH landings; direct failure rows carry no PeerID so URL identity fallback (findDampedByURL) resolves them - C1 suite passes unchanged, no existing test assertion touched (diff has zero removed test lines).
- Absence sweep REQUIRED (measured 18:18:41Z omission): post-BFS before return, previously reachable MERGED (Via!="") keys not served this walk re-served verbatim within grace with fresh DeliveredAt/depth; past grace nothing. Bounded by existing store eviction - no second store (stop rule not triggered). Sweep guarded to BFS walks (maxDepth>0): an unguarded first cut broke TestAggregateCacheScopesByMaxDepth (direct-only walk resurrecting merged peers) - guard is load-bearing.
- Double-grace discriminator (spec 5.2 Arm B): mergedEntryTime keys entry by row LastSeen when parseable else merge time, so reporter+merger damping compose <=~75s not ~120s. Tester 338 Arm B must measure this live.
- Damped-absent rows write no Routes, join no nextFrontier (test asserts ResolveTarget miss + C-mesh call count stays setup-only 1).
- Red-first: 5 new merged tests FAIL on 13bbc7e (verbatim in /tmp/wp7-evidence/mergedrow-coder/red.txt), green after. Race clean, full meshread PASS, Layer1 6/0, pre-commit hook green. Fence: only meshread.go+meshread_test.go vs 13bbc7e; types.go md5 eb987e80 unchanged. No fleet touch (tester owns 338 arms).
