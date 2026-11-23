---
status: accepted
date: 2026-11-23
---

# 0020 — Mesh stats range proxy: peer-to-peer history queries

## Context

Session 051 (ADR 0019) put durable stats history in each
peer's own SQLite store and made `GET /peer/stats?since=
&until=&step=` serve ranges from it. The Peers UI (session
052) charts per-peer history — but remote peers are only
visible through the reporting peer's `GET /peer/mesh`,
whose rows forward a **bounded 60-sample window**
(`stats_history`, ADR 0019). That window is ~5 minutes at
5s ticks: enough for sparklines, not for a time-range
chart ("show me the last day").

The operator's rule (ADR 0019): performance data **lives
on the peer that produced it** and is served **over the
mesh**. The UI only ever talks to its own peer; reaching
another peer's stored history must be a peer→peer fetch,
never a direct UI→peer call, and never a sync of the data
to the reporting peer.

## Decision

**`GET /peer/stats/range?peer=<url>&since=&until=&step=`**
on the reporting peer, proxying the range query to the
configured mesh peer's existing `GET /peer/stats?since=
&until=&step=` (ADR 0019) over plain HTTP — the same
carrier as every other mesh read (ADR 0001). The reporting
peer forwards the response body verbatim; it stores
nothing, so there is still **no sync of stats between
hosts** — the query is live, the data stays home.

- `peer` must be a **configured** sync peer (star) or a
  transitive peer reached through the mesh BFS (ADR 0017);
  an unknown peer is a 404 with a human-readable error.
  Reachability is resolved from the aggregator's known
  rows (peer URL → reachable), never by probing an
  arbitrary URL from the request path.
- A dead/unreachable peer answers **502** with the
  classification (`error_kind`, ADR 0018 vocabulary), never
  500 — the UI renders the detail as unavailable, the
  page survives (mesh independence, ADR 0012/0015).
- Per-peer timeout: the existing meshread budget (3s).
  The proxy holds no cache; responses are `no-store`
  (history is already cached on the producing peer).
- **Self queries need no proxy**: when `peer` is the
  reporting peer itself, the handler serves its own store
  directly (same code path as `GET /peer/stats`).

### Wire (additive, backward-compatible)

- `GET /peer/stats/range?peer=<url>&since=<t>&until=<t>&step=<s>`
  → `PeerStats` (`{latest, history}`, unchanged shape).
- `since`/`until` accept RFC 3339 or unix seconds;
  `step` is the minimum resolution in seconds (ADR 0019
  handler rules). `step` is chosen by the UI from the
  range width so a 1-year view is ≤ ~2000 points.
- Old peers have no `/peer/stats/range` — the proxy
  returns the range from their (ring-only) `/peer/stats`
  range endpoint when present, else 502. Nothing breaks.

## Consequences

- Peers detail Performance tab can offer real presets
  (15m → 1y) for **every** mesh peer, data always served
  from the producing peer's own store.
- The reporting peer gains no stored state and no sync
  traffic; a proxy failure degrades one detail view, not
  the mesh (same tolerance as meshread rows).
- Any future UI peer reads through the same proxy — zero
  peer-side work (ADR 0019 consequence, preserved).
