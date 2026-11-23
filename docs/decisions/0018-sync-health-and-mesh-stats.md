---
status: accepted
date: 2026-11-22
---

# 0018 — Sync-health reporting + mesh stats extensions

## Context

Mesh Map (formerly Mesh Status; sessions 032–038) renders **configured** pull
relationships and manifest freshness. It cannot say whether
sync is actually *working*: the sync loop (`sync.LoopWith`)
discards the `SyncOnce` result, and nothing records per-peer
last-success, failures, or round activity. Meanwhile
`meshread.probe()` fetches each peer's `/peer/stats` but forwards
only hostname + uptime, and `entries_total_bytes` is on the wire
but never mapped in the UI. The operator asked for the full
set: all free (already on the wire) + cheap (already fetched,
discarded) + actual sync health.

## Decision

Additive, backward-compatible wire extensions (old peers
omit the new fields; readers treat absence as unknown, never
as zero/false):

- **`GET /peer` + `GET /peer/mesh` self row gain
  `sync_status`** (in-memory, resets on restart — presentation
  state like ADR 0014, never durable):
  - per configured peer: `url`, `last_attempt_at`,
    `last_success_at`, `consecutive_failures`, `last_error`,
    `last_error_kind` (`timeout|refused|http|decode|apply|`),
    `last_round_ms`.
  - round aggregates: `last_round_at`, `last_round_duration_ms`,
    `rounds_total`, `ok_rounds_total`,
    `files_pulled_total`, `bytes_pulled_total`.
  Retention: entries for peers removed from config are
  dropped on the next round so the list never lies.
- **`GET /peer/mesh` peer rows gain:**
  - `entries_total_bytes` mapped to the UI (was on the wire).
  - the remote's full latest stats sample as `stats`
    (single sample, not the 60-ring — the request path stays
    cheap; history remains per-peer `/peer/stats`).
  - `probe_ms` — time `meshread.probe()` spent on the peer
    (peer+manifest+stats under the existing 3s budget).
  - `error_kind` — classified offline cause, same vocabulary
    as `last_error_kind` (auth/network-shape free).
- **No Manifest change** (no rev/digest field): manifest
  *age* remains the freshness signal; a rev field would force
  a manifest-format decision this session does not need.
- **UI derivations (no wire):** version/commit skew vs self,
  graph aggregates (online/offline/stale counts, in/out
  degree, mutual count, isolated nodes, unresolved
  `sync_peers` URLs, clock-skew hint from
  `generated_at` vs `last_seen` delta).

`error_kind` classification is best-effort: exact transport
errors from `net/http` (`*url.Error` unwrap) map to
`timeout`/`refused`; HTTP status → `http`; JSON failure →
`decode`; apply failure → `apply`; anything else stays `""`
(the raw `error` string is always kept alongside).

## Consequences

- Mesh Map can answer "is the mesh working, and since
  when?" per edge direction (self's own sync health) and
  "how loaded is that peer?" per node (forwarded stats),
  without new per-peer endpoints.
- Sync health is in-memory only: a peer restart reports
  `sync_status` empty until the first round (30s default) —
  the UI renders that as "no data yet", not as failure.
- Old peers' mesh rows simply lack the new fields; the UI
  renders fewer rows, never errors.
