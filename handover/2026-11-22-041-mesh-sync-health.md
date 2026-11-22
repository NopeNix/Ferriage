---
date: 2026-11-22
session: 041
slug: mesh-sync-health
topics: [mesh, sync-health, stats, adr-0018]
---

# Session 041 — Mesh sync-health + stats (ADR 0018)

Operator picked "all free + cheap + actual sync health" from
the mesh-status stats menu.

**What was done**

- **ADR 0018** (`docs/decisions/0018-sync-health-and-mesh-stats.md`)
  — additive wire, accepted: `sync_status` on `/peer` + mesh
  self row (in-memory tracker), mesh peer rows gain forwarded
  sampler `stats`, `probe_ms`, `error_kind`. No Manifest rev
  field this session (freshness stays timestamp-based).
- **Backend** — `internal/sync/health.go` (`Tracker`: per-peer
  last attempt/success, consecutive failures, error + kind,
  round duration; round aggregates incl. files/bytes pulled;
  removed peers drop on the next round); `Apply` returns
  `RoundStats`; `SyncOnceDetailed`/`PeerOutcome` per peer;
  `LoopWithTracker`; `ErrorKind` classifier
  (timeout/refused/http/decode/apply). `meshread` forwards the
  full latest sampler sample + probe timing + error kind;
  `cmd/peer` wires tracker into loop, `/peer`, mesh self.
- **UI** — summary strip (online/offline/stale/mutual,
  version-skewed, isolated, unresolved config entries,
  sync-failing peers, last-round tallies), amber skew dots,
  details rows (state size, cpu/mem/disk/load/containers/
  docker/sample-age, clock skew, probe latency, error kind,
  pull degree, self sync-health). All pure derivations —
  zero new fetches.

**Verification**

- Layer 1 **6/0**; web **99 tests** (was 94: +4 meshGraph
  derivations, +1 MeshStatus rich-details); `gen:check`
  green against the new binary (55 interfaces).
- Live on dev mesh: self `rounds 11, ok 11`; all 4 test peers
  reachable with stats/probe forwarded; commit `b9d8e74`
  everywhere, **0 version skew**.
- Dev stack + test peers `ferriage-test-p{1..4}` recreated
  from `nopenix/ferriage:skeleton` at `b9d8e74` (same
  `peer_id`s/state volumes — recreate with same
  volumes/env to update a test peer).
- Screenshot `/tmp/mesh-041b.png`: full mesh green, summary
  strip reads `5 online · 0 offline · 0 stale · 2 mutual ·
  last sync round: 11 (11 ok)`.

**Operator asks / next**

- Baselines **not** regenerated: mesh-status PNG diff vs the
  038 baseline is 5.52% (the new strip + dots). Regenerate
  `ui-2026-11-22-mesh-status(.png/-dark.png)` after
  sign-off.
- Known limitation: sync health is self-only (this peer's
  pull loop). Forwarding transitive peers' `sync_status`
  would need meshread to read it via `/peer` — cheap if
  wanted.
- Commit `b9d8e74` on main. **Not pushed** (operator-gated).
