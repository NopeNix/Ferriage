---
date: 2026-11-21
session: 022
slug: dev-reverse-proxy
topics: [dev, reverse-proxy, usability, bff]
---

# Session 022 — Dev reverse-proxy entry wired (:8435)

- Operator entry: `ferriage-nbg.sec.nopenix.de` (NOT bare
  `.sec.nopenix` — that is NXDOMAIN from this host) →
  `134.255.181.123`, live behind NetBird OAuth2
  forward-auth (302 → `netbird.nopenix.de/oauth2/auth`).
  Proxy target = `:8435` on the home box.
- BFF now listens on `:8435` (auth off = ADR 0004 dev mode)
  → peer `:18082` (the layer-3 test peer, reused). Curl
  `healthz` 200, `api/peer` OK; headless-Chrome screenshot
  vs `tests/baselines/ui-2026-11-20-stack-list.png`:
  0.43% (threshold 2%) — pass.
- New `deploy/dev/dev-up.sh`: idempotent launcher (reuses a
  live peer/BFF, else starts a scratch peer + BFF on
  :8435); `--stop` kills both via `/tmp/ferriage-dev-*.pid`.
  Documented in `docs/deployment.md` § Dev reverse-proxy entry.
- ⚠ Zone-1: `:8435` auth-off proxies `/api/*` open — it must
  never be exposed publicly without the proxy (TLS +
  forward-auth) in front. That's the dev-verification deal;
  prod stays BFF OIDC behind the proxy. Localhost Dex flow
  (:19080/:18081, ADR 0003) untouched.
- Live after session: Docker compose stack — UI `:8435` +
  peer `:18080` (`restart: unless-stopped`); stop with
  `deploy/dev/dev-up.sh --stop`.
- **Outage lesson (same day, operator-reported):** the
  `:8435` BFF died with its shell — plain nohup child, not
  a service. Peer `:18082` survived (older session), so the
  failure was BFF-only. **Fix per operator ask (Docker
  autostart):** killed host procs + the leftover
  `mystifying_swirles` probe container (`restart=no`, no
  ports, no socket) and started the shipped compose stack
  (v0.1.0 images current; `restart: unless-stopped`).
  UI `0.0.0.0:8435->5173`, peer `:18080`. Screenshot
  0.48%. `deploy/dev/dev-up.sh` is now a compose wrapper.
  Gotcha: `docker run` leftovers with `restart=no` look
  alive but contribute nothing — check `RestartPolicy` +
  `PortBindings`, not just `docker ps`.
