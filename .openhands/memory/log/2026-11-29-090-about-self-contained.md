---
date: 2026-11-29
session: 90
slug: about-self-contained
topics: [ui, about, bff]
---

# Session 090 — About self-contained + dev-mode badge (ROADMAP 5.2 #8)

## Shipped

- AboutPage refetches peer/session/healthz itself on mount
  (no App props); App's dead uiIdentity removed. Offline =
  error + retry, not borrowed stale state.
- BFF /healthz additive `auth: "on"|"off"` is the honest
  dev-mode signal (badge + auth row). Prefer explicit
  signal over inferring dev from the stub session.
- Mesh size = `peer.sync_peers.length + 1`. Lean: no new
  endpoint, no wire change beyond healthz field.
- Tests: AboutPage 2→5; layer 1 6/0.

## Next

#6 Defaults (operator decisions), #6b Notifications
(operator decision), #4 gap-check, #5.
