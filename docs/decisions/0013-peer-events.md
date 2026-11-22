---
status: accepted
date: 2026-11-22
---

# 0013 — Peer event bus: GET /events (SSE, Phase 5 WP 5.0.1)

## Context
Phase 5.1 promises *zero Refresh buttons*: every page renders
live data without manual reloads. The UI today polls on demand
only (user clicks Refresh, 6 buttons across pages). Polling
costs a request per page per interval and still goes stale
between polls. A push channel is the honest answer: the peer
already knows when state changes (state-dir writes, audit
appends, backup/update/notify outcomes, future peer sampler
ticks); the UI needs to be *told*, not ask.

Transport choice: **Server-Sent Events** over plain HTTP.
The BFF already proxies HTTP (incl. streaming fetch bodies);
EventSource is same-origin, cookies carry the OIDC session
(ADR 0004 Zone-1 gate is free), reconnection is built into
the browser, and no WS upgrade/pipe is needed (contrast the
WS console, ADR 0005, which needs `proxyWsUpgrade`).

## Decision
- **New endpoint: `GET /events` on the peer** (SSE,
  `text/event-stream`). The BFF forwards it as a normal
  `/api/events` request through the streaming `proxyApi`
  fetch path — no OIDC changes, no upgrade handling.
- **Events are signals, not payloads**: one SSE event
  carries `{topic, rev, ts}` only. The UI refetches the
  affected resource on receipt. Correctness never depends
  on delivery.
- **Closed topic set** (Phase 5 WP 5.0.1):
  `stacks`, `audit`, `backup`, `update`, `notify`,
  `peerstats`.
- **`rev` is a per-topic monotonic counter** (starts at 1,
  incremented per published event — *not* wall-clock, so
  clock skew cannot fake freshness). A client resuming
  with `Last-Event-ID: <rev>` gets only newer events; the
  `peerstats` topic (WP 5.0.2) emits on its sampler tick.
- **Reconnect ⇒ full resync.** Because revs are in-memory
  only, no replay buffer is kept: on reconnect the UI
  does a full refetch of every resource. This keeps the
  peer stateless (CONCEPT: state is files; revs are
  presentation state) and makes the SSE stream a pure
  optimisation — a missed event costs at most one extra
  stale render until the 60s per-page safety-net refetch
  (WP 5.1) or the next event.
- **Publish is non-blocking.** Each subscriber has a
  bounded buffer (16 events). A slow subscriber that
  exceeds its buffer is **dropped** (never blocks a
  publisher). Publish fan-out never holds a lock while
  writing.
- **`stacks` is debounced** (250ms coalescing window):
  mesh sync applies many file writes per round; without
  debounce each file would emit its own event and the UI
  would refetch in a loop. One coalesced signal per burst
  is enough — the UI refetches the *current* list.
- **Publish points** (the peer is the only publisher):
  - `stacks`: state-dir writes (compose PUT, import,
    deploy completion), sync `Apply` when it changed
    anything, sync local-delete tombstones (ADR 0012).
  - `audit`: audit-store appends that recorded an entry.
  - `backup`: backup run/restore/forget outcomes.
  - `update`: update check results, policy changes,
    auto-update runs (manager + handler).
  - `notify`: notifier sends (test + lifecycle events).
  - `peerstats`: sampler tick (WP 5.0.2 — this ADR
    defines the topic; the sampler publishes it later;
    an empty `/peer/stats` consumer is fine until then).
- **Heartbeats**: the handler writes an SSE comment
  (`: ping`) every 15s so BFF/proxy/LB idle-timeouts
  don't reap the stream.

## Consequences
- `internal/events` is the only package that knows the
  wire shape; handlers gain a one-line `bus.Publish(topic)`
  hook at their completion points. No handler changes
  its response semantics.
- The peer holds *no* durable event state: a peer
  restart resets all revs to 1 and drops subscribers.
  Clients must treat any reconnect as "resync
  everything" (that is the documented client contract —
  WP 5.1's `useLiveTopic` implements it).
- Cross-peer fan-out is *not* part of this ADR (WP
  5.0.3); each peer's `/events` describes only that
  peer's local changes. When UI peers join the mesh
  (5.0.3), their peers' topics arrive via the mesh read
  layer, not this bus.
- Env knobs: `FERRIAGE_EVENTS_DISABLE=1` turns the bus
  off (the endpoint still serves; it simply never
  publishes). Buffer size and debounce window are
  constants for v0.1.0.
