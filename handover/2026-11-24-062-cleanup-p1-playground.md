---
date: 2026-11-24
session: 062
slug: cleanup-p1-playground
topics: [cleanup, mesh, dinD]
---

## State at wrap

- Dev stack live on `9416b35` (peer :18080 / UI :8435); DinD p1–p4
  all on `9416b35`, all healthy, mesh reachable from dev peer.
- **Test env cleaned (operator request)**: P1 = the playground
  (`data` 2/2 MariaDB+worker with live 161MB datadir, `web` 2/2
  nginx+redis — all compose-created, no seeded duplicates);
  **P2–P4 empty** (no containers, no volumes, no stacks).
- `big`/`cache` state dirs deleted on all 4 peers (verified no
  heal-back after sync rounds). `tools`, `data`, `web` state dirs
  remain as synced copies (dirs ≠ stacks — stacks need containers).
- Probe fixtures from the ADR 0026 live test already removed in
  session 062 main; this wrap adds the P1/P2/P3/P4 cleanup.
- **Uncommitted**: session-062 cleanup was operational only (no repo
  changes). All repo work from 062 main is committed (`9416b35`).

## Notes for next session

- P1's `data` uses an **anonymous** MariaDB volume (mounts-discovery
  captures it; version 17 test-proven pattern holds).
- `docker compose down` is a **no-op** on the seeded test-peer
  containers (compose 5.7 doesn't see label-only `docker run`
  containers); cleanup had to go through `docker rm -f` +
  `volume rm`. If fixtures are re-seeded via `scripts/test-peers.sh`,
  this quirk returns.
- Next: ROADMAP Phase 5.2 #6 (Settings → Defaults) when the operator
  picks it up; baselines from session 060 still pending sign-off.
