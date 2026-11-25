---
date: 2026-11-25
session: 069
slug: migrate-verify-plan
topics: [migrate, verify, preflight, plan]
---

## Operator decision (wrap-up, build next session)

Build B (render + pull) as a verification preflight step in
migration, **default ON**, two modal switches:
- new `verify_render` (default true) — compose renders on target
- `pull_images` flipped default false→true — pulls images
Both create/start nothing. Failure fails the stack and
blocks source cleanup (reuse remove_source_only_if_healthy).

Dead setting found: PullImages exists in Settings/modal/API
but nothing calls it; deploy.Pull unused; the failure only
surfaces at manual Start. Full build spec, test matrix,
and live-proof plan live in
handover/2026-11-25-069-migrate-verify-next.md.

Do NOT build in this wrap-up session — operator said next session.
Detail: docs/decisions/0030 (known stack detail) closed at
d21f449; dev :8435 on wip-068.
