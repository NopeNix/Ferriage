---
date: 2026-12-05
session: 137
slug: peer-wedge-fix
topics: [mesh, carrier, wedge, deadline]
---

# Session 137 — /peer handler wedge: root cause + fix in `carrier.call()`

## Root cause (136's open #1, closed)

136's SIGQUIT dump showed 140+ `GossipDirect` goroutines parked in
`ReadBytes` ("IO wait, 18 minutes") behind `sync.(*Handler).peer →
effectivePeers → call()`, despite 135's 2s context. The investigation:

- 135 fixed the *caller* (`cmd/peer/main.go`: `context.Background()` →
  2s `WithTimeout`). But `internal/carrier/carrier.go:call()` was never
  hardened:
  - it only set a socket deadline **if the ctx had one** — any
    deadline-less ctx (nil, or a manual-cancel ctx — e.g. sync-loop
    ticks, blob ops sharing the round ctx) got an **unbounded**
    `ReadBytes`;
  - it **discarded the `SetDeadline` error** (`_ =`), so a failed
    deadline setup silently left the read unbounded too.
- 136's candidate (b) — "SetDeadline silently fails for some fd
  state" — is exactly what check-the-error now guards; the dominant
  hole was (a): deadline-less ctxs reaching `call()`.

## Landed (committed locally, NOT pushed)

- `call()` now: nil-ctx → Background; **fallback `defaultCallTimeout`
  = 2s** when the ctx has no deadline (never widens a tighter caller
  deadline — only fires when none was set); **returns the
  `SetDeadline` error** instead of `_ =`; plus `context.AfterFunc`
  closing the conn so a manual-cancel ctx (no deadline) also
  interrupts the read. Every IPC op benefits, not just gossip.
- Regression test `TestCall_BoundedWhenSidecarNeverReplies`: a silent
  sidecar (accepts, never replies — the exact wedge shape). Verifies
  deadline-less ctx fails at ~2s and a 300ms caller deadline fires at
  300ms (not widened). Also caught + fixed a test bug where the ctx
  was built at table-construction time and expired before subtests ran.
- Layer 1: 6/0.

## Verified live

- `refresh-go`: bindir `8f0942d4`, dev sidecar matches, re-attach OK.
- `/peer` hammer: 100× (5 rounds of 20 concurrent) — all ~1–2ms,
  healthz 1.4ms after. No handler pile-up. (23 threads, not 140+.)
- SIGQUIT killed the dev peer (Go exits on SIGQUIT) — Docker
  restarted it (RestartCount 1); sync re-converged by the next 30s tick.
- Depth-16 mesh walk: **2s** (134: 153s, 135: 2–5s) — the wedge fix
  also removed gossip stalls from inside the walk.
- Snake B (`c765debf`) off-rows with `use of closed network
  connection` — same failures snake-a logged as `i/o timeout` before
  this binary started (load-slow sidecar, pre-existing flapping per
  135's "C/D flap at host load 14-18"); outcome unchanged, only the
  error wording changed. Not a regression.

## Still open (136 list, unchanged)

- S3 (D→dev file / ns mismatch), S2 (proxy to D), S4 (partition/heal).
- Watchdog idea from 136 dropped: the transport-level bound makes it
  unnecessary.
