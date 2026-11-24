---
date: 2026-11-24
session: 066
slug: peer-upgrade-migration-proof
topics: [test-peers, migration, verification]
---

## What was done

- Peer P1–P4 update to the session-065 binary: built `ferriage-peer` into `.test-peers-bin/` and restarted all four DinD peers, re-seeded stacks (`bash scripts/test-peers.sh`), rewired mesh. All healthy; `removeStack` contract live on all 4.
- **Migration proof (operator ask):** throwaway `migtest` (alpine + named volume + healthcheck) on P1 → migrated to P2 via `POST /peer/mesh/migrate` (`move-full`): all 6 steps ok (resolve → preflight → stop → transfer 354B → start → cleanup), status done in 26s. Volume marker `MIGRATION-PROOF` intact on P2; mesh aggregate shows stack only on P2.
- New-endpoint proof on P2 via proxy: stop → marker persisted (`2026-11-24T22:37:18Z`), start → healthy, `DELETE` + `volumes=true` → containers + state dir gone, audit `remove/migtest/200`. Fresh P3 `volprobe` remove: `VOLUME-GONE` confirms volumes flag works.
- Mesh sanity: aggregate 10 stacks, 0 offline; BFF `/api/peer/mesh/stacks` coherent; UI screenshot: 9 selected → bar Migrate/Start/Stop/Remove.

## Gotchas

- DinD peers need a **static** binary: local `go build` defaults to CGO-on → glibc-linked → `/opt/ferriage/ferriage-peer: not found` in the alpine-based DinD containers. Use `CGO_ENABLED=0 go build`.
- The pre-existing `migtest_data` orphan volume was from the snapshot **name-map wart** (session 061 open item), not remove: migration restores under the original daemon name while compose declares a different ref — `down -v` can't see it. Remove is honest; the wart is in snapshot restore.
- `docker exec` health loops can hang while DinD restores sandboxes — wait for `docker info` before `docker ps`.
