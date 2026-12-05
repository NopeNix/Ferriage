#!/bin/sh
# Ferriage peer container entrypoint (WP-2, ADR 0034).
#
# One container runs two processes (ADR 0034 consequence:
# the sidecar runs next to the peer in the SAME container
# — PID sharing is deliberate to keep identity + liveness
# coupling one unit):
#
#   * ferriage-iroh (Rust sidecar): the QUIC carrier.
#     Binds the endpoint as the peer's own keypair
#     (.ferriage/identity.json, whose public key IS the
#     peer_id), serves incoming QUIC streams by relaying
#     them to the peer's mux over the peer.sock Unix
#     socket, and answers the peer's dial-by-id IPC over
#     iroh.sock.
#   * ferriage-peer (Go): the mux on TCP :8080 (operator
#     API) AND on the peer.sock Unix socket (the sidecar
#     reaches the same handler through the carrier).
#
# The peer is PID 1 (exec'd last); the sidecar is its
# child. A dead sidecar degrades mesh carrier ops to
# per-peer errors — the peer keeps serving its operator
# API (mesh independence, CONCEPT req. 9).
set -eu

# FD ceiling (session 142): the sidecar holds one
# Unix-socket pair per dial-stream plus QUIC sockets;
# under gossip/dial churn the default 1024 soft limit
# starved it into EMFILE (sidecar exited). Raise it
# where the image allows; never fail the boot over it.
ulimit -n 65536 2>/dev/null || true

mkdir -p /run/ferriage /var/log

# The sidecar's log is now size-capped by the writer
# itself (session 143, CappedLog in iroh/src/main.rs:
# rename to .1 at 50MB). Keep one belt-and-suspenders
# cleanup of any pre-143 multi-gigabyte file so a
# resurrected container doesn't keep eating disk.
if [ -f /var/log/ferriage-iroh.log.1 ]; then
    size=$(stat -c %s /var/log/ferriage-iroh.log.1 2>/dev/null || echo 0)
    [ "$size" -gt 52428800 ] && rm -f /var/log/ferriage-iroh.log.1 2>/dev/null || true
fi

# Start the sidecar in the background (identity file
# path may not exist on first boot — the peer creates
# it; the sidecar retries via the peer's identity when
# present, else generates an ephemeral keypair and the
# peer's own identity becomes the endpoint id on the
# next restart — see cmd/peer: identity is loaded
# before the mux serves, and the sidecar reads the same
# file).
if [ "${FERRIAGE_IROH_DISABLE:-}" != "1" ]; then
    ferriage-iroh >>/var/log/ferriage-iroh.log 2>&1 &
    echo "ferriage-iroh sidecar started (pid $!)"
fi

exec ferriage-peer
