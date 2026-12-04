---
status: accepted
date: 2026-12-04
---

# 0045 — External stacks: in-place compose edit + read-only export (no adopt-first)

## Context

ADR 0040/0041 made daemon-direct and checkout-lifecycle
actions work on external (label-adopted) stacks, but compose
**edit** stayed 409 — the peer never wrote the operator's
checkout file. The only path to editing was `adopt-state`
(ADR 0032): copy the whole checkout into Ferriage state,
sync secrets mesh-wide, diverge from the operator's copy.

The operator's model is simpler: "it's my stack; let me fix
the image tag and redeploy." Forcing a state copy to bump
one line is friction, not safety. Adopt-first was explicitly
rejected (session 128): in-place edit is a permanent mode,
not a bridge.

Export for external was also 409 — yet migrate already
captures external stacks in-process via staged temp dirs
(`migrate.captureAdoptedLocal`), proving the same code path
works for a plain download.

## Decision

- **In-place compose edit for writable checkouts.** `PUT
  /stacks/{name}/compose` on an external stack resolves the
  labelled file (same-fs, then `/host-root` — exactly the
  read order) and, when the peer can write it, edits it
  **in place**: render validation first (400 on proven
  failure, nothing written), original backed up to
  `<file>.ferriage-bak` in the checkout dir, tmp+rename
  preserving perms. No state dir created, nothing syncs,
  other peers never see the change. Non-writable
  checkouts (daemon-copy-only, `:ro` mount — the shipped
  `deploy/docker-compose.yml` mounts `/host-root:ro`) keep
  the 409: the editor is read-only and says why.
- **`writable` flag on `GET /stacks/{name}/compose`**
  (additive, ADR 0042 discipline — old peers/report lists
  are unaffected). The UI gates the editor on it, and PUT
  re-checks at write time (TOCTOU).
- **Read-only export for external.**
  `POST /stacks/{name}/export` materialises the labelled
  compose into a hidden temp dir (`.export-adopted-<name>`)
  under the state dir and runs the same `snapshot.Export`
  path (volumes via daemon copy, same v1/v2 negotiation).
  The temp dir is removed on return; the checkout is never
  written; no state dir for the stack is created. Import
  stays managed-only (an external import would have no
  destination).
- **Adopt stays the promotion path.** Full sync, backup,
  `down-v`, and cross-peer management still require
  `adopt-state` (ADR 0032). Its dialog now spells out the
  full deal — what is copied, what stays behind, and why —
  before the operator confirms.

## Consequences

- Amends ADR 0040's matrix (compose PUT, export) and
  ADR 0041's "the peer never writes to the checkout" line.
- A writable `/host-root` mount (operator choice) is what
  makes containerised peers edit checkouts; `:ro` keeps
  them read-only by default — no surprise host-fs writes.
- Divergence: in-place edits are not versioned or
  conflict-detected. `.ferriage-bak` is the only history.
- UI: StackDetail gets a permanent Adopt / Export / Import
  rail; external stacks show their limits inline.
