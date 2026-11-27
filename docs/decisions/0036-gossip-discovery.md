---
status: accepted
date: 2026-11-27
---

# 0036 — Gossip discovery: one trusted seed, then the roster spreads itself (WP-4 substrate)

## Context

Today a peer connects only to peers it is *configured* to know
(`FERRIAGE_PEER` + `PUT /peer/config`, ADR 0016), with transitive
*revelation* of configured links via `GET /peer/mesh` (ADR 0017)
and the known-set POST (ADR 0033). Configuring a mesh is manual:
every host must be handed every other host's id/invite. The
operator asked whether the mesh could build itself, and decided
the shape in plain terms (2026-11-27): *"a private mesh just
needs some point to start at — if we give it only its first
neighbor and from there on everything works."*

Three shapes were on the table:

- A well-known global gossip room (every Ferriage install shares
  one meeting place, then namespaces carry the separation).
- A private label-derived room (topic = a secret mesh code).
- **Anchor + roster**: one trusted seed at onboarding; the roster
  then spreads peer to peer by gossip.

This ADR records the third as the decision. The first was
rejected because a global room is a shared lobby: fine for a
single home mesh, but its separation is namespace-only — the
label gives *separation* (no accidental cross-talk) but **zero
protection**, since a label is a name, not a lock. The second was
rejected for a structural reason: a room topic derived from a
namespace the peer doesn't have yet can't be joined before the
ticket arrives. Both put separation pressure on the discovery
layer, where it doesn't belong.

## Decision

### 1. One trusted seed, handed out at onboarding

A new host receives exactly one thing at onboarding: the
identity of **one existing mesh peer to anchor on** — its
endpoint id (+addr hint where the operator has one), the same
seed `FERRIAGE_PEER` already carries (ADR 0006 onboarding
already renders the operator peer into the new host's compose).
No mesh code, no label, no global room. The seed is the *only*
trust input discovery accepts. Everything else is derived.

### 2. Gossip is announcement-only discovery, never authority

Each peer's sidecar joins a **gossip room whose topic is the
mesh doc's namespace id** (`blake3` derivations are not needed:
the room topic IS the namespace id, learned at join). Presence
messages are `{peer_id, addr_hint, version}` — hints for the
dial cache, never identity claims:

- Gossip is **best-effort presence**, not membership. A peer
  that merely announces is *seen*, never dialed, never synced
  with, never imported for state.
- The `GET /peer` roster (`sync_peers` on the wire, ADR 0017) is
  served only over an **authenticated QUIC connection** (the
  endpoint key proves identity). A stranger knocking under the
  mesh's name receives no roster and no ticket — the roster
  answer itself is the keyhole.
- Membership is acquired exactly one way: **the seed's roster**
  (or a further roster learned from an already-trusted peer —
  the transitive walk, ADR 0017/0033 unchanged) plus **the doc
  read ticket** (WP-3 `GET /peer/doc`, import-once). A host only
  ever joins the mesh whose seed it was given.

This is Lock 2 of the security boundary: *stranger announces →
we see it → we never dial, never sync, never import.* It is
pinned by a test in this WP, not by an implementation promise.

### 3. Rosters spread the mesh; convergence is the proof obligation

The effective dial set for `doc.start_sync`, the sync pull list,
and `GET /peer/mesh` is:

```
effective = (pin_in ∪ gossip_neighbours) − pin_out, capped at max_neighbours
```

where `pin_in`/`pin_out`/`max_neighbours` extend
`.ferriage/peer.json` (below) and *gossip_neighbours* is the
sidecar's currently-speaking neighbour table. The `sync_peers`
wire field continues to report the **effective** set, so MeshMap
draws gossip edges with no UI or wire change (ADR 0017's graph
model is untouched — edges are still derived from (gossip-
discovered) neighbour lists exactly as they were derived from
configured lists).

**Convergence acceptance (the non-negotiable test):**

- Fresh 14-peer test mesh, **zero `PUT /peer/config`**: every
  peer anchors on its seed (the dev peer / one friend hint),
  the roster spreads, all peers converge within <1 min and
  MeshMap shows the full graph.
- **Kill the seed mid-proof**: the remaining mesh still converges
  — if it only holds together while the seed lives, it is a star,
  not a mesh.
- A peer started later joins via its seed and pulls state from
  the converged mesh.

### 4. `PUT /peer/config` survives as pinning / max-fanout preference

`peer.json` gains three fields; `GET /peer/config` reports the
*configured* list as before and never the gossip-derived set:

| Field | Meaning | Default |
|---|---|---|
| `sync_peers` | pin-in: always dialed, gossip or not (legacy behavior preserved) | env seed (ADR 0016) |
| `exclude_peers` | pin-out: never dialed even when gossip finds them | `[]` |
| `max_neighbours` | fanout cap on the effective set | 64 (`peerconfig.MaxPeers`) |

The operator no longer needs config to *grow* the mesh — only
to pin a peer in/out or cap fan-out.

### 5. What does *not* change

- **Identity**: endpoint id = peer_id; gossip never accepts a
  peer's identity on a peer's word alone — the endpoint key
  proves it (the scope fence from the WP spec).
- **The doc**: namespace, author==identity, ticket join
  (ADR 0035) are untouched; gossip supplies *dial candidates*
  for `start_sync`, not doc identity.
- **Tombstone/sync policy** (ADR 0012), API style (ADR 0033),
  the carrier (ADR 0034), and wire freeze (no new HTTP
  peer↔peer endpoints — the roster rides the existing
  `/peer` field over the existing carrier).
- **Mesh independence**: gossip is best-effort; a peer whose
  gossip finds nothing (sidecar down, no seed) still serves its
  operator API and degrades to pin-in-only — never "management
  dead" (CONCEPT req. 9).
- **No paid relay fallback, no new relay operator process**:
  hole-punching on public NATs; N0 preset relays only as Iroh
  itself falls back (WP spec scope fence).

## Scope fence

- Volume-snapshot blobs are WP-5 (state-file blobs only here).
- Blobs snapshots unchanged in shape (§5 above).
- No new persistent state beyond `peer.json` fields and the
  sidecar's in-memory presence cache (ephemeral; a restart
  re-discovers the mesh).

## Consequences

- Adding a host costs the operator one thing: a seed (already
  the onboarding flow's rendered peer). The roster, the ticket,
  and the topology all arrive by gossip.
- At scale, a mesh hears only its own roster — rosters never
  cross meshes because a roster is only answered to an
  authenticated QUIC peer that already holds the ticket.
- The dev/test proof is one friend hint (`FERRIAGE_IROH_ADDR`)
  + the namespace pin, not 14 preconfigured ids: if gossip
  convergence can't be proven hermetically that way, the
  fallback is a local `iroh-relay` container in
  `test-peers.yml` — recorded here so the plan B is a decision,
  not a surprise.
- Multi-mesh operators stay isolated by construction: each mesh
  has its own namespace, room, ticket, and roster.

## WP-4 work-package contract

Assumes: WP-2 dial-by-id + WP-3 ticket join (both shipped).
Hands to WP-5: *"peer discovery is a mesh property"* — dial-by-id
+ gossip-discovered candidates are the input to blob snapshot
transfer.
