---
date: 2026-11-30
session: 095
slug: compose-validation-gate
topics: [compose, validation, migrate]
---

# Session 095 — compose validation gate + migrate source preflight

- Migrate `stop-source 502` was NOT a migrate bug: seed script wrote bigdata compose without `services:` header; hand-started `docker run --label` bypassed `docker compose up` validation until `docker compose stop` validated it.
- Layer 1 shipped: `PUT /stacks/{name}/compose` renders via `docker compose config` in scratch dir BEFORE atomic rename; proven failure = 400, file untouched; docker-unavailable = write proceeds.
- Layer 2 shipped: migrate `preflight-source` step = `src.Render` on SOURCE before backup/stop/transfer; sync-delivered invalid compose fails fast with `source compose invalid:` instead of late 502.
- Repair: p18 bigdata compose rewritten + validated; seed template fixed. Live proof: invalid PUT 400 (file kept), broken-stack migrate fails at preflight-source before mutation.
- Costly reminders: `scripts/dev refresh` still hangs (build-lock carry-over); `up --build peer` wipes FERRIAGE_IROH_ADDR — restart dev peer manually with `FERRIAGE_IROH_ADDR=$(cat /tmp/bootstrap-map.txt)`.
