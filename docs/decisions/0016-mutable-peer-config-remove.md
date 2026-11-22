---
status: accepted
date: 2026-11-22
---

# 0016 — Mutable peer config + host removal (WP 5.2.2 backend, session 033)

> **Status: proposed** — drafted in session 033 for operator
> sign-off. Flips to `accepted` on sign-off; no code lands
> before then (AGENTS.md §7: wire/config changes need a
> decided ADR before implementation).

## Context

Phase 5's Peer List (ROADMAP §5.2.2) needs two peer
operations that do not exist:

1. **Peer config is env-only.** `cmd/peer/main.go` reads
   `FERRIAGE_PEER` once at startup (`splitPeers`) and
   freezes it: both the sync loop (`sync.LoopWith`) and the
   mesh aggregator (`meshread.Aggregator.Peers`) hold the
   captured slice. There is no way to add or remove a sync
   peer without editing compose env and recreating the
   container. ADR 0015 explicitly deferred this: *"no new
   `FERRIAGE_PEER` mutation API"*.
2. **Removal does not exist.** Onboarding (ADR 0006) is
   one-way: SSH in, render compose, `up -d`. Nothing can
   tear a host down. "Remove a peer" today = operator SSHes
   in by hand, runs `docker compose down`, and edits every
   other peer's env by hand.

Operator decisions (session 033): remove = SSH teardown
of all Ferriage containers on the host **plus** unlinking
it from the mesh; the host's state volume is **kept**
(no `-v`); a pre-remove backup is an **optional checkbox**
on the confirm dialog; do the **full mutable-config ADR
now**; split the work — session 033 = ADR + backend,
session 034 = UI.

## Decision

### 1. Mutable peer config: `.ferriage/peer.json`

- **New file-backed config**, following the exact
  precedent of `.ferriage/update.json` (ADR 0009) and
  `.ferriage/identity.json`: under the state dir's
  `.ferriage/` (never synced — sync never walks it),
  written atomically (temp file + rename), mode `0644`,
  dir `0755`. One file, extensible: v0.1.0 carries only
  the sync-peer list; peer naming and per-peer update
  defaults (future Settings work) extend the same file,
  not new files.
  ```json
  { "sync_peers": ["http://peer-b:8080"] }
  ```
- **Env is bootstrap-only, file wins.** `FERRIAGE_PEER`
  seeds the list **only when `peer.json` is absent** (the
  first run after upgrade — every existing deployment
  behaves exactly as today). Once the file exists — even
  as `{ "sync_peers": [] }` — it is authoritative and env
  is ignored. An empty file therefore lets the operator
  *clear* an env-seeded list without editing compose.
  `GET /peer/config` reports which source is live
  (`"file"` or `"env"`) so the UI copy is honest.
- **New package `internal/peerconfig`** owns the file:
  load at startup, `Get() []string` (clone), `Set(list)`
  (validate → save → atomic swap), `Source() string`.
  The live list is held in an `atomic.Pointer`-swapped
  slice (or equivalent RWMutex); both consumers read it
  **per tick / per request**, never a frozen capture:
  - `sync.LoopWith` / `SyncOnce`: the `peers []string`
    parameter becomes a `func() []string` getter.
  - `meshread.Aggregator.Peers` becomes the same getter.
  No restart is needed for config changes to take effect.
- **Corruption handling** (mirrors `update.json`):
  invalid file at startup = fatal (fail loud, like
  identity/ledger load); invalid file on `PUT` = the
  in-memory list is left untouched and the request 500s.
  The swap happens only after a successful save.
- **API** (typed in `internal/api`, OpenAPI + drift test
  + `gen:check`, audit via existing middleware):
  - `GET /peer/config` → `{ sync_peers: [...], source }`
  - `PUT /peer/config` body `{ sync_peers: [...] }` →
    validates, saves, swaps, returns the new config.
    Validation: each entry must be a valid `http://` or
    `https://` URL with a host; entries are trimmed and
    trailing-slash-normalized; duplicates rejected; the
    peer's own URL (`FERRIAGE_SELF_URL`, default the
    listen addr) rejected; ≤ 64 entries. `PUT` publishes
    `TopicStacks` (existing closed topic set, ADR 0013 —
    no new topic in v0.1.0); the UI also refetches
    immediately after a successful mutation (WP 5.1 rule),
    so per-peer pages stay correct without a new topic.
- **Not in v0.1.0:** `FERRIAGE_SYNC_INTERVAL` in the
  file, per-peer naming, any listener/dial-back change.
  The file shape reserves room for them.

### 2. Host removal: `POST /hosts/remove`

- **New endpoint** in `internal/onboard` (same package as
  onboarding, reusing its SSH `Runner`/`Client`, TO-FU host
  keys, and key-only auth — ADR 0006). Request:
  `{ address, user?, private_key, peer_url?, backup? }`.
  Response mirrors onboarding: ordered `steps` + `error`;
  failure (after partial progress) returns 502 with the
  partial steps so the UI shows how far removal got.
- **Steps** (synchronous, like onboarding — ADR 0006
  precedent; no job/poll in v0.1.0):
  1. `ssh` — connect (same dial as onboard).
  2. `backup` (only when `backup: true`) — run a **node**
     restic backup on the host peer itself, through its
     own API: `docker exec ferriage-peer-1 curl -s -X POST
     http://localhost:8080/backup/run -d '{"stack":""}'`
     (curl is already in the peer image — the compose
     healthcheck uses it). The snapshot lands in the host
     peer's restic repo on the **kept volume**, so it
     survives teardown and is restorable by re-onboarding
     the host. If restic is not configured on the host
     peer the step fails and removal **aborts** (fail
     closed on a destructive op) with the reason in
     `detail`.
  3. `compose-down` — `cd <hostDir> && docker compose
     down` (**never `-v`**; `ferriage_state` is always
     kept — operator decision). `<hostDir>` is discovered
     with the same root/non-root logic as onboarding
     (`/opt/ferriage` vs `~/ferriage`).
  4. `verify-down` — the peer port no longer answers
     `/healthz` (or the container is gone). Best-effort:
     a listener that never answered is reported as such,
     not as failure.
  5. `config-drop` — when `peer_url` is set and present in
     this peer's live sync list, drop it from `peer.json`
     in-process (same atomic save+swap as `PUT`); when
     absent, a no-op step noting that. This is the
     "remove from mesh" half: the mesh already degrades a
     dead peer to an offline row (ADR 0012), and with
     mutable config the operator peer stops probing it
     entirely — no hand-editing of env on any peer.
- **Left behind, deliberately:** the rendered
  `docker-compose.yml` and the host dir on the removed
  host (so a manual `docker compose up` there re-joins;
  the UI copy states this). No `-v`, no `rm -rf`, no
  Docker uninstall. Deleting the host dir is a v0.2.0
  decision, not a silent default.
- **Audit + notifications:** the middleware records
  `hosts.remove` with actor/target/status like every
  other mutation. Two new notify events mirror
  onboarding: `remove.ok` / `remove.failed` (added to the
  closed set — the UI's Notifications surface reads a
  closed list, so this ADR is the notice). A successful
  removal publishes `TopicStacks`.
- **Self-remove guard:** the remove handler refuses to
  drop the local peer's own URL from its config (the
  `PUT` validation already rejects it), and `peer_url`
  equal to the operator peer's own URL is a no-op step,
  never a removal of self.

### 3. Twins

- **CLI** (`cmd/ferriage`): `ferriage peer config get`,
  `ferriage peer config set <url>...`, `ferriage hosts
  remove --address … --key … [--backup] [--peer-url …]`.
- **MCP**: `remove_host` + `set_peer_config` tools
  (19 → 21), dispatched in-process through the peer mux
  like every other tool (ADR 0010) — remove is an
  operator action of the same class as `onboard_host`,
  so it gets the same surface.

### 4. Session split

Session 033 (this one): ADR + `internal/peerconfig` +
`GET/PUT /peer/config` + `POST /hosts/remove` + CLI/MCP
twins + tests. **No UI changes** — web types regenerate
(`gen:check` green) but nothing consumes them yet, same
rule as ADR 0015's endpoint landing before the pages.
Session 034: nav restructure (Nodes section deleted,
Peer Performance placeholder moved under Mesh), Peer
List table, per-row Remove with the confirm dialog +
optional backup checkbox, `OnboardHost` as "add a peer".

## Alternatives considered

- **Control peer owns config** (one peer is the
  config authority): rejected — violates mesh-first. No
  special node ever (CONCEPT); a config authority is a
  control plane by another name.
- **UI-side fan-out** (BFF calls `PUT` on every known
  peer): rejected — the synchronous fan-out a dead peer
  can stall, which ADR 0015 killed for reads and which
  the mesh-independence principle (ROADMAP §5.2 intro)
  forbids. Remove is one `PUT` on the operator peer +
  one SSH teardown; there is no fan-out anywhere.
- **Remove = teardown only, "remove from mesh" as
  honest copy** (the earlier lean option): rejected by
  the operator — full mutable config was explicitly
  chosen, and it closes the loop this ADR exists for.

## Consequences

- Peers can be added, repointed, and removed at runtime
  with no container recreation; `GET /peer/mesh` (ADR
  0015) and the sync loop immediately reflect the new
  list. Env config remains the zero-config bootstrap for
  first boot and for the onboarded host's rendered
  compose file (which still carries `FERRIAGE_PEER`
  pointing at its operator — file-absent seeding does
  the right thing there).
- Sync correctness is untouched: shrinking the peer list
  only shrinks the next tick's pull set; the ledger and
  origin gates (ADR 0012) need no surgery. A peer removed
  while holding origins keeps those copies on the
  remaining peers (origin gating); they simply stop
  receiving updates from it — which is the defined
  meaning of "removed from mesh".
- Coverage (session 033): Go unit tests for `peerconfig`
  (load/save, file-wins-over-env, empty-file-wins,
  validation: bad URL, duplicate, self, cap) and for
  `POST /hosts/remove` (fake `Runner`: backup step
  skipped/included, `compose down` asserted **without**
  `-v`, config-drop present/absent, abort-on-backup-
  failure); handler bad-body tests; layer 1 6/0; live
  proof of a full round-trip on an ephemeral peer (add
  via `PUT`, remove via SSH, `/peer/mesh` drops it, the
  host volume survives `docker volume inspect`), then
  dev-stack redeploy (AGENTS.md §10.5).
