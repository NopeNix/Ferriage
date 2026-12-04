# Deployment

## Hosts

| Host | Role | Notes |
|---|---|---|
| Home box | **DEV** — prototyping, agent iteration | Edit → rebuild → run here → screenshot; dev BFF on `:8435` behind `ferriage-nbg.sec.nopenix.de` (see below) |
| VPS | **PROD** | First-milestone peer. Never test mesh/agent changes without confirmation |
| LAN host(s) | **PROD** | Additional peers |

Dev vs prod discipline: `AGENTS.md` §5. State which host a change was
tested on in `HANDOVER.md`.

## Dev fast loop (session 103)

The default iteration loop is **not** an image build. Image builds
(rebuilding Rust + npm in containers) dominated session feedback —
measured: `cargo build --release` ~9 min × 2 builds, `npm ci` in a
container minutes, vs. **2.6s** for a host Go compile and **2s** for
a host `vite build`. Tiers (see `AGENTS.md` §5, `scripts/dev`):

- **Tier 0 — every edit (seconds):** unit tests only.
  `scripts/test.sh --fast` for Go+web, or the narrowest
  `go test ./internal/<pkg>/` / `npx vitest run <file>`.
- **Tier 1 — behavior check (~30s):** `scripts/dev refresh-go`
  (Go) and/or `scripts/dev refresh-ui` (web). No image, no Rust,
  no npm ci: the dev peer runs the host-built static binary via
  the overlay `deploy/dev/docker-compose.fast.yml`, the UI
  container serves the host-built `web/dist`. Test peers already
  run host binaries this way (`.test-peers-bin`, also stamped by
  `refresh-go`). Stamping: host builds carry `-ldflags
  Version=dev Commit=<short HEAD>` so identity is honest;
  `scripts/dev check` prints the hashes (stale-binary trap stays
  detectable — sessions 076/081).
- **Tier 2 — ship/release only (minutes):** full image builds
  (`scripts/dev refresh`, `docker compose up -d --build`,
  `scripts/test.sh` full routine). The overlay is never used for
  a release; the shipped images remain the source of truth.

Tradeoffs, named: overlay peers don't run bit-identical release
images (stamping is manual, sidecar reuse depends on the
`iroh/src` stamp); the UI fast path loses container parity
(node version, BFF env) — fine for iteration, re-verify the
container before ship. When in doubt, Tier 2 is the honest one.

## SSH onboarding (zero-touch)

1. Add a host by **address + SSH key** — nothing else.
2. First contact over SSH: check Docker + Compose plugin, install
   if missing.
3. Start **one Ferriage container** (persistent volume) on the host.
   That container is the entire agent and establishes mesh
   connections to other endpoints.

⚠ Step 2 installs Docker on the target — destructive-adjacent.
Confirm with the operator before running against any host that
isn't the dev box.

## Reverse proxy coexistence

- Ferriage ships **no built-in reverse proxy** and never binds
  80/443. The user's existing proxy (e.g. Traefik) routes the UI
  on whichever node you enter, via labels.
- **OIDC**: one canonical hostname per instance; aliases
  canonicalize at the edge (OIDC sessions bind to the entering host).

### Dev reverse-proxy entry (home box, 2026-11-21)

- Operator-provided entry: **`ferriage-nbg.sec.nopenix.de`**
  (resolves to 134.255.181.123; live behind NetBird OAuth2
  forward-auth, 302 → `netbird.nopenix.de/oauth2/auth`) →
  **`:8435` on this box**. It stays for development
  verification of the UI behind the proxy.
- **Wire-in:** the shipped `deploy/docker-compose.yml` (peer +
  UI, `restart: unless-stopped` — Docker autostarts it on
  daemon restart/reboot), started via `deploy/dev/dev-up.sh`
  — or directly: `FERRIAGE_TAG=v0.1.0 FERRIAGE_PORT=18080
  FERRIAGE_UI_PORT=8435 docker compose -f deploy/docker-compose.yml up -d`.
  UI on `:8435`, peer on `:18080` (8080 is Open WebUI on this
  box), both **auth off** (ADR 0004 dev mode).
  `curl http://127.0.0.1:8435/healthz` → 200. `--status`
  reports both ports; `--stop` runs `compose down`.
- ⚠ **Zone-1 caveat:** with auth off, `:8435` proxies `/api/*`
  unauthenticated — it must **never** listen on a public
  interface without the proxy in front. The proxy entry
  terminates TLS and gates access (NetBird forward-auth);
  that satisfies Zone 1 for dev verification only. Prod
  remains BFF OIDC (ADR 0004) behind the proxy.
- The bare `ferriage-nbg.sec.nopenix` (no `.de`) is NXDOMAIN
  from this host — use the `.de` form.
- The `localhost:19080` Dex flow (ADR 0003) is unchanged and
  remains the Zone-1 gate test path.

## Mesh networking

- Outbound-only connections, NAT-safe, keypair-based identity
  (dial keys, not IPs). No inbound ports, no port forwarding,
  no VPN required.

### Default test mesh (dev home box, session 130)

- **5 test peers + dev peer = 6 mesh peers, 2 UIs** — the
  default for all mesh testing (trimmed from 18 test peers
  in session 130 for image-volume cost + recreate speed;
  widen via `scripts/test-peers.yml` + `PEERS` in
  `scripts/test-peers.sh` if scale needs to come back).
- `scripts/test-peers.sh up` brings up the 5 DinD peers
  (`p1`–`p5`, pinned bridge IPs `172.21.0.20–.24`, hermetic
  QUIC binds `19301–19305`, bootstrap-address map in
  `/tmp/bootstrap-map.txt`) plus `ui2` (`:8436`, attached
  to test-p2 — its BFF proxies to the peer beside it, which
  proves the UI-is-a-participant contract). The dev peer
  stays on `:18080` with its own UI on `:8435`.
- Verify: `curl http://127.0.0.1:18080/peer/mesh` →
  6/6 reachable, `bash scripts/test-peers.sh --status`.
  Mesh Map at `http://127.0.0.1:8435/#/mesh-map` must show
  **15 mutual** edges (K₆) — if it draws a star, the
  pinning was skipped (re-run `scripts/test-peers.sh up`).
- The entrypoint's single-seed (the dev peer's id) is only
  the bootstrap seed. The `sync_peers` roster of every peer
  is pinned to the whole fleet by `wire_mesh` in
  `scripts/test-peers.sh` (session 131); gossip is
  announcement-only and does not converge a full graph on
  this overlayfs DinD fleet (live-proved: gossip receives
  but `gossip_peers n=0/1` and the sync list stays as
  pinned).

## Images & releases

- GitHub home: [`NopeNix/Ferriage`](https://github.com/NopeNix/Ferriage)
  (public, confirmed 2026-11-20).
- Docker Hub: **`nopenix/ferriage`** (peer, confirmed 2026-11-20)
  and **`nopenix/ferriage-ui`** (UI/BFF, Phase 4). ghcr.io mirrors
  both (`ghcr.io/NopeNix/Ferriage/{ferriage,ferriage-ui}`).
  First image tag: record here when the first image ships.
- Version stamping: images are built with
  `--build-arg FERRIAGE_VERSION=vX.Y.Z --build-arg FERRIAGE_COMMIT=<sha>`
  (`deploy/Dockerfile`, `deploy/Dockerfile.ui`). The peer reports both
  on `GET /healthz`; the BFF reports both on its own `GET /healthz`.
- Shipping: `scripts/release.sh vX.Y.Z` (manual, dry-run with
  `--dry-run`) or push a `v*` tag and let `.github/workflows/release.yml`
  build/push/release in CI. Both stamp identical build-args.
  CI needs repo secrets `DOCKERHUB_USERNAME` + `DOCKERHUB_TOKEN`.
- Release rules (tag / release / image push need explicit
  confirmation): `AGENTS.md` §6.
- Run: `FERRIAGE_TAG=vX.Y.Z docker compose -f deploy/docker-compose.yml up -d`
  (peer on `:8080`, UI on `:5173`; OIDC env for the UI, see compose).

## Backup / restore (first-class)

- Incremental, deduplicating snapshots (restic-style).
- Per-stack backup: volumes + bind mounts + overlay dirs + image
  tarballs + compose files + env — restorable onto any node.
- Export/import = the same snapshot format as a portable file.
- Restore is **health-gated** — not done until the stack is healthy.

## Auto-update (distributed)

- Each node runs its own update loop: digest poll per stack,
  redeploy on change, Shoutrrr on every event.
- Policy per stack: `poll` (report only) vs `auto` (redeploy).
  Databases/stateful services default to `poll`, never `auto`.
- Snapshot-before-update is mandatory for anything with state.
