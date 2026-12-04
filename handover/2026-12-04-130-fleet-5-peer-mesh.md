---
date: 2026-12-04
session: 130
slug: fleet-5-peer-mesh
topics: [mesh, test, default, fleet, ui2]
---

# Session 130 — Default test mesh: 5 test peers + dev peer, 2 UIs

## Summary

Operator ask: make **5 peers + 2 UIs** the new default test mesh. Built it: old 18-peer DinD fleet wiped and trimmed to `p1`–`p5`; a second UI (`ui2`, `:8436`, attached to test-p2) added to `scripts/test-peers.yml`. The dev peer (`deploy-peer-1`, `:18080`, UI1 `:8435`) is the 6th peer, so the fleet is **6 peers + 2 UIs**. `GET /peer/mesh` shows 6/6 reachable; both UIs healthy; ui2's `/api/peer` returns test-p2, proving UI-from-any-node. Fast loop updated (`refresh-ui` recreates ui2; overlay mounts host dist+BFF); docs (`test-peers-README.md`, `docs/deployment.md`) say trim rationale + how to widen.

## Live state (dev home box)

- UI1 `http://127.0.0.1:8435` (dev peer) + UI2 `http://127.0.0.1:8436` (test-p2) — both auth-off, 200.
- Mesh: dev peer `c3e30701` + p1 `c419f572` (web) + p2 `bf396e02` (data) + p3 `4bddbc26` (cache) + p4 `81c4c833` (tools) + p5 `b8058a28` (api). Bootstrap map at `/tmp/bootstrap-map.txt` (6 entries).
- Reproduce: `bash scripts/test-peers.sh up` then `bash scripts/test-peers.sh --status`.

## Not done

- Browser-level proof of ui2's Mesh Status / Peers pages (API proof only this session). If asked, screenshot ui2 against the Mesh Status baseline.
- No Go/TS code touched; no layer-1 run needed (compose + shell only, syntax/compose-validated).

## Commits

Pending — single commit with memory log + this handover (not pushed, per §6).
