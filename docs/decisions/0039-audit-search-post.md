---
status: accepted
date: 2026-11-29
---

# 0039 — Audit search moves to POST + offset; JSONL export

## Context

ROADMAP Phase 5.2 item 7 (Audit Log) needs pagination,
time-range filtering, and export. `GET /audit?limit&actor&action&since`
carries filter *data* in the query string — the exact shape
ADR 0033 forbids ("payload data in the body, never in a GET
query string"). WP-1 (session 074) deliberately left audit
for a later session while closing the other GET-with-data
endpoints. The peer's Query also slices after sort with no
offset and returns no total, so the UI cannot paginate honestly.

## Decision

- **New endpoint `POST /audit/search`** — the canonical
  search. Body: `{limit?, offset?, actor?, action?, since?}`
  (`since` RFC 3339). Response: `{entries, total}` — `total`
  is the full match count, so the UI pager can render stable
  pages (`total` is additive; `AuditResponse` gains `total,omitempty`
  would break older readers formatting — instead POST response
  uses a new `AuditSearchResponse`; the GET response stays as-is
  for compatibility).
- **`GET /audit` stays, unchanged** — backward compatibility
  for CLI/MCP/curl. New clients use POST. GET gains no offset/total.
- **`GET /audit/export`** streams the raw JSONL file
  (`Content-Disposition: attachment; audit.jsonl`, `application/octet-stream`).
  No filter params — export is the whole file. No payload in
  query → stays GET per ADR 0033. Read-only; audit-exempt.
- **Read-only POST is audit-exempted**: `classify()` skips
  `/audit/search` (same category as `/peer/mesh/expand`,
  `/peer/stats/range`, `/update/{name}/check`) — it changes no
  durable state, so it is not recorded.
- **Limits**: `limit` 1..500, `offset` ≥ 0 (0 = start).
  Validation mirrors the GET handler (400 on bad input).

## Consequences

- UI paginates with honest positioning ("showing 1–50 of 1234")
  using `total`; filters debounce 300ms so typing fires ≤1 req/300ms.
- CLI `--limit/--actor/--action/--since` + `--offset` migrate to
  POST; MCP `get_audit` migrates to POST (same `limit/actor/action/since` args, +`offset`).
- Transport unchanged: POST rides the same mux over TCP
  (UI/BFF/CLI, plaintext on trusted net) and over the Unix
  socket for the Iroh sidecar's incoming QUIC dials (E2E by
  endpoint id, HTTP bytes inside are plaintext) — same as GET.
