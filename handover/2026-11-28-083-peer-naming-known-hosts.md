---
date: 2026-11-28
session: 83
slug: peer-naming-known-hosts
topics: [naming, known-hosts, ADR-0038, mesh]
---

# Session 083 — Peer naming (1A) + read-only TOFU known-hosts (2A)

Merged `wp4-gossip-discovery` → `main` (fast-forward, `163a2c5`;
not pushed — operator-gated). Then shipped ADR 0038 (ROADMAP 5.2
#6): **1A** synced-mesh-wide naming, **2A** read-only known-hosts.

**Naming (1A, implemented as peer-reported):** a "synced file"
is impossible — `BuildManifest` never walks `.ferriage/` (same
rule as identity). So `.ferriage/peer-name` is peer-local while
each peer *reports* it: additive `name` on `GET /peer`
(`PeerResponse`), `PeerMeshSelf`, `PeerMeshPeer` mesh rows
(`probe()` forwards `PeerResponse.name`), editable via
`GET|PUT /peer/config`. Authorship is intrinsic — a peer can
only name itself — so no LWW/tombstone surface. Default unset
renders peer_id everywhere (zero behavior change for unnamed
peers). UI: Peers rows + MeshMap labels prefer the name,
subtitle keeps peer_id; name editors live in the MeshConfig card.
CLI: `peer config set --name`; MCP: name rides `get_peer`.

**Known hosts (2A):** `GET /hosts/known` (read-only — no mutation
endpoints per your call) returns pinned host keys with SHA256
fingerprints recomputed via `ssh.ParseAuthorizedKey`; `pinned=true`
when the env pin file wins. CLI: `ferriage hosts known`; MCP:
`get_known_hosts` (2A = no mutation tools). UI: KnownHosts card
in the actions dialog.

Tests: `internal/peername` + `internal/onboard/known_test.go` (Go),
`PeerList.name.test.tsx` (4 web tests, 173 total web tests green);
OpenAPI drift passes; full routine **68/0**.

## State
- Dev stack rebuilt at this commit, verified on `:8435`.
- Branch state: on `main` at this commit; `wp4-gossip-discovery`
  still exists locally pointing at the merge base. **Not pushed**
  — push is yours.

## Next
ROADMAP §6 (Settings → Defaults per-peer update default +
Notifications split), then Phase 5.3 ship gate.
