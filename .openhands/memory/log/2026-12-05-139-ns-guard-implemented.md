---
date: 2026-12-05
session: 139
slug: ns-guard-implemented
topics: [mesh, snake, namespace, ADR-0047, carrier]
---

# ADR 0047 namespace join guard implemented (option A)

- Guard predicate is the **doc head** (content rows), not `Ledger.HasSynced()`:
  origin peers that only wrote have an empty ledger but head content.
  Kind `joinMeshDoc` + periodic re-check (tick 1 + every 3rd) replaces
  `joinOnce` in `publish.go`. Refusal is loud (`REFUSED namespace switch`),
  empty/tombstone-only heads switch freely.
- Live-caught the 138 fork being prevented: A fetched B's `1c6e3436`
  ticket post-refresh and refused. Guard defends *both* sides (later also
  refused B/C/D's freshly-minted `4bccddb0`).
- Open carrier-storm thread: 12:10–12:24 snake sidecars did ~151k
  dials (~94/s), load 10+, 350–620 MB logs, then stopped. Isolated Go
  `RoundTrip` repro passes; suspect = `doc.rs` global `Mutex<Doc>` held
  across awaits + 2s `defaultCallTimeout` fallback failing queued reads.
  B/C/D explicit rebase (pin wipe) deferred to operator: rebase now
  through the storm, or storm root-cause first.
- Layer 1 6/0; refresh-go live (`59527f6d`).
