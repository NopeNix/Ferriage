# Orchestrator queue — WP-6 mesh resource storm + snake closeout

> First orchestrated WP (WP-1 in orchestrator terms). Slices run
> **strictly sequentially, one per session**: planner → coder →
> tester → scribe. Each slice closes only with tester PASS
> (+ operator approval where gated) and scribe records in the
> same commit. Session numbers are monotonic; **next free = 159**.

## Slices

| Slice | Title | Depends on | File targets | Status | Session | Gate result |
|---|---|---|---|---|---|---|
| fd (pre-WP-6) | Sidecar fd leak — semaphore before accept, fds flat at 16 | — | Rust sidecar IPC accept loop (session 143) | **done** (session 143) | 143 | Gate `/peer/doc` 4/4, depth-16 walk 7 peers, Layer 1 6/0 |
| 1 | Go peer memory accumulation (RSS plateau) | fd | TBD — planner to confirm owning package | **done** (session 144) | 144 | Gate PASS — 30-min churn slopes deploy 0.118, snake 0.134–0.345, test 0.002–0.139 MB/min, final RSS max 92.2MB, Layer 1 6/0 |
| 2 | Sync convergence (delta-only transfer) | 1 | TBD — planner to confirm | **done** (session 145) | 145 | Gate PASS — Windows A/B/C PASS: converged sync 0/0/0, genuine delta exactly 1 file/8194B per receiver, Layer 1 6/0, cargo 8/8 |
| 3 | Mesh walk 45s timeout + Mesh Map visual sign-off | 2 | TBD — planner to confirm | **done** (session 146, visual close-out 147) | 146 | Gate PASS — 10 depth-16 walks all 9 peers p95 15.711s <30s none ≥45s, Tier 2 fresh 8fb6a285/d47a0534, Layer 1 6/0, cargo 8/8; stalls = connect timeout B/C/D (STREAM_TIMEOUT never fired); **operator visual sign-off APPROVED AS-IS 20:52Z** — after PNG `ui-2026-12-07-wp6-slice3-mesh-map-after-1920.png` sha256 3877de202173a57a4259005bf2316216a61a5f9c43869151b5876a138bbf24cc (1920x937, 151137B); caveats: snake-b circle clipped at top viewport edge (label+edges visible, tally 9/9 delivered); height 937 not 1080; prescribed png-diff % not computable (baseline 780x493 vs after 1920x937, script verbatim 'size mismatch 780x493 vs 1920x937'; resized supplementary 7.42% differ = viewport shift + fleet 5->9) |
| 4 | S2 proxy to D | 3 | `cmd/peer/main.go`, `internal/meshread/meshread.go`, `internal/meshread/nexthopstream_test.go` | **done** (session 148) | 148 | Gate PASS (with-flake-recorded) — Tier 1 rebuild peer `8fb6a285`→`83c45d72` all 10 peers (iroh `d47a0534` unchanged, 0 stale, 9/9 reachable); Layer 1 5/1 known-flaky `internal/sync TestPublishWithTracker_RejoinsPeriodically` passing on re-run; cargo 8/8 via `rust:1.91-alpine`; 4a envelope sha256 `1157d8ece13c…` (151B) + content `6a20117684…` == D `compose.yaml`, dev `sync_peers` no D; 4b WS console to D via UI/BFF echo proven, grep `no next-hop stream wired` == 0 on all 5 peer logs; visual Mesh Map 9/9 delivered, resized diff 6.04% viewport-only, `web/` untouched (no operator visual sign-off required, Go-only slice); no-regressions sync delta 0, `/peer/mesh` 200, walk 0.699s, fds flat 11/16, RSS 53.83MiB dev, NetIO +4.2MB/5min |
| 5 | S4 partition/heal | 4 | `internal/sync/mesh_test.go` (+ intersection test), `internal/sync/*_test.go` test-only (5a); `scripts/test-partition.sh` (new, test-fleet only, snake-refusing) + existing `scripts/test-peers.sh` `wire_mesh()` reuse (5b); `internal/sync/pull.go` + `internal/sync/publish.go` + `internal/sync/sync.go` (ADR 0050 tombstone arm), `internal/deploy/handler.go` +1 line (5i-A) | **partial — 5a PASS, 5b PASS, 5i-A harness-green NEEDS-WINDOW** (harness-first 5a + test-fleet 5b confirmation; snake a–d frozen/read-only, snake B–C cut **removed — rejected-by-operator**; 5i-A ADR 0050 accepted + implemented, live re-proof pending); slice NOT closed | 149 (spec) / 150–152 (5a) / 156–157 (5i-A coder/tester) / 158 (scribe) | **5a PASS-5A** (tester 151 `3565d9f9`): 14 top-level + 4 subtests targeted PASS, full `internal/sync` ok 0.444s, Layer 1 6/0, cargo 8/8, snake-refusal demo 2/2 verbatim; PM re-verify 22:54Z: targeted ok 0.253s, sync ok 0.454s, Layer 1 6/0, diff 2 files 309 insertions + 1 script. Zero product-code diffs. **FENCE BREACH on record:** coder ran helper cut+heal once on live test fleet vs explicit order; net-zero verified PM 22:50Z + tester 22:53Z (p1–p5 `[]` before/after, snake pins unchanged, 0 stale 9/9) — 5b NOT proven by this run. **5b PASS-5B** (tester 153, live window): cut/heal + `DELETE /stacks/s5b-far` persisted, 9-min idempotency, p1–p5 only, snake frozen. **5i-A harness-green NEEDS-WINDOW** (tester 157): ADR 0050 ACCEPTED 2026-12-08 (ledger `BlobHash` + tombstone-arm compare + PublishOnce doc-Delete, no wire change); coder 156 implemented in fence (sync.go +1 field, pull.go BlobHash arm + SHA fallback + 4-site propagation, publish.go Delete emission, handler.go +1 line; M3 untouched); repro 2/2 PASS unskipped, full sync ok, Layer 1 6/0, cargo 8/8, `TestLedgerWithoutBlobHashParses` green, zero fleet commands, tripwire intact; PM re-verify ok 0.022s/0.459s, diff in fence. s5b-near **LEAVE** on p1-p5. **Live re-proof NOT RUN — NEEDS-WINDOW** (operator confirmation pending) |

File targets marked **TBD** are confirmed by the planner when it
writes the slice spec; coder does not guess them.

## Operator gates

| Gate | Slice(s) | Required before |
|---|---|---|
| CDP visual sign-off (before/after PNGs + baseline + operator approval) | 3 (any UI slice) | slice 3 closes |
| Operator ADR for any wire/format change (`AGENTS.md` §7) | any | implementation starts |
| Operator ADR for any Zone-1 (pre-login) change (§7) | any | implementation starts |
| Explicit confirmation for push / tag / release (§6) | any | the release side |
| Fleet restart (snake + test fleet currently STOPPED) | 1–5 | slice live proof |

## Rollback

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**
  (session 143 pre-orchestrator snapshot).
- Tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**
  (verified present).
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code) or
  restore the tarball (full tree). Uncommitted orchestrator setup
  files revert via `git checkout -- .` / `git clean`.

## Kill authority

The **orchestrator may stop stuck containers/processes** (e.g. a
runaway peer eating RAM) to protect the dev host. The orchestrator
**never codes** — fixes belong to coder sessions, one slice at a
time. Fleet restarts for live proof need the operator gate above;
stopping to protect the host does not.
