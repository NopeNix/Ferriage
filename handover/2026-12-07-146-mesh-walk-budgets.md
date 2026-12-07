---
date: 2026-12-07
session: 146
slug: mesh-walk-budgets
topics: [mesh, meshread, carrier, iroh, walk]
---

# Session 146 — WP-6 Slice 3 PASS-pending-visual: mesh walk budgets + sidecar STREAM_TIMEOUT

Dev host only. Spec: `docs/work-packages/WP-6-slice-3-mesh-walk-visual.md`
(session-proof spec) + ADR 0049 (`docs/decisions/0049-mesh-walk-budgets.md`,
committed `1c1e6fd`). Branch `orchestrator-work` HEAD `dfd55e3` +
uncommitted 5-file diff at record time; scribe commits code + records
together. No push/tag/release.
Evidence below is tester-verified; scribe transcribed, not re-measured.

## Done

Walk-budget alignment (ADR 0049), no wire / Zone-1 change:

- **Go `internal/meshread/meshread.go`:** `fetchTimeoutFloor` is now
  `Timeout + 30s level headroom + 5s acquire slack` = **45s** at the
  default 10s Timeout (was 30s — smaller than probe 10s + level 30s
  = 40s worst case, so a slow remote depth=1 expand was cut off at
  the caller and the BFS amputated C/D past A→B). Total-walk
  deadline pinned at **90s** via new `totalWalkBudget()` — deliberately
  NOT `3×fetchTimeout` (135s would re-admit the session-134 blowup);
  small test Timeouts scale proportionally (9:1). `mesh-walk:` log
  lines per walk / BFS level / expand / probe phase
  (elapsed, peers/frontier, budget, cause) — timing rides logs,
  `PeerMeshResponse` shape byte-identical.
- **Go `internal/carrier/carrier.go`:** `acquire()` → `acquireOp(ctx, op)`;
  acquire wait logged when >=100ms and on every ctx-cancelled
  acquire (op + wait). Wait counts against the caller's ctx budget,
  not in addition to it (ADR 0049 §3).
- **Go `cmd/peer/main.go`:** HTTP mesh client `30s → 45s`, aligned
  with the new fetchTimeout floor (a 30s client Timeout would clamp
  an HTTP expand below its ctx budget).
- **Rust `iroh/src/main.rs`:** `STREAM_TIMEOUT = 15s` caps
  `accept_uni` (response-stream accept) in both `dial` and
  `dial-stream` — `DIAL_TIMEOUT` only wrapped `endpoint.connect`, so
  a post-connect stall parked the dial task unbounded, holding its
  IPC permit + QUIC conn until Go's ctx closed IPC (task wasn't
  reading IPC). Streaming op (proxy body, 180s Go budget) is NOT
  capped. Dial path promoted `debug! → info!` with `elapsed_ms`
  per phase (`dialing` incl. `ip_addrs`, `connected`,
  `uni-stream-open`, `request-written`,
  `response-stream-accepted`, `dial-op-failed`/`dial-op-done`).
- **Tests `internal/meshread/meshread_test.go`:** new budget
  regression tests for the 45s floor / pinned 90s total.

Files (`git diff --stat HEAD`, 5 files, 457 insertions, 67 deletions):

```
 cmd/peer/main.go                   |   7 +-
 internal/carrier/carrier.go        |  20 +--
 internal/meshread/meshread.go      | 146 ++++++++--
 internal/meshread/meshread_test.go | 179 +++++++++++
 iroh/src/main.rs                   | 172 ++++++++++++--
```

## Tests

- Layer 1 (`scripts/test.sh --fast`) **6/0**.
- `cargo test` in `iroh/` **8/8** (run explicitly; Layer 1 does not
  cover Rust).
- Guardrails intact on all 10 peers (Slice 1 values).

## Live proof

Tier 2 fresh builds, all **10 peers** — peer `8fb6a285`, sidecar
`d47a0534`:

- **10 depth-16 mesh walks, all 9 peers every walk.** Durations:
  **0.019s** (warm) + **15.50–15.71s**. **p95 15.711s < 30s**,
  max **15.711s**, **none >= 45s**. Acceptance bar met
  (10/10, p95 <30s, no walk ≥45s).
- Dial logs (tester): **connect timeout to B/C/D**
  (`ip_addrs=[]`, **15s DIAL_TIMEOUT**, **66** count on dev);
  **STREAM_TIMEOUT never fired** — stalls are connect-time (no
  address known for B/C/D), not post-connect response-stream
  stalls. **A reachable**; walks still deliver all 9 peers via
  expand.
- **fds flat at 11** (peer), **RSS max 182.8MiB**, guardrails
  intact. Fleet left **UP** (dev + snake a–d + test p1–p5).

## Open / next

- **OPERATOR VISUAL SIGN-OFF — OPEN (THE gate, `AGENTS.md` §2/§10).**
  Tester did **NOT** self-approve and **no Slice 3 PNG baselines
  exist** under `tests/baselines/` (checked at record time).
  Operator must eyeball the Mesh Map at **1920px** before/after +
  PNG diff per spec Acceptance §5 (CDP `scripts/cdp-shot.mjs`
  `#/mesh-map`, fresh profile, wait text `delivered`,
  `scripts/png-diff.mjs` 2% threshold). Slice 3 does **not** close
  until the operator approves in chat; the after PNG then becomes
  the committed baseline. Pre-fix "before" shot needs the pre-fix
  binary — flag for the operator task.
- **Slice 4 (next, planned):** S2 proxy to D. May assume depth-16
  walk reliably reaches all 9 peers (10/10, p95 15.711s) and
  converged sync ≈ 0 (Slice 2 contract, untouched here). Must NOT
  assume gossip NetIO cheap (~24MB/5min, Slice 2 finding, fenced
  out of Slice 3 per spec Decision §4) or a small blobs store
  (163MB residual, no GC).
- Carried risks: B/C/D direct QUIC dial still times out at connect
  (`ip_addrs=[]`) — walk survives via A expand, but direct-dial
  reachability to B/C/D is unresolved. Pre-existing
  `TestServeWSQuicRoundTrip` race (carried). Snake A GOMEMLIMIT
  fallback gap (carried).

## Gate state

Slice 3 **PASS-pending-visual**, recorded session 146. Layer 1 6/0,
cargo 8/8, Tier 2 fresh all 10 peers (`8fb6a285` / `d47a0534`),
10 depth-16 walks all 9 peers (p95 15.711s < 30s, none ≥45s),
fds flat 11, RSS max 182.8MiB. Committed locally only;
never pushed/tagged/released. Visual gate still open — operator
sign-off required before Slice 3 closes.
