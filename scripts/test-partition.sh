#!/usr/bin/env bash
# Test-fleet partition/heal helper (WP-6 Slice 5, 5b proof tooling).
# NOT a product dependency. Dev home box only, test fleet only
# (ferriage-test-p1..p5). The snake (ferriage-snake-a..d) and the
# deploy peer (deploy-peer-*) are FROZEN by the operator: this
# helper fails closed on any of those names — before writing any
# config. See docs/work-packages/WP-6-slice-5-s4-partition-heal.md
# § Decision and § Exact file targets.
#
# What it does:
#   cut   record each test peer's pre-cut sync_peers (GET
#         /peer/config via docker exec wget), then re-pin the
#         fleet into two subsets (default {p1,p2} vs {p3,p4,p5})
#         via PUT /peer/config — the same raw-nc wire pattern
#         as scripts/test-peers.sh wire_mesh (BusyBox wget has
#         no PUT; the peer listens on :8080 inside the DinD
#         container). The recorded inverse is written to a file
#         the heal step reads back.
#   heal  restore the recorded pre-cut pin sets (exact inverse).
#   demo  print the refusal path without touching the fleet:
#         invoke the guard with a snake name and show it exits
#         non-zero with no config written (Acceptance #7).
#
# PARTIAL PARTITION (measured, DG-40): cut re-pins sync_peers on the test peers ONLY. It does NOT isolate the mesh doc carrier, gossip, or mesh-expand.
# In the full fleet, deploy and snake are common neighbours of both sides, so fork stacks may appear on the far side within one sync round (DG-40: fork-a reached p4 within 20s).
# A fully isolated two-sided split needs the 5b conditions: a test-only mesh, or the bridge peers stopped.
#
# NEVER run this against the snake. NEVER run `cut`/`heal`
# without the operator-confirmed 5b window (STATUS.md gates).
# The 5b live cut is executed by the tester inside that window;
# this session writes the helper only.
#
# Usage:
#   scripts/test-partition.sh demo
#   scripts/test-partition.sh cut [--state <file>] [--subset <p1,p2>]
#   scripts/test-partition.sh heal [--state <file>] [--subset <p1,p2>]
# Overrides by env: PARTITION_STATE (default
#   /tmp/ferriage-partition-state.json), TEST_PEERS (default
#   "p1 p2 p3 p4 p5"), DEV_PEER_URL (unused here — test peers
#   only; the dev peer is never re-pinned by this helper).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

# Container names this helper may EVER touch. Everything else —
# ferriage-snake-*, deploy-peer-* included — is refused by the
# guard below, fail-closed (no config written).
ALLOWED_PEERS=(p1 p2 p3 p4 p5)
STATE_FILE="${PARTITION_STATE:-/tmp/ferriage-partition-state.json}"

# ---- guard: fail closed on snake/deploy/other names ----
# $1 = container name (or bare target). Exits 1 BEFORE any
# docker/config access when the name is not an allowed test peer.
# The snake and deploy patterns are called out explicitly so the
# refusal is loud and auditable (Acceptance #7).
refuse_unsafe() {
  local target="$1"
  case "$target" in
    ferriage-snake-*|snake-*)
      echo "REFUSED: $target is a snake peer — the snake is frozen (WP-6 Slice 5). No config written." >&2
      return 1
      ;;
    deploy-peer-*|deploy-peer|peer)
      echo "REFUSED: $target is the deploy peer — not a test-fleet peer. No config written." >&2
      return 1
      ;;
  esac
  local ok=0 p
  for p in "${ALLOWED_PEERS[@]}"; do
    [ "$target" = "ferriage-test-$p" ] && ok=1
  done
  if [ "$ok" -ne 1 ]; then
    echo "REFUSED: $target is not a test-fleet peer (allowed: ${ALLOWED_PEERS[*]}). No config written." >&2
    return 1
  fi
  return 0
}

# Container name for a bare test-peer short name (p1 .. p5).
container_for() { echo "ferriage-test-$1"; }

# GET /peer/config for one container (BusyBox wget, no PUT — PUT
# rides raw nc below, exactly as test-peers.sh wire_mesh does).
get_config() { # $1=container
  docker exec "$1" wget -q -O- http://127.0.0.1:8080/peer/config 2>/dev/null
}

# PUT /peer/config {"sync_peers":[...]} via raw nc (BusyBox wget
# has no PUT; DinD ships nc). $1=container $2=json-array
put_config() { # $1=container $2=json-array
  local name="$1" json="$2"
  docker exec "$name" sh -c "printf 'PUT /peer/config HTTP/1.1\r\nHost: 127.0.0.1:8080\r\nContent-Type: application/json\r\nContent-Length: ${#json}\r\nConnection: close\r\n\r\n$json' | nc 127.0.0.1 8080" 2>/dev/null | grep -q "200 OK"
}

# Peer id of one container (index-aligned collection happens in
# the caller, mirroring test-peers.sh's peer_ids loop).
peer_id() { # $1=container
  docker exec "$1" wget -q -O- http://127.0.0.1:8080/peer 2>/dev/null \
    | python3 -c 'import json,sys; print(json.load(sys.stdin)["peer_id"])' 2>/dev/null || true
}

usage() {
  echo "usage: $0 <cut|heal|demo> [--state <file>] [--subset <p1,p2>]" >&2
  echo "  cut   record pre-cut sync_peers, re-pin {subset} vs rest (TEST FLEET ONLY; partial partition — see header)" >&2
  echo "  heal  restore the recorded pre-cut pins (exact inverse)" >&2
  echo "  demo  demonstrate the snake/deploy refusal (no fleet touched)" >&2
  exit 2
}

mode="${1:-}"
[ -n "$mode" ] || usage
shift

state_file="$STATE_FILE"
subset=""
while [ $# -gt 0 ]; do
  case "$1" in
    --state)  state_file="$2"; shift 2 ;;
    --subset) subset="$2"; shift 2 ;;
    *) usage ;;
  esac
done

# Subset membership as a space-separated short-name string.
# Default {p1,p2} vs {p3,p4,p5} per the spec's example; the
# complement is derived, never named on the command line.
subset_list="${subset:-p1,p2}"
subset_list="${subset_list//,/ }"

# Resolve: $1=short name -> in-subset(1)/out(0)
in_subset() {
  local s
  for s in $subset_list; do [ "$1" = "$s" ] && return 0; done
  return 1
}

case "$mode" in
  demo)
    # Acceptance #7: prove the helper refuses a snake name
    # (and a deploy name) with a non-zero exit and no config
    # written. refuse_unsafe runs before any docker access, so
    # invoking it here touches no fleet state at all.
    echo "== snake-refusal demo (no fleet touched) =="
    refused=0
    # shellcheck disable=SC2312
    refuse_unsafe "ferriage-snake-b" && echo "  ! ferriage-snake-b NOT refused (bug)" || refused=$((refused+1))
    echo "  ferriage-snake-b refused (exit 1, no config written)"
    refuse_unsafe "deploy-peer-1" && echo "  ! deploy-peer-1 NOT refused (bug)" || refused=$((refused+1))
    echo "  deploy-peer-1 refused (exit 1, no config written)"
    echo "  semantics: PARTIAL PARTITION (measured, DG-40): cut re-pins sync_peers on the test peers ONLY. It does NOT isolate the mesh doc carrier, gossip, or mesh-expand."
    if [ "$refused" -eq 2 ]; then
      echo "demo PASS: snake + deploy refusals proven (2/2, non-zero exits)"
      exit 0
    fi
    echo "demo FAIL: expected 2 refusals" >&2
    exit 1
    ;;
  cut)
    # Collect ids (index-aligned with ALLOWED_PEERS, like
    # test-peers.sh) BEFORE any write.
    ids=()
    for p in "${ALLOWED_PEERS[@]}"; do
      n="$(container_for "$p")"
      refuse_unsafe "$n"          # fail-closed guard on every target
      id="$(peer_id "$n")"
      [ -n "$id" ] || { echo "  ! $n: no peer_id (not healthy?)" >&2; exit 1; }
      ids+=("$id")
      echo "  $n id=${id:0:8}"
    done
    # Record pre-cut pins (exact inverse) BEFORE re-pinning.
    {
      echo "{"
      echo "  \"cut_at\": \"$(date -u +%FT%TZ 2>/dev/null || echo unknown)\","
      echo "  \"pre_cut\": {"
      first=1
      for i in "${!ALLOWED_PEERS[@]}"; do
        n="$(container_for "${ALLOWED_PEERS[$i]}")"
        cfg="$(get_config "$n" || echo '{}')"
        pins="$(printf '%s' "$cfg" | python3 -c 'import json,sys; print(json.dumps(json.load(sys.stdin).get("sync_peers", [])))' 2>/dev/null || echo '[]')"
        [ "$first" -eq 1 ] || echo ","
        first=0
        printf '    "%s": %s' "$n" "$pins"
      done
      echo ""
      echo "  }"
      echo "}"
    } > "$state_file"
    echo "  pre-cut pins recorded -> $state_file"
    # Re-pin: in-subset members list only in-subset peers'
    # ids; out-subset members list only out-subset peers' ids.
    for i in "${!ALLOWED_PEERS[@]}"; do
      p="${ALLOWED_PEERS[$i]}"
      n="$(container_for "$p")"
      others=()
      for j in "${!ALLOWED_PEERS[@]}"; do
        # same side <=> both in or both out
        if (in_subset "$p" && in_subset "${ALLOWED_PEERS[$j]}") || (! in_subset "$p" && ! in_subset "${ALLOWED_PEERS[$j]}"); then
          [ "${ids[$j]}" != "${ids[$i]}" ] && others+=("${ids[$j]}")
        fi
      done
      json="$(printf '%s\n' "${others[@]:-}" | python3 -c 'import sys,json; print(json.dumps([l.strip() for l in sys.stdin if l.strip()]))')"
      if put_config "$n" "{\"sync_peers\":$json}"; then
        echo "  $n: sync_peers pinned to ${#others[@]} peers (partition side)"
      else
        echo "  ! $n: PUT /peer/config failed" >&2
        exit 1
      fi
    done
    echo "cut done. Inverse: $0 heal (restores $state_file)"
    echo "cut done — PARTIAL partition: sync_peers pins only; bridge peers (deploy/snake) still carry doc/gossip between sides, so far-side fork stacks before heal are the documented DG-40 behaviour, not a heal failure."
    ;;
  heal)
    [ -f "$state_file" ] || { echo "  ! no recorded pre-cut state at $state_file — run cut first" >&2; exit 1; }
    for p in "${ALLOWED_PEERS[@]}"; do
      n="$(container_for "$p")"
      refuse_unsafe "$n"          # fail-closed guard on every target
      pins="$(python3 -c "import json,sys; d=json.load(open('$state_file')); print(json.dumps(d['pre_cut'].get('$n', [])))" 2>/dev/null || echo '[]')"
      if put_config "$n" "{\"sync_peers\":$pins}"; then
        echo "  $n: sync_peers restored ($pins)"
      else
        echo "  ! $n: PUT /peer/config failed" >&2
        exit 1
      fi
    done
    echo "heal done (exact inverse of cut) — pre-cut sync_peers pins restored."
    ;;
  *)
    usage
    ;;
esac
