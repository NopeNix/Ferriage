---
date: 2026-11-26
session: 074
slug: wp1-post-hygiene
topics: [wp1, post-hygiene, adr0033]
---
# Session 074 — WP-1 POST hygiene (ADR 0033 completion)

Implemented the WP-1 spec (`docs/work-packages/WP-1-post-hygiene.md`).

**Wire:** `POST /peer/stats/range` `{since, until, step}` and
`POST /stacks/{name}/services/{svc}/logs` `{tail, since}` — both
audit-exempt, GET kept for back-compat. `/peer/mesh/expand`
unchanged; mesh stack-proxy gained the POST logs twin
(`/peer/mesh/stacks/.../logs`). Proxy POST range targets the
owner's POST `/peer/stats/range` with GET fallback for legacy
peers; no `?peer=` means "this peer's own history" (self default).

**Server:** `internal/peerstats` (ServeRangePost),
`internal/logs` (servePost/writeTail), `internal/meshread`
(RangeHandler POST + SelfPost), `internal/audit` classify()
exemption — including the `/peer/mesh/stacks/` proxy form,
caught live: earlier version audited the proxied POST logs.

**UI/CLI:** `web/bff/index.mjs` already forwards POST bodies;
`client.ts` `peerStatsRange`/`peerStatsRangeProxy`/`logs`
switched to POST; CLI `ferriage logs` POSTs the body.
OpenAPI + `web/src/api/types.ts` regenerated (`gen:check` green).

**Live proof (dev stack rebuilt `3605b1d-wp1b` :8435):**
POST range via BFF 200 (self + remote proxy, no audit entries);
POST logs via BFF 200 (tail lines); Peers page settled in CDP —
16 peers, self spark stats live; audit count unchanged across
POST-reads (before=50 after=50). Layer 1 **6/0**.

**Gotcha:** `POST /peer/stats/range` in both peerstats and
meshread panics the mux — the path belongs to meshread only.

Next: WP-2 (sidecar carrier), gated on this WP — now green.
