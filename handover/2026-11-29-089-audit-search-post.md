---
date: 2026-11-29
session: 89
slug: audit-search-post
topics: [audit, ui, adr, api]
---

# Session 089 — Audit Log: POST search + offset + export (ROADMAP 5.2 #7)

## What shipped (ADR 0039)

- **POST /audit/search** `{limit,offset,actor,action,since}` →
  `{entries,total}` — canonical search, filter in the body
  (ADR 0033 wire rule). `total` = full match count for an
  honest pager. GET /audit kept unchanged for compat.
- **GET /audit/export** streams raw JSONL (`audit.jsonl`,
  `application/x-ndjson`) — UI download link + `ferriage
  audit export` (raw to stdout). Audit-middleware exempt
  (read-only post, same category as /peer/mesh/expand).
- Twins: CLI `--offset` + `audit export`; MCP `get_audit`
  gains `offset` (build → POST with JSON body).
- UI AuditLog: debounced actor/action filters (300ms,
  ≤1 req/300ms), time-range select (All/24h/7d/30d →
  `since`), Prev/Next pager with "Showing X–Y of Z",
  Export link, Retry kept. Filter+page in one state object
  so a filter change resets the page atomically.
- Tests: 4 new Go tests (offset/total, search handler incl.
  query-params-ignored, middleware exemption, export incl.
  empty log); MCP fakePeer gains POST /audit/search; web
  AuditLog 3→7 tests (debounce, pager offsets, since,
  export link). Layer 1: 6/0.

## Lessons

- `useLiveTopic` only re-runs `load` on mount/SSE/reconnect —
  filter state changes need their own refetch effect (with
  a mounted-guard to skip the mount double-fetch). The old
  component's per-keystroke filtering apparently never
  fetched without an SSE event — the debounce test caught it.
- `{"limit":0}` is the zero value = omitted → defaults to
  50 (json omitempty). Test must not assert 400 for it.

## Next session

1. ROADMAP 5.2 #8 About (own refetch, dev-mode badge) —
   small, no decisions blocking.
2. ROADMAP 5.2 #6 Settings → Defaults (per-peer auto-update
   default + restore UI) — needs operator decisions first:
   default values + restore confirm copy.
3. ROADMAP 5.2 #6b Notifications — needs operator decision
   on env-only secrets line.
4. ROADMAP 5.2 #4 Stacks gap-check + #5 Stack detail.
