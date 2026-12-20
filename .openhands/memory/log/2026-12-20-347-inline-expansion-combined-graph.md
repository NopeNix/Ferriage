---
date: 2026-12-20
session: 347
slug: inline-expansion-combined-graph
topics: [ui, peers, wp7]
---
# 347 coder-retry2 (WP-7 round-3)
- Product 3be9533: PeerList Sheet->inline expanded row (single-open toggle, PeerDetail unchanged/fetch same), CombinedHostsGraph.tsx NEW (single PM-amendment file): aggregates only mesh-carried stats_history + self poll, <=160 ts-buckets, CPU/MEM mean IO/NET summed rates, gaps skipped, Recharts Legend. No new API (inventory types.ts PeerMeshPeer.stats_history + PeerStatsSample fields).
- Tests in PeerList.test.tsx (helper folded there to stay in fence): 23 pass, name 5 pass, Layer1 6/0, gen:check exit0 md5 9f4f00a5..., perf 10x1000->160 in 22.6ms.
- Evidence /tmp/wp7-evidence/uiversion-coder-retry2/. Tester 348 Tier-1 screenshots + operator round-3 sign-off pending. Push pending operator.
