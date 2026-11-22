---
date: 2026-11-22
session: 033
slug: mutable-config-remove
topics: [phase5, peer-config, remove, adr-0016]
---

# Session 033 — WP 5.2.2 backend: mutable peer config + host removal (ADR 0016)

## Done
- ADR 0016 accepted (operator sign-off). Decisions:
  remove keeps the volume, optional backup checkbox,
  **full** mutable config (not honest-copy), split the
  work — 033 backend, 034 UI.
- `internal/peerconfig` (new): `.ferriage/peer.json`,
  atomic save, validation, env-bootstrap/file-wins,
  live atomic swap. Sync loop + meshread read the live
  list per tick / per request — no restart after PUT.
- `GET/PUT /peer/config` handlers (validate → save →
  swap → TopicStacks). Typed API + OpenAPI + drift
  cases; web types regenerated (52 interfaces).
- `POST /hosts/remove` (SSH teardown in `internal/onboard`):
  optional node backup on the host peer first (aborts
  if restic isn't configured), `docker compose down`
  (never -v), config-drop unlinks the peer from this
  peer's mesh config. Audit via middleware, notify
  `remove.ok/failed`.
- Twins: CLI (`peer config get|set`, `hosts remove`),
  MCP 19→22 (`get/set_peer_config`, `remove_host`).
- Layer 1 **6/0**; live proof on ephemeral :18933
  (PUT → mesh follows live, invalid PUT 400, restart =
  file wins) + SSH round-trip (onboard :18099 → remove
  with unlink → volume survives, mesh drops it).
- Dev stack rebuilt + redeployed at `11bfafe` (§10.5):
  peer + UI healthz ok, `/api/peer/config` live, mesh
  honest single-peer. `ferriage-nbg.sec.nopenix.de`
  runs this session's backend now.

## Operator asks / notes
- **ADR 0006's `FERRIAGE_ONBOARD_ALLOW_LOCAL` localhost
  refusal does not exist in code** — localhost onboard
  just worked. Either implement it or amend ADR 0006.
- The `ferriage_state` volume left on this host from
  the proof is harmless (proof of volume-keep).
- No UI changes this session (per split); `types.ts`
  has the new interfaces un-consumed.

## Next
- **Session 034 (UI)**: delete the Nodes section,
  move Peer Performance placeholder under Mesh, Peer
  List table (`/peer/mesh` + `OnboardHost` as "add a
  peer"), per-row Remove dialog (confirm + optional
  backup checkbox) → `/hosts/remove`, `/peer/config`
  integration, baselines. Also: the ADR 0006 localhost
  guard question above.
