---
date: 2026-12-05
session: 136
slug: union-map-reattach
topics: [mesh, snake, scripts, union-map, refresh-go]
---

# Session 136 — union bootstrap map + snake-head re-attach in refresh-go

## Problem (135's open item #1)

`refresh-go` recreates deploy-peer-1 from `/tmp/bootstrap-map.txt`
(fleet only) — every refresh dropped the snake head wiring; 134/135
manually restored it each time.

## Landed (committed locally, NOT pushed)

- **test-peers.sh**: snake head (A) discovered when the snake stack
  is up; its hint (`A=172.31.20.10:19401`) appended to the union
  bootstrap map, `SNAKE_A_ID` exported so `wire_mesh` pins dev =
  fleet ∪ {A} (deduped both ways — snake phase 5 dedup append
  added).
- **Corrupt dev entry fixed**: the dev map entry was
  `172.21.0.4172.31.20.30:46695` — a ranges-over-all-networks
  `docker inspect` concatenated deploy_default + snake_snake-ui
  IPs. Now deploy_default-scoped (fallback: first IP).
- **snake-lib.sh** (new): `snake_head_reattach` extracted from
  snake-peers.sh phase 5, shared. Bakes the UNION dev map
  (fleet entries from bootstrap-map.txt + A, dedup'd by peer_id)
  — an A-only map clobbered the fleet hints and took p1–p5
  offline (caught live). Keeps the fast overlay so refresh-go
  doesn't silently swap back to the image binary.
- **scripts/dev**: `snake_reattach` runs after the dev recreate
  in both `refresh-go` and `refresh`; no-op when the snake is down.
- **test-peers-entry.sh**: seed `wget` time-boxed `-T 10` (BusyBox
  wget has no default timeout — a slow dev peer wedged every
  fresh test peer's entrypoint for minutes behind this fetch).

## Verified live

- 3× `refresh-go` (one interrupted by operator Ctrl-C on a
  host-load stall, two clean): re-attach fired once per run
  (`A: re-pinned [B,dev]`, `dev: pinned [fleet,A]`), A reachable
  immediately in the script's own `check`.
- Depth-16 after run 3: fleet p1–p5 + A + B via A + C via B —
  the chain extends further than 135's (load permitting).
- Map file: dev entry `172.21.0.4:37191` (was corrupt), A appended.
- Layer 1 6/0 (one web flake under load — Migrations isolated
  re-run + full-suite re-run: 259/259).

## Still open

- **/peer handler wedge** (see below) — blocks refresh-go end-to-end
  under load; 135's 2s GossipDirect bound did not fully fix it.
- S2 (proxy to D), S3 (D→dev file / ns mismatch), S4 (partition/heal)
  unchanged.

## Costly lessons

- **Recreate-with-overlay wipes the previous overlay's env**: the
  snake dev-map bake replaces `FERRIAGE_IROH_ADDR` unless unioned
  with the existing map. Any map-baking step must merge, not replace.
- **The image binary ≠ bindir binary trap extends to scripts**:
  test-peers.sh's internal dev recreate uses the image only, so
  fast-loop iterations silently revert to image code (the
  11:01 wedged process was running the 09:42 image build... and
  the bindir binary — both wedge, see below).
- **`/peer` handler wedge, unresolved**: goroutine dump showed
  140+ `GossipDirect` goroutines stuck in `ReadBytes` ("IO wait,
  18 minutes") from `sync.(*Handler).peer` → `effectivePeers`
  → `call()`, despite a 2s ctx. Local repro proved
  SetDeadline+ReadBytes times out correctly at 2.000s — so the
  ctx reaching `call()` in the peer is NOT the 2s one, or
  SetDeadline silently fails (`_ =` ignores the error) for
  some fd state. Candidates: (a) ctx without deadline from an
  older code path still in a binary, (b) `SetDeadline` error
  on unix sockets whose fd isn't pollable in some state,
  (c) sidecar accepts + streams without newline (ReadBytes
  deadline should still fire — so this argues (a)/(b)).
  Next session: check the error return of SetDeadline and
  the exact ctx identity at the call site; consider
  `SetReadDeadline` on the dial itself + a watchdog that
  kills the peer after N wedged handlers.
