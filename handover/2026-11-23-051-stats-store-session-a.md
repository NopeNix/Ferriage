---
date: 2026-11-23
session: 051
slug: stats-store-session-a
topics: [stats, sqlite, mesh, backend, ADR 0019]
---

## Operator decision

Peer Performance is **merged into Peer List**, renamed
**Peers** — one list page with traffic-light sparklines,
click → tabbed detail (connectivity / stacks / performance).
Performance data must be **collected and stored on the peer
itself** (in the peer's container DB); any UI peer asks and
gets it **over the mesh**, no direct UI↔peer connection
needed. **No sync of stats between hosts** — when a peer is
gone, its stats are gone, by design. No central store.
SQLite approved; **2-year retention with tiered thinning**
(operator's ladder: 5s raw <24h → 10s <2d → 20s <7d →
60s <14d → 5m <30d → 30m <6mo → 60m). Work split A
(backend) then B (UI).

## ADR 0019

`docs/decisions/0019-per-peer-stats-store.md` (+ index row):
peer-local SQLite (modernc, CGO-free), tier table,
retention + compaction rules, additive wire. Operator's
"7d=60s vs a week=5min" overlap resolved as 14d→5min,
flagged in the ADR.

## Session A shipped (backend, committed)

- `internal/statsdb`: SQLite at
  `<stateDir>/.ferriage/stats.db` (never synced — `.ferriage/`
  is unwalked), WAL+b busy-timeout, hourly idempotent
  compaction, gauges mean / counters re-stamp / containers
  max / docker_ok any-false. Store failures non-fatal.
- Sampler persists every tick; ring stays the fast cache.
- `GET /peer/stats?since=&until=&step=` range queries
  (RFC 3339 or unix); store errors degrade to ring, never 500.
- Mesh rows gain bounded `stats_history` (cap 60) forwarded
  peer→peer; dead peer still = offline row.
- OpenAPI + regenerated TS types (`stats_history?`,
  `api.peerStatsRange`) — gen:check clean.
- `go get modernc.org/sqlite` bumped the `go` directive to
  1.26 (x/sys); downgraded x/sys+modernc so it stays **1.25.0**
  (local golangci-lint is built with go1.25 — don't let
  `go get` raise the directive again).

## Verification

- Unit: statsdb (insert/query/window/step, thinning math,
  tier ladder, compaction idempotency + retention prune,
  nil-store), peerstats handler range + garbage params.
- `scripts/test.sh --fast` **6/0**.
- Live proof, ephemeral peer (fresh binary, `:8080` because
  `FERRIAGE_ADDR` env, not `-addr` flag): default + range +
  step queries; DB survived peer death (10 rows/44s span
  read back read-only). Proof dir removed.

## Not done (session B)

Peers rename, traffic-light row sparklines, tabbed detail
(Overview/Connectivity/Performance/State/Actions) with
Recharts — needs no further wire change. Open UI calls
carried from the design pass: recharts dep sign-off,
thresholds (70/90 proposed), remove/config placement.
Dev stack not rebuilt (session A is peer-side; rebuild is
session B's end-of-session push per AGENTS.md §10.5).
Nothing pushed.
