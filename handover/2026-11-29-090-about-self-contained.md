---
date: 2026-11-29
session: 90
slug: about-self-contained
topics: [ui, about, bff]
---

# Session 090 — About page: self-contained + dev-mode badge (ROADMAP 5.2 #8)

## What shipped

- **AboutPage refetches itself**: own `api.peer()` + session
  + `/healthz` on mount; no props from App. App's dead
  `uiIdentity` fetch + state removed. Peer-down → honest
  offline state (error + retry), never stale App data.
- **Dev-mode badge**: BFF `/healthz` gains additive `auth:
  "on"|"off"` (explicit signal, not the stub-session
  inference). Badge "Dev mode — auth off" + `auth` row
  (OIDC / off (dev mode)).
- **Mesh size** from `peer.sync_peers.length + 1`; peer name
  row (ADR 0038 `name`).
- Stays lean: no new endpoint, no wire change beyond the
  additive healthz field.
- Tests: AboutPage 2→5 (self-refetch, badge, offline+retry,
  nameless peer); App.test untouched and green.
  Layer 1: 6/0.

## Next session

1. **#6 Settings → Defaults** (per-peer auto-update default
   + restore UI) — needs operator decisions first:
   default values + restore confirm copy.
2. **#6b Notifications** — needs operator decision on the
   env-only secrets line.
3. **#4 Stacks gap-check**, **#5 Stack detail**.
Carry-overs: sccache question, pre-commit freshness gate;
restic pw / Hub rate limit / stale UI image.
