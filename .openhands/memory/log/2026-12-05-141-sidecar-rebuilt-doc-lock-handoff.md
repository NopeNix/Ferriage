---
date: 2026-12-05
session: 141
slug: sidecar-rebuilt-doc-lock-handoff
topics: [mesh, carrier, sidecar, doc-lock]
---

# Sidecar rebuilt; storm = doc-mutex fencing (all ops, not just start_sync)

- Rebuilt sidecar (`cf48a6a8`), refresh-go reused it, restarted snake
  B/C/D. Gate still red: D/A 200, C intermittent, **B mostly 502**.
- `publish:` 2s-timeout persists on B/C (dev clean). Root cause:
  `doc.rs` holds `self.doc.lock()` across awaits in `set_file`,
  `entries`, `ticket`, `delete`, `export_entry` — 140 only fixed
  `start_sync`. Fix = clone-before-await in all six ops.
- Next: apply fix, rebuild, restart B/C/D, re-gate, then rebase.
  Detail: `handover/2026-12-05-141-sidecar-rebuilt-doc-lock-handoff.md`.
