---
date: 2026-11-23
session: 056
slug: dind-test-peers
topics: [dev, test-peers, dind, mesh]
---

## Learnings (expensive to rediscover)

- **DinD peer-in-one-container pattern**: peer binary is
  extracted from the peer image (`docker cp`) to
  `.test-peers-bin/` and bind-mounted over `/opt/ferriage`
  inside a `docker:dind` container; entrypoint starts
  dockerd on the unix socket in a per-peer `/var/run`
  volume, waits for the socket, execs the peer. The peer
  never mounts the host socket — isolation is the point.
- **Stale `docker.pid` on volume resume**: dockerd refuses
  to start when a previous run's pid file survives in the
  persistent `/var/run` volume ("process with PID 7 is
  still running"). The peer process keeps serving
  `/healthz` from cached state, so health checks lie while
  `/stacks` 502s. Fix: `rm -f /var/run/docker.pid` in the
  entrypoint. Debugging signal: `docker exec <peer> docker
  ps` fails while `wget healthz` succeeds.
- **Dev Docker hostname is `ai`** — the distro image's
  default. With DinD peers the hostname becomes per-peer
  (`test-pN`) via `hostname:` + the daemon Info RPC; the
  StacksTable fallback (session 055) is now a safety net,
  not the primary path.
- **`scripts/test-peers.sh --stop` then `up` is the
  persistence proof**: volumes keep peer state + daemon
  images; pid-file clear makes resume reliable. Tested
  stop→start: distinct stacks/hostnames intact.
- **DinD test stacks**: real images per peer (nginx/redis/
  mariadb/alpine), `--restart unless-stopped`, compose
  labels for adoption. One gotcha: mariadb exits without
  `MARIADB_ROOT_PASSWORD` — degraded-row fixtures must set
  it or they crash-loop instead of running.
