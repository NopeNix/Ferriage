# Ferriage — Roadmap

Canonical spec: [`CONCEPT.md`](CONCEPT.md). Operating contract:
[`AGENTS.md`](AGENTS.md). **Goal of this file:** make dev iteration
cheap — the fastest path from idea to working code on the home box,
with the least paperwork per step. Records exist to unblock the
*next* session, not to document this one.

> **Low-record principle:** if a step doesn't change what the next
> agent must know, don't write it down. One line in `HANDOVER.md` >
> a page in `handover/` > nothing. Detail only for root causes,
> decisions, and expensive-to-rediscover facts.

## Dev loop (the whole game)

```
edit (home box) → scripts/test.sh --fast → docker compose up (1 peer, local)
→ browser (real Chrome, live instance) → screenshot if UI touched
```

- **Home box only** for prototyping. VPS/LAN = prod, never test
  mesh changes against them without confirmation (AGENTS.md §5).
- **No commits between micro-iterations.** Commit when the change is
  done and `--fast` is green — not at every save.
- **Point at the live URL from the instance you changed** (never
  from memory). Record it in `HANDOVER.md`.

## Phase 0 — Decisions (1 session, blocks everything)

Confirm the stack so scaffolding doesn't get re-litigated:

- [x] Go peer + Docker (`docker/docker/client`) + Compose
      (`compose-spec/compose-go`) SDKs (confirmed 2026-11-20)
- [x] React + shadcn/ui UI (separate container) (confirmed 2026-11-20)
- [x] Iroh mesh (`iroh-docs` / `iroh-gossip` / `iroh-blobs`)
      (confirmed 2026-11-20)
- [x] GitHub home: `NopeNix/Ferriage` (confirmed 2026-11-20);
      Docker Hub: `nopenix/ferriage` (confirmed 2026-11-20);
      first image tag recorded in `docs/deployment.md` when shipped
- [x] Dev = home box, prod = VPS + LAN hosts (confirmed)

**Exit:** stack confirmed in `HANDOVER.md`; ADR only if a choice
deviates from CONCEPT.

## Phase 1 — First milestone: two peers, one stack, moved with volume

The milestone that proves the category (CONCEPT § "First milestone").

| Step | Deliverable | Prove it |
|------|-------------|----------|
| 1.1 | `cmd/`, `internal/`, `go.mod` skeleton; peer binary starts, serves health endpoint | `scripts/test.sh --fast` |
| 1.2 | State dir: stacks on disk; peer lists stacks from labels (adopt existing) | `docker compose ps` untouched stacks appear |
| 1.3 | Mesh sync: two peers (home box + VPS) replicate state dir | file added on A appears on B (✓ 2026-11-20, ADR 0001) |
| 1.4 | Export: snapshot stack + **volumes** → portable file | round-trip restore on same host (✓ 2026-11-20, ADR 0002) |
| 1.5 | Import/move: restore snapshot on other peer → deploy → **health-gated** (✓ 2026-11-20) | stack healthy on B, data intact |
| 1.6 | `deploy/docker-compose.yml` for Ferriage itself; layer-2 smoke in `scripts/test.sh` turns green (✓ 2026-11-20) | `scripts/test.sh` (full) |

**Exit:** one existing stack adopted on each host, moved across with
its volume, healthy on arrival. Record host + URL in `HANDOVER.md`.

## Phase 2 — UI shell (first pixels) ✓ 2026-11-20

- [x] Minimal React/shadcn UI container — stack list, peer status
  ("offline in UI" for dead hosts). Stack detail is Phase 3.
- [x] Zone-1 auth gate: OIDC-only login in the BFF (rate limit,
  CSRF, strict cookies) — ADR 0004. Dev IdP: Dex (ADR 0003).
- [x] Playwright baseline: `tests/baselines/` + png-diff in
  `scripts/test.sh` layer 3 (scripts/png-diff.mjs).

**Exit:** live UI in a real browser, screenshot baseline committed.

## Phase 3 — Breadth (in priority order)

1. **API-first + CLI** — typed API, every UI action has a CLI twin ✓ 2026-11-20
2. **Logs / stats / exec** — stream, stats, container console,
   Monaco editor (compose schema autocomplete + validation + diff) ✓ 2026-11-20 (ADR 0005)
3. **SSH onboarding** — zero-touch: address + key → Docker check →
   one Ferriage container (confirm before non-dev hosts) ✓ 2026-11-20 (ADR 0006)
4. **Notifications** — Shoutrrr (built-in channel) ✓ 2026-11-20 (ADR 0007)
5. **Audit log** — who did what, when ✓ 2026-11-20 (ADR 0008)
6. **Auto-update** — per-node digest poll, `poll` vs `auto` policy,
   snapshot-before-update, DBs default `poll` ✓ 2026-11-20 (ADR 0009)
7. **MCP server** — homelab is AI-heavy ✓ 2026-11-20 (ADR 0010)
8. **Backup/restore polish** — incremental restic snapshots,
   retention, node-level disaster recovery

## Phase 5 — v0.1.0 polish (decided 2026-11-22, sessions 025–027)

The last work before the operator-gated Phase-4 ship.
Worked **menu point by menu point**, one session per point:
shape with the operator → code → live screenshot vs
baseline → sign-off. **Audience: any LLM picking up a work
package cold.** Each work package below is self-contained —
goal, current state (what the code does today), concrete
tasks, explicit open decisions (with the recommendation to
confirm in-session per AGENTS.md §7), and a done criterion.
If a detail seems unclear, ask the operator (one question
per turn, AGENTS.md §7) — do not guess at wire formats,
naming, or IA.

> **How to read this phase.** 5.0 = two shared backend
> prerequisites several menu points need. 5.1 = the live
> layer + theme that every page inherits. 5.2 = the menu
> points themselves, in work order. 5.3 = ship gate.

### Phase 5.0 — Shared backend prerequisites

Two new peer endpoints. Wire formats need an ADR
(docs/decisions/) *before* implementation, per AGENTS.md §7.

#### WP 5.0.1 — Peer event bus (SSE) ✓ 2026-11-22 (session 028, ADR 0013)

- **Goal:** `GET /events` on the peer pushes invalidation
  signals to the UI. Events are *signals* (`{topic, rev, ts}`),
  not payloads — the UI refetches the affected resource.
  Correctness never depends on delivery: SSE reconnect
  (`Last-Event-ID`/revision) → full resync; 60s full-refetch
  safety net per page.
- **Topics:** `stacks` (state-dir writes, adopt/deploy/
  import), `audit` (mutation middleware), `backup`,
  `update`, `notify`, `peerstats`.
- **Shipped:** `internal/events` bus (per-topic monotonic revs,
  non-blocking publish, slow-subscriber drop at 16, stacks
  debounced 250ms), SSE handler with 15s heartbeats, publish
  points (audit Append, notify deliver/test, update store/
  run/policy, backup run/restore/forget, sync LoopWith,
  compose PUT, deploy, import, onboard), `RegisterWith`
  twins for handlers that build their own `Handler`, audit
  `statusRecorder.Flush` for streaming, OpenAPI
  `EventEnvelope` + `gen:check` green, Layer 1 6/0, live
  proof over the BFF (`/api/events`).

#### WP 5.0.2 — Peer performance sampler

- **Goal:** `GET /peer/stats` — current-peer performance
  snapshot, sampled *on the peer*, served from cache, never
  per-request. Emits `peerstats` topic (WP 5.0.1).
- **Design (decided):** sampler goroutine, 5s tick, one
  aggregated Docker `Info` + `/proc` read (CPU delta, mem,
  disk, container count, load, IO) into an in-memory ring
  buffer (~60 samples = 5 minutes). This is the "fast, not
  slow" answer: sample once, serve many. *Never* query
  Docker per UI request; never read remote peers' stats
  over HTTP (see "mesh independence" §5.2 intro).
- **Tasks:** sampler + ring buffer; `GET /peer/stats`
  (latest snapshot + history window); Go tests (delta math,
  no-daemon behaviour — zero/empty, not 500).
- **Open decisions:** exact metric set + units (ask the
  operator: CPU %, mem, disk used/total, IO net/disk?,
  container count, load average, uptime — and the wire
  shape); ADR for the wire format (new `/peer/stats`).
- **Done when:** `curl /peer/stats` returns a full snapshot
  with no daemon call on the request path; history buffer
  fills within ~5 min.
- **Status ✓ 2026-11-22 (session 029, ADR 0014):** shipped.
  `internal/peerstats` — 5s ticks (Docker `Info` + /proc:
  stat, meminfo, loadavg, uptime, net/dev minus lo,
  diskstats minus loop, root statfs), CPU% between-tick
  delta, cumulative net/disk counters, `docker_ok` flag,
  60-ring; `GET /peer/stats` `{latest, history}` from cache
  only; `peerstats` published per tick; zero/empty never
  500; `FERRIAGE_PEER_STATS_DISABLE=1` keeps the route,
  stops the loop. Layer 1 6/0, `gen:check` green (45
  interfaces); live proof on ephemeral :18099 (dev
  compose stack still v0.1.0 — rebuild operator-gated).

#### WP 5.0.3 — Multi-peer read layer (blocks Peers + Topology) **✓ 2026-11-22 (session 030, ADR 0015)**

- **Goal:** let one UI instance see *all* mesh peers —
  including UI peers — honestly. *Only* aggregate what the
  mesh already knows; never fan out synchronous HTTP calls
  that a dead peer can stall (mesh independence §5.2 intro).
- **Current state (the blocker):** `GET /sync/manifest` and
  `GET /peer` return *only the local peer's* data. Mesh
  config is env-only (`FERRIAGE_PEER` list of peer URLs for
  pull-sync). The UI container is a mesh participant today
  only by convention (BFF proxies to one peer; it holds no
  state of its own).
- **Tasks:** a peer endpoint that reports *configuration +
  last-known mesh view*: configured peer URLs, per-peer
  reachable status, last successful sync pull (time, peer,
  entries), the peer's own identity. The UI aggregates from
  the peers it is *configured* to reach, within a per-peer
  timeout, rendering each peer independently (per-peer
  tolerance, ADR 0012). UI peers are marked as UI peers in
  the payload (a UI peer that has no state dir reports as a
  UI participant, not a stack host).
- **Open decisions (must be settled with the operator in-
  session — this is the biggest single item in the
  roadmap):** (a) peer-to-peer stat/discovery fan-out (peer
  asks its configured peers, aggregates, serves one response)
  vs (b) UI-side fan-out (UI asks the peers it knows about).
  Recommendation: (a) — one HTTP hop, consistent error
  semantics, matches "every peer manages itself". Either
  way: per-peer timeout + per-peer error rows, never a
  whole-page failure on one dead peer.
- **Done when:** two peers in the dev stack + one dead peer
  → Peers page shows both live rows + one offline row, page
  itself never errors on the dead one.

### Phase 5.1 — Cross-cutting: live layer + theme **✓ 2026-11-22 (session 031)**

Applies to **every** menu point; done once, inherited
everywhere.

**Live, no refresh buttons.** Goal: zero Refresh buttons
(6 today: header, About, Backup, Audit, Update, Logs — all
deleted). One `useLiveTopic(topic, refetch)` hook; mutations
refetch immediately after success; reconnect → resync all.
User is told: header **"● Live · updated Xs ago"** + stale
banner when the stream dies (dead peer degrades to "offline
in UI", never "management dead"). Error-state *retry*
buttons stay (recovery ≠ refresh). Logs/console/stats keep
their existing live streams (documented exception: streams,
not state).

**Theme.** Light/Dark/System in the header, System default,
localStorage only (presentation pref — never mesh state,
never synced), inline `index.html` script against flash,
Tailwind v4 `@custom-variant dark`, Monaco follows the
switch, dark baselines added.

**Done when:** `grep RefreshCw web/src` = 0 outside tests;
`scripts/test.sh --fast` green; theme switcher live.

**Status ✓ 2026-11-22 (session 031):** shipped. `api/events.ts`
singleton EventSource (ref-counted, starts online — fresh page
≠ reconnect) + `useLiveTopic` (mount + topic + reconnect
resync + 60s safety net, serialized/coalesced refetches);
App (`stacks`) + backup/update/audit cards adopted; list no
longer flashes on live refetch. `LiveIndicator` with 5s stale
grace; Audit keeps Retry; logs button → "Reload now".
`lib/theme.ts` + `useTheme` + shadcn `DropdownMenu` (new);
Anti-flash script; `@custom-variant dark`; Monaco `vs-dark`.
Layer 3 → `scripts/cdp-shot.mjs` (CDP waits for real content —
virtual-time stalls on the live page) + light/dark baselines.
Layer 1 6/0, web 51 tests, layer 3 8/8 (`--skip-container`).

### Phase 5.2 — Menu points, one by one

Worked in this order. **Mesh independence (non-negotiable,
applies to every work package here):** the mesh construct
must always work with no direct dependencies. Peers join,
sync, and leave without any peer or UI container being a
dependency of any other. Where the UI needs cross-peer
data (Peer List, Topology, Peer Performance), it reads what
the *mesh itself* already knows (manifests, cached
samplers, last-seen) — data flows peer→UI through existing
channels, and a peer that is down degrades its own row to
"offline", never the page. No work package may introduce a
new synchronous fan-out that hangs on a dead peer.

#### 1. Mesh → Mesh Map (visual topology)

- **Goal:** a visual representation of the mesh and its
  connections between peers — a zoomable, panable map. Nodes
  = peers (including UI peers), edges = sync relationships,
  node badges = status/freshness.
- **Current state:** no page exists (placeholder). No
  graph component in the tree today.
- **Tasks:** pick a library (suggestion below — confirm in-
  session); build `MeshTopology` in `web/src/nav/`: nodes
  from WP 5.0.3 aggregation (self + peers), edges from
  configured `FERRIAGE_PEER` relationships, status colour
  from manifest freshness; zoom/pan controls; node click →
  Peer List detail; component tests (pure: node/edge builder
  from a fixture payload).
- **Library suggestion (do not reinvent the wheel):**
  **React Flow (`@xyflow/react`)** — the shadcn-adjacent
  default, declarative React API, built-in zoom/pan/minimap,
  mature, MIT. Fits "<500 nodes" trivially. Alternatives:
  **Cytoscape.js** (strongest if graph *algorithms* —
  layout search, path finding — matter; heavier imperative
  API), **Sigma.js + Graphology** (WebGL, only if the graph
  must scale to thousands of nodes). Have the operator
  confirm React Flow in-session; note the bundle-size impact
  on the UI image.
- **Open decisions:** layout mode (force-directed live
  physics vs static ring/radial? — for a handful of peers a
  static radial layout is calmer and cheaper);
  click-through target (Peer List?); what an edge means
  (configured pull direction A→B? manifest freshness? both?);
  legend + offline styling.
- **Done when:** layout is deterministic for a fixture
  (same payload → same positions), screenshot baseline
  signed off, offline peer renders greyed with "offline".

#### 2. Mesh → Peer List (was Nodes/Peers placeholder)

- **Goal:** a list of *all* peers — UI peers and normal
  peers — with details and action buttons (add, remove,
  onboard, inspect).
- **Current state:** the old "Nodes" page shows *only* the
  `OnboardHost` form — there is no peer list at all. The UI
  never consumes `GET /sync/manifest`.
- **Tasks (`web/src/nav/` + client):** new table (peer_id,
  type: ui/peer, version, state-dir entries, last sync,
  last-seen, status) from WP 5.0.3; self badge; onboard form
  as the "add a peer" action on this page; action buttons
  per row (inspect → About-ish detail, remove); empty
  state (single-peer mesh: "only this peer — add a peer to
  form a mesh"); live topic: `stacks` (manifest freshness).
- **Open decisions:** peer naming (free-form name stored
  where — localStorage? peer state dir? ask); remove-a-peer
  semantics (config change vs ledger tombstone? — probably
  config-only + honest copy); TOFU known-hosts list
  (`.ferriage/known_hosts` has no API reader — add one?);
  onboarding progress: synchronous form today (`POST
  /hosts/onboard` blocks) — keep synchronous for v0.1.0 or
  job/poll?
- **Done when:** single-peer and two-peer+one-dead cases
  screenshot-verified; web tests for empty/offline rows.
- **Status ✓ 2026-11-22 (session 034, WP 5.2.2 UI):**
  shipped. `Nodes` deleted; `Peer Performance`
  placeholder moved under Mesh; `PeerList.tsx` —
  self + sync-peer rows from `GET /peer/mesh`,
  single-peer empty state, offline row (never a page
  error), live `stacks` topic. OnboardHost is the
  "add a peer" action; Remove dialog (backup
  checkbox → `POST /hosts/remove`, volume kept) and
  mesh-config editor (`GET/PUT /peer/config`) live
  behind the "Add / remove a peer" toggle. Remove
  semantics per ADR 0016: SSH teardown + unlink, not
  config-only. Web 70 tests, layer 1 6/0, light+dark
  baselines committed. Open decisions still pending
  for later: peer naming, TOFU known-hosts reader.

#### 3. Mesh → Peer Performance → **merged into #2 (Peers)**

- **Operator decision 2026-11-23 (session 051):** Peer
  Performance merges into Peer List, renamed **Peers** —
  one list page (all peers, per-peer sparklines, traffic-light
  colours) + click → tabbed detail (connectivity /
  stacks / performance). The `mesh-performance` placeholder
  leaf goes away.
- **Backend (ADR 0019, session A, done):** per-peer SQLite
  stats store (`internal/statsdb`, modernc CGO-free) —
  2y retention, tiered thinning 5s→60min; `GET /peer/stats?
  since=&until=&step=` range queries; mesh rows forward
  bounded `stats_history`. Stats are **never synced**
  (per-peer, gone = gone); UI reads through its peer over
  the mesh, so future UI peers light up with no peer work.
- **Session B (UI only, no wire change) — DONE
  2026-11-23 (session 052):** Peers rename (nav + hash
  alias `#/mesh-performance` → `#/mesh-peers`), hand-rolled
  SVG sparklines in rows (Recharts only in detail — per-cell
  ResponsiveContainer is layout thrash), tabbed detail with
  Recharts 3 charts (CPU/mem/disk/net/load), traffic-light
  70/90, flat counters render "—". Live `peerstats` +
  `stacks` topics. Web 123, layer 1 6/0, dev stack
  redeployed. **Remaining:** fresh Peers baselines
  (light+dark) pending operator sign-off.

#### 4. Stacks (list)

- **Goal:** all stacks *in the mesh*, as a list with filters
  and useful columns. Columns/spaces to be worked out with
  the operator in-session (proposal below, not locked).
- **Current state:** `StackCard` grid (name, running/total,
  compose path, per-service rows) in `App.tsx`; adopted badge
  (session 023). No filters, no per-stack actions on the
  card, no multi-peer aggregation.
- **Tasks:** convert grid → table/list with columns (proposal:
  name · origin [state/adopted] · health running/total ·
  per-service status dots · image tags · last deploy/update
  · peer/host); text filter + origin/health filter chips;
  sort by name/status; row click → StackDetail; live topic:
  `stacks`.
- **Open decisions (work out together, per operator):** the
  exact column set (propose: name, health, services count,
  origin, images, peer, last event — pick in-session); does
  "in the mesh" mean *aggregate across peers* (needs
  WP 5.0.3 read-through — same blocker as Peer List) or
  current-peer only for v0.1.0? Recommendation: current-
  peer table now, peer column added when WP 5.0.3 lands.
- **Open for later (not v0.1.0):** create/delete/rename
  stack flows, stack-level start/stop, import wizard outside
  detail, "move stack with volume to another peer" as one
  UI operation (backend exists via export/import).

#### 5. Stack detail (drill-down, not a menu entry)

- **Goal:** per-stack workbench — services with status,
  per-service restart/stop/console/logs, compose editor,
  deploy/export/import.
- **Current state:** `StackDetail.tsx` renders
  `ServiceTools` for *every* service stacked inline (own
  Logs/Exec/Console buttons each — unusable for >2
  services), plus `StatsPanel`, `ComposeEditor`,
  deploy/export/import. Monaco `path` can collide across
  stacks (`compose-${stack}.yaml`).
- **Tasks:** tabbed per-service tools (service tabs → one
  Logs/Exec/Console at a time); unique Monaco model path
  per stack; deploy-after-save affordance in the editor;
  logs follow/tail toggle + auto-scroll + stream filter;
  deploy result section that clears/replaces honestly.
- **Open decisions:** service lifecycle actions need a new
  backend endpoint (`POST /stacks/{name}/services/{svc}/
  restart|stop|start` — does not exist today; Docker
  restart = ContainerRestart on the daemon, check existing
  deploy code paths first); keep one-shot exec *and* WS
  console, or merge? (recommendation: keep both — exec is
  scripted one-shot, console is interactive; label them as
  such); tabs vs accordion for services.
- **Done when:** a 3-service stack screenshot shows one
  service's tools at a time; per-service restart/stop
  round-trip verified live; baseline signed off.

#### 6. Settings → Defaults (Backup + Auto-Update) + Notifications (own sub-item)

- **Goal (rewritten by the operator, sessions 027–028):**
  auto-update **default is set per peer** in the UI
  (today it is env-only `FERRIAGE_UPDATE_*` + `update.json`,
  default `poll`); the **per-stack setting under Settings
  → Stacks settings *overrides* the peer default**. The
  Defaults page stays stacked (Backup + Auto-Update), **not
  split into separate menu entries** — *except* Notifications,
  which the operator (session 028) promoted to its own
  Settings sub-item (see §6b). *Rename note: the operator's
  "stacks → stacksettings" override lives here as the
  existing per-stack policy toggle — clarify the exact name
  in-session.*
- **Current state:** Backup card: node backup + prune ✓,
  snapshot list ✓ — but **restore (`api.restoreBackup`)
  has zero UI**, per-stack backup exists in the API and
  only node backup is exposed. Notify card: read-only
  (env-only per ADR 0007, decided) — moving to its own
  Settings sub-item per §6b. Update card: per-stack
  poll/auto toggle + status ✓ — but `checkUpdate` /
  `runUpdate` client fns are unused in UI.
- **Tasks:**
  - *Auto-update — per-peer default + per-stack override:*
    new `GET/PUT /update/defaults` (default policy, default
    interval); effective policy = stack override ?
    peer default (today: stack override ? env default ?
    poll). Reuse the `update.json` file-backend pattern;
    audited via existing middleware. UI: Defaults card gets
    the peer-default form; per-stack rows keep their
    override toggle (clear vs explicit — the "clear" state
    means "inherit from peer", already supported by
    `setPolicy` empty path — verify in-session).
  - *Backup:* restore UI (per-stack snapshot chip + node
    restore with health-gated result display), per-stack
    backup button, retention value surfaced (prune is
    hardcoded keep-7 today — expose or at least print it).
- **Open decisions:** auto-update default values
  (poll/24h today — keep?); restore confirmation UX
  (destructive — confirm dialog wording is
  operator-visible, ask before finalising copy).
- **Done when:** per-peer update default change flips
  effective policy of a stack with no override; restore
  round-trip health-gated live; baseline signed off.
  Live topics: `backup`, `update`.

#### 6b. Settings → Notifications (own sub-item; decided session 028)

- **Goal:** Notifications leaves the stacked Defaults page
  and becomes its **own sub-item under Settings** —
  the operator wants it visible and separate because it
  will grow: general firing rules first, then
  **per-stack and per-peer notification settings** (future,
  explicitly in scope).
- **Current state:** the `NotifyStatus` card is stacked
  inside Defaults; it is read-only (env-only per ADR
  0007). The peer's closed event set is `deploy.*`,
  `onboard.*`, `update.*`, `backup.*`, `notify.test`.
- **Tasks (when worked):** move the card into its own
  `Settings → Notifications` page; peer endpoints to
  read/write notification config (channel list, per-event
  switches) persisted in `.ferriage/` (same pattern as
  `update.json`); **secrets stay env-only** — UI edits
  names/types/switches, URLs/secrets still come from env
  (ADR 0007 spirit survives; ask the operator to confirm
  this line). Then, in later passes: **per-stack** rules
  (which events for this stack) and **per-peer** rules
  scoped to one mesh peer. Live topic: `notify`.
- **Done when:** notification config change via UI
  survives peer restart and shows in `GET /notify`;
  baseline signed off.

#### 7. Audit Log

- **Goal:** who did what, when — filterable, paginated,
  exportable.
- **Current state:** filters (actor/action) ✓ but fire per
  keystroke; hard limit 50, no offset; `GET /audit`
  already supports `since` and the UI never sends it; error
  state has no retry; no export.
- **Tasks:** debounced filters; time filter (`since` + named
  ranges); pagination (limit/offset — needs an API change,
  verify server supports offset before promising it); error
  retry button; export button (download JSONL from the
  existing API — verify shape in-session). Live topic:
  `audit`.
- **Open decisions:** pagination vs "load more" vs infinite
  scroll? Export format (JSONL download vs copy-to-clipboard)?
- **Done when:** keystroke filter = ≤1 request/300ms;
  paginated navigation works against a >50-entry fixture;
  baseline signed off.

#### 8. About (Settings sub-leaf)

- **Goal:** build + deployment identity, honest about what
  it is.
- **Current state:** peer id/version/commit (`GET /peer`)
  + BFF version/commit + signed-in `sub` (session 024);
  data arrives via App-level `load()` — after 5.1 it must
  come from its own refetch.
- **Tasks:** own refetch on mount; add honest dev-mode
  badge when BFF auth is off; confirm what else is cheap
  and useful (state dir path? mesh peer count from WP
  5.0.3? `FERRIAGE_PEER` configured list?).
- **Open decisions:** keep it lean (identity + liveness) or
  become the deployment-facts page? (recommendation: lean
  for v0.1.0 — facts belong on Peers/Topology pages anyway).
- **Done when:** page renders correctly with the peer down
  (honest offline state, no App-level coupling); baseline
  signed off.

**Non-goals for every package above (CONCEPT):** no RBAC,
no new DB, no built-in reverse proxy, no new dependency
without operator sign-off (the graph library is the one
exception, confirmed in the Mesh Map session). State/
wire changes need an ADR (AGENTS.md §7).

### Phase 5.3 — Ship gate

- Full routine `scripts/test.sh` green (67/0 was the Phase-4
  bar; it only grows), both theme baselines committed and
  signed off.
- **Then stop.** Phase 4 ship (tag → release → push images)
  happens only on explicit operator confirmation (AGENTS.md
  §6). No new features after this point — a change request
  becomes a v0.2.0 item.

## Phase 4 — Ship (only when user says so)

Tag → release → push image (AGENTS.md §6). Never push/tag/release
without explicit confirmation. Reached only via the Phase 5.3
gate.

## Record-keeping (minimum viable)

| When | File | What |
|------|------|------|
| Every session end | `HANDOVER.md` | Rewrite `~40` lines: where work is, next step, host, live URL |
| Only if you learned something expensive | `.openhands/memory/log/<date>-<nnn>-<slug>.md` + index row | Root cause / quirk / decision — not a diary |
| Only if a decision sticks | `docs/decisions/NNNN-<slug>.md` | Wire/sync format, Zone-1, release tag changes |
| Feature/change ships | `git commit` | `--fast` green first; update `HANDOVER.md` in same commit |

**Don't record:** directory listings, obvious commands, per-step
narratives, anything re-discoverable with `ls`/`grep`.

## Open questions (live — answer these first)

1. ~~Docker Hub namespace?~~ — `nopenix/ferriage` (confirmed 2026-11-20).
   First image tag still to record in `docs/deployment.md` at ship time.
2. ~~IdP for dev OIDC?~~ — Dex (ADR 0003), dev-only. Prod IdP
   is a separate Phase 4 decision.
3. ~~State-sync mechanism: git-style vs file-sync~~ — decided
   2026-11-20: manifest-based file sync (ADR 0001).

## Phase 6 — Iroh substrate (decided 2026-11-25)

The mesh's committed substrate: a Rust `ferriage-iroh`
sidecar per host (ADR 0034). WP specs in
`docs/work-packages/` — each session-proof (input
snapshot + decision + scope fence + laddering + proof),
sequenced **WP-1 → WP-5** with hard gates (WP-2
blocked by WP-1; WP-3/4 carry the ADR 0012 tombstone
rule verbatim).

- [x] **WP-1** POST hygiene — close remaining
  GET-with-data → POST+body (ADR 0033; 1 session) ✓ 2026-11-26 (session 074)
- [ ] **WP-2** Sidecar carrier — dial by endpoint
  id through IPC (ADR 0034; 2–3 sessions)
- [ ] **WP-3** Docs + blobs store — manifest →
  iroh-doc (ADR 0035; 3–4 sessions)
- [x] **WP-4** Gossip discovery — mesh self-assembles
  (ADR 0036; 2 sessions) — design locked 2026-11-27 (session 079): one trusted seed at onboarding, announcement-only gossip (never authority), roster spreads over authenticated QUIC, ticket join unchanged; in progress
- [ ] **WP-5** Blobs snapshots — volume transfer
  delta-only (ADR 0037; 2 sessions) — in progress 2026-11-27 (session 080): format-v2 blob-set manifest, blob_import/exists/export IPC, migrate delta path with v1 tar fallback
