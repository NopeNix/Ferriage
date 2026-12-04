---
date: 2026-12-04
session: 133
slug: snake-adr0046-multihop
topics: [mesh, snake, adr-0046, multi-hop, gossip, snake-peers]
---

# Session 133 — snake topology + ADR 0046 multi-hop routing (P1–P4 shipped, pushdown pending)

## What shipped (commits `013cb70`, `31fb044`; layer 1 6/0; NOT pushed)

ADR 0046 (`docs/decisions/0046-multihop-mesh-routing.md`, index row added):

- **P1 — discovery merge**: `Aggregator.Aggregate()` merges `POST /peer/mesh/expand` rows **verbatim** (reachable + offline, hostname/stats/sync_peers) instead of re-probing far candidates directly from the reporter (it has no route to them). Merged rows carry additive `via` (API type + OpenAPI field); the aggregator populates `Routes` (far id/URL → next-hop). MaxDepth default 3→16; `parseDepth` cap 10→32 (the 10 silently amputated chains).
- **P2 — next-hop proxy**: `peerCall` recursion with `X-Ferriage-Via` trail (append per hop, stripped at owner), hop limit 16, loop detection → `error_kind: loop`, SSRF guard preserved (unknown peers never dialed). Stack proxy `resolvePeer` accepts routed targets; WS upgrades forward via new `NextHopStream` hook (`serveWSVia`, dup Close'd body pattern from serveWSQuic). `cmd/peer` wires the transport (HTTP for URL hops, sidecar `RoundTripBudget` for peer_id hops). Only peer-id/stream paths need the sidecar; URL hops are HTTP.
- **P3 — stacks/stats routed**: `StacksHandler` fans out to Routes keys; range proxy GET+POST guards accept routed peers; identity for routed rows comes from the routing-table key.
- **P4 — direct vs seen gossip**: sidecar `Presence.direct` set (HyParView `NeighborUp` + successful dials via `remember()`); `gossip_direct` IPC field; carrier `GossipDirect()`; `cmd/peer` `effectivePeers()` unions direct only (was: flooded presence − the snake's exclude-pin hack is deleted from the script).
- Follow-ups: `fetchMesh` 30s floor (nested Aggregate probes its own peers under 3s; 3s budget starved nested hops entirely); `probe()` manifest best-effort (`reachable + manifest_err`, stats-last contract kept) — slow `DocEntries` no longer fails whole rows (was a pre-0046 test assumption, migrated); `viaAppend` + loop-check reference fixes.

Snake fixture: `scripts/snake-peers.yml` + `scripts/snake-peers.sh` (dev-A-B-C-D, per-link /24s, UI on `:8444`, per-peer bootstrap maps, phase 5 dev head). Live-verified: snake A–D all merge the full chain (`B/C/D reachable via X`, 0 sync failures, neighbor-only effective sets **without** exclude pins). Dev peer (`c3e307`, `:8435`) recreated from the `skeleton` image built from this checkout; test-peers fleet untouched and healthy.

## Blocker (root-caused, not fixed — next session)

`CarrierFetcher.GetMesh` decodes the expand response with a **2MB `LimitReader`**. Nested depth-16 expansions carry the full `stats_history` ring (60 samples) per peer plus sync statuses — from `c3e307` the nesting through A pulls in dev's 5 mesh-fleet peers' full histories and exceeds 2MB, so the decode fails and the hidden frontier silently shrinks to A-only. Hence: **Mesh Map on `:8435` still draws dev → A only** ("1 unresolved config entry" is the A→B edge). The snake peers' 4-peer nested walks fit under 2MB and merge fully — this is why merge proved correct there while c3e307 shows the gap.

Fix candidates (next session, in order): (1) raise the GetMesh/expand decode cap (and `StatHistory` trim in nested expansion — the wire doesn't need 60 samples three hops deep); (2) re-verify from `:8435` Mesh Map; then S3 (file D→dev), S2 (proxy to D), S4 (partition/heal).

## Costly lessons

- **DinD has no python3/no jq** — `scripts/snake-peers.sh` must do in-container JSON rewrites with awk/sed only; a python3 exec inside a DinD peer fails silently (got re-discovered the hard way). Pinned JSON files are formatted text; awk `"exclude_peers": [` → `[]` is sufficient.
- Bind-mounted binaries: `.test-peers-bin/ferriage-peer` is mounted `ro` into DinD peers, so host rebuilds need a **container restart** to take effect (the bind is live content, but a running process caches the old image). `docker cp` into a ro bind fails `read-only` — never copy over it; replace the host file + restart.
- `file` fields: passing `sync_peers`-only PUTs to `/peer/config` keeps live `exclude_peers` (omitted-field-keeps semantics); migration from pinned excludes needs an explicit `{"exclude_peers":[]}` — validated by 400 otherwise (API returns 400 on unknown key?) — check `PUT /peer/config` acceptance for empty exclude on old binaries.
- Recreate drops `docker network connect` attachments: the dev peer's `snake_snake-ui` attach (`.30`) must be re-connected **after** every `--force-recreate`, before expecting hints to dial.
- Expanded evidence stores: `gossip_peers ok n=…` logs show seen vs direct counts — quickest signal that P4 is alive without parsing IPC.
- Rust changes need a Docker build (`rust:1.91-alpine` + musl-dev), ~3 min first time; no host cargo on the dev box.
