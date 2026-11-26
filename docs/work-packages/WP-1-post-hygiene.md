# WP-1 — POST hygiene: payload data leaves the query string (session-proof)

## Why this exists (context any future session must have)

The wire rule is in `AGENTS.md` §3 (ADR 0033, session
072): **request payload data goes in the body, never
in a GET query string; query strings keep routing
only** (path ids + the mesh-proxy's `?peer=` routing
key). TLS protects the wire, not access logs — query
strings land in logs, proxy logs, and browser history.
An ADR-0033 example of the *correct* shape:
`POST /peer/mesh/expand` with `{depth, known:[peer_ids]}`
in the JSON body, GET kept for back-compat.

This WP is the **mechanical completion** of that rule
before the Iroh carrier lands (ADR 0034): every
remaining GET that carries *payload data* becomes a
POST-with-body, so the sidecar migration (WP-2) never
re-maps a GET-with-query transport. Freeze new
peer↔peer HTTP endpoints until Iroh lands; routing
keys (`?peer=`, `?path=`) are *not* payload data and
stay GET.

## Input snapshot (current wire, step 1)

Enumerated GET-with-data surfaces (verify, don't trust):
- `GET /peer/stats/range?since&until&step` — stored
  history range filter. Borderline → POST.
- `GET /stacks/{name}/services/{svc}/logs?tail=&since=`
  — log tail window. Borderline → POST.
- `GET /peer/mesh?depth=…` — already has its POST twin
  (`/peer/mesh/expand`, ADR 0033). Do NOT regress it.
- `GET /sync/blob?path=…`, `/peer/mesh/stacks/?peer=…`
  — **routing keys**, stay GET (path identity is the
  route, not payload).
- Grep for every remaining `Query().Get` server-side;
  any new query param discovered here gets the same
  treatment.

## Decision (target shape per endpoint)

- POST + JSON body `{since, until, step}` /
  `{tail, since}` mirrors the expand shape.
- **Audit-exempt** like `/peer/mesh/expand`, or it
  pollutes the operator audit log (middleware audits
  every non-GET). Classify exemption is the
  `internal/audit/middleware.go` `classify()` exemption
  pair.
- BFF change: `web/bff/index.mjs` `body: req.method
  === "GET" || "HEAD" ? undefined : req` — removing
  the special case (BFF forwards what it proxies).
- **Back-compat**: keep the GET route working during
  the cutover (legacy peers / curl), strip it one
  session later. UI/CLI move to the POST form now.

## Scope fence (must NOT touch)

- No new peer↔peer HTTP endpoints.
- No change to sync/migration/blob protocols.
- No Iroh work (that is WP-2).
- MeshMap / mesh `/peer/mesh` — already correct.

## Acceptance proof

- `scripts/test.sh --fast` 6/0 + `gen:check` green.
- Chrome behind the BFF in CDP: stats range page +
  logs page load; the busy-bar resolves in the
  first paint.
- Audit log has **no** entries for the new POST-reads.

## Contract with next WP

After this WP, the peer↔peer wire surface is POST-only
for payload-carrying endpoints. **WP-2's spec lists the
final table** — do not start WP-2 until this page's
fingerprints match reality (curl the endpoints listed
above; if a GET-with-data remains, this WP is not done).
