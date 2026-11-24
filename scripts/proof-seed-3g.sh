#!/usr/bin/env bash
# Seed a `big` stack with a 3 GiB incompressible volume on
# P1 (ferriage-test-p1), mirroring the session-061 `big`
# fixture. Dev box only. Idempotent-ish: refuses if `big`
# already exists.
set -euo pipefail
P1=ferriage-test-p1

if docker exec "$P1" sh -c 'test -d /stacks/big' 2>/dev/null; then
  echo "stack 'big' already exists on P1 — aborting" >&2
  exit 1
fi

# 1. State dir + compose (mounted volume bigdata).
docker exec "$P1" sh -c '
set -e
mkdir -p /stacks/big
cat > /stacks/big/compose.yaml <<EOF
services:
  worker:
    image: alpine:3.20
    command: ["sh", "-c", "while true; do sleep 30; done"]
    volumes:
      - bigdata:/data
volumes:
  bigdata:
EOF
# Compose up creates the volume and starts the worker.
cd /stacks/big && docker compose up -d
'

# 2. Fill bigdata with 12 x 256 MiB incompressible parts
#    (urandom). One-shot helper container (daemon copy
#    path inside the DinD peer).
docker exec "$P1" sh -c '
set -e
docker rm -f bigfill >/dev/null 2>&1 || true
ctr=$(docker create --name bigfill -v big_bigdata:/data alpine:3.20 sh -c "for i in 1 2 3 4 5 6 7 8 9 10 11 12; do head -c 268435456 /dev/urandom > /data/part\$(printf %02d \$i).bin; done")
docker start -a bigfill
docker rm bigfill >/dev/null
docker run --rm -v big_bigdata:/data alpine:3.20 sh -c "du -sh /data"
'

# 3. Fresh ls so the mesh sees it.
curl -s "http://127.0.0.1:18080/peer/mesh/stacks" | python3 -c "
import json,sys
d=json.load(sys.stdin)
for p in d['peers']:
    for s in (p.get('stacks') or []):
        if s['name']=='big':
            print(p['url'], s.get('origin'), s['running_count'], '/', s['container_count'])
"
