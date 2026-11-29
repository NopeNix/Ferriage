---
date: 2026-11-28
session: 86
slug: iroh-breakage-audit
topics: [iroh, audit]
---

# Session 086 — post-Iroh breakage audit

Collect-only audit of every UI function against dev peer
`14ad7c0`. Two real bugs, rest is env/design.

- **I-1 P0**: `doc_set` fails every tick — “Attempted to insert
  to read only replica” (`iroh/src/doc.rs`: `ticket()` shares
  `ShareMode::Read`, `join_ticket` imports it read-only).
  Local publish dead, mesh health still green — lying signal.
- **I-2 P0**: state-stack migration to peer_id target fails
  “400 not a gzip snapshot” — target import never takes the
  v2 `RestoreBlobSet` branch, falls to v1 gzip reader. Suspects:
  `blobsAvailableWithRetry` probe or `peekFormat` on the
  carrier stream body.
- Env gaps (not bugs): restic password unset (backup UI dead),
  Docker Hub rate limit (update check), UI image stale
  (`e1e7173` vs peer `14ad7c0`), `big` has no state dir so
  adopt fails correctly.
- Working: stacks/mesh/config, services lifecycle, logs/stats/
  exec, compose read, deploy, v2 export→import, migrations
  list, audit, MCP initialize, SSE.
- Not probed: compose PUT, remote running-svc exec/console
  echo, MCP calls, UI pixels.

Detail: `handover/2026-11-28-086-iroh-breakage-audit.md`.
