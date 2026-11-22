---
status: accepted
date: 2026-11-22
---

# 0014 — Peer performance sampler: GET /peer/stats (WP 5.0.2)

## Context
Phase 5.2's Peer Performance page needs a per-peer performance
snapshot (CPU, memory, disk, IO, containers, load, uptime) and
a short history window for a sparkline/graph. The peer already
serves per-container stats (`GET /stacks/{name}/stats`,
ADR 0005) but **nothing about the peer host itself**, and the
UI must never query the Docker daemon per request or fan out
synchronous HTTP calls to mesh peers (mesh independence,
ROADMAP 5.2: read what the mesh knows; a dead peer degrades
its row only — never stalls a page).

## Decision
- **New endpoint: `GET /peer/stats` on the peer**, served from
  an in-memory cache. **No Docker or `/proc` read happens on
  the request path** — a request handler touching the daemon
  per poll is exactly what this WP exists to avoid.
- **Sampler goroutine, 5s tick**: one aggregated Docker
  `Info` call + `/proc` reads (stat, meminfo, loadavg, uptime,
  net/dev) per tick, into an in-memory **ring buffer of the
  last 60 samples (≈5 minutes)**. This is the "fast, not
  slow" answer: sample once, serve many.
- **Wire shape** (typed in `internal/api`, OpenAPI
  `PeerStats`/`PeerStatsSample`):
  `{latest: PeerStatsSample, history: [PeerStatsSample...]}`
  — latest is the newest buffer entry; history is the whole
  ring, oldest-first, capped at 60. Metric set + units,
  operator-confirmed round 0 (session 029):
  `ts` (RFC 3339), `cpu_percent` (delta between ticks,
  percent of online CPUs), `mem_used_bytes`/`mem_total_bytes`
  (from `MemAvailable`), `disk_used_bytes`/`disk_total_bytes`
  (root filesystem, `statfs`), `net_rx_bytes`/`net_tx_bytes`
  (cumulative `/proc/net/dev`, rates are a UI derivation from
  consecutive samples — the peer carries no diffed bus state),
  `disk_read_bytes`/`disk_write_bytes` (cumulative
  `/proc/diskstats`, same rationale), `containers`
  (Docker `Info` count), `load1` (1-minute load average),
  `uptime_sec` (boot-stable, from `/proc/uptime`).
- **Degradation**: without a Docker daemon, `containers`
  is 0 and the rest still report (host self-knowledge never
  depends on the daemon). Without `/proc` (non-Linux dev),
  host fields are zero. **Zero/empty, never 500** — the
  sampler records a `docker_ok`-false sample instead of
  erroring; `GET /peer/stats` always answers 200 once the
  sampler has produced ≥1 sample, and answers a zero
  snapshot until then.
- **Publishes `peerstats`** (topic defined ADR 0013) on
  every tick. The UI refetches `/peer/stats` on each
  signal, so it tracks the 5s cadence without polling.
- Env knobs: `FERRIAGE_PEER_STATS_DISABLE=1` stops the
  sampler (endpoint serves a zero snapshot); tick (5s) and
  ring size (60) are constants for v0.1.0.
- **Not a CLI twin this session** (ROADMAP: API-first —
  the typed response lands in `internal/api` + OpenAPI so
  the web types generate; a CLI command is a 5.2-page
  scheduling call, not a wire-format issue).

## Consequences
- `internal/peerstats` knows the sampler + handler; the
  handler struct takes a `Sampler` interface so tests inject
  fakes (delta math, no-daemon) without a daemon.
- Cross-peer aggregation is *not* in this ADR: each peer
  serves only its own `/peer/stats`. The mesh read layer
  (WP 5.0.3) aggregates peer-reported snapshots the same
  way it aggregates identities — per-peer tolerance, never
  a live fan-out. The UI container stays a mesh participant,
  not a special node.
- The ring buffer is presentation state (like event revs,
  ADR 0013): it is not durable, resets on restart, and the
  UI must render "history warming up" for the first ~5
  minutes rather than treating an empty buffer as an error.
