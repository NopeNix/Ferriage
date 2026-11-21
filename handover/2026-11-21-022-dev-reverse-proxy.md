---
date: 2026-11-21
session: 022
slug: dev-reverse-proxy
topics: [dev, reverse-proxy, usability, bff]
---

# Session 022 — Dev reverse-proxy entry wired (:8435)

Operator added a reverse-proxy entry for development
verification: **`ferriage-nbg.sec.nopenix.de` → `:8435`**
(this box), to stay while developing. Wired in:

- BFF listening on `:8435` (auth off, ADR 0004 dev mode)
  → peer `:18082` (live layer-3 test peer, reused).
- `deploy/dev/dev-up.sh` (new) — idempotent peer+BFF
  launcher for the proxy target; `--stop` to tear down.
- `docs/deployment.md` § Dev reverse-proxy entry —
  hostname, wire-in, and the Zone-1 caveat (auth-off
  :8435 must only ever sit behind the proxy).

**Verification (home box):** `curl :8435/healthz` → 200;
headless-Chrome screenshot vs
`tests/baselines/ui-2026-11-20-stack-list.png`: 0.43%
(threshold 2%) — pass. The public hostname itself answers
302 → NetBird OAuth2 (forward-auth is doing its job); it
cannot be fully verified from this host without NetBird
credentials. **Use the `.de` form** — bare
`ferriage-nbg.sec.nopenix` is NXDOMAIN from here.

**Live instance after this session:** peer `:18082` + BFF
`:8435` running (stop: `deploy/dev/dev-up.sh --stop`).
Dex localhost flow (:19080/:18081) untouched.

**Post-session outage (same day):** the `:8435` BFF died with
its shell — it was a plain nohup child, not a service. Peer
`:18082` (from an earlier session) survived; only the BFF
was down, so the proxy entry 502'd.

**Fix (operator ask: UI on :8435 with Docker autostart):**
moved off host processes entirely. Stopped both host procs +
the leftover `mystifying_swirles` smoke-probe container
(`restart=no`, no ports, no socket — it was decoration) and
started the **shipped compose stack**:
`FERRIAGE_TAG=v0.1.0 FERRIAGE_PORT=18080 FERRIAGE_UI_PORT=8435
docker compose -f deploy/docker-compose.yml up -d`.
v0.1.0 images were already current (no code changes since
the tag). Both containers `restart: unless-stopped` +
healthy; UI `0.0.0.0:8435->5173`, peer `0.0.0.0:18080->8080`.
Screenshot vs baseline 0.48% (threshold 2%) — pass.
`deploy/dev/dev-up.sh` rewritten as a thin compose wrapper
(`--status` / `--stop` → `compose down`). Docker daemon
restart/reboot now restarts the stack automatically.
