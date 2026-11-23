#!/usr/bin/env bash
# Isolated test peers for mesh UI work (dev home box only).
#
# WHY: peers sharing the host's Docker daemon all report the
# same adopted stacks (labels are daemon-global) and the same
# Docker hostname — the mesh stacks table, Mesh Map and Peers
# page look duplicated. Each test peer here is a DinD container
# (own daemon, own data-root, own socket) running the Ferriage
# peer binary against it, so reporting is per-peer and distinct.
#
#   scripts/test-peers.sh          bring up (idempotent)
#   scripts/test-peers.sh --stop   stop (images+volumes kept)
#   scripts/test-peers.sh --wipe   stop + delete volumes
#   scripts/test-peers.sh --status health + mesh summary
#
# Each peer runs realistic lightweight test stacks (real
# images, varied service counts and health states, all
# labelled for adoption) started by this script after the
# daemons are healthy, so the mesh stacks table shows
# genuine per-peer rows immediately.
#
# Wiring: the dev peer (deploy/docker-compose.yml, :18080)
# pulls these peers via PUT /peer/config — run after up:
#   curl -X PUT http://127.0.0.1:18080/peer/config \
#     -H 'content-type: application/json' \
#     -d '{"sync_peers":["http://ferriage-test-p1:8080",...]}'
# (the script does this for you when the dev peer is up).
#
# Peers pull from the deploy peer: each peer's FERRIAGE_PEER
# is http://peer:8080 (the deploy_default DNS name). Set via
# the peer's own PUT /peer/config in the loop below.
#
# Requires: docker:dind (pulled on first run), nopenix/ferriage
# to run the peer binary inside DinD, nginx:alpine / redis:alpine /
# mariadb:11 / alpine for the test stacks (pulled once per daemon).
# Ports: none published. Daemon TCP stays off (unix socket in
# a per-peer volume). DinD needs --privileged.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

ENTRY="$REPO_ROOT/scripts/test-peers-entry.sh"
COMPOSE="docker compose -f scripts/test-peers.yml"
PEERS=(p1 p2 p3 p4)
DEV_PEER_URL="http://127.0.0.1:18080"

mode="${1:-up}"
case "$mode" in
  up|--stop|--wipe|--status) ;;
  *) echo "Unknown arg: $1 (up | --stop | --wipe | --status)" >&2; exit 2 ;;
esac

# The entrypoint script and peer binary must be visible
# inside the DinD containers. The compose file is declarative;
# we bind-mount them at up-time via a small overlay so the
# files stay in the repo without a build context.
overlay() {
  local f
  f="$(mktemp /tmp/ferriage-test-peers-overlay.XXXXXX.yml)"
  # Peer binary: pull the peer image and extract the static
  # binary to a host path the DinD containers can bind-mount.
  # (The peer image itself is not run — only its binary, next
  # to the daemon it manages.)
  local bindir="$REPO_ROOT/.test-peers-bin"
  mkdir -p "$bindir"
  if [ ! -x "$bindir/ferriage-peer" ]; then
    docker pull nopenix/ferriage:skeleton >/dev/null 2>&1 || docker pull nopenix/ferriage:latest >/dev/null
    local cid
    cid="$(docker create nopenix/ferriage:skeleton 2>/dev/null || docker create nopenix/ferriage:latest)"
    docker cp "$cid:/usr/local/bin/ferriage-peer" "$bindir/ferriage-peer"
    docker cp "$cid:/usr/local/bin/ferriage" "$bindir/ferriage" 2>/dev/null || true
    docker rm "$cid" >/dev/null
    chmod +x "$bindir/ferriage-peer"
  fi
  {
    echo "services:"
    for p in "${PEERS[@]}"; do
      echo "  $p:"
      echo "    volumes:"
      echo "      - $ENTRY:/entry.sh:ro"
      echo "      - $bindir:/opt/ferriage:ro"
      echo "    environment:"
      echo "      FERRIAGE_ADDR: ':8080'"
      echo "      FERRIAGE_STATE_DIR: /stacks"
      echo "      FERRIAGE_PEER: http://peer:8080"
    done
  } > "$f"
  echo "$f"
}

peer_health() { # $1=container
  docker exec "$1" wget -q -O- http://127.0.0.1:8080/healthz >/dev/null 2>&1
}

case "$mode" in
  --stop)
    $COMPOSE down
    echo "test peers stopped (volumes kept)"
    exit 0
    ;;
  --wipe)
    $COMPOSE down -v
    echo "test peers wiped (volumes deleted)"
    exit 0
    ;;
  --status)
    $COMPOSE ps
    for p in "${PEERS[@]}"; do
      name="ferriage-test-$p"
      if peer_health "$name"; then echo "$name: peer healthy"; else echo "$name: peer NOT healthy (see docker logs $name)"; fi
    done
    if curl -fsS "$DEV_PEER_URL/healthz" >/dev/null 2>&1; then
      echo "dev peer mesh stacks:"
      curl -s "$DEV_PEER_URL/peer/mesh/stacks" | python3 -c "
import json,sys
d=json.load(sys.stdin)
print('  self', d['self']['peer_id'][:8], [s['name'] for s in d['self']['stacks']])
for p in d['peers']:
    print(' ', p['url'], 'reachable' if p.get('reachable') else 'OFFLINE', 'host', p.get('hostname'), [s['name'] for s in (p.get('stacks') or [])])
" || echo "  (mesh stacks unavailable)"
    fi
    exit 0
    ;;
esac

# ---- up ----
ov="$(overlay)"
trap 'rm -f "$ov"' EXIT
docker compose -f scripts/test-peers.yml -f "$ov" up -d
echo "test peers starting; waiting for daemons + peers..."
for p in "${PEERS[@]}"; do
  name="ferriage-test-$p"
  for i in $(seq 1 60); do
    peer_health "$name" && break
    sleep 2
  done
  if peer_health "$name"; then echo "$name: healthy"; else echo "$name: NOT healthy after 120s (docker logs $name)" >&2; fi
done

# ---- realistic test stacks (distinct per peer) ----
# Each peer adopts these by label (ADR 0001 spirit: adopt,
# don't rewrite). Services are real lightweight images with
# real commands, varied counts and health states, so the
# mesh stacks table shows genuine rows (running/degraded,
# multi-service dots, image names) instead of one sleeper.
#
#   p1: web (nginx + redis)      — 2 running services
#   p2: data (mariadb + worker)  — 2 running services
#   p3: cache (redis + exited)   — 1 running, 1 exited
#   p4: tools (alpine sleeper)   — 1 running service
#
# Images pull once per daemon (cached in its volume). All
# carry --restart unless-stopped so a DinD bounce does not
# leave stacks in the wrong state. Container names get a
# per-peer prefix so they are unique inside each daemon.
seed_stack() { # $1=peer $2=project $3=service $4=image $5=cmd...; idempotent
  local peer="$1" project="$2" svc="$3" image="$4"; shift 4
  local cname="$project-$svc"
  docker exec "$peer" docker inspect "$cname" >/dev/null 2>&1 && return 0
  for j in 1 2 3; do
    docker exec "$peer" docker run -d --name "$cname" \
      --restart unless-stopped \
      --label "com.docker.compose.project=$project" \
      --label "com.docker.compose.service=$svc" \
      "$image" "$@" >/dev/null 2>&1 && return 0
    sleep 3
  done
  echo "  ! could not start $peer/$cname" >&2
}

echo "seeding realistic test stacks..."
# p1: web — nginx (port 8080 inside its own net) + redis
seed_stack ferriage-test-p1 web app nginx:alpine nginx -g "daemon off;"
seed_stack ferriage-test-p1 web cache redis:alpine redis-server
# p2: data — mariadb + a busy worker (mariadb needs a
# password env or it exits immediately — that crash loop is
# the degraded row, but let it at least try to run)
docker exec ferriage-test-p2 docker run -d --name data-db \
  --restart unless-stopped \
  --label com.docker.compose.project=data \
  --label com.docker.compose.service=db \
  -e MARIADB_ROOT_PASSWORD=test \
  mariadb:11 --datadir=/tmp/mysql >/dev/null 2>&1 || true
seed_stack ferriage-test-p2 data worker alpine:3.20 sh -c "while true; do sleep 30; done"
# p3: cache — redis running, one exited (no restart policy:
# it stops after one tick, like a crashed service)
seed_stack ferriage-test-p3 cache primary redis:alpine redis-server
docker exec ferriage-test-p3 docker run -d --name cache-replica \
  --label com.docker.compose.project=cache \
  --label com.docker.compose.service=replica \
  alpine:3.20 sleep 2 >/dev/null 2>&1 || true
# p4: tools — single alpine sleeper
seed_stack ferriage-test-p4 tools runner alpine:3.20 sleep infinity
echo "test stacks seeded"

# ---- wire the mesh ----
# Peers pull from the deploy peer (already via FERRIAGE_PEER).
# The deploy peer must list the test peers: PUT /peer/config
# (ADR 0016, live — no restart).
if curl -fsS "$DEV_PEER_URL/healthz" >/dev/null 2>&1; then
  peers_json='["http://ferriage-test-p1:8080","http://ferriage-test-p2:8080","http://ferriage-test-p3:8080","http://ferriage-test-p4:8080"]'
  curl -fsS -X PUT "$DEV_PEER_URL/peer/config" -H 'content-type: application/json' -d "{\"sync_peers\":$peers_json}" >/dev/null
  echo "dev peer mesh config updated (4 test peers)"
else
  echo "dev peer not up at $DEV_PEER_URL — skipped mesh wiring (run PUT /peer/config yourself)"
fi
echo "done. Verify: scripts/test-peers.sh --status"
