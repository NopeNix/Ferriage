---
date: 2026-12-04
session: 130
slug: fleet-5-peer-mesh
topics: [mesh, test, default, fleet]
---

# Session 130 — Default test mesh: 5 test peers + dev peer, 2 UIs

Operator ask: "spin up a mesh of 5 peers and 2 ui's and make this our new default when it comes to testing with our mesh."

## What changed

- Old 18 DinD test peers (`p1`–`p18`) wiped (`--wipe`) and removed from `scripts/test-peers.yml`, `scripts/test-peers.sh` (`PEERS=(p1..p5)`), and `scripts/dev` overlay. Trim was deliberate: the 18-peer fleet carried ~1GB of image volume per DinD and was slow to recreate; 5 peers still give distinct stacks/hostnames/down-peer coverage.
- Default mesh is now **6 peers + 2 UIs**: 5 DinD test peers (`p1`–`p5`, stacks `web`/`data`/`cache`/`tools`/`api`) + the dev peer (`deploy-peer-1` on `:18080`, UI1 `:8435`) + **ui2** (`:8436`, same `nopenix/ferriage-ui:skeleton` image, attached to test-p2 with `FERRIAGE_PEER=http://ferriage-test-p2:8080`) — proving the UI-is-a-mesh-participant contract (BFF proxies to the peer beside it).
- `scripts/dev refresh-ui` recreates ui2 too; test-peers overlay mounts host `web/dist` + `web/bff` into ui2 for the fast loop. `scripts/test-peers-README.md` + `docs/deployment.md` updated; re-widening = add `pN` service + `PEERS` entry.

## Live proof

- `scripts/test-peers.sh up`: 5/5 test peers healthy, bootstrap map 6 entries (`/tmp/bootstrap-map.txt`), dev + test peers recreated with map baked in.
- `GET /peer/mesh` on `:18080`: 6/6 reachable; stacks per peer verified (`web`/`data`/`cache`/`tools`/`api` on test-p1..p5).
- `:8435/healthz` + `:8436/healthz` both 200 (commit `8df656b`); ui2 `/api/peer` returns test-p2's `peer_id` — second UI reaches the mesh from a different peer.
- `scripts/dev check`: test peers 5 running, 0 stale, mesh 6/6.

## Not done / next

- Browser proof of ui2's Mesh Status + Peers pages (API proof exists; Chrome capture was out of scope for this infrastructure session).
- No code / wire changes — only compose + shell. Layer 1 untouched (no Go/TS touched; `bash -n` + `docker compose config` validation only).

## Commits

Pending — this memory index update + handover wrap-up in the same commit (not pushed).
