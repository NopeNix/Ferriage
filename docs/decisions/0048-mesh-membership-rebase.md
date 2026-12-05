---
status: accepted
date: 2026-12-05
---

# 0048 — Mesh membership + explicit rebase

## Context

ADR 0047 made namespace joins safe (a content-bearing peer refuses a
different namespace) but left membership *implicit*: the first reachable
neighbor's ticket still wins for an empty peer, and a genuinely divergent
peer can only be healed by manually deleting `.ferriage/iroh-doc.json`
and restarting. Two namespaces can both gain content and then refuse each
other forever. **Membership needs to be an explicit operator fact**, not a
consequence of dial order.

## Decision

Separate **membership** (which mesh am I part of) from **replication**
(doc sync, already epidemic once the namespace matches):

1. **Intended namespace is a peer-local operator fact.** It lives in the
   peer's mutable config (`peer.json`) as `namespace`, reachable via
   `GET/PUT /peer/config` (ADR 0016, no restart). When unset, the peer
   accepts the first reachable neighbor's namespace (fresh bootstrap —
   unchanged). When set, the peer joins *that* namespace: an empty head
   switches to it; a content-bearing head on a different namespace stays
   put and logs divergence until the operator rebases.
2. **Explicit rebase endpoint.** `POST /peer/namespace/rebase`
   with `{"peer_id": "<destination peer>", "confirm": true}`:
   fetches the destination ticket over the carrier
   (`GET /peer/doc`), records a backup marker in the audit log with
   both namespace ids, imports the destination ticket (replacing the
   pin), and returns `{namespace, backed_up:true}`. Idempotent —
   rebasing to the current namespace is a no-op success. CSRF/auditing
   follow the peer's normal middleware; the endpoint is POST-per-ADR-0033.
3. **The ADR 0047 guard stays the last line of defence.** Rebase is
   the only legitimate cross-namespace move; the periodic convergence
   check still refuses unguarded switches.
4. **No wire change.** `GET /peer/doc` already serves the ticket; the
   rebase endpoint is peer-local (operator→peer), never peer-to-peer.
   ADR 0034's wire freeze survives.

## Consequences

- An operator can heal any split deterministically: pick the destination
  peer, rebase each divergent peer, verify namespace convergence —
  an audited, one-step-per-peer recovery instead of pin-file surgery.
- Membership is visible/reproducible (`GET /peer` reports the pinned
  namespace; `PUT /peer/config` pins it without restart).
- The "first reachable wins" bootstrap remains for empty peers, but
  once a namespace is intended it can never be silently repurposed.
