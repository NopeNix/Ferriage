---
status: accepted
date: 2026-11-25
---

# 0033 — Mesh transitive hop moves to POST with known-set in body

## Context

MeshMap works in two phases: `depth=0` paints the
reporting peer's own connections instantly, then the
**full transitive walk** (`GET /peer/mesh`, default
depth 3) expands cross-connections. At 14 DinD peers
(`scripts/test-peers.yml`, p1–p14) the full walk took
**42 seconds** (depth=2 alone 16s) and the UI sat on a
blocking spinner. Two compounding causes:

1. The BFS frontier loop fetched `GET {peer}/peer/mesh`
   **sequentially** (one roundtrip per frontier peer per
   level). A 14-peer mesh = 14 sequential roundtrips per
   level.
2. The walk never stopped early: after level 1 there
   was nothing new to discover (the star is fully known
   via `http://peer:8080`), but the loop still ran
   further levels because the loop condition was only
   `len(frontier) > 0`, not "did we discover anything?".
3. The transitive call carried **no caller state**: the
   remote peer re-probed every peer it knew, including
   ones the caller already had, and returned duplicates
   the caller deduplicated *after* the cost was paid.
   There was nowhere to put the caller's known set —
   query strings are the wrong shape for a payload that
   grows with the mesh.

## Decision

- **New endpoint `POST /peer/mesh/expand`** with the
  payload in the request **body**:
  `{"depth": N, "known": [peer_ids]}` — the same
  `PeerMeshResponse` as `GET /peer/mesh`, but the
  known set (stable `peer_id`s; URLs also accepted,
  matched against remote peers' URL fields) seeds the
  remote peer's `discovered` dedupe, so it only walks
  to **genuinely unknown** peers and only returns rows
  the caller did not have.
- **General wire rule** (see AGENTS.md §3): request
  data goes in the body, never in a GET query string;
  a GET that must carry data becomes POST. Read-only
  POSTs exist — e.g. this endpoint. Path-routed GETs
  (`/sync/blob?path=`, the mesh proxy's `?peer=`) are
  routing keys, not payload data, and stay GET.
- **Backward-compatible**: `GET /peer/mesh?depth=N`
  stays (old peers, CLI probes, curl); the fetcher
  POSTs to `/peer/mesh/expand` and falls back to GET on
  404/405 (legacy peers without the expand route). The
  UI still fetches depth=0 first (direct paint) then
  full.
- **Parallel BFS frontier**: frontier peers are
  fetched concurrently per level, results land by
  index. **Early exit**: if a level discovers nothing
  new, the walk stops immediately (nothing deeper can
  find something new).
- **Post-probe known check**: a candidate URL is new
  but its probed peer_id may be in the known set
  (caller-supplied ids) — the row is dropped instead
  of re-adding a peer the caller already has.
- **Read-only POST**: the expand handler never
  mutates mesh state; the audit middleware exempts it
  (same category as `/update/{name}/check`), so it
  never pollutes the operator audit log.
- **Bounded known set**: attacker-controlled lists are
  length-capped (256) before seeding the dedupe.

## Consequences

- Full mesh at 14 peers: **42s → ~2.3s** (depth=0 still
  ~0.1s); the full walk is still bounded by the
  per-peer 3s timeout, now run concurrently.
- The transitive hop no longer re-probes known peers:
  each remote peer's response contains only genuinely
  unknown rows.
- The peer↔peer wire for transitive discovery is now
  POST-with-body; GET remains for back-compat only.
- The audit log is unaffected (expand is exempt).
- `OpenAPI` + drift test (`internal/api`) cover the
  new schema; layer 1 **6/0**.
