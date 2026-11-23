---
date: 2026-11-23
session: 054
slug: presets-connectivity
topics: [ui, presets, connectivity, ADR 0020, mesh proxy]
---

## Operator decision

Performance tab: preset time selector. Connectivity tab:
all mesh details we already have. State tab: **remove**.
Operator also confirmed the standing rule: stats live on
the producing peer, served over the mesh, never synced.

## What shipped (commit 922b9dc)

**Backend — ADR 0020 (wire change, operator-approved via
the "make sure it's live + over the mesh" brief):**
- `GET /peer/stats/range?peer=<url>&since=&until=&step=`
  (new ADR `docs/decisions/0020-mesh-stats-range-proxy.md`):
  the reporting peer proxies a stored-history range query
  to a configured mesh peer's `/peer/stats` over the
  mesh. Data stays on the producing peer — **no sync**.
- Configured-peers-only + SSRF guard (unconfigured = 404);
  dead peer = 502 with `error_kind`, never 500.
- Self queries (`peer` == SelfURL) are served locally via
  the exported `peerstats.Handler.ServeRange` — no
  recursion.
- OpenAPI + client `peerStatsRangeProxy`; `gen:check`
  green. Meshread tests: SSRF guard, self-local, verbatim
  forwarding, dead-peer 502.

**UI:**
- Performance presets `15m / 1h / 6h / 24h / 7d / 30d /
  90d / 1y` with auto step (≤ ~600 points). Self uses
  `/peer/stats` range; remote uses the mesh proxy (never
  a direct UI→peer call).
- Connectivity now shows **everything**: identity/role/
  probe/manifest, `load_status` (depth/delivered),
  inbound + outbound sync edges, `sync_status` rounds/
  ok/files/bytes/last-round, per-peer sync health
  (attempt/success/failures/ms), host/uptime/containers/
  docker from the stats sample.
- State tab **deleted** (manifest-only content already
  lives in Connectivity; it was noise).
- Web **124 tests** (preset fetch assertions via
  `peerStatsRangeMock` args, tab count = 2).

## Verification

Layer 1 **6/0**. Live end-to-end on the dev mesh:
dev peer → test-p1 via the proxy returned 60 stored rows
(step=60); unconfigured peer → 404 (SSRF guard); self
range → 61 rows in the last hour. Screenshots: preset
selector with 1h active, 1h CPU chart with visible
spikes. Dev stack rebuilt + redeployed. Commit
`922b9dc` on main, not pushed.

## Open

- Fresh Peers baselines (light+dark) still pending
  sign-off (session 052).
- Next roadmap: **#4 Stacks list** (table + filters).
