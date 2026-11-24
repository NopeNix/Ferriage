---
date: 2026-11-24
session: 062
slug: cleanup-p1-playground
topics: [cleanup, dinD]
---

## Cleanup (operator request): P1 playground, P2–P4 empty

- P4: removed `tools` runner + exited debris containers +
  `big_bigdata`/`big_data` volumes.
- P3: removed `big`/`cache` containers + `bigdata`/`big_data` volumes.
- P2: removed `data` (running MariaDB) + stopped `web` containers
  and both anonymous volumes.
- Deleted `/stacks/big` + `/stacks/cache` on **all 4 peers** so the
  synced copies can't heal each other (verified after 35s+).
- P1: removed `probe1` + orphan anonymous volumes (`15b14f67`,
  `d820baef`); brought `data` up via `docker compose up -d` (2/2);
  de-duplicated `web` (seeded `web-app`/`web-cache` + compose-created
  `web-app-1`/`web-cache-1` — kept the compose-created set).
- Result: P1 = `data` 2/2 + `web` 2/2 (all compose-created);
  P2–P4 = zero containers, zero volumes.

## Expensive learnings

- **`docker compose down` is a no-op on the seeded test-peer
  containers**: compose 5.7 doesn't see label-only `docker run`
  containers (missing `com.docker.compose.version`/network labels),
  so `down` exits 0 without touching them. Cleanup must use
  `docker rm -f` + `docker volume rm`. The seed fixture
  (`scripts/test-peers.sh`) creates this trap every re-seed.
- State dirs are synced copies on every peer: an "empty peer" can
  still hold `/stacks/<name>` while having no stack (no containers).
  Deleting a stack's dir everywhere is safe (no holder → no heal);
  verify after a sync interval.
