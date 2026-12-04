---
date: 2026-12-04
session: 133
slug: snake-adr0046-multihop
topics: [mesh, snake, adr-0046, multi-hop, gossip, snake-peers]
---

# Session 133 — snake topology (dev-A-B-C-D) + ADR 0046 multi-hop routing

Operator ask: simulate mesh scenarios where peers exchange data with **no direct connection** (snake, not mesh), make `c3e307…` (dev peer, `:8435` UI) part of it, then ship the long-term sustainable fix ("do all!").

## Landed (committed locally, NOT pushed)

- **ADR 0046** (`docs/decisions/0046-multihop-mesh-routing.md`) + README index row.
- **P1 — discovery merge**: expand rows merged verbatim + `via` + Routes table; MaxDepth 3→16; parseDepth 10→32.
- **P2 — next-hop routing**: `peerCall` recursion + `X-Ferriage-Via`, hop-limit/loop, SSRF guard kept; proxy + WS (`serveWSVia` via `NextHopStream`); `cmd/peer` router wired.
- **P3 — stacks/stats routed**: fan-out includes routed peers; range proxy guards accept routed targets.
- **P4 — direct vs seen gossip**: `Presence.direct`, `gossip_direct`, carrier `GossipDirect`, `Effective(direct)`. Exclude-pin hack removed from the snake script.
- Follow-ups: `fetchMesh` 30s floor; manifest best-effort (`manifest_err`); snake script DinD-safe (awk rewrite, no python3 in DinD).
- **Layer 1: 6/0.** Rust sidecar builds via Docker (`rust:1.91-alpine`); Go builds host-side (`CGO_ENABLED=0`).
- **Snake fixture**: `scripts/snake-peers.yml` + `scripts/snake-peers.sh` (phases 1–5, dev head on `snake_snake-ui` at `.30`). Live: A–D merge the full chain; effective sets neighbor-only with zero failures and zero exclude pins. Dev peer recreated from `nopenix/ferriage:skeleton` built from this checkout; snake peers run bindir binaries (Go) + freshly built sidecar; test-peers fleet (p1–p5) untouched, healthy.

## Why you still see only snake-a on the Mesh Map (:8435)

`c3e307`'s expand **also** has to carry the nested rows of its 5 fleet peers (full 60-sample stats histories each) plus the whole snake — that total exceeds the hard **2MB `LimitReader`** in `CarrierFetcher.GetMesh` (`internal/meshread/meshread.go`), so the decode fails and the frontier silently shrinks to A. The snake 4-peer trees fit under 2MB, which is why merge verified there while dev shows the gap. It's a payload-cap bug, not a routing bug.

## Next session (in order)

1. **Fix the expand cap**: raise/remove the 2MB `LimitReader` (and/or trim `stats_history` in nested expands — 60 samples at depth N is the real bulk).
2. Rebuild + redeploy dev peer; confirm `:8435` Mesh Map shows `dev → A → B → C → D`.
3. **S3**: D→dev file propagation proof.
4. **S2**: UI proxy to D through the chain (compose/stats/logs/console).
5. **S4**: partition (`docker network disconnect`) + heal; B stop.
6. Screenshot baselines + memory/handover update.

## Operator notes

- `:8444` snake UI is a spare; the UI you use is `:8435` (`c3e307…`).
- Recreations drop the `snake_snake-ui` attach on deploy-peer-1 — reconnect it (`172.31.20.30`) after any recreate.
- Nothing pushed to origin; merges stay operator-gated per AGENTS §6.
