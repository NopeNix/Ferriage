#!/bin/sh
# Entrypoint for the isolated test peers (see test-peers.yml).
#
# Each test peer is ONE container: the Docker daemon (DinD,
# --privileged, own data-root) plus the Ferriage peer binary.
# The daemon's unix socket lives in the per-peer /var/run
# volume so the peer talks to ITS OWN daemon only — never
# the host's /var/run/docker.sock that the dev peer mounts.
#
# This script is bind-mounted into each DinD container by
# test-peers.sh (compose file keeps it declarative; the
# mount is added at up-time so the file stays in the repo
# without a docker build context).
set -eu

# FD ceiling (session 142): the sidecar holds one
# Unix-socket pair per dial-stream plus QUIC sockets;
# under gossip/dial churn the default 1024 soft limit
# starved it into EMFILE (sidecar exited). Raise it
# where the image allows; never fail the boot over it.
ulimit -n 65536 2>/dev/null || true

# Peer binaries are bind-mounted from the host at /opt/ferriage
# (the peer image is not what runs here — only its static
# binary, next to the daemon).
PEER_BIN=/opt/ferriage/ferriage-peer
IROH_BIN=/opt/ferriage/ferriage-iroh

# A resumed container may carry a stale pid file from the
# previous run (the /var/run volume is persistent) — dockerd
# then refuses to start. Clear it before launching.
rm -f /var/run/docker.pid

# Start the daemon in the background; keep its stdout for
# `docker compose logs p1` debugging.
dockerd --host=unix:///var/run/docker.sock --data-root=/var/lib/docker --tls=false \
    >/var/log/dockerd.log 2>&1 &

# Wait for the socket (the peer's first Docker call must
# not race the daemon).
for i in $(seq 1 60); do
    if [ -S /var/run/docker.sock ]; then
        break
    fi
    sleep 1
done
if [ ! -S /var/run/docker.sock ]; then
    echo "dockerd did not create /var/run/docker.sock" >&2
    cat /var/log/dockerd.log >&2
    exit 1
fi

# WP-2: the iroh sidecar runs next to the peer (ADR 0034 —
# same container, PID sharing is deliberate). It binds as
# the peer's own keypair and serves QUIC to the peer's mux
# over the peer.sock Unix socket. Set FERRIAGE_PEER_STATS_DISABLE
# etc. via compose environment, same as the peer.
mkdir -p /run/ferriage /var/log

# The sidecar's log is size-capped by the writer itself
# (session 143, CappedLog: rename to .1 at 50MB);
# the hot-path INFO chatter that grew B's log to 1.6GB
# is now DEBUG. Keep a one-off cleanup of a pre-143
# multi-GB file if one lingers on a resumed container.
if [ -f /var/log/ferriage-iroh.log.1 ]; then
    size=$(stat -c %s /var/log/ferriage-iroh.log.1 2>/dev/null || echo 0)
    [ "$size" -gt 52428800 ] && rm -f /var/log/ferriage-iroh.log.1 2>/dev/null || true
fi

if [ "${FERRIAGE_IROH_DISABLE:-}" != "1" ] && [ -x "$IROH_BIN" ]; then
    FERRIAGE_IROH_IDENTITY=/stacks/.ferriage/identity.json \
    FERRIAGE_IROH_SOCKET=/run/ferriage/iroh.sock \
    FERRIAGE_PEER_HTTP_SOCK=/run/ferriage/peer.sock \
    "$IROH_BIN" >>/var/log/ferriage-iroh.log 2>&1 &
    echo "ferriage-iroh sidecar started (pid $!)"
fi

# Seed the peer list with the deploy peer's peer_id so
# the sync loop joins its doc (WP-3) and the dial set is
# QUIC by peer_id, never the retired URL path. Discover
# it over HTTP once (the only bootstrap moment where
# HTTP is legitimate — like onboarding's peer_url).
# On failure, leave FERRIAGE_PEER unset: gossip will
# surface the mesh via the deploy peer's doc.
# Time-boxed (session 136): BusyBox wget has no default
# timeout, so a slow-to-start dev peer wedged every fresh
# test peer's entrypoint for minutes behind this fetch.
if [ -z "${FERRIAGE_PEER:-}" ] && wget -q -T 10 -O- http://peer:8080/peer >/tmp/.devpeer.json 2>/dev/null; then
    seed_id="$(awk -F'" peer_id":"' '{print $2}' /tmp/.devpeer.json | cut -d'"' -f1)"
    if [ -n "$seed_id" ]; then
        export FERRIAGE_PEER="$seed_id"
        echo "seeded FERRIAGE_PEER=$seed_id"
    fi
fi
rm -f /tmp/.devpeer.json
# The peer image's entrypoint is ferriage-peer; we are
# inside the DinD image, so invoke the peer binary directly.
exec "$PEER_BIN"
