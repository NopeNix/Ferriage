---
date: 2026-11-23
session: 054
slug: presets-connectivity
topics: [ui, presets, ADR 0020, mesh]
---

## Learnings (expensive ones)

- **Mock arg forwarding trap:** `peerStatsRange: () => mock()`
  drops args — vitest records zero-arg calls even when the
  component passes args. Forward explicitly:
  `(...args: unknown[]) => mock(...args)`. And assert on the
  mock module's calls, not the impl fn's.
- The detail's range fetch and the list's self-stats poll
  share one mock — distinguish by arg shape (detail passes
  `since/step`, list polls pass nothing).
- ADR 0020 pattern: **mesh proxy** = reporting peer
  forwards a verbatim HTTP GET to a configured peer's
  existing endpoint, 3s timeout, 502+error_kind on failure,
  configured-only + self-short-circuit. Data stays home;
  no sync. SSRF guard is "peer ∈ config else 404".
- Connectivity tab is where `sync_status`, `load_status`,
  inbound/outbound edges, and per-peer sync health all
  surface — the wire already carried them; the UI just
  wasn't rendering them.
- State tab removed after 2 sessions: manifest entries/bytes
  belong in Connectivity, stacks detail belongs in Stacks.
