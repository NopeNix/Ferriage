---
date: 2026-11-29
session: 89
slug: audit-search-post
topics: [audit, ui, adr, api]
---

# Session 089 — Audit search POST + offset + export (ROADMAP 5.2 #7)

## Shipped

ADR 0039: `POST /audit/search` (filter in body, ADR 0033) →
`{entries,total}`; `GET /audit` kept unchanged; `GET
/audit/export` streams raw JSONL. CLI `--offset` +
`audit export`; MCP `get_audit` → POST + `offset`. UI:
300ms debounce, time-range select (since), pager with
total, Export link; filter+page in one state object.

## Expensive lessons

- **useLiveTopic never refetches on filter change**: it
  fires `load` only on mount/SSE/reconnect/safety-net, all
  via a ref to the latest `load`. My component needed its
  own effect calling `load` when the filter/page identity
  changes (mounted-guard skips the mount double-fetch). The
  old AuditLog appeared to filter per keystroke but in
  practice never refetched without an SSE event — the
  debounce test exposed it. For any future filter page:
  filter changes need an explicit fetch effect.
- **Filter+page in one state object**: separate page state
  + reset effect produces a stale-page request with new
  filters (intermediate wrong slice). Atomic `{filters,
  page}` updates in the handlers avoid it.
- **`{"limit":0}` = zero value = omitted → 50**: with
  `omitempty` JSON, limit 0 can't be expressed; don't test
  400 for it.
- Test fake timers + `waitFor` hang (debounce setTimeout
  frozen); real timers + waitFor works for debounce tests.

## Next

ROADMAP 5.2 #8 About, then #6 (needs operator decisions),
#6b (needs operator decision), #4 gap-check, #5.
