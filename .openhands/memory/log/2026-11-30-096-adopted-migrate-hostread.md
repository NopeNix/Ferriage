---
date: 2026-11-30
session: 096
slug: adopted-migrate-hostread
topics: [adopted, migrate, carrier]
---

# Session 096 — adopted migrate from adopted state + host-read fallback

- `preflight-source` is origin-aware now: state→Render, adopted→Compose. Before, adopted migrate always 409'd at preflight.
- `adopt.HostRead` (new): one-shot `docker run /:/host:ro alpine cat <path>` via the docker socket — reads checkouts outside /host-root (/tmp/…). Wired as step 4 in adoptstate + compose adopted reads; `FERRIAGE_HOST_READ_DISABLE=1` opts out.
- `captureAdoptedLocal` must pass `*bytes.Reader` to Import: a *bytes.Buffer goes chunked and v1 restore dies with "not a gzip snapshot". Live-proofed: adopted-demo → p3 with include_volumes=true now done (was 400).
- adopt-state for /tmp checkouts → 200. Residual: adopt *plan* render warning for /tmp dirs (classification only).
