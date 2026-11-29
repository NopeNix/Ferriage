---
date: 2026-11-28
session: 86
slug: iroh-breakage-audit
topics: [iroh, audit, breakage]
---

# Session 086 — post-Iroh breakage audit (collect-only)

Operator ask: after the Iroh switch, collect *every* broken
function across the UI, grouped, no fixes. Method: inventory of
`web/src/api/client.ts` + pages + `cmd/peer/main.go` route table,
then live API probes against dev peer `14ad7c0` (`:18080`) and
BFF `:8435`, plus docker logs. Test stacks: `big` (adopted,
daemon-only, volume `big_bigdata`), `deploy` (running),
`ferriage-smoke-*` (state), `owui-tooling` (adopted),
`seed-legacy2-fresh` (state), remote peers `web/data/cache/tools`.

## Verdict

The Iroh carrier path is **mostly healthy**. Two real bugs found
(I-1, I-2 below), both in the WP-3/WP-5 doc/blob layer. The rest
are config/env gaps or correct-by-design behaviour that *looks*
broken from the UI.

## P0 — real bugs

### I-1. Sync publish permanently fails: “Attempted to insert to read only replica”
- What: every 30s sync tick, `PublishOnce` → `doc_set` →
  `import_file progress: Attempted to insert to read only replica`.
  19 occurrences in 30 min; *every* publish fails.
- Effect: local disk writes never reach the doc, so state sync
  from this peer is dead (only pulls/receive may work). The mesh
  `sync_status` still reports 5 ms rounds — **the health signal
  lies**: rounds succeed, publish dies silently in logs.
- Probable cause (not fixed): the doc handle was imported as
  **Read** capability (`import(ticket)` without write) or the
  `import_namespace` write path didn't take. `join_ticket` uses
  `api.import(ticket)`; ticket was created with
  `ShareMode::Read` (`ticket()` in `iroh/src/doc.rs`) — iroh-docs
  `import` of a read ticket opens a read-only replica.
- Repro: `docker logs deploy-peer-1 | grep "read only replica"`.

### I-2. Migration of a state stack to a peer_id target fails: “400 not a gzip snapshot”
- What: `move-full` migration of `big` to p1 (`77bc…`) failed at
  `snapshot-transfer` with `400 not a gzip snapshot`.
- Path: `transfer()` → both v2 + `include_volumes` →
  `transferBlobSet()` → `src.Export()` (format-v2 manifest-only
  archive, 73 KB for 5 MB — correct) → `tgt.ImportManifestFrom`
  (renders `X-Ferriage-Blob-Source`) → target **never took the
  v2 branch**, fell through to v1 `Restore`, whose gzip reader
  rejected the stream.
- Root chain (not fixed): import routes v2 only if
  `h.Blobs != nil` **and** `peekFormat` reports v2. The
  carrier streaming body arrives via `RoundTripStream`;
  v1/v2 detection plus `blobsAvailableWithRetry` are the
  suspects — if the blob probe latches unavailable, or the
  peeked prefix replay drops the gzip header, the v1 restore
  gets a non-gzip stream. Note the WP-5 probe fix (session 082)
  made availability per-request — verify it actually fires on
  the carrier import path.
- Repro: Migrations page → move `big` (state) to p1 →
  Migrations list shows the failed job with step detail.

## P1 — broken-looking but config/env

- **Backup / restore / forget all fail**: `password_set: false`,
  repo uninitialised. Dev peer has `FERRIAGE_RESTIC_PASSWORD`
  empty. Not an Iroh bug. Needs a password env before the
  backup UI can do anything.
- **Update check/run degraded**: `unresolvable` — Docker Hub
  rate limit (`toomanyrequests`) on `alpine:3.20`. Registry
  quota, not code.
- **Deploy/UI image mismatch**: peer `14ad7c0`, UI BFF still
  `e1e7173` (session 083). Peer-only changes since; UI should
  be rebuilt for the audit to be UI-faithful. Live probes were
  therefore API-level; UI pixels not re-verified.
- **Adopt-plan / adopt-state on `big` fails** (“compose file
  /stacks/big/compose.yaml is not readable”): correct behaviour
  — `big` is daemon-only, no state dir at `/stacks/big`. Not a
  bug; adopt needs a compose under the state dir (or the repo
  checkout root — `big`'s checkout isn't mounted).

## P2 — correct-by-design, UX footguns

- `GET /stacks/{name}` bare → `404 page not found`. There is
  no bare detail route; detail = `/services` + `/compose` +
  `/stats`. UI never calls it directly, so invisible, but a
  hand-typed URL 404s instead of the stack.
- Adopted stacks: `POST /stacks/big/start|stop` → 409 with a
  correct message. Service-level start/stop works
  (`POST …/services/worker/start` → ok). UI gates exist, but
  stack-level action on adopted is a dead end — expected.
- Remote peer `web/app` is **stopped**: logs answer
  `"stack is stopped (no containers)"`, exec answers daemon
  “not running”. Both are the correct stopped handling.
  Remote WS console upgrades (101) then fails exec-create on
  the stopped container — also correct, but the UI shows it as
  a generic console error.
- `POST /notify/test` → 503 “no FERRIAGE_NOTIFY_URLS”: env
  unset on dev peer. Correct.
- `GET /hosts/known` → `{"hosts":[],"pinned":false}`: no TOFU
  pins yet. Correct.
- Migration of **adopted** `big` → fails at `snapshot-transfer`
  with the correct “adopt it first” message. See §P1.

## Grouped results (what works)

- **Stacks list** (`GET /stacks`, `GET /peer/mesh/stacks`): OK —
  7 local, 4 peers × 1 stack each, all reachable+named.
- **Peer / mesh / config** (`/peer`, `/peer/mesh` at depth 0 and
  full, `/peer/mesh/expand`, `/peer/config`): OK.
- **Service lifecycle**: inspect / start / stop / restart local
  and remote: OK (incl. remote start of stopped `web/app`
  accepted by the daemon path).
- **Logs / stats / exec**: local + remote-proxy POST: OK.
- **Compose read**: OK. (Compose *write* not probed — PUT not
  exercised; add to next audit.)
- **Deploy** (state stack `ferriage-smoke`): OK, healthy.
- **Export → import roundtrip**: v2 export (394 B manifest-only
  archive) → import on same peer: OK.
- **Migrations list/summary/detail**: OK.
- **Audit**: OK, entries recording the probes.
- **MCP**: `initialize` OK. (Tool *calls* not probed.)
- **Events SSE**: stream holds (no error within 3s).

## Not probed (next audit)

Compose PUT, service exec against a *running* remote service,
WS console echo on a running remote service, MCP tool calls,
UI pixels (rebuild UI first), onboard/remove-host happy path
(needs a disposable SSH target), backup with a password set.

## Recommended order for the fix session

1. I-1 (read-only replica) — sync is the product; this is it.
2. I-2 (gzip fallthrough) — verify `blobsAvailableWithRetry`
   + `peekFormat` on the carrier import body; log which branch
   was taken.
3. Set `FERRIAGE_RESTIC_PASSWORD` in dev so backup UI isn't
   dead, rebuild UI to `14ad7c0`+HEAD.
