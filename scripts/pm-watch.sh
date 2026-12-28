#!/bin/bash
# pm-watch.sh — zero-token watcher for Ferriage PM (no LLM).
# Usage: pm-watch.sh <conversation_id> [poll_interval_sec] [timeout_min] [hook_file]
# Polls Canvas API, writes flag file on finished/error/stuck, exits.
# Flag: /home/user/Ferriage/.pm-watch/<id>.done (status + timestamp)
set -u
CID="${1:?conversation_id required}"
INTERVAL="${2:-30}"
TIMEOUT_MIN="${3:-60}"
HOOK="${4:-}"
fire_cb() {
  if [ -n "$HOOK" ] && [ -f "$HOOK" ]; then
    (cd /home/user/Ferriage && timeout 20 python3 scripts/pm-callback.py fire "$CID" "$1" --hook-file "$HOOK") || true
  fi
}
KEY_FILE="/home/user/.openhands/agent-canvas/api-key.txt"
BASE="http://127.0.0.1:18000"
WATCH_DIR="/home/user/Ferriage/.pm-watch"
mkdir -p "$WATCH_DIR"
KEY="$(cat "$KEY_FILE")"
DEADLINE=$(( $(date +%s) + TIMEOUT_MIN * 60 ))
while [ "$(date +%s)" -lt "$DEADLINE" ]; do
  STATUS="$(curl -s -m 10 -H "X-Session-API-Key: $KEY" "$BASE/api/conversations/$CID" 2>/dev/null | python3 -c "import sys,json; print(json.load(sys.stdin).get('execution_status','?'))" 2>/dev/null || echo "poll-error")"
  case "$STATUS" in
    finished|error|stuck|stopped)
      printf "%s %s %s\n" "$(date -u +%FT%TZ)" "$CID" "$STATUS" > "$WATCH_DIR/$CID.done"
      fire_cb "$STATUS"
      echo "done $CID $STATUS"
      exit 0
      ;;
  esac
  sleep "$INTERVAL"
done
printf "%s %s timeout\n" "$(date -u +%FT%TZ)" "$CID" > "$WATCH_DIR/$CID.done"
fire_cb timeout
echo "timeout $CID"
exit 1
