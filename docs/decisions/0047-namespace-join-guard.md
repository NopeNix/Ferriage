---
status: accepted
date: 2026-12-05
---

# 0047 — Namespace join: lineage guard + periodic convergence

## Context

`PublishWithTracker` (`internal/sync/publish.go`) joins the mesh doc
namespace **once per process** (`joinOnce`): on the first round it fetches
the ticket from the first reachable neighbor (`GET /peer/doc` over the
carrier) and imports it. The sidecar's `join_ticket` (`iroh/src/doc.rs`)
drops the current doc and imports the new namespace — a silent base switch.

Session 138 root-caused the consequence (snake topology): peer B joined
doc `1c6e3436` at first boot while A was on it; when A restarted and its
ticket fetch from B failed under flaky transport (closed connection), the
loop fell through to the dev peer and A **silently switched base docs** to
the fleet namespace `60697fd5`, orphaning `1c6e3436`. B never re-fetched,
so the mesh split into two docs with a wedge peer between them. First-reachable-wins
+ silent switch + no convergence check = a flaky dial can fork a mesh.

## Decision

Two changes, both in Go policy — no wire change (wire freeze, ADR 0034
survives; `GET /peer/doc` already served them):

1. **Lineage guard.** Before `ImportTicket` to a *different* namespace, the
   go side checks lineage: the local doc head is non-empty (content rows
   exist under any author). If lineage exists, the switch is **refused** —
   loud log, keep the current doc — instead of silently orphaning it. A
   peer that genuinely must rebase onto a new doc (e.g. after a wipe)
   resets explicitly (delete `.ferriage/iroh-doc.json`/state and restart,
   or the operator equivalent). An empty doc head may switch freely —
   fresh peers still bootstrap normally.
2. **Periodic convergence re-check.** The join no longer runs only once
   per process. On a cadence ( every `--sync`-ticks, bounded per round),
   the loop re-fetches neighbor tickets and compares namespaces. A
   peer on a divergent ns with no lineage switches to the divergent
   neighbor's doc (self-heal for the 138 case when the peer has nothing
   to lose); a peer with lineage only logs the drift — it never
   ping-pongs.

## Consequences

- A flaky dial can no longer fork a doc namespace: restart under flaky
  transport keeps the peer on its current doc (stale but whole) instead of
  silently re-homing.
- Genuine rebase becomes one explicit operator action, not a silent side
  effect of restart order.
- Periodic checks add one `GET /peer/doc` per neighbor per cadence — cheap
  (the ticket fetch is already the per-round cost shape), and gated so a
  lineage-holding peer only logs drift.
