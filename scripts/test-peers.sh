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
PEERS=(p1 p2 p3 p4 p5)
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
    # Stamp build identity (I-091-09): the bindir binary is
    # extracted from this image, so without -ldflags it
    # reports commit=unknown and the mesh UI flags spurious
    # version-skew on every test peer.
    local commit="${FERRIAGE_COMMIT:-$(git -C "$REPO_ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)}"
    local version="${FERRIAGE_VERSION:-dev}"
    docker build -f "$REPO_ROOT/deploy/Dockerfile" -t "nopenix/ferriage:$tag" \
      --build-arg FERRIAGE_COMMIT="$commit" \
      --build-arg FERRIAGE_VERSION="$version" \
      "$REPO_ROOT" >/dev/null
    local cid
    cid="$(docker create "nopenix/ferriage:$tag")"
    docker cp "$cid:/usr/local/bin/ferriage-peer" "$bindir/ferriage-peer"
    docker cp "$cid:/usr/local/bin/ferriage" "$bindir/ferriage" 2>/dev/null || true
    docker cp "$cid:/usr/local/bin/ferriage-iroh" "$bindir/ferriage-iroh" 2>/dev/null || true
    docker rm "$cid" >/dev/null
    chmod +x "$bindir/ferriage-peer"
    [ -f "$bindir/ferriage-iroh" ] && chmod +x "$bindir/ferriage-iroh" || true
  fi
  # restic (session 490): the DinD image (docker:dind) ships no
  # restic, so a first backup job's `restic init` failed and the
  # old Stat-only ensureRepo kept the empty dir as a poisoned
  # "initialized" repo forever (manual binary copy per recreate
  # was the 489 workaround). Extract restic from the peer
  # image (deploy/Dockerfile apk-adds it, musl-linked like the
  # DinD base) with the same docker-cp mechanism as ferriage-peer
  # above, and bind-mount it onto PATH in every test peer below.
  # Only extracted when missing, so a warm bindir never rebuilds.
  if [ ! -x "$bindir/restic" ]; then
    local rtag="${FERRIAGE_TAG:-skeleton}"
    local rcid
    rcid="$(docker create "nopenix/ferriage:$rtag")"
    docker cp "$rcid:/usr/bin/restic" "$bindir/restic"
    docker rm "$rcid" >/dev/null
    chmod +x "$bindir/restic"
  fi
  {
    echo "services:"
    local i=1
    for p in "${PEERS[@]}"; do
      # Hermetic QUIC bind ports, one per peer (19301..19305 —
      # same shape as layer 2.5's 19001/19002). A relay-only
      # fleet cannot converge (N0 relay was how dials died);
      # hermetic binds + the bootstrap-address map below are
      # what gossip converges from (ADR 0036). Each touches
      # the container's own bridge IP (loopback inside a
      # DinD netns is unreachable from the dev peer).
      local bind="0.0.0.0:$((19300 + i))"
      echo "  $p:"
      echo "    volumes:"
      echo "      - $ENTRY:/entry.sh:ro"
      echo "      - $bindir:/opt/ferriage:ro"
      # restic on PATH for the peer's backup execs (session 490;
      # see the extraction above). /usr/local/bin is on the DinD
      # PATH ahead of /usr/bin, so `restic` resolves with no env.
      echo "      - $bindir/restic:/usr/local/bin/restic:ro"
      # WP-7 stack-backup (§3.5): ONE conditional — when the
      # throwaway restic pw file exists, mount it into p1
      # ONLY (file-password arm; secret never in env/argv).
      # Absent file ⇒ emits nothing (byte-identical behaviour).
      if [ "$p" = "p1" ] && [ -f "$HOME/.config/ferriage-wp7-test/restic.pw" ]; then
        echo "      - $HOME/.config/ferriage-wp7-test/restic.pw:/run/secrets/restic.pw:ro"
      fi
      # Pinned bridge IP (p1=.20 … p5=.24 on
      # deploy_default 172.21.0.0/16): recreate must not
      # change IPs, or the bootstrap-address map built
      # from them goes stale on every recreate. .2 (dev
      # peer) and .17 (ui) are left dynamic.
      echo "    networks:"
      echo "      deploy_default:"
      echo "        ipv4_address: 172.21.0.$((19 + i))"
      echo "    environment:"
      echo "      FERRIAGE_ADDR: ':8080'"
      echo "      FERRIAGE_STATE_DIR: /stacks"
      # FERRIAGE_PEER is discovered by the entrypoint at
      # boot: it GETs the deploy peer's /peer once (trusted
      # seed, WP-4) and seeds the sync list with the deploy
      # peer's peer_id — the WP-3 dial substrate.
      echo "      FERRIAGE_IROH_BIND_ADDR: $bind"
      echo "      IROH_RELAY_MODE: disabled"
      # WP-6 Slice 1 guardrail (inner): soft Go heap
      # limit at 75% of the 1536MiB outer cap (dev
      # rule; sizing in scripts/test-peers.yml p1).
      # Injected here, not in the .yml: the inner
      # peer's env is written by this overlay.
      echo "      GOMEMLIMIT: 1152MiB"
      # WP-7 stack-backup (§3.5, same conditional as the mount
      # above): p1 only, file arm only, absent ⇒ nothing.
      if [ "$p" = "p1" ] && [ -f "$HOME/.config/ferriage-wp7-test/restic.pw" ]; then
        echo "      FERRIAGE_RESTIC_PASSWORD_FILE: /run/secrets/restic.pw"
      fi
      # Bootstrap-address map (peer_id=host:port for every
      # peer incl. the dev peer): the dial substrate when
      # relay/DNS discovery is unavailable (hermetic fleet).
      # Written by the wiring pass below on every up; the
      # compose pass is the only moment env can be injected
      # at container creation, so a FRESH map needs a
      # restart to take effect (the wiring pass handles it).
      if [ -f /tmp/bootstrap-map.txt ]; then
        echo "      FERRIAGE_IROH_ADDR: $(cat /tmp/bootstrap-map.txt)"
      fi
      i=$((i + 1))
    done
    # Second UI (ui2, session 130): same fast-loop mounts
    # as the dev UI — dist + BFF from the host build, so
    # refresh-ui keeps both UIs current without an image rebuild.
    echo "  ui2:"
    echo "    volumes:"
    echo "      - $REPO_ROOT/web/dist:/app/dist:ro"
    echo "      - $REPO_ROOT/web/bff:/app/bff:ro"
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

# Migrate older test peers off the URL seed: peer.json
# (file wins over env, ADR 0016) can hold the old
# http://peer:8080 sync list from earlier up flows.
# Remove it and restart so the entrypoint's peer_id
# seed governs. Idempotent — fresh peers have nothing.
echo "dropping stale URL-seeded peer.json from test peers..."
for p in "${PEERS[@]}"; do
  name="ferriage-test-$p"
  # Peek at the running peer's live config: if it still
  # holds a URL peer (file already loaded into memory),
  # delete the file and restart so the entrypoint's
  # peer_id seed governs the next boot. Fresh peers
  # have no peer.json at all — no restart for them.
  if docker exec "$name" sh -c 'grep -q "http://" /stacks/.ferriage/peer.json 2>/dev/null' >/dev/null 2>&1; then
    docker exec "$name" rm -f /stacks/.ferriage/peer.json >/dev/null 2>&1 || true
    docker restart "$name" >/dev/null 2>&1 || true
  elif docker exec "$name" test -f /stacks/.ferriage/peer.json >/dev/null 2>&1; then
    docker exec "$name" rm -f /stacks/.ferriage/peer.json >/dev/null 2>&1 || true
  fi
done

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
echo "test stacks seeded"

# ---- wire the mesh ----
# FULL MESH (session 131): EVERY peer lists EVERY other
# peer in sync_peers (pin-in, ADR 0016/0036). Gossip was
# expected to fill the roster after a one-seed join, but
# empirically it does not converge to a full graph here
# (overlayfs DinD + stale doc-import tickets), so the
# operator pin-in IS the mesh by design — no PUT on the
# dev peer alone (that gave a star: only the dev peer
# listed the fleet, every test peer listed at most the
# dev peer, Mesh Map drew the star). BusyBox wget in DinD
# has no PUT method, so the test-peer PUTs ride a raw
# HTTP/1.1 request over `nc` (which DinD ships).
wire_mesh() { # $1=dev peer id
  local dev_id="$1"
  local full=("${peer_ids[@]}" "$dev_id")
  for p in "${PEERS[@]}"; do
    local n="ferriage-test-$p"
    local self="${peer_ids[$(( ${p#p} - 1 ))]:-}"
    # peer_ids is index-aligned with PEERS (p1 -> [0]).
    local others=()
    local q
    for q in "${full[@]}"; do
      [ "$q" != "$self" ] && others+=("$q")
    done
    local json
    json="$(printf '%s\n' "${others[@]}" | python3 -c 'import sys,json; print(json.dumps([l.strip() for l in sys.stdin if l.strip()]))')"
    if docker exec "$n" sh -c "printf 'PUT /peer/config HTTP/1.1\r\nHost: 127.0.0.1:8080\r\nContent-Type: application/json\r\nContent-Length: ${#json}\r\nConnection: close\r\n\r\n$json' | nc 127.0.0.1 8080" 2>/dev/null | grep -q "200 OK"; then
      echo "  $n: sync_peers pinned to ${#others[@]} peers"
    else
      echo "  ! $n: PUT /peer/config failed" >&2
    fi
  done
  # Dev peer: union of the fleet and the snake head (A).
  # The snake script also appends A, but refresh-go ZEROES
  # this list — so the union must live here, not only in
  # snake phase 5, or every refresh drops the snake head
  # (sessions 134/135). Snake network attach + hint bake
  # are the refresh-go re-attach step; here we only make
  # sure the pinned list always contains A when its id is
  # known. `resolved` = existing pins U fleet U A; the
  # localhost merged_neighbors merge makes route-known but
  # unpinned peers harmless either way, but an explicit
  # pin is what makes the dial direct (not via-loop).
  local dev_pins=("${peer_ids[@]}")
  if [ -n "${SNAKE_A_ID:-}" ]; then
    dev_pins+=("$SNAKE_A_ID")
    echo "  dev peer: union pin includes snake A (${SNAKE_A_ID:0:8})"
  fi
  local ids_json
  ids_json="$(printf '%s\n' "${dev_pins[@]}" | python3 -c 'import sys,json; print(json.dumps([l.strip() for l in sys.stdin if l.strip()]))')"
  curl -fsS -X PUT "$DEV_PEER_URL/peer/config" -H 'content-type: application/json' -d "{\"sync_peers\":$ids_json}" >/dev/null
  echo "  dev peer: sync_peers pinned to ${#dev_pins[@]} peers"
}

peer_ids=()
for p in "${PEERS[@]}"; do
  n="ferriage-test-$p"
  id="$(docker exec "$n" wget -q -O- http://127.0.0.1:8080/peer 2>/dev/null \
        | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || true)"
  if [ -n "$id" ]; then peer_ids+=("$id"); else echo "  ! $n: no peer_id (not healthy?)" >&2; fi
done
if curl -fsS "$DEV_PEER_URL/healthz" >/dev/null 2>&1 && [ "${#peer_ids[@]}" -gt 0 ]; then
  # Bootstrap-address map (ADR 0036 hermetic dial hints):
  # each test peer's sidecar binds 0.0.0.0:$((19300+i))
  # (bridge IP — loopback inside a DinD netns is
  # unreachable from the dev peer). A relay-only fleet
  # cannot converge; this explicit map is the dial
  # substrate until relay/DNS discovery exists (prod).
  # It must cover EVERY peer that dials: test peers (blob
  # downloader resolves the provider id through the
  # endpoint's address lookup — an id-only dial is the
  # "Unable to download" failure) and the dev peer.
  # Snake head (A) discovery: when the snake stack is
  # up, its peer_id + hint must join the union map and
  # the dev pin list, or refresh-go recreating the dev
  # peer from this map drops the snake head entirely
  # (sessions 134/135 — manually restored every time).
  # SNAKE_A_ID is exported so wire_mesh below picks it
  # up even if snake-peers.sh already ran phase 5.
  SNAKE_A_ID=""
  SNAKE_MAP_SUFFIX=""
  if docker ps --format '{{.Names}}' 2>/dev/null | grep -q '^ferriage-snake-a$'; then
    SNAKE_A_ID="$(docker exec ferriage-snake-a wget -q -O- http://127.0.0.1:8080/peer 2>/dev/null \
      | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || true)"
    if [ -n "$SNAKE_A_ID" ]; then
      SNAKE_MAP_SUFFIX="$SNAKE_A_ID=172.31.20.10:19401"
      echo "  snake head discovered: A=${SNAKE_A_ID:0:8} (union map + dev pin)"
    fi
  fi
  export SNAKE_A_ID
  i=1
  addrs=""
  for p in "${PEERS[@]}"; do
    n="ferriage-test-$p"
    id="$(docker exec "$n" wget -q -O- http://127.0.0.1:8080/peer 2>/dev/null \
          | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || true)"
    [ -n "$id" ] || { echo "  ! $n: no peer_id (bootstrap hint skipped)" >&2; i=$((i+1)); continue; }
    ip="$(docker inspect "$n" --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' 2>/dev/null | head -1)"
    [ -z "$ip" ] && ip=127.0.0.1
    addr="$ip:$((19300 + i))"
    addrs="${addrs:+$addrs,}$id=$addr"
    i=$((i + 1))
  done
  # The dev peer's own entry: the dev peer is a member of
  # the fleet (it dials test peers and is dialled by them),
  # so the map needs its entry too. Its sidecar binds an
  # ephemeral port (no FERRIAGE_IROH_BIND_ADDR on the dev
  # peer); discover it from the peer container's UDP
  # sockets — the one bound to 0.0.0.0 is the QUIC endpoint.
  dev_id="$(curl -fsS "$DEV_PEER_URL/peer" 2>/dev/null \
           | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || true)"
  if [ -n "$dev_id" ]; then
    # Network-scoped inspect: deploy-peer-1 is usually
    # attached to BOTH deploy_default and snake_snake-ui,
    # and a ranges-over-all-networks inspect concatenates
    # both IPs (172.21.0.4 + 172.31.20.30 -> the bogus
    # "172.21.0.4172.31.20.30" value found in the map
    # file, session 136). The fleet reaches dev via
    # deploy_default, so ask for THAT network's IP.
    dev_ip="$(docker inspect deploy-peer-1 --format '{{(index .NetworkSettings.Networks "deploy_default").IPAddress}}' 2>/dev/null || true)"
    [ -z "$dev_ip" ] && dev_ip="$(docker inspect deploy-peer-1 --format '{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}' 2>/dev/null | awk '{print $1}')"
    [ -z "$dev_ip" ] && dev_ip=127.0.0.1
    dev_port="$(docker exec deploy-peer-1 sh -c 'cat /proc/net/udp 2>/dev/null' \
               | awk '$2 ~ /^00000000:/ {split($2,a,":"); print a[2]}' | head -1 \
               | python3 -c 'import sys; print(int(sys.stdin.read().strip(),16))' 2>/dev/null || true)"
    if [ -n "$dev_port" ] && [ "$dev_port" != "0" ]; then
      addrs="${addrs:+$addrs,}$dev_id=$dev_ip:$dev_port"
    else
      echo "  ! dev peer QUIC port undiscovered (bootstrap hint for dev peer skipped)"
    fi
  else
    echo "  ! dev peer: no peer_id (bootstrap hint skipped)"
  fi
  if [ -n "$SNAKE_MAP_SUFFIX" ]; then
    addrs="${addrs:+$addrs,}$SNAKE_MAP_SUFFIX"
  fi
  if [ -n "$addrs" ]; then
    echo "$addrs" > /tmp/bootstrap-map.txt
    echo "bootstrap map written to /tmp/bootstrap-map.txt ($(echo "$addrs" | tr ',' '\n' | wc -l) entries)"
    # Apply the map. Test-peer IPs are pinned in the
    # overlay, so recreating with the new map keeps IPs
    # stable and the map stays valid across the recreate.
    # The dev peer is recreated only when its baked-in
    # map differs; its own bridge IP may then change,
    # making its single map entry stale until the next
    # up (the address cache heals it from the first
    # successful dial — a hint set, not a lock).
    echo "recreating test peers with the map baked in..."
    # The overlay must be regenerated AFTER the map is
    # written: it bakes FERRIAGE_IROH_ADDR into every
    # test peer at creation. Regenerating reads the new
    # file; the old overlay holds the previous map.
    $COMPOSE -f "$(overlay)" up -d --force-recreate >/dev/null 2>&1 || true
    echo "recreating dev peer with the map baked in..."
    NEWO="$(mktemp /tmp/ferriage-dev-map.XXXXXX.yml)"
    printf 'services:\n  peer:\n    environment:\n      FERRIAGE_IROH_ADDR: %s\n' "$addrs" > "$NEWO"
    FERRIAGE_TAG="${FERRIAGE_TAG:-skeleton}" FERRIAGE_PORT=18080 FERRIAGE_UI_PORT=8435 \
    FERRIAGE_VERSION=dev FERRIAGE_COMMIT="${FERRIAGE_COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo unknown)}" \
    docker compose -f deploy/docker-compose.yml -f "$NEWO" up -d --force-recreate peer >/dev/null 2>&1 || true
    rm -f "$NEWO"
    for p in "${PEERS[@]}"; do
      name="ferriage-test-$p"
      for i in $(seq 1 30); do peer_health "$name" && break; sleep 1; done
    done
    # The map recreate above restarts every peer (fresh
    # peer.json only if the old one was stale): re-pin the
    # full roster on the recreated peers so the mesh is a
    # mesh, not a star. Without this the fresh peers fall
    # back to the entrypoint's single-seed (the dev peer)
    # and Mesh Map draws a star (session 131).
    dev_id="$(curl -fsS "$DEV_PEER_URL/peer" 2>/dev/null \
             | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || true)"
    if [ -n "$dev_id" ]; then
      wire_mesh "$dev_id"
      echo "reconciled full-mesh pinning after map recreate (fire for next sync tick)"
      for p in "${PEERS[@]}"; do
        name="ferriage-test-$p"
        for i in $(seq 1 30); do peer_health "$name" && break; sleep 1; done
      done
      # Heal-vs-restart: first-round export races can make
      # a couple of links fail an export once (stale
      # doc-import tickets); a peer restart clears it.
      # Only restart peers that still report failures.
      for conv in ferriage-test-p1 ferriage-test-p2 ferriage-test-p3 ferriage-test-p4 ferriage-test-p5 deploy-peer-1; do
        peer_fail="$(docker exec "$conv" wget -q -O- http://127.0.0.1:8080/peer 2>/dev/null \
                     | python3 -c 'import json,sys; d=json.load(sys.stdin); print(sum(1 for p in d.get("sync_status",{}).get("peers",[]) if p.get("consecutive_failures")))' 2>/dev/null || echo 0)"
        if [ "${peer_fail:-0}" != "0" ]; then
          echo "  restarting $conv (convergence heal)"
          docker restart "$conv" >/dev/null 2>&1 || true
        fi
      done
      for conv in ferriage-test-p1 ferriage-test-p2 ferriage-test-p3 ferriage-test-p4 ferriage-test-p5 deploy-peer-1; do
        for i in $(seq 1 30); do docker exec "$conv" wget -q -O- http://127.0.0.1:8080/healthz >/dev/null 2>&1 && break; sleep 1; done
      done
      # Re-verify the pins survived (they persist in
      # peer.json volumes — restarts keep them).
      wire_mesh "$(curl -fsS "$DEV_PEER_URL/peer" 2>/dev/null | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || echo '')"
    fi
  fi
else
  echo "dev peer not up at $DEV_PEER_URL — skipped mesh wiring (run PUT /peer/config yourself)"
fi
echo "done. Verify: scripts/test-peers.sh --status"
