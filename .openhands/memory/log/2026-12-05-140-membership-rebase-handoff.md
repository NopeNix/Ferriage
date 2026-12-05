---
date: 2026-12-05
session: 140
slug: membership-rebase-handoff
topics: [mesh, namespace, membership, rebase, carrier, handoff]
---

# ADR 0048 membership + rebase implemented; storm blocks proof

- Tree-local (uncommitted): ADR 0047 guard + `joinMeshDoc`, ADR 0048
  `namespace` in peer.json/config, `POST /peer/namespace/rebase`,
  join rule honors intended ns.
- Carrier storm fixes in tree but NOT live: roster-gated
  `start_sync`, 30s `RoundTripBudget` for ticket fetches,
  Rust-side mutex dropped before `start_sync` await.
  `cargo check` clean in docker; sidecar not yet rebuilt.
- Live: intended ns `60697fd5` pinned on dev + snake a/b/c/d.
  B/C/D still `4bccddb0`. Rebase B/C/D→A = 502 (closed-conn storm,
  `doc namespace` 502s on B/C/D self-side) — root cause of the
  `use of closed network connection` failure is still the
  sidecar-side doc-mutex stall under the siderecar storm.
- Next agent: rebuild sidecar, restart snake, gate on `/peer/doc`
  200 on B/C/D, then rebase + new D probe → dev. Do NOT rebase
  blind — old `s3probe` on D is stale.
- Layer 1 6/0 mid-session (re-check after gofmt); nothing pushed.
