# Decision records (ADRs)

One short file per decision: `NNNN-<slug>.md`, numbered
chronologically. This file is the **index** — keep it telegraphic
(number, link, one-line consequence). Detail lives in the files.

## Format

```md
---
status: accepted | superseded | rejected
date: YYYY-MM-DD
---

# NNNN — <title>

## Context
## Decision
## Consequences
```

## Index

| # | Decision | Status | Consequence |
|---|---|---|---|
| 0001 | [State sync: manifest-based file sync](0001-state-sync.md) | accepted | manifest+blob protocol, LWW per file; transport swappable to Iroh later |
| 0002 | [Snapshot format: single gzip+tar](0002-snapshot-format.md) | accepted | one-file snapshot; volumes via helper-container exec capture (not restic repo) |
| 0003 | [Dev IdP: Dex (not Zitadel)](0003-dev-identity-provider.md) | accepted | single-container dev OIDC; prod IdP is a separate decision |
| 0004 | [Zone-1 auth in the UI BFF, not the peer](0004-ui-bff-auth.md) | accepted | BFF holds OIDC session + proxies /api; peer stays plaintext on trusted net; dev-mode auth-off sanctioned behind the dev reverse-proxy entry (:8435, NetBird fwd-auth) |
| 0005 | [Logs/stats/exec + Monaco (Phase 3 item 2)](0005-logs-stats-exec-monaco.md) | accepted | polling JSON for logs/stats; hand-rolled RFC 6455 console; Monaco vendored offline; BFF raw upgrade pipe for WS |
| 0006 | [SSH onboarding (Phase 3 item 3)](0006-ssh-onboarding.md) | accepted | native Go SSH, key-only, TO-FU/pinned host keys, get.docker.com install, peer pulls from operator peer |
| 0007 | [Shoutrrr notifications (Phase 3 item 4)](0007-shoutrrr-notifications.md) | accepted | env-only URLs (FERRIAGE_NOTIFY_URLS, option A), best-effort async, redacted GET /notify + test |
| 0008 | [Audit log (Phase 3 item 5)](0008-audit-log.md) | accepted | append-only JSONL in .ferriage/, middleware-recorded mutating actions, actor via X-Ferriage-Actor from BFF, GET /audit read-only |
| 0009 | [Auto-update (Phase 3 item 6)](0009-auto-update.md) | accepted | per-node digest-poll loop, poll/auto per stack, stateful→poll default, snapshot-before-update, Shoutrrr events |
| 0010 | [MCP server (Phase 3 item 7)](0010-mcp-server.md) | accepted | hand-rolled MCP Streamable HTTP at POST /mcp (stateless), tools dispatch in-process through the peer mux, BFF OIDC gate |
| 0011 | [Restic backup (Phase 3 item 8)](0011-restic-backup.md) | accepted | restic CLI-in-peer (docker compose precedent), repo in .ferriage/restic-repo, password env-only, incremental per-stack + node, retention, health-gated restore |
| 0012 | [Multi-peer sync: origin-gated deletes](0012-multi-peer-sync.md) | accepted | amends 0001: deletes fire only on the origin peer's absence + local-delete tombstones (unanimity vote deadlocks), per-peer error tolerance, content-aware tombstones, additive origin_id wire; 3-peer Go + container tests |
| 0013 | [Peer event bus: GET /events (SSE)](0013-peer-events.md) | accepted | signals-only SSE `{topic, rev, ts}`, per-topic monotonic revs, non-blocking publish (slow subs dropped), 250ms `stacks` debounce, reconnect ⇒ full resync; BFF proxies via streaming fetch |
| 0014 | [Peer performance sampler: GET /peer/stats](0014-peer-stats.md) | accepted | on-peer 5s sampler (Docker Info + /proc) into 60-ring, cached `GET /peer/stats`, `peerstats` per tick; zero/empty, never 500; cross-peer aggregation is WP 5.0.3 |
| 0015 | [Multi-peer read layer: GET /peer/mesh](0015-multi-peer-read.md) | accepted | peer-side aggregation (fan-out a, operator-decided): one hop serves self + one row per configured sync peer, per-peer 3s timeout, dead peer = offline row, never 500; no new stored state |
| 0016 | [Mutable peer config + host removal](0016-mutable-peer-config-remove.md) | accepted | `.ferriage/peer.json` + `GET/PUT /peer/config` (env = bootstrap-only, file wins, live swap, no restart) + `POST /hosts/remove` SSH teardown (volume kept, optional node backup, unlink from mesh) |
| 0017 | [Transitive mesh discovery](0017-transitive-mesh-discovery.md) | accepted | additive `sync_peers` on `/peer` + peer rows; `/peer/mesh` BFS-merges every peer's pull list (depth 3, cap 64, per-hop timeout, never 500); UI merges canonical directed/mutual edges; UI-peer binary still future (`is_ui` false in v0.1.0) |
| 0018 | [Sync-health reporting + mesh stats extensions](0018-sync-health-and-mesh-stats.md) | accepted | additive `sync_status` on `/peer` + mesh self row (per-peer last ok/attempt/error/fails + round counters, in-memory); mesh rows gain forwarded stats sample + `probe_ms` + classified `error_kind`; UI maps `entries_total_bytes`, version skew, graph aggregates, clock skew |
| 0019 | [Per-peer stats store: SQLite, tiered thinning, mesh-served history](0019-per-peer-stats-store.md) | accepted | peer-local SQLite metrics (modernc, CGO-free) at `.ferriage/stats.db`, never synced; 2y retention, tiered thinning 5s→60min; `GET /peer/stats?since=&until=&step=` range queries + bounded `stats_history` on mesh rows; store failures non-fatal |
| 0020 | [Mesh stats range proxy: peer-to-peer history queries](0020-mesh-stats-range-proxy.md) | accepted | `GET /peer/stats/range?peer=<url>&since=&until=&step=` proxies a range query to a configured mesh peer's store over plain HTTP; configured-peers-only, dead peer = 502 never 500; no stats sync, data stays on the producing peer |
| 0021 | [Mesh stacks aggregate: all stacks in the mesh, one endpoint](0021-mesh-stacks-aggregate.md) | accepted | `GET /peer/mesh/stacks` fans out to every configured peer's `GET /stacks` + local stacks; dead peer = reachable:false row; hostname reused from sampler probe; server does not merge same-name stacks |
| 0022 | [Mesh stack proxy: remote control + adopted compose read](0022-mesh-stack-proxy.md) | accepted | `?peer=<url>` proxy for the stack endpoint family (compose/deploy/export/import/logs/stats/exec/console WS) + additive `source` on ComposeResponse; adopted compose read-only via Docker label, PUT/deploy/export stay 409 |
| 0023 | [Service lifecycle endpoints](0023-service-lifecycle.md) | accepted | per-service inspect (Docker facts) + POST start/stop/restart on the daemon; proxied through ADR 0022; deploy = pull+recreate+health-gate = "update" |
| 0024 | [Stack lifecycle: start/stop + stopped state](0024-stack-lifecycle-state.md) | accepted | POST /stacks/{name}/start|stop via compose; stopped-by-Ferriage in `.ferriage/stacks.json` (peer-local, never synced), additive `Stack.stopped_by`; proxied through ADR 0022 |
| 0025 | [Stack migration: peer-side async jobs + Migrations page](0025-stack-migration.md) | accepted | `POST /peer/mesh/migrate` async on reporting peer (peer-to-peer streaming, never browser), `.ferriage/migrations.jsonl` + `migrations` SSE topic; settings modal (volumes, stop-before, source_action default move-stop/move-full double-confirm, preserve state); adopted = labelled compose + volumes; Stacks→Migrations menu |
| 0026 | [Snapshot: restore under original daemon volume name](0026-snapshot-original-volume-name.md) | accepted | additive `Voldesc.full` (format stays v1); restore creates volumes under the original daemon name (old archives fall back to `stack_name`); `overwrite_volumes` opt-in (modal destructive confirm) removes-then-recreates on collision |
| 0027 | [Migration live steps + transfer progress](0027-migration-live-steps-progress.md) | accepted | additive `Step.running` + progress bytes on `MigrationStep`, `total_bytes`/`file_count` on `SnapshotManifest`; orchestrator persists per step + per tick, Steps tab shows running steps and a determinate/indeterminate progress bar |
| 0028 | [Migrations payload & throttle](0028-migrations-payload-throttle.md) | accepted | `migrations` topic debounced 350ms; progress persists at most per 350ms AND 1% gained; new `GET /peer/mesh/migrations/summary` (no step history) for Stacks badge + Migrations list; detail sheet keeps full `GET /{id}` — 3 GiB transfer: ~3,600 reqs/100 MB → 253 reqs/1.31 MB |
| 0029 | [Stack remove: DELETE with state-dir delete + ledger tombstone](0029-stack-remove.md) | accepted | additive `DELETE /stacks/{name}?volumes=` (compose down [-v], state dir gone, ledger tombstones pre-written — ADR 0012 discipline); proxied via 0022; audit `remove`; CLI `remove` + MCP `remove_stack` twins |
| 0030 | [Known stacks from the state dir](0030-known-stacks-from-state-dir.md) | accepted | `GET /stacks` merges daemon labels with on-disk state dirs (synthetic 0/0 state rows, never `.ferriage`/dot-dirs); daemon error stays 502; preserve-stopped migration carries stopped-by on local target; `deleteLocalState` clears the real marker |
| 0032 | [Adopt into state: promote an external stack to Ferriage-managed](0032-adopt-into-state.md) | accepted | additive `GET /stacks/{name}/adopt-plan` + `POST /stacks/{name}/adopt-state`: working-dir inventory (files/env/binds/volumes/secrets classified, never silently dropped) + verbatim file copy into `stacks/<name>/`; containers/volumes untouched; UI dialog + CLI twins |
| 0031 | [Migration target verification preflight](0031-migration-verify-preflight.md) | accepted | after import, before any start: `verify-render` (`docker compose config --format json`) + `verify-pull` (`docker compose pull`) on the target via new `POST /stacks/{name}/render` + `/pull` (and mesh-proxy twins); both modal switches default ON; failure fails the stack and blocks source cleanup through the existing `remove_source_only_if_healthy` gate; nothing is created or started |
| 0033 | [Mesh expand: POST with known-set in body](0033-mesh-expand-knownset-post.md) | accepted | `POST /peer/mesh/expand` `{depth, known:[peer_ids]}` replaces the transitive `GET` hop: remote peer seeds dedupe from the caller's known set and only walks to genuinely unknown peers; parallel BFS frontier + early-exit on empty discovery; general rule — payload data in body, GET-query is routing only; read-only POST, audit-exempt; full mesh 42s→2.3s at 14 peers |
| 0034 | [Iroh as substrate: Rust sidecar carrier](0034-iroh-sidecar-carrier.md) | accepted | Go peer unchanged on its wire; a Rust `ferriage-iroh` sidecar on localhost IPC dials peers by endpoint id over QUIC (hole-punch + relay fallback + E2E encryption); blobs/docs/gossip available at latest Iroh; wire freeze — no new HTTP peer↔peer endpoints until carrier lands; identity = endpoint id |
| 0035 | [Docs + blobs store: manifest → iroh-doc](0035-docs-blobs-store.md) | accepted | state-sync substrate becomes an iroh-doc (CRDT kv over iroh-blobs) under the unchanged ADR 0012 Go policy; author==peer identity so origin is intrinsic; HTTP /sync/* retired; amendment: shared namespace pin / ticket join (identity-derived namespace minted per-peer docs that never converged) + tombstone-wins projection, publish never re-authors copies, LWW-winner export; Layer 2.5 3-peer chaos green (fan-in, edit, partition, heal, delete) |
| 0036 | [Gossip discovery: one trusted seed, roster spreads itself](0036-gossip-discovery.md) | accepted | announcement-only gossip (never authority) under the doc namespace room; membership only via seed roster + read ticket over authenticated QUIC; `peer.json` gains `exclude_peers`/`max_neighbours` pinning; effective dial set = (pin-in ∪ gossip) − pin-out; convergence-proof obligation incl. seed-kill; MeshMap/ADR 0017 graph unchanged |
| 0037 | [Volume snapshots over iroh-blobs](0037-blobs-snapshots.md) | accepted | format-v2 blob-set snapshot (`{path, sha256, blob_hash, size}`): export imports files into the source blobs store, import fetches only missing blobs by hash and verifies BLAKE3 before install; v1 tar stays importable + `Accept: application/tar` export fallback; migrate chooses blob-set when both peers advertise `x-snapshot-v2`; restic/health-gate unchanged |
| 0038 | [Peer naming + read-only TOFU known-hosts reader](0038-peer-naming-known-hosts.md) | accepted | name = peer-local `.ferriage/peer-name` (never synced as a file — `.ferriage/` is sync-excluded by construction) but peer-reported: additive `name` on `GET /peer`, `PeerMeshSelf`, mesh rows, and `GET/PUT /peer/config` for editing (authors-in-normal); `GET /hosts/known` read-only exposes pinned host keys + fingerprints (2A — no mutation endpoints; trust management stays with SSH onboarding, ADR 0006) |
| 0039 | [Audit search: POST + offset, JSONL export](0039-audit-search-post.md) | accepted | `POST /audit/search` `{limit,offset,actor,action,since}` → `{entries,total}` is canonical; `GET /audit` stays unchanged for compat; `GET /audit/export` streams raw JSONL (no filters); read-only POST audit-exempt (ADR 0033 wire rule) |
| 0040 | [Adopted vs state stacks: capability matrix](0040-adopted-state-capability-matrix.md) | accepted | daemon-direct actions (services/logs/exec/console/stats) work on adopted; file-backed (deploy/down-v/remove/backup/update) 409 via `state.ErrAdopted`; migrate orchestrator is the only exception (I-091-06) |
