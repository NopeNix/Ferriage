---
date: 2026-12-05
session: 137
slug: peer-wedge-fix
topics: [mesh, carrier, wedge, deadline]
---

# Session 137 — /peer wedge root cause: `carrier.call()` deadline holes

- 135's 2s ctx on the caller was necessary but insufficient: `call()`
  only set a deadline when the ctx *had* one, and discarded
  `SetDeadline` errors. Any deadline-less ctx (nil or manual-cancel —
  sync ticks, blob ops) → unbounded `ReadBytes` → 140+ parked handlers.
- Fix in `call()`: nil→Background, 2s fallback only when no deadline
  (never widens a tighter one), check `SetDeadline` error, plus
  `context.AfterFunc` conn-close for cancel-without-deadline.
- Lesson: bound the transport, not the call sites — every IPC op
  shares the one `call()`. Test caught its own bug first (ctx built at
  table time, expired before subtests) — build ctx inside each subtest.
- Live: 100x /peer hammer ~1-2ms, depth-16 walk 2s; "use of closed
  network connection" errors on snake are the same pre-existing
  slow-sidecar failures, reworded.
