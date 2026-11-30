---
date: 2026-11-30
session: 097
slug: direction2-relay-dns
topics: [relay, dns, blobs, iroh]
---

# Session 097 — Direction 2 scoped (operator: relay/DNS discovery)

- Failure `blob_fetch: Unable to download` root cause: blobs Downloader gets only endpoint ids, no addresses; with relay disabled + empty bootstrap map no QUIC route exists, though docs mesh is 18/18.
- Direction 2 blocked live on this fleet: (1) no pkarr publish anywhere in sidecar, (2) relay.n0.iroh.link + pkarr.n0.iroh.link both NXDOMAIN here (named relays euc1-1 do resolve), (3) Minimal preset is direct-only — needs env-flag preset switch in build_endpoint.
- Next-session plan: pkarr publish on bind (env-gated), IROH_PRESET switch, then flip fleet and re-run p8->p15.
- Shelf alternative ready: thread FERRIAGE_IROH_ADDR to every sidecar (map already computed in test-peers.sh).
- No code changes this session (scoping); commit is docs only.
