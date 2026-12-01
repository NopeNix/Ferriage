---
status: accepted
date: 2026-12-01
---

# 0042 — Origin display names: managed / external

## Context

The `origin` badge pairs **state / adopted** (ADR 0030, ADR 0040).
The operator named it confusing ("state and adopted is
nonsense") and picked **managed / external** after a proposal
round (session 105).

## Decision

- **Display-only rename.** The UI badge, column header, detail
  copy, and compose `source` label render `managed` for the
  `state` wire value and `external` for `adopted`. The wire
  values stay `"state"` / `"adopted"` everywhere (peer JSON,
  openapi, CLI/MCP twins, migrate payload) — zero mesh risk,
  no migration, no paired rollout.
- **Deferred option.** Renaming the wire values themselves
  would need an ADR amendment + a migration note and a
  same-version rollout of every peer (mesh rows cross
  peers). Not taken; revisit if the wire values ever change
  for another reason.

## Consequences

- New endpoints classify by the wire values, display by the
  new names — the mapping lives in the UI only.
- `ErrAdopted` and the 409 text keep wire terminology
  (accurate) while the badge says `external`.
