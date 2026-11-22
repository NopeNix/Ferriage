---
date: 2026-11-22
session: 038
slug: mesh-hostname-quality-layout
topics: [phase5, mesh-status]
---

# Session 038 — Hostname labels, busy bar, collapsible help, full-height layout

- Sampler exposes Docker daemon hostname (`info.Name`
  on the existing Info RPC); `/peer/mesh` rows carry
  `hostname` + `uptime_sec` read-through from the
  remote's cached `/peer/stats`. Graph labels nodes by
  hostname (peer_id fallback; offline = URL).
- Two phases now run *sequentially* so the busy bar
  actually renders between them ("Loading direct…"
  then "Expanding mesh… N delivered · M pending");
  concurrent Promise.all batched both setStates into one
  tick — the root cause of the frozen "0 delivered".
  Tallies persist across refetches (no "0 of 0" flash).
- Diagram is full-height (`calc(100vh-240px)`);
  explainer collapsible, collapsed by default.
- Public IP + country flag: NOT implemented — no
  geo-IP in tree; needs an ADR/dependency decision.
  Details panel has manifest age + last aggregate +
  host uptime instead (no fake TCP stats).
- Same-host lab: 4 test peers share one Docker daemon,
  so labels repeat (`ai`) — test artifact, not a bug.
