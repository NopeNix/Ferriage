---
date: 2026-12-05
session: 138
slug: s3-ns-investigation
topics: [mesh, snake, namespace, sync]
---

# S3 namespace split — root cause (read-only investigation)

- Two docs live: B/C/D=`1c6e3436`, A+dev+p1-p5=`60697fd5`. A is the wedge
  peer, member of neither chain beyond itself.
- `internal/sync/publish.go` `PublishWithTracker` joins **once per process**,
  first-reachable-neighbor ticket wins (`joinOnce` 187-237). B joined at first
  round 09:47 when A was on the old doc; A's 11:44 restart fetched from B
  (failed: closed conn under load), fell through to dev, and **silently
  switched docs** (`joined` branch), never re-checking.
- Sidecar `join_ticket` (`iroh/src/doc.rs:345`) correctly drops+imports+pins —
  the bug is Go policy, not Rust. `open()` honors the file pin, so restart
  continuity works; the split is purely first-reachable-wins + silent switch +
  no convergence.
- Live probes: D `s3probe` → C→B, stops at A ✓expected. Positive control
  A `s3probe-a` → dev failed at 130s: A had 57 carrier close/timeout errors
  (fleet 0), `/peer/doc` on A intermittently 502, dev pulled 0 files. The
  A↔dev carrier flap blocks even same-doc sync — fix transport stability
  before trusting any S3/S2 proof. Probes left in place as proof assets.
- Next needs operator call (AGENTS §7): ledger/origin guard before ns switch
  + periodic convergence re-check, as one ADR; fixture rejoin regardless.
  Full detail: `handover/2026-12-05-138-s3-ns-investigation.md`.
