#!/usr/bin/env bash
# Dev stack for reverse-proxy verification (home box only).
#
# Wires the dev BFF to :8435 so an external reverse proxy
# (e.g. https://ferriage-nbg.sec.nopenix.de, NetBird forward-auth)
# can point at this instance while developing:
#   reverse proxy (TLS + forward-auth)  ->  localhost:8435  (this BFF)
#                                          ->  peer (default :18082)
#
# This is DEV ONLY: the BFF runs with no OIDC issuer, so it
# proxies /api/* unauthenticated (ADR 0004 dev mode). Never
# expose 8435 directly on a public interface — the proxy must
# terminate TLS and gate access (NetBird OAuth2 here).
# The localhost Dex flow (ADR 0003, :19080/:18081) is untouched
# and remains the Zone-1 gate test path.
#
# Usage:
#   deploy/dev/dev-up.sh [--peer-port N] [--bff-port N] [--stop] [--status]
# Defaults: peer :18082, BFF :8435. The peer is started only
# if nothing is already listening on the peer port (the layer-3
# test harness leaves one running; a fresh peer gets its own
# scratch state dir under /tmp).
#
# NOTE: processes started here are plain nohup children — they
# do NOT survive a shell/session exit (that is how :8435 went
# down on 2026-11-21). If the entry stops answering, re-run
# this script; it reuses whatever is still up.
set -euo pipefail

PEER_PORT="${FERRIAGE_DEV_PEER_PORT:-18082}"
BFF_PORT="${FERRIAGE_DEV_BFF_PORT:-8435}"
STOP=0
STATUS=0

for arg in "$@"; do
    case "$arg" in
        --peer-port) shift; PEER_PORT="$1"; shift ;;
        --bff-port)  shift; BFF_PORT="$1"; shift ;;
        --stop) STOP=1; shift ;;
        --status) STATUS=1; shift ;;
        *) echo "Unknown arg: $arg (see header for usage)" >&2; exit 2 ;;
    esac
done

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$REPO_ROOT"

if [ "$STOP" -eq 1 ]; then
    for f in /tmp/ferriage-dev-bff.pid /tmp/ferriage-dev-peer.pid; do
        if [ -f "$f" ]; then
            kill "$(cat "$f")" >/dev/null 2>&1 || true
            rm -f "$f"
        fi
    done
    echo "dev stack stopped"
    exit 0
fi

if [ "$STATUS" -eq 1 ]; then
    for spec in "BFF:$BFF_PORT" "peer:$PEER_PORT"; do
        name="${spec%%:*}"; port="${spec##*:}"
        if curl -fsS --max-time 3 "http://127.0.0.1:$port/healthz" >/dev/null 2>&1; then
            echo "$name :$port UP"
        else
            echo "$name :$port DOWN (re-run without --status to start it)"
        fi
    done
    exit 0
fi

# Peer: reuse a live one on the peer port, else start a scratch peer.
if curl -fsS "http://127.0.0.1:$PEER_PORT/healthz" >/dev/null 2>&1; then
    echo "peer already healthy on :$PEER_PORT (reusing)"
else
    DEV_STATE="$(mktemp -d /tmp/ferriage-dev.XXXXXX)"
    mkdir -p "$DEV_STATE/stacks"
    FERRIAGE_ADDR=":$PEER_PORT" FERRIAGE_STATE_DIR="$DEV_STATE/stacks" \
        go run ./cmd/peer >"$DEV_STATE/peer.log" 2>&1 &
    echo $! > /tmp/ferriage-dev-peer.pid
    for i in $(seq 1 30); do
        curl -fsS "http://127.0.0.1:$PEER_PORT/healthz" >/dev/null 2>&1 && break
        sleep 0.5
    done
    echo "peer started on :$PEER_PORT (state: $DEV_STATE/stacks)"
fi

# BFF on the proxy-target port. Auth off = dev mode (ADR 0004).
if curl -fsS "http://127.0.0.1:$BFF_PORT/healthz" >/dev/null 2>&1; then
    echo "BFF already healthy on :$BFF_PORT (reusing; stop with --stop to restart)"
else
    (cd web && PORT="$BFF_PORT" FERRIAGE_PEER="http://localhost:$PEER_PORT" \
        node bff/index.mjs >/tmp/ferriage-dev-bff.log 2>&1) &
    echo $! > /tmp/ferriage-dev-bff.pid
    for i in $(seq 1 30); do
        curl -fsS "http://127.0.0.1:$BFF_PORT/healthz" >/dev/null 2>&1 && break
        sleep 0.5
    done
    echo "BFF on :$BFF_PORT -> peer :$PEER_PORT (log: /tmp/ferriage-dev-bff.log)"
fi

echo "reverse proxy target: http://localhost:$BFF_PORT/"
echo "verify: curl http://127.0.0.1:$BFF_PORT/healthz"
