#!/usr/bin/env bash
# Shared snake-head wiring (session 136): factorised out of
# snake-peers.sh so scripts/dev can re-run it after
# refresh-go recreates deploy-peer-1 — which drops the
# snake_snake-ui network attach and the dev-side hint that
# snake-peers.sh phase 5 baked in (sessions 134/135:
# manually restored every time).
#
# Source this file; do not run it. Expects (from the
# caller): REPO_ROOT, ENTRY, plus the peer_health /
# peer_id / container / put_config / wait_healthy
# helpers snake-peers.sh defines. Works standalone too
# when those are defined by the caller (scripts/dev
# defines its own minimal copies).
#
# snake_head_reattach A_ID B_ID [OV_FILE]
#   Re-wires dev<->A: snake-dev-map bake + dev recreate,
#   network attach (.30), A-side hint bake + A recreate,
#   re-pin A=[B,dev], union-pin A into dev's sync_peers
#   (deduped — test-peers.sh wire_mesh already unions A
#   via SNAKE_A_ID, so a blind append would double-pin).
#   Idempotent; no-op when the snake is not up.

snake_head_reattach() { # re-wire dev<->A after a dev recreate
  # Args: $1=A-id $2=B-id $3=snake overlay file (optional;
  #       else a minimal one is generated for sa only)
  local A_ID="${1:-}" B_ID="${2:-}" OV="${3:-}"
  local DEV_URL="http://127.0.0.1:18080" DEV_NET="snake_snake-ui" DEV_IP="172.31.20.30"
  curl -fsS "$DEV_URL/healthz" >/dev/null 2>&1 || { echo "  dev peer not up at $DEV_URL - skipped dev head wiring"; return 0; }
  if [ -z "$A_ID" ]; then
    A_ID="$(peer_id ferriage-snake-a 2>/dev/null || docker exec ferriage-snake-a wget -q -O- http://127.0.0.1:8080/peer 2>/dev/null | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || true)"
  fi
  if [ -z "$B_ID" ]; then
    B_ID="$(peer_id ferriage-snake-b 2>/dev/null || docker exec ferriage-snake-b wget -q -O- http://127.0.0.1:8080/peer 2>/dev/null | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || true)"
  fi
  [ -n "$A_ID" ] && [ -n "$B_ID" ] || { echo "  snake A/B not up — skipped dev head wiring"; return 0; }
  local dev_id
  dev_id="$(curl -fsS "$DEV_URL/peer" | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])')"
  echo "  dev peer id=${dev_id:0:8}"
  # Union map: the existing dev hint set (fleet entries
  # from FERRIAGE_IROH_ADDR / /tmp/bootstrap-map.txt)
  # PLUS the A entry. Baking an A-only map would
  # clobber the fleet hints and take p1-p5 offline
  # (session 136, caught live). Dedup by peer_id:
  # the A entry replaces any stale A address.
  local BASE_MAP=""
  if [ -f /tmp/bootstrap-map.txt ] && [ -s /tmp/bootstrap-map.txt ]; then
    BASE_MAP="$(cat /tmp/bootstrap-map.txt)"
  else
    BASE_MAP="$(docker inspect deploy-peer-1 --format '{{range .Config.Env}}{{println .}}{{end}}' 2>/dev/null | sed -n 's/^FERRIAGE_IROH_ADDR=//p')"
  fi
  local A_ENTRY="$A_ID=172.31.20.10:19401" DEV_MAP=""
  if [ -n "$BASE_MAP" ]; then
    DEV_MAP="$(printf '%s,%s' "$BASE_MAP" "$A_ENTRY" | python3 -c '
import sys
entries = [e for e in sys.stdin.read().strip().split(",") if e]
seen = {}
order = []
for e in entries:
    pid = e.split("=", 1)[0]
    if pid not in seen: order.append(pid)
    seen[pid] = e
print(",".join(seen[p] for p in order))
')"
  else
    DEV_MAP="$A_ENTRY"
  fi
  printf 'services:\n  peer:\n    environment:\n      FERRIAGE_IROH_ADDR: %s\n' "$DEV_MAP" > /tmp/snake-dev-map.yml
  # Keep the fast-loop overlay if it exists: refresh-go
  # recreates the dev peer with it (host-built binary),
  # so an image-only recreate here would silently swap
  # back to the image binary on every refresh-go
  # (session 136, caught live). The overlay is dev-only
  # by construction, never a release.
  local FAST_OVERLAY=""
  if [ -f "$REPO_ROOT/deploy/dev/docker-compose.fast.yml" ]; then
    FAST_OVERLAY="-f $REPO_ROOT/deploy/dev/docker-compose.fast.yml"
    # The fast overlay interpolates ${REPO_ROOT} in the
    # bind-mount source; docker compose needs it in the
    # environment, not just a shell variable.
    REPO_ROOT="$REPO_ROOT"
    export REPO_ROOT
  fi
  FERRIAGE_TAG="${FERRIAGE_TAG:-skeleton}" FERRIAGE_PORT=18080 FERRIAGE_UI_PORT=8435 FERRIAGE_VERSION=dev FERRIAGE_COMMIT="${FERRIAGE_COMMIT:-$(git -C "$REPO_ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)}" \
    docker compose -f "$REPO_ROOT/deploy/docker-compose.yml" $FAST_OVERLAY -f /tmp/snake-dev-map.yml up -d --force-recreate peer >/dev/null 2>&1 || true
  docker network connect --ip "$DEV_IP" "$DEV_NET" deploy-peer-1 2>/dev/null || true
  for i in $(seq 1 30); do curl -fsS "$DEV_URL/healthz" >/dev/null 2>&1 && break; sleep 1; done
  # peer_id persists in the ferriage_state volume, so
  # dev_id is stable across recreates; re-read anyway
  # (defensive) for A's pin below.
  dev_id="$(curl -fsS "$DEV_URL/peer" 2>/dev/null | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || echo "$dev_id")"
  local dev_port
  dev_port="$(docker exec deploy-peer-1 sh -c 'cat /proc/net/udp' | awk '$2 ~ /^00000000:/ {split($2,a,":"); print a[2]}' | head -1 | python3 -c 'import sys; print(int(sys.stdin.read().strip(),16))' 2>/dev/null || true)"
  printf 'services:\n  sa:\n    environment:\n      FERRIAGE_IROH_ADDR: %s=172.31.10.11:19402,%s=%s:%s\n' "$B_ID" "$dev_id" "$DEV_IP" "$dev_port" > /tmp/snake-map-a2.yml
  if [ -z "$OV" ]; then
    OV="$(mktemp /tmp/ferriage-snake-sa-overlay.XXXXXX.yml)"
    cat > "$OV" <<EOF
services:
  sa:
    volumes:
      - $ENTRY:/entry.sh:ro
      - $REPO_ROOT/.test-peers-bin:/opt/ferriage:ro
    environment:
      FERRIAGE_ADDR: ':8080'
      FERRIAGE_STATE_DIR: /stacks
      FERRIAGE_IROH_BIND_ADDR: 0.0.0.0:19401
      IROH_RELAY_MODE: disabled
EOF
  fi
  docker compose -f "$REPO_ROOT/scripts/snake-peers.yml" -p snake -f "$OV" -f /tmp/snake-map-a2.yml up -d --force-recreate sa >/dev/null 2>&1 || true
  case "$OV" in /tmp/ferriage-snake-sa-overlay.*.yml) rm -f "$OV";; esac
  wait_healthy "$(container a)" || true
  put_config "$(container a)" "{\"sync_peers\":[\"$B_ID\",\"$dev_id\"]}" && echo "  A: re-pinned [B,dev]" || echo "  ! A re-pin failed"
  dev_fleet="$(curl -fsS "$DEV_URL/peer/config" | python3 -c 'import json,sys; print(json.dumps(json.load(sys.stdin)["sync_peers"]))' 2>/dev/null || true)"
  if [ -n "$dev_fleet" ] && [ "$dev_fleet" != "[]" ]; then
    # Dedup against A: test-peers.sh wire_mesh unions A
    # itself (SNAKE_A_ID); a blind append would double-pin.
    dev_new="$(python3 -c "import json,sys; a=json.loads('$dev_fleet'); a.append('$A_ID') if '$A_ID' not in a else None; print(json.dumps({'sync_peers':a}))")"
    curl -fsS -X PUT "$DEV_URL/peer/config" -H 'content-type: application/json' -d "$dev_new" >/dev/null && echo "  dev: pinned [fleet,A]" || echo "  ! dev PUT failed"
  fi
  rm -f /tmp/snake-dev-map.yml /tmp/snake-map-a2.yml
}
