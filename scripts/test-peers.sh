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
PEERS=(p1 p2 p3 p4 p5 p6 p7 p8 p9 p10 p11 p12 p13 p14)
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
    # Build the peer image from the local tree (the same
    # tag the dev stack uses) and extract from it — the
    # test fleet runs THIS checkout's binary, never a
    # stale registry tag.
    local tag="${FERRIAGE_TAG:-skeleton}"
    docker build -f "$REPO_ROOT/deploy/Dockerfile" -t "nopenix/ferriage:$tag" "$REPO_ROOT" >/dev/null
    local cid
    cid="$(docker create "nopenix/ferriage:$tag")"
    docker cp "$cid:/usr/local/bin/ferriage-peer" "$bindir/ferriage-peer"
    docker cp "$cid:/usr/local/bin/ferriage" "$bindir/ferriage" 2>/dev/null || true
    docker cp "$cid:/usr/local/bin/ferriage-iroh" "$bindir/ferriage-iroh" 2>/dev/null || true
    docker rm "$cid" >/dev/null
    chmod +x "$bindir/ferriage-peer"
    [ -f "$bindir/ferriage-iroh" ] && chmod +x "$bindir/ferriage-iroh" || true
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
#
# The compose label is real too: seed_compose drops a
# compose.yaml at /stacks/<project>/ inside each DinD
# daemon with the config_files/working_dir labels pointing
# at it. Without them, adopted stacks have no compose to
# show (session 057: the StackDetail workbench needs it).
seed_compose() { # $1=peer $2=project $3=shell-fragment...; writes /stacks/<project>/compose.yaml
  local peer="$1" project="$2"; shift 2
  docker exec "$peer" mkdir -p "/stacks/$project"
  {
    echo "services:"
    "$@"
  } > /tmp/.fc.yaml
  docker exec -i "$peer" sh -c "cat > /stacks/$project/compose.yaml" < /tmp/.fc.yaml
  rm -f /tmp/.fc.yaml
  # Existing containers lack the label (seeded before
  # session 057): label them in place so the compose
  # fallback resolves without a wipe.
  for c in $(docker exec "$peer" docker ps -aq --filter "label=com.docker.compose.project=$project"); do
    docker exec "$peer" docker label "$c" \
      "com.docker.compose.project.config_files=/stacks/$project/compose.yaml" \
      "com.docker.compose.project.working_dir=/stacks/$project" >/dev/null 2>&1 || true
  done
}
seed_stack() { # $1=peer $2=project $3=service $4=image $5=cmd...; idempotent
  local peer="$1" project="$2" svc="$3" image="$4"; shift 4
  local cname="$project-$svc"
  docker exec "$peer" docker inspect "$cname" >/dev/null 2>&1 && return 0
  for j in 1 2 3; do
    docker exec "$peer" docker run -d --name "$cname" \
      --restart unless-stopped \
      --label "com.docker.compose.project=$project" \
      --label "com.docker.compose.service=$svc" \
      --label "com.docker.compose.project.config_files=/stacks/$project/compose.yaml" \
      --label "com.docker.compose.project.working_dir=/stacks/$project" \
      "$image" "$@" >/dev/null 2>&1 && return 0
    sleep 3
  done
  echo "  ! could not start $peer/$cname" >&2
}

echo "seeding realistic test stacks..."
# p1: web — nginx (port 8080 inside its own net) + redis
seed_compose ferriage-test-p1 web sh -c 'printf "  app:\n    image: nginx:alpine\n    command: [\"nginx\", \"-g\", \"daemon off;\"]\n  cache:\n    image: redis:alpine\n    command: [\"redis-server\"]\n"'
seed_stack ferriage-test-p1 web app nginx:alpine nginx -g "daemon off;"
seed_stack ferriage-test-p1 web cache redis:alpine redis-server
# p2: data — mariadb + a busy worker (mariadb needs a
# password env or it exits immediately — that crash loop is
# the degraded row, but let it at least try to run)
seed_compose ferriage-test-p2 data sh -c 'printf "  db:\n    image: mariadb:11\n    environment:\n      MARIADB_ROOT_PASSWORD: test\n  worker:\n    image: alpine:3.20\n    command: [\"sh\", \"-c\", \"while true; do sleep 30; done\"]\n"'
docker exec ferriage-test-p2 docker run -d --name data-db \
  --restart unless-stopped \
  --label com.docker.compose.project=data \
  --label com.docker.compose.service=db \
  --label com.docker.compose.project.config_files=/stacks/data/compose.yaml \
  --label com.docker.compose.project.working_dir=/stacks/data \
  -e MARIADB_ROOT_PASSWORD=test \
  mariadb:11 --datadir=/tmp/mysql >/dev/null 2>&1 || true
seed_stack ferriage-test-p2 data worker alpine:3.20 sh -c "while true; do sleep 30; done"
# p3: cache — redis running, one exited (no restart policy:
# it stops after one tick, like a crashed service)
seed_compose ferriage-test-p3 cache sh -c 'printf "  primary:\n    image: redis:alpine\n  replica:\n    image: alpine:3.20\n"'
seed_stack ferriage-test-p3 cache primary redis:alpine redis-server
docker exec ferriage-test-p3 docker run -d --name cache-replica \
  --label com.docker.compose.project=cache \
  --label com.docker.compose.service=replica \
  --label com.docker.compose.project.config_files=/stacks/cache/compose.yaml \
  --label com.docker.compose.project.working_dir=/stacks/cache \
  alpine:3.20 sleep 2 >/dev/null 2>&1 || true
# p4: tools — single alpine sleeper
seed_compose ferriage-test-p4 tools sh -c 'printf "  runner:\n    image: alpine:3.20\n    command: [\"sleep\", \"infinity\"]\n"'
seed_stack ferriage-test-p4 tools runner alpine:3.20 sleep infinity

# p5: api — nginx alone
seed_compose ferriage-test-p5 api sh -c 'printf "  web:\n    image: nginx:alpine\n    command: [\"nginx\", \"-g\", \"daemon off;\"]\n"'
seed_stack ferriage-test-p5 api web nginx:alpine nginx -g "daemon off;"
# p6: queue — redis alone
seed_compose ferriage-test-p6 queue sh -c 'printf "  broker:\n    image: redis:alpine\n    command: [\"redis-server\"]\n"'
seed_stack ferriage-test-p6 queue broker redis:alpine redis-server
# p7..p14: lightweight alpine workers, distinct project names
for n in 7 8 9 10 11 12 13 14; do
  proj="svc$n"
  seed_compose "ferriage-test-p$n" "$proj" sh -c "printf \"  worker:\n    image: alpine:3.20\n    command: ['sh','-c','while true; do sleep 30; done']\n\""
  seed_stack "ferriage-test-p$n" "$proj" worker alpine:3.20 sh -c "while true; do sleep 30; done"
done
echo "test stacks seeded"

# ---- wire the mesh ----
# Peers pull from the deploy peer (already via FERRIAGE_PEER).
# The deploy peer must list the test peers: PUT /peer/config
# (ADR 0016, live — no restart).
if curl -fsS "$DEV_PEER_URL/healthz" >/dev/null 2>&1; then
  peers_json='["http://ferriage-test-p1:8080","http://ferriage-test-p2:8080","http://ferriage-test-p3:8080","http://ferriage-test-p4:8080","http://ferriage-test-p5:8080","http://ferriage-test-p6:8080","http://ferriage-test-p7:8080","http://ferriage-test-p8:8080","http://ferriage-test-p9:8080","http://ferriage-test-p10:8080","http://ferriage-test-p11:8080","http://ferriage-test-p12:8080","http://ferriage-test-p13:8080","http://ferriage-test-p14:8080"]'
  curl -fsS -X PUT "$DEV_PEER_URL/peer/config" -H 'content-type: application/json' -d "{\"sync_peers\":$peers_json}" >/dev/null
  echo "dev peer mesh config updated (14 test peers)"
else
  echo "dev peer not up at $DEV_PEER_URL — skipped mesh wiring (run PUT /peer/config yourself)"
fi
echo "done. Verify: scripts/test-peers.sh --status"
