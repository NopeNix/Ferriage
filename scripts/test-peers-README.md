# Isolated test peers (DinD) — dev box only

Every Ferriage peer talks to a Docker daemon via the
`docker.sock` it mounts. If several peer containers mount
the **same** host socket, they all see the same daemon:
same adopted stacks (labels are daemon-global), same
Docker hostname from the Info RPC (the dev box's `ai`),
same containers. The mesh stacks table, Mesh Map and Peers
page then look duplicated and lie about per-peer state.

These test peers avoid that by giving **each peer its own
Docker daemon**:

| File | What |
|---|---|
| `scripts/test-peers.yml` | 5 `docker:dind` services (`p1`–`p5`), each `--privileged`, own `/var/lib/docker` volume, own `/var/run` socket volume, `hostname: test-pN`, on the `deploy_default` network (so the dev peer resolves them as `ferriage-test-pN:8080`). Plus `ui2` — a second UI (same `nopenix/ferriage-ui` image) attached to test-p2 on `:8436`, its BFF proxying to the peer it runs beside (`FERRIAGE_PEER=http://ferriage-test-p2:8080`). The dev peer (`deploy/docker-compose.yml`) is the 6th mesh member and its UI keeps `:8435`, so the default mesh is **6 peers + 2 UIs** (session 130; the old 18-peer fleet was trimmed for image-volume cost + recreate speed) |
| `scripts/test-peers.sh` | The operator entry point (below). Also extracts the peer binary from `nopenix/ferriage` into `.test-peers-bin/` (gitignored) and bind-mounts it over `/opt/ferriage` — the DinD image carries no Ferriage binary. **Full-mesh wiring (session 131):** after the seed/stacks join it PUT-pins every peer's `sync_peers` to the whole fleet (dev + p1–p5 minus self, via a raw `nc` PUT — DinD's BusyBox wget has no PUT), and re-pins after the bootstrap-map force-recreate. Without this you get a **star**, not a mesh: only the dev peer lists the test peers, every test peer lists at most the dev peer, Mesh Map draws the star, and gossip discovery alone never converges a full graph (live-proved) |

No daemon TCP is published (`2375/2376` stay inside the
container network); the peer talks to its own daemon over
the unix socket in its per-peer `/var/run` volume. The
host's `/var/run/docker.sock` is never mounted into a test
peer — that's the whole point.

## Commands

```sh
scripts/test-peers.sh              # bring up (idempotent) + test stacks + wire mesh
scripts/test-peers.sh --status     # health + mesh stacks summary
scripts/test-peers.sh --stop       # stop, volumes kept
scripts/test-peers.sh --wipe       # stop + delete volumes (peer state gone)
docker compose -f scripts/test-peers.yml logs p1   # one peer's daemon+peer logs
```

Bring-up (the script does all of it):

1. Extracts `ferriage-peer` from `nopenix/ferriage:skeleton`
   to `.test-peers-bin/` (refreshed if missing; delete the
   dir to force a refresh).
2. `up -d` the 5 DinD services (overlay adds the entrypoint
   bind-mount + `FERRIAGE_*` env; the peer pulls from
   `http://peer:8080`, the deploy peer) plus `ui2`
   (`:8436`, attached to test-p2).
3. Waits for each peer's `/healthz` (up to 120s — first
   run pulls `docker:dind`).
4. Seeds **realistic test stacks** per peer inside that
   peer's own daemon (real images, varied service counts
   and health states, all adopted by compose labels):
   `web` (nginx+redis) on p1, `data` (mariadb+worker) on
   p2, `cache` (redis + one exited) on p3, `tools`
   (alpine sleeper) on p4, `api` (nginx) on p5. The old
   `queue` (p6) + `svc7`–`svc18` rows were dropped in the
   session-130 trim to 5 test peers. Idempotent — already-running
   containers are left alone; retries while the daemon
   warms up. Images pull once per daemon. Each stack also gets a real `compose.yaml` at `/stacks/<project>/` inside the
   daemon with config_files/working_dir labels pointing at it (adopted compose reads,
   ADR 0022, need a file to show) — the rows resolve as `state` origin on their
   peer; the local `deploy`/`scripts` rows cover the adopted (read-only) path.
5. **Wire the full mesh**: PUT-pin every peer's `sync_peers`
   to the whole fleet (dev + p1–p5, minus self), both before
   and after the bootstrap-map recreate. Session 130 only
   PUT the dev peer's list — that draws a **star** in Mesh
   Map (only the dev peer lists anyone). The script's
   `wire_mesh` + re-pin + failure-heal restart do this now
   (session 131). The entrypoint's single-seed dev-peer id
   stays only as the bootstrap seed, never the roster.

## What you get

- **Mesh stacks table**: distinct rows per peer — `web`,
  `data`, `cache`, `tools` with Host `test-pN` (the daemon
  hostname), varied healthy/degraded states and per-service
  dots, not 4× the dev box's stacks. The dev peer keeps its
  own stacks (`demo`, `deploy`, `owui-tooling`, …).
- **Mesh Map / Peers**: distinct node labels and per-peer
  stats from each daemon's Info/meminfo — no more `ai` ×4.
- **Down-peer tolerance**: stop one (`docker stop
  ferriage-test-p2`) and its rows degrade to offline; the
  page survives.

## Gotchas (learned the hard way)

- **Stale `docker.pid`**: the per-peer `/var/run` volume
  persists across `down`/`up`. A resumed container's
  previous dockerd pid file makes the new dockerd refuse
  to start ("process with PID 7 is still running") — but
  the peer keeps serving `/healthz` off its cached state,
  so health checks lie and `/stacks` 502s. The entrypoint
  clears the pid file; if you see `502` from a test peer's
  `/stacks`, check `docker exec ferriage-test-pN docker ps`
  first.
- **Host socket leak**: never add
  `/var/run/docker.sock:/var/run/docker.sock` to these
  services — it defeats the isolation. The dev peer
  (`deploy/docker-compose.yml`) keeps its host-socket
  mount; that's the only peer allowed to see the host
  daemon.
- **`--privileged`**: DinD needs it (overlayfs + cgroups).
  Dev box only, never prod.
- **Images per daemon**: each DinD caches its own images
  (`nginx`/`redis`/`mariadb`/`alpine` pull once per peer on
  first run). Disk cost is ~1GB across 5 volumes (session 130
  trim from 18); `--wipe` reclaims it.
- **`.test-peers-bin/`** holds the extracted peer binary
  (gitignored). It is the `:skeleton` build from the last
  extraction — delete it after rebuilding the peer image
  to test new peer code in the DinD peers.
- **TCP 2375/2376**: shown in `docker ps` output because
  DinD exposes them internally; nothing is published to
  the host. Don't add `ports:` — the unix socket is the
  intended path.

## Cleanup

`--stop` keeps volumes (peer state + daemon images).
`--wipe` deletes them. Old same-daemon test peers
(`/tmp/ferriage-peers/p{1..4}` state dirs, host-socket
mounts) are retired — if you still have `ferriage-test-p*`
containers from that era, `docker rm -f` them before
running the script.
