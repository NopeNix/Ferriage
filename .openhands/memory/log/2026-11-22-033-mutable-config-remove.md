---
date: 2026-11-22
session: 033
slug: mutable-config-remove
topics: [phase5, peer-config, remove, adr-0016]
---

# Session 033 — WP 5.2.2 backend: mutable peer config + host removal (ADR 0016)

## Done
- **ADR 0016 accepted** (operator sign-off): `.ferriage/peer.json`
  + `GET/PUT /peer/config` (env = bootstrap-only, file wins,
  live swap without restart) + `POST /hosts/remove` SSH
  teardown (volume always kept, optional node backup,
  unlink from mesh config). Operator decisions: keep
  volume, optional backup checkbox, full mutable config
  (not honest-copy), session split 033 backend / 034 UI.
- **`internal/peerconfig`** (new): file load (absent =
  env seeds, invalid = fatal), atomic temp+rename save,
  validate (http(s) URL + host, trim/trailing-slash
  normalize, dupe + self + >64 reject), `Remove` for
  the mesh unlink. `source` ("file"|"env") reported.
- **Live swap:** `sync.LoopWith`/`SyncOnce` peers param
  widened to `any` ([]string for tests, PeerList getter
  in prod) — reads per tick; `meshread.Aggregator.Peers`
  likewise. Cmd/peer passes the provider everywhere:
  sync loop, meshread, onboard config-drop, and
  `peerconfig.RegisterWith` (GET/PUT, publishes
  TopicStacks). The env-var freeze is gone.
- **`POST /hosts/remove`** in `internal/onboard`
  (reuses SSH Runner/Client, TO-FU, key-only):
  ssh → backup (docker exec into host peer, node restic
  backup through its own `/backup/run`; aborts removal
  when the snapshot isn't returned — fail closed) →
  `compose down` (never -v) → verify-down (best-effort)
  → config-drop (unlink from this peer's list).
  Publishes TopicStacks; notify `remove.ok/failed`
  (closed set grows).
- **Wire:** `PeerConfig`/`PeerConfigSet`/`RemoveRequest`/
  `RemoveResponse` in `internal/api` + OpenAPI paths and
  schemas + drift test cases; web `types.ts` regenerated
  (52 interfaces, 4 new).
- **Twins:** CLI `ferriage peer config get|set`,
  `ferriage hosts remove … --backup --peer-url`; MCP
  `get_peer_config`, `set_peer_config`, `remove_host`
  (19→22).
- **Layer 1 6/0.** Live proof on ephemeral peer :18933:
  env feeds meshread (2 dead rows) → PUT drops one
  (1 row, mesh follows live) → invalid PUT 400 (live
  list untouched) → restart with different env, file
  wins. Full round-trip over SSH (localhost sshd):
  onboard `nopenix/ferriage:skeleton` :18099 → mesh
  reachable 2 entries → `hosts remove --peer-url` (ssh,
  compose-down, verify-down, config-drop all ✓) →
  port dead, `ferriage_state` volume survives, mesh
  dropped the peer without restart.
- **Dev stack rebuilt/redeployed** ( §10.5) at HEAD
  `11bfafe`: peer + UI healthz ok, `/api/peer/config`
  live (`{"sync_peers":[],"source":"env"}`), mesh honest
  single-peer. Commit pending (this session's).
- **No UI changes** (per split): types.ts regenerated
  but nothing consumes the new endpoints yet — session
  034 wires them.

## Operator asks / notes
- **ADR 0006 references `FERRIAGE_ONBOARD_ALLOW_LOCAL=1`
  localhost-refusal, but that guard does not exist in
  the code** — localhost onboard worked with no env.
  Follow-up: implement the refusal (or amend ADR 0006).
  Live sshd on this box makes the footgun real.
- The live remove proof's `ferriage_state` volume on
  this host still holds the onboarded peer's state
  (proof of volume-keep). Nothing else depends on it.
- `sync.LoopWith` now accepts `any` for peers — a
  wart, deliberate: keeps the mesh/sync tests passing
  with plain slices while prod passes the provider.
  If it spreads, revisit with a typed interface.

## Next
- Session 034 (UI): delete Nodes section, Peer
  Performance placeholder under Mesh, Peer List table
  on `/peer/mesh` + `OnboardHost` as add, per-row
  Remove with confirm dialog + optional backup
  checkbox, wired to `/peer/config` + `/hosts/remove`.
