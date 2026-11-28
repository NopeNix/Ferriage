---
date: 2026-11-28
session: 83
slug: peer-naming-known-hosts
topics: [naming, known-hosts, ADR-0038, mesh]
---

# Session 083 — Peer naming (1A) + read-only TOFU known-hosts (2A)

Merged `wp4-gossip-discovery` → `main` (fast-forward at 163a2c5;
not pushed — operator-gated). ADR 0038: **1A** naming mesh-wide,
**2A** read-only known-hosts.

Key architecture call (worth remembering): "synced file" is
impossible — `BuildManifest` excludes `.ferriage/` by
construction — so the name is peer-local (`.ferriage/peer-name`)
but peer-*reported* on `GET /peer`, `PeerMeshSelf`, and mesh
rows via `meshread.probe` forwarding `PeerResponse.name`.
Authorship intrinsic, zero sync-wire change, additive
`name,omitempty` everywhere. Editing rides `PUT /peer/config`
(pointer distinguishes omitted vs explicit-clear).

Known-hosts: `GET /hosts/known` read-only, fingerprints via
`ssh.ParseAuthorizedKey` (NOT `ssh.NewPublicKey` — that one
rejects the known_hosts base64 form). `pinned=true` when
`FERRIAGE_SSH_KNOWN_HOSTS` wins. CLI `ferriage hosts known`,
MCP `get_known_hosts` (read-only tools only).

Also: `FERRIAGE_PEER_URL` gen from the *old* dev peer silently
drops new fields — regen web types against a freshly built
peer when the contract grows. Full routine 68/0.
