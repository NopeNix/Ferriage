---
date: 2026-11-23
session: 056
slug: dind-test-peers
topics: [dev, test-peers, dind, mesh]
---

## Operator ask

Peers sharing one Docker daemon report the same adopted
stacks and the same hostname (`ai`), so mesh UI work is
testing against a lie. Sidemission before iterating the
Stacks table: give each test peer its own Docker daemon
(DinD), start lightweight test stacks inside it, make the
setup persistent and documented.

## What shipped (committed this session, wrap)

- `scripts/test-peers.yml` — 4 `docker:dind` services
  (`p1`–`p4`), each `--privileged`, own `/var/lib/docker`
  + `/var/run` volumes, `hostname: test-pN`, on
  `deploy_default` (the dev peer's network). No published
  ports; daemon TCP stays internal.
- `scripts/test-peers-entry.sh` — in-container entrypoint:
  clears stale `docker.pid`, starts dockerd on the unix
  socket, waits for it, execs the Ferriage peer binary
  (bind-mounted from the host at `/opt/ferriage`).
- `scripts/test-peers.sh` — operator entry: extracts the
  peer binary from `nopenix/ferriage:skeleton` into
  `.test-peers-bin/` (gitignored), brings the peers up,
  starts one labelled alpine sleeper per peer
  (`test-stack-N`, distinct per daemon), and `PUT
  /peer/config` on the dev peer to wire the mesh live.
  `--status` / `--stop` / `--wipe` modes.
- `scripts/test-peers-README.md` — the full doc (why,
  commands, gotchas). `.gitignore` + `.test-peers-bin/`.
- Old same-daemon peers (`ferriage-test-p{1..4}` on the
  host socket, `/tmp/ferriage-peers/p{1..4}`) removed.

## Verified

- Each peer healthy; distinct daemons: `test-p1`…
  `test-p4` hostnames, one `test-stack-N` each.
- Mesh stacks: self 4 stacks + 4 peers × 1 distinct
  stack (screenshot: 8 rows, hosts `test-p1`…`test-p4`).
- Stop→start cycle: daemons recover via the pid-file
  clear; stacks and hostnames persist (volumes kept).

## Realistic test stacks (operator request, same session)

The single alpine sleeper per peer was replaced with
varied real services so the mesh table exercises genuine
rows: `web` (nginx+redis, 2/2) on p1, `data` (mariadb+worker,
2/2) on p2, `cache` (redis + one exited, 1/2 degraded) on
p3, `tools` (alpine, 1/1) on p4. `seed_stack()` in
`test-peers.sh` is idempotent, labels carry the compose
project/service for adoption, and all running services use
`--restart unless-stopped`. Screenshot: 8 rows, distinct
hosts/states/dots. Gotcha: mariadb exits without a root
password env — the degraded-row fixture needs
`MARIADB_ROOT_PASSWORD` set or it crash-loops forever.

## Open / notes for next session

- **Next session: StackDetail deep-dive** (ROADMAP #5) —
  the operator flagged the stack detail page (click a row)
  as "still garbage and not even functioning". That page
  predates the mesh table and still assumes single-peer
  `/stacks` data; fix the layout and the dead actions
  (restart/stop/logs/console) together.
- First-run DinD pulls `docker:dind` (~100MB) once;
  `.test-peers-bin` refresh requires deleting the dir.
- The Stacks table's degenerate-hostname fallback
  (session 055) is now unnecessary on the dev mesh but
  stays as a safety net for real deployments.
