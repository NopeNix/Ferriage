---
status: accepted
date: 2026-11-28
---

# 0038 — Peer naming and a read-only TOFU known-hosts reader (ROADMAP 5.2 #6)

## Context

ROADMAP Phase 5.2 item 2 (Peer List, session 034) shipped with two
open decisions carried forward: peers are identified only by their
peer_id (64-hex) / hostname, and `.ferriage/known_hosts` (the TOFU
store of ADR 0006) has no API reader. The operator picked **1A**
(name synced mesh-wide) and **2A** (read-only known-hosts) on
2026-11-28.

## The synced-file trap (why the name is *reported*, not *synced*)

"Synced mesh-wide" cannot mean a synced file: `BuildManifest`
never walks `.ferriage/` (like `identity`, `ledger`, `peer.json`),
and a state-root file would be ambiguous with stack dirs. The
name therefore lives peer-locally in `.ferriage/peer-name`
(newline-trimmed text, validate: 1–64 chars, no control chars,
no path separators) while the *peer itself* reports it:

- additive `name,omitempty` on `GET /peer` (`PeerResponse`) and
  the mesh self row `PeerMeshSelf`, so a naming peer that serves
  the field never breaks an older reader;
- `meshread.probe` forwards `PeerResponse.name` onto its
  `PeerMeshPeer` row (another additive field), so name flows to
  every peer's aggregation without a new endpoint;
- no sync-wire change, no tombstone/LWW surface — authorship is
  intrinsic (a peer can only name itself), so there is nothing to
  reconcile.

The name is edited through the existing mutable-config surface:
`GET|PUT /peer/config` gains an additive `name` field (PUT lets
the operator set the peer's *own* display name; omitted keeps the
current value). A new `GET /peer/name` is deliberately *not*
added — one endpoint, additive field.

## Known-hosts reader (2A, read-only)

`GET /hosts/known` (peer-local read of `.ferriage/known_hosts`)
returns the pinned host entries — host, key algorithm, SHA256
fingerprint recomputed from the stored base64 key — plus
`pinned: true` (the env pin file `FERRIAGE_SSH_KNOWN_HOSTS`
takes precedence when configured). No mutation endpoints: pinning
and unpinning stay with the SSH onboarding flow (ADR 0006);
surfacing what the peer trusts is the gap, managing trust in
the UI is a follow-up. POST-reads do not apply: the payload is
none, ADR 0033 is untouched (query- and body-free GET).

## Consequences

- Peers/Topology render the friendly name with peer_id
  fallback; updates arrive via the existing `stacks` SSE topic
  on PUT (mesh view changed).
- CLI (`ferriage peer name`) + MCP (`get_peer` tool surface)
  gain the read twin; origin-aware UI editing reuses the
  `api.PeerConfig` contract.
- Back-compat: older peers omit `name`; the UI falls back to
  the 12-char peer_id title it shows today.
