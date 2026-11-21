#!/usr/bin/env bash
# Dev stack for reverse-proxy verification (home box only).
#
# Wires the UI BFF to :8435 so an external reverse proxy
# (e.g. https://ferriage-nbg.sec.nopenix.de, NetBird forward-auth)
# can point at this instance while developing:
#   reverse proxy (TLS + forward-auth)  ->  localhost:8435
#                                          ->  deploy-ui-1 (container)
#                                          ->  deploy-peer-1 (container)
#
# The stack is the shipped compose file (deploy/docker-compose.yml)
# with `restart: unless-stopped` — Docker autostarts it on daemon
# restart and reboot, and Compose manages the containers. The
# images used are the released v0.1.0 pair (nopenix/ferriage,
# nopenix/ferriage-ui); bump FERRIAGE_TAG to move.
#
# This is DEV ONLY: the BFF runs with no OIDC issuer, so it
# proxies /api/* unauthenticated (ADR 0004 dev mode). Never
# expose 8435 directly on a public interface — the proxy must
# terminate TLS and gate access (NetBird OAuth2 here).
# The localhost Dex flow (ADR 0003, :19080/:18081) is untouched
# and remains the Zone-1 gate test path.
#
# Usage:
#   deploy/dev/dev-up.sh [--stop] [--status]
# Ports: peer :18080 (8080 is Open WebUI on this box), UI :8435.
set -euo pipefail

TAG="${FERRIAGE_TAG:-v0.1.0}"
PEER_PORT="${FERRIAGE_PORT:-18080}"
UI_PORT="${FERRIAGE_UI_PORT:-8435}"
STOP=0
STATUS=0

for arg in "$@"; do
    case "$arg" in
        --stop) STOP=1; shift ;;
        --status) STATUS=1; shift ;;
        *) echo "Unknown arg: $arg (see header for usage)" >&2; exit 2 ;;
    esac
done

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$REPO_ROOT"

compose() {
    FERRIAGE_TAG="$TAG" FERRIAGE_PORT="$PEER_PORT" FERRIAGE_UI_PORT="$UI_PORT" \
        docker compose -f deploy/docker-compose.yml "$@"
}

if [ "$STOP" -eq 1 ]; then
    compose down
    echo "dev stack stopped (containers removed; images + ferriage_state volume kept)"
    exit 0
fi

if [ "$STATUS" -eq 1 ]; then
    compose ps --format '{{.Name}} {{.Status}}'
    for spec in "UI:$UI_PORT" "peer:$PEER_PORT"; do
        name="${spec%%:*}"; port="${spec##*:}"
        if curl -fsS --max-time 3 "http://127.0.0.1:$port/healthz" >/dev/null 2>&1; then
            echo "$name :$port UP"
        else
            echo "$name :$port DOWN (re-run without --status to start it)"
        fi
    done
    exit 0
fi

compose up -d
for i in $(seq 1 30); do
    curl -fsS "http://127.0.0.1:$UI_PORT/healthz" >/dev/null 2>&1 && break
    sleep 0.5
done
compose ps --format '{{.Name}} {{.Image}} {{.Status}} {{.Ports}}'
echo "reverse proxy target: http://localhost:$UI_PORT/ (restart: unless-stopped)"
echo "verify: curl http://127.0.0.1:$UI_PORT/healthz"
