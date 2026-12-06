---
date: 2026-12-06
session: 144
slug: go-peer-memory
topics: [mesh, memory, carrier, meshread, guardrail]
---

# Session 144 — WP-6 Slice 1 PASS: Go peer memory bounds

Dev host only. Spec: `docs/work-packages/WP-6-slice-1-go-peer-memory.md`
(spec v2, committed `2d48301`). No push/tag/release.

## Done

F1 + F10 + guardrails, coder diff frozen and committed as-is:

- **F1 (retained):** `internal/meshread` `Aggregator.cache` sweep + cap
  16 entries — eviction-free cache no longer retains forever.
- **F10 (spec v2 primary):** carrier semaphore **32**, mesh walks
  **4**, IPC cap **22MB** — bounds in-flight carrier/mesh-walk work
  on the shared carrier path (see memory log for sizing rationale).
- **Guardrails:** dev `2GB` / `1536MiB`, snake/test `1536m` /
  `1152MiB` (`mem_limit` outer + `GOMEMLIMIT` inner, DinD split).

Files changed (`git diff --stat`, HEAD `2d48301`):

```
 deploy/docker-compose.yml          |  19 +++
 internal/carrier/carrier.go        |  94 ++++++++++++++-
 internal/carrier/stream.go         |  11 ++
 internal/meshread/meshread.go      | 162 ++++++++++++++++++++++++-
 internal/meshread/meshread_test.go | 240 +++++++++++++++++++++++++++++++++++++
 scripts/snake-peers.sh             |   6 +
 scripts/snake-peers.yml            |  35 ++++++
 scripts/test-peers.sh              |   6 +
 scripts/test-peers.yml             |  43 ++++++++
 9 files changed, 608 insertions(+), 8 deletions(-)
```

Plus untracked `internal/carrier/bounds_test.go` (new regression
tests, committed with the diff). No `scratch_*.go` remains.

## Tests

- Layer 1 **6/0** — orchestrator + tester both verified.
- Tester FAIL #1 (F1 only): snake slopes **1.36 / 1.58 / 1.71
  MB/min**, final max **229MB**, 30-min churn **07:59–08:29 UTC**.
- Coder retry instrumentation: F2–F5 transient-only, in-flight
  hypothesis (**300–500 conns snake vs 11 test**).
- Tester re-run **PASS** (churn **09:14:51–09:37 UTC**, 31 samples,
  fresh `dc1700e7` all peers). Pass bar: slope <1.0 MB/min and
  final RSS <1GB per peer.

| Peer | Slope (MB/min) | Verdict |
|---|---|---|
| deploy | 0.118 | PASS |
| snake-a | 0.182 | PASS |
| snake-b | 0.345 | PASS |
| snake-c | 0.159 | PASS |
| snake-d | 0.134 | PASS |
| test p1–p5 | 0.002–0.139 | PASS (all) |

Final RSS max **snake-a 92.2MB** (all <1GB bar).

## Live proof

- Freshness: `dc1700e7` all **10 peers**.
- fds: peer flat **11** all peers at end; sidecar **14–17**
  (snake-b sidecar **143** at end snapshot, not monotonic).
- Mesh walks: **9 peers, 15.6s** at start.
- Guardrails verified live via `docker inspect`.
- System during proof: load **~5–10**, RAM **~7GB**, no kills.
  Fleet left **UP**.

## Open / next

- **Slice 2:** sync convergence (delta-only transfer) — planned next.
- **Snake A GOMEMLIMIT fallback gap** in `scripts/dev refresh-go`
  snake re-attach (tester worked around by re-running
  `snake-peers.sh` last; pre-existing code + new guardrail
  interaction — flagged for coder, do NOT fix here).
- **Pre-existing `TestServeWSQuicRoundTrip` race** (`carrierproxy_test`
  fake, reproduced on pristine HEAD).
- **F3/F4 streaming polish** deferred per spec v2.

## Gate state

Slice 1 **PASS**, recorded session 144. Layer 1 6/0, 30-min churn
PASS (slopes 0.12–0.35, final max 92.2MB). Committed locally only;
never pushed/tagged/released.
