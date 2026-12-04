#!/usr/bin/env bash
# Snake-topology mesh (session 133): dev-A-B-C-D chain, each link
# its own bridge network. The dev peer (c3e307, :8435 UI) is
# the head of the snake; :8444 is a spare UI on A. Dev box only.
#
#   scripts/snake-peers.sh          bring up (idempotent)
#   scripts/snake-peers.sh --status mesh summary from A's view
#   scripts/snake-peers.sh --stop   stop, volumes kept
#   scripts/snake-peers.sh --wipe   stop + delete volumes
#
# Staged bring-up: the entrypoint seeds FERRIAGE_PEER from
# http://peer:8080 (the deploy peer) which is OFF the snake,
# so we bring peers up one at a time and PUT the left
# neighbor's peer_id as each peer's seed instead — the
# bootstrap chain. The bootstrap map (FERRIAGE_IROH_ADDR)
# is written neighbor-only and baked in via a force-recreate,
# exactly like scripts/test-peers.sh.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

ENTRY="$REPO_ROOT/scripts/test-peers-entry.sh"
COMPOSE="docker compose -f scripts/snake-peers.yml -p snake"
PEERS=(a b c d)
# neighbor map: who each peer may reach directly
NEIGHBORS=( "b" "a c" "b d" "c" )
# pin-out (ADR 0036): keep gossip from adding non-neighbors
# to the dial set - gossip floods the whole chain, so
# without exclude the effective set converges to K4 and
# the dials fail (no route). A:[c d] B:[d] C:[a] D:[a b]
# ADR 0046: direct-vs-seen gossip means pin-in alone
# keeps the dial set neighbor-only (flooded presence is
# seen-only, never dialed). Exclude pins removed as proof.

mode="${1:-up}"
case "$mode" in up|--stop|--wipe|--status) ;; *) echo "Unknown arg: $1" >&2; exit 2;; esac

peer_health() { docker exec "$1" wget -q -O- http://127.0.0.1:8080/healthz >/dev/null 2>&1; }
peer_id() { docker exec "$1" wget -q -O- http://127.0.0.1:8080/peer 2>/dev/null | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || true; }
container() { echo "ferriage-snake-$1"; }

case "$mode" in
  --stop) $COMPOSE down; echo "snake stopped (volumes kept)"; exit 0;;
  --wipe) $COMPOSE down -v; echo "snake wiped (volumes deleted)"; exit 0;;
  --status)
    $COMPOSE ps
    for p in "${PEERS[@]}"; do
      n="$(container "$p")"
      if peer_health "$n"; then echo "$n: healthy id=$(peer_id "$n" | cut -c1-8)"; else echo "$n: NOT healthy"; fi
    done
    echo "--- A's mesh view (from A :8080, what the snake UI sees) ---"
    docker exec ferriage-snake-a wget -q -O- http://127.0.0.1:8080/peer/mesh 2>/dev/null | python3 -c "
import json,sys
d=json.load(sys.stdin)
print(' self', d['self']['peer_id'][:8], 'sync_peers', [s[:8] for s in d['self'].get('sync_peers',[])])
for p in d['peers']:
    ls=p.get('load_status') or {}
    print(' ', p['url'][:8], 'reachable' if p.get('reachable') else 'OFFLINE', 'host', p.get('hostname'), 'depth', ls.get('depth'), [s['name'] for s in (p.get('stacks') or [])])
" || echo "  (mesh unavailable)"
    exit 0;;
esac

# ---- overlay (same shape as test-peers.sh) ----
overlay() {
  local f; f="$(mktemp /tmp/ferriage-snake-overlay.XXXXXX.yml)"
  local bindir="$REPO_ROOT/.test-peers-bin"
  mkdir -p "$bindir"
  if [ ! -x "$bindir/ferriage-peer" ]; then
    echo "extracting peer binary (run scripts/test-peers.sh first or wait)..." >&2
    exit 1
  fi
  {
    echo "services:"
    local i=1
    for p in "${PEERS[@]}"; do
      echo "  s$p:"
      echo "    volumes:"
      echo "      - $ENTRY:/entry.sh:ro"
      echo "      - $bindir:/opt/ferriage:ro"
      echo "    environment:"
      echo "      FERRIAGE_ADDR: ':8080'"
      echo "      FERRIAGE_STATE_DIR: /stacks"
      echo "      FERRIAGE_IROH_BIND_ADDR: 0.0.0.0:$((19400 + i))"
      echo "      IROH_RELAY_MODE: disabled"
      if [ -f /tmp/snake-bootstrap-map.txt ]; then
        echo "      FERRIAGE_IROH_ADDR: $(cat /tmp/snake-bootstrap-map.txt)"
      fi
      i=$((i + 1))
    done
    echo "  snake-ui:"
    echo "    volumes:"
    echo "      - $REPO_ROOT/web/dist:/app/dist:ro"
    echo "      - $REPO_ROOT/web/bff:/app/bff:ro"
  } > "$f"
  echo "$f"
}

# PUT sync_peers=[ids...] to one snake peer (BusyBox wget has no PUT; raw nc).
put_config() { # $1=container $2=json-array
  local name="$1" json="$2"
  docker exec "$name" sh -c "printf 'PUT /peer/config HTTP/1.1\r\nHost: 127.0.0.1:8080\r\nContent-Type: application/json\r\nContent-Length: ${#json}\r\nConnection: close\r\n\r\n$json' | nc 127.0.0.1 8080" 2>/dev/null | grep -q "200 OK"
}

ids=()   # index-aligned with PEERS
wait_healthy() { # $1=container
  for i in $(seq 1 60); do peer_health "$1" && return 0; sleep 2; done
  return 1
}

# ---- phase 1: staged up, one peer at a time ----
ov="$(overlay)"; trap 'rm -f "$ov"' EXIT
echo "== phase 1: staged bring-up =="
for idx in 0 1 2 3; do
  p="${PEERS[$idx]}"; n="$(container "$p")"
  $COMPOSE -f "$ov" up -d "s$p" >/dev/null 2>&1 || true
  if ! wait_healthy "$n"; then echo "  ! $n not healthy"; exit 1; fi
  id="$(peer_id "$n")"; ids[$idx]="$id"
  echo "  $n up, id=${id:0:8}"
  # seed the NEXT peer with this peer's id (bootstrap chain)
  if [ $idx -lt 3 ]; then
    next="${PEERS[$((idx+1))]}"
    # peer.json doesn't exist yet (fresh) — cfg lands on next boot
    # via FERRIAGE_PEER only if we recreate; instead PUT after it boots.
    echo "  (will seed $next with ${id:0:8} after it boots)"
  fi
done
$COMPOSE -f "$ov" up -d snake-ui >/dev/null 2>&1 || true

# ---- phase 2: neighbor pinning (sync_peers) ----
echo "== phase 2: neighbor pinning =="
for idx in 0 1 2 3; do
  p="${PEERS[$idx]}"; n="$(container "$p")"
  ids_json="[]"
  for nb in ${NEIGHBORS[$idx]}; do
    for j in 0 1 2 3; do [ "${PEERS[$j]}" = "$nb" ] && ids_json="$(python3 -c "import json;print(json.dumps(json.loads('$ids_json')+['${ids[$j]}']))")"; done
  done
  json="{\"sync_peers\":$ids_json}"
  # drop stale url-seeded peer.json like test-peers.sh does
  docker exec "$n" sh -c 'grep -q "http://" /stacks/.ferriage/peer.json 2>/dev/null' >/dev/null 2>&1 \
    && { docker exec "$n" rm -f /stacks/.ferriage/peer.json; docker restart "$n" >/dev/null 2>&1 || true; wait_healthy "$n" || true; }
  if put_config "$n" "$json"; then echo "  $n: sync_peers = ${NEIGHBORS[$idx]}"; else echo "  ! $n: PUT failed"; fi
done
# ADR 0046 migration: peer.json written by the old script
# carries exclude_peers pin-out. PUT omits exclude = keep
# live values (peerconfig), so wipe it explicitly once;
# direct-vs-seen gossip keeps the dial set neighbor-only
# without it.
echo "== clearing stale exclude_peers (direct-vs-seen replaces it) =="
for idx in 0 1 2 3; do
  p="${PEERS[$idx]}"; n="$(container "$p")"
  docker exec "$n" sh -c 'cat /stacks/.ferriage/peer.json' 2>/dev/null | python3 -c "
import json,sys
try:
    d = json.load(sys.stdin)
except Exception:
    sys.exit(0)
if d.get('exclude_peers'):
    print('EXC_PRESENT')
" 2>/dev/null | grep -q EXC_PRESENT && {
    json="{\"sync_peers\":$(python3 -c "import json;print(json.dumps(json.load(open('/dev/stdin'))['sync_peers']))" 2>/dev/null || echo '[]'),\"exclude_peers\":[]}"
    ids_json="[]"
    for nb in ${NEIGHBORS[$idx]}; do
      for j in 0 1 2 3; do [ "${PEERS[$j]}" = "$nb" ] && ids_json="$(python3 -c "import json;print(json.dumps(json.loads('$ids_json')+['${ids[$j]}']))")"; done
    done
    put_config "$n" "{\"sync_peers\":$ids_json,\"exclude_peers\":[]}" && echo "  $n: exclude cleared" || echo "  ! $n: clear failed"
  }
done

# ---- phase 3: neighbor-only bootstrap map + recreate ----
echo "== phase 3: bootstrap map (neighbor hints only) =="
# shared-link IP per peer (the IP on the link to each neighbor)
SHARED_IP=( "172.31.10.10" "172.31.10.11" "172.31.11.11" "172.31.12.11" )
HINT_IP=( "172.31.10.11" "172.31.10.10" "172.31.12.11" "172.31.12.10" )
# hint ip: for b, which of its two IPs? use link-ab ip for a-hint, link-bc for c-hint => per-neighbor below
# NOTE: hint = the TARGET's IP on the shared link + target bind port.
# (B-hint from C uses B's link-bc IP 172.31.11.10, not 172.31.11.11.)
addrs=""
for idx in 0 1 2 3; do
  # each peer's map lists its NEIGHBORS' ids with the IP on their shared link
  for nb in ${NEIGHBORS[$idx]}; do
    for j in 0 1 2 3; do
      [ "${PEERS[$j]}" = "$nb" ] || continue
      ip="${HINT_IP[$idx]}"
      # b needs two different hint IPs depending on neighbor; fix:
      if [ $idx -eq 1 ] && [ "$nb" = "c" ]; then ip="172.31.11.11"; fi
      if [ $idx -eq 2 ] && [ "$nb" = "b" ]; then ip="172.31.11.10"; fi
      if [ $idx -eq 2 ] && [ "$nb" = "d" ]; then ip="172.31.12.11"; fi
      addrs="${addrs:+$addrs,}${ids[$j]}=$ip:$((19400 + j + 1))"
    done
  done
done
echo "$addrs" > /tmp/snake-bootstrap-map.txt
echo "  map: $addrs"
# one map for the whole fleet is wrong (hints are per-peer),
# so bake per-peer maps via separate overlays per service.
echo "  baking per-peer maps via recreate..."
for idx in 0 1 2 3; do
  p="${PEERS[$idx]}"; n="$(container "$p")"
  mine=""
  for nb in ${NEIGHBORS[$idx]}; do
    for j in 0 1 2 3; do
      [ "${PEERS[$j]}" = "$nb" ] || continue
      ip="${HINT_IP[$idx]}"
      if [ $idx -eq 1 ] && [ "$nb" = "c" ]; then ip="172.31.11.11"; fi
      if [ $idx -eq 2 ] && [ "$nb" = "b" ]; then ip="172.31.11.10"; fi
      if [ $idx -eq 2 ] && [ "$nb" = "d" ]; then ip="172.31.12.11"; fi
      mine="${mine:+$mine,}${ids[$j]}=$ip:$((19400 + j + 1))"
    done
  done
  cat > /tmp/snake-map-$p.yml <<EOF
services:
  s$p:
    environment:
      FERRIAGE_IROH_ADDR: $mine
EOF
  $COMPOSE -f "$ov" -f /tmp/snake-map-$p.yml up -d --force-recreate "s$p" >/dev/null 2>&1 || true
  wait_healthy "$n" || true
done
rm -f /tmp/snake-map-*.yml

# ---- phase 4: re-pin after recreate (recreate restarts peers) ----
echo "== phase 4: re-pin after recreate =="
for idx in 0 1 2 3; do
  p="${PEERS[$idx]}"; n="$(container "$p")"
  ids_json="[]"
  for nb in ${NEIGHBORS[$idx]}; do
    for j in 0 1 2 3; do [ "${PEERS[$j]}" = "$nb" ] && ids_json="$(python3 -c "import json;print(json.dumps(json.loads('$ids_json')+['${ids[$j]}']))")"; done
  done
  json="{\"sync_peers\":$ids_json}"
  put_config "$n" "$json" && echo "  $n: re-pinned" || echo "  ! $n: re-pin failed"
done
# ---- phase 5: dev peer as snake head (session 133) ----
# The dev peer (deploy/docker-compose.yml, :8435 UI) joins
# as the head: dev-A-B-C-D. Attach its container to
# snake-ui with a stable .30 (recreates drop the attach,
# so re-connect AFTER the recreate), bake neighbor hints
# both ways, pin dev<->A, exclude the rest of the chain.
# The test-peers fleet keeps its own pinning; untouched.
echo "== phase 5: dev peer as snake head =="
DEV_URL="http://127.0.0.1:18080"
DEV_NET="snake_snake-ui"
DEV_IP="172.31.20.30"
if curl -fsS "$DEV_URL/healthz" >/dev/null 2>&1; then
  dev_id="$(curl -fsS "$DEV_URL/peer" | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])')"
  echo "  dev peer id=${dev_id:0:8}"
  printf 'services:\n  peer:\n    environment:\n      FERRIAGE_IROH_ADDR: %s=172.31.20.10:19401\n' "${ids[0]}" > /tmp/snake-dev-map.yml
  FERRIAGE_TAG="${FERRIAGE_TAG:-skeleton}" FERRIAGE_PORT=18080 FERRIAGE_UI_PORT=8435 FERRIAGE_VERSION=dev FERRIAGE_COMMIT="${FERRIAGE_COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo unknown)}" \
    docker compose -f deploy/docker-compose.yml -f /tmp/snake-dev-map.yml up -d --force-recreate peer >/dev/null 2>&1 || true
  docker network connect --ip "$DEV_IP" "$DEV_NET" deploy-peer-1 2>/dev/null || true
  for i in $(seq 1 30); do curl -fsS "$DEV_URL/healthz" >/dev/null 2>&1 && break; sleep 1; done
  dev_port="$(docker exec deploy-peer-1 sh -c 'cat /proc/net/udp' | awk '$2 ~ /^00000000:/ {split($2,a,":"); print a[2]}' | head -1 | python3 -c 'import sys; print(int(sys.stdin.read().strip(),16))' 2>/dev/null || true)"
  printf 'services:\n  sa:\n    environment:\n      FERRIAGE_IROH_ADDR: %s=172.31.10.11:19402,%s=%s:%s\n' "${ids[1]}" "$dev_id" "$DEV_IP" "$dev_port" > /tmp/snake-map-a2.yml
  $COMPOSE -f "$ov" -f /tmp/snake-map-a2.yml up -d --force-recreate sa >/dev/null 2>&1 || true
  wait_healthy "$(container a)" || true
  put_config "$(container a)" "{\"sync_peers\":[\"${ids[1]}\",\"$dev_id\"]}" && echo "  A: re-pinned [B,dev]" || echo "  ! A re-pin failed"
  dev_fleet="$(curl -fsS "$DEV_URL/peer/config" | python3 -c 'import json,sys; print(json.dumps(json.load(sys.stdin)["sync_peers"]))' 2>/dev/null || true)"
  if [ -n "$dev_fleet" ] && [ "$dev_fleet" != "[]" ]; then
    dev_new="$(python3 -c "import json,sys; a=json.loads('$dev_fleet'); a.append('${ids[0]}'); print(json.dumps({'sync_peers':a}))")"
    curl -fsS -X PUT "$DEV_URL/peer/config" -H 'content-type: application/json' -d "$dev_new" >/dev/null && echo "  dev: pinned [fleet,A] excl [B,C,D]" || echo "  ! dev PUT failed"
  fi
  rm -f /tmp/snake-dev-map.yml /tmp/snake-map-a2.yml
else
  echo "  dev peer not up at $DEV_URL - skipped dev head wiring"
fi
echo "done. Verify: scripts/snake-peers.sh --status  (UI http://127.0.0.1:8444, dev http://127.0.0.1:8435)"
