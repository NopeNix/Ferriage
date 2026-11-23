---
date: 2026-11-23
session: 057
slug: stackdetail-mesh-proxy
topics: [stackdetail, mesh-proxy, compose, console, ui]
---

## Learnings (expensive to rediscover)

- **The compose label path is a daemon-host path.** A
  peer container cannot read `/home/...` from its own
  stat — the label's `config_files` is meaningful only
  on the daemon's filesystem. Resolution order that
  works: same-fs read → `/host-root` read (deploy
  compose bind-mounts `${FERRIAGE_HOST_ROOT:-/home/user}`
  at `/host-root:ro`; the peer strips label ancestors
  until a join reads) → daemon `CopyFromContainer` per
  service container. The copy fallback alone would have
  failed the live proof — the file is on the host, not
  in any container of the stack.
- **DinD test stacks had no compose file at all.**
  `docker run` + 2 labels → adopt knows the project but
  there is nothing to read. Fix was in the fixture, not
  the product: `seed_compose` writes
  `/stacks/<project>/compose.yaml` inside each DinD
  daemon and `docker label` patches the containers in
  place (no wipe). Note the side effect: a compose file
  under the peer's state dir flips the row to `state`
  origin — remote-but-editable, which is the path the
  workbench test actually wants. Truly adopted+remote
  (label-only remote) isn't reachable with DinD peers
  as seeded; covered instead by local adopted rows.
- **The mesh proxy's console WS needs a second raw
  pipe, and the BFF's was already generic.** Chain:
  browser → BFF `proxyWsUpgrade` → reporting peer →
  `serveWS` (hijack, dial owner, relay 101, pipe both
  ways). The Go proxy must not terminate WS. Vouched
  by a live echo round-trip through all three hops.
- **`.test-peers-bin/ferriage-peer` is busy while the
  DinD containers run** — refresh needs `--stop` first.
- **`/host-root` join gotcha**: label `/home/user/Ferriage/x`
  with mount root `/home/user` resolves at
  `/host-root/Ferriage/x`, not `/host-root/home/user/...`.
  `filepath.Join(hostRoot, path)` is wrong when the
  mount root is an ancestor — strip ancestors of the
  label path until the join reads. Live-proofed.
- **`type` annotation in a plain `cp` heredoc eats the
  file**: heredocs into Go files keep getting mangled
  (tab stripping corrupts them) — write Go files with
  the file editor, not `cat <<EOF`.
