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
- Live after session: peer `:18082` + BFF `:8435` running;
  stop with `deploy/dev/dev-up.sh --stop`.
- **Outage lesson (same day, operator-reported):** the
  `:8435` BFF died with its shell — plain nohup child, not
  a service. Peer `:18082` survived (older session), so the
  failure was BFF-only. `:8435` is **not durable** across
  session exits; re-run `deploy/dev/dev-up.sh` to restore
  (idempotent). Added `--status` (reports both ports).
  A systemd user unit would be the durable fix — deferred,
  not asked for.
