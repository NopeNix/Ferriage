#!/usr/bin/env bash
# Seed a throwaway `seed` stack with a 1 GiB incompressible
# volume on P1, for the ADR 0027 live-proof migration.
# Dev box only. Idempotent-ish: refuses if `seed` exists.
set -euo pipefail
P1=ferriage-test-p1
docker exec "$P1" sh -c '
set -e
mkdir -p /stacks/seed
cat > /stacks/seed/compose.yaml <<EOF
services:
  worker:
    image: alpine:3.20
    command: ["sh", "-c", "while true; do sleep 30; done"]
    volumes:
      - bigdata:/data
volumes:
  bigdata:
EOF
docker rm -f seedfill >/dev/null 2>&1 || true
ctr=$(docker create --name seedfill -v bigdata:/data alpine:3.20 sh -c "for i in 1 2 3 4; do head -c 268435456 /dev/urandom > /data/part\$i.bin; done")
docker start -a seedfill >/dev/null
docker rm seedfill >/dev/null
docker volume ls --format "{{.Name}}" | grep -i bigdata || docker volume ls
'
echo "seeded"
