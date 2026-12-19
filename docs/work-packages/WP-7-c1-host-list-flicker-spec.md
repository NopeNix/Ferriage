---
date: 2026-12-19
session: 264
slug: wp7-c1-host-list-flicker
topics: [WP-7, C1, meshread, roster, hysteresis, PM-v2]
---

# WP-7 C1 — The host list stops flickering online/offline (was: roster-flap hysteresis, optional)

> Planner session 264. **Read-only spec** — this file is the only
> write. No product code, no fleet config, no restarts by this
> session. Coder implements exactly the fence below in one session;
> tester proves it with measured before/after series.

## 0. Operator Packet (PM v2 — plain words, read this first)

- **Outcome you will see:** the host/computer list stops
  flickering a computer online → offline → online. A computer
  is only declared gone after it has been unreachable for a
  sustained stretch (about a minute), not on one missed check.
- **Demo proof:** a tester counts, over a stated run of repeated
  checks of the host list, how many times each computer flips
  state — before and after. After the change: a computer that
  answers again within the minute never flips to offline in
  the list, and a computer that is truly gone (or was never
  reachable) still shows offline. Counts and timings quoted,
  never prose.
- **Failure behaviour:** if this breaks, the list can lag by
  seconds-to-a-minute before a truly dead computer is shown
  dead. No data loss, nothing to restart, no computer gets
  removed from the list.
- **Tradeoff:** seconds of delay before a dead host is declared
  dead, in exchange for no flicker. (Already approved in this
  form before this spec was written.)
- **My call (PM/planner default, logged — not a question):**
  damp the *display decision* where the list is built, for
  about one minute, and only for computers that have answered
  successfully before. A computer that has never answered
  shows offline immediately — a real wiring fault must stay
  visible, never papered over. Quality over speed,
  sustainable, reversible.
- **Reversible?** Yes. Reverting the change restores today's
  instant online/offline answers. No stored format changes.
- **Gate:** none beyond the approved packet above. No layout
  change, so no screenshot sign-off. Push/tag/release still
  operator-gated per AGENTS.md §6.

## 1. Why

PRODUCT.md journey 3: *"A host dies, I keep managing from
another. Dead host shows as offline; everything else still
works."* The STATUS C1 backlog row (session 264 queue):
*"Host list stops flickering online/offline (was: roster-flap
hysteresis, optional)"*, originating in the F1 close
(session 256) OPEN: *"roster-flap p1-p4 hysteresis optional"*.

Planner investigation (this session, code read + live read-only
polls, §2) found three things the coder must know:

1. **There is no roster state anywhere.** "Online/offline" in
   every host-list surface is one live boolean per peer,
   recomputed from scratch on every request. No code anywhere
   remembers that a peer answered a minute ago. A single
   failed probe flips the UI instantly. The mechanism for
   flicker is real and code-verified, whether or not today's
   fleet happens to be quiet.
2. **Today's fleet does not flicker — it is permanently
   offline at the dev peer**, for a wiring reason unrelated
   to hysteresis (§2.3). Any hysteresis must not mask this:
   peers that have *never* answered in this process must
   still show offline immediately.
3. The session-256 OPEN wording ("roster-flap p1-p4") most
   plausibly refers to the F1 tester's storm count
   ("roster ≤2/peer reported (p1:2 p3:2 p4:1)", session 255) —
   which in code is the sync loop's `start_sync` re-fire
   reason `roster change` (`internal/sync/publish.go:469-475`,
   the *configured peer list* changing), not the host list
   flipping. That reading is **not proven**; §2 records both.
   Either way, no hysteresis exists in either place today,
   and this slice targets the operator-visible host list only.

## 2. Input snapshot (measured this session, HEAD `6f53337`, branch `orchestrator-work`)

### 2.1 Where online/offline is decided (verified by reading code)

- **One probe, one boolean.** `probe()` in
  `internal/meshread/meshread.go:2163` fetches one peer's
  `/peer` (carrier QUIC via sidecar for bare peer ids,
  `CarrierFetcher.GetPeer` :423; HTTP for URLs) under a
  per-peer budget `Timeout = 10s` (:47). *Any* `GetPeer`
  error → `Reachable=false` row with `Error`/`ErrorKind`,
  returned immediately (:2187-2193). Success → `Reachable=true`,
  `LastSeen = now` (:2220). Manifest/stats failures after
  `/peer` succeeds only degrade fields, never the row.
- **No memory between probes.** `Aggregator.Aggregate` (:776)
  caches a whole walk for `meshCacheTTL = 30s` (:712)
  single-flight — but `Handler.serve` clones the aggregator
  per request via `cloneForRequest` (:668), which sets
  `cp.cache = nil`, so every HTTP request re-walks and
  re-probes. The cache only dedupes concurrent identical
  walks. There is no last-good row, no consecutive-failure
  count, no timestamp comparison in the decision.
- **Transitive rows are verbatim merges.** BFS levels merge
  frontier peers' rows unchanged (reachable + offline,
  `Via` stamped) at :1133+ — a flip on the frontier peer's
  own probe propagates to everyone else's view.
- **Error classification gap (measured):**
  `errorKind()` (:2417) returns `""` for carrier dial errors
  — including the addressing failure below. Live rows today
  carry `error_kind` absent on every offline peer.
- **UI consumes the boolean directly, twice per refresh.**
  `web/src/nav/meshGraph.ts:98-99` `freshnessOf`:
  `!reachable → "offline"`; `buildMeshGraph` (:181) node kind
  `peer|offline` straight from `reachable`.
  `web/src/nav/PeerList.tsx:85,151` same. The Mesh Map polls
  `depth=0` (direct-only paint) then full walk sequentially
  (`web/src/nav/MeshMap.tsx` `load()`, ~:575-605) and
  `applyMesh` replaces state per phase — so even with a
  perfect backend, one transient direct-probe failure paints
  offline then online *within a single refresh*. Poll cadence:
  `useLiveTopic` safety net 60s (`web/src/hooks/useLiveTopic.ts:7`),
  Mesh Map auto-refresh default 60s (session 046 prefs).
- **`scripts/dev check`** (:93-99) does one
  `curl /peer/mesh` and prints `reachable`/`OFFLINE` per row —
  a single-sample verdict with no error shown. Measured
  output today: six `OFFLINE` lines with **blank names**
  (offline rows carry no `peer_id`/`name`, and the printer
  falls back to `p.get('peer_id','')[:8]` = empty).

### 2.2 Measured live series (this session, read-only, dev host)

Polls of `http://127.0.0.1:18080/peer/mesh` from the dev peer
(self `c3e30701…`, 6 configured bare-peer-id peers):

```
2026-12-19T11:28:03Z..11:28:12Z  depth=0 ×10 polls, 1s apart:
  every poll: n=6, reachable=0/6, probe_ms 1–3 per peer
  1325:F d062:F 88f1:F f0c8:F 3d95:F 0a55:F   (identical all 10)
2026-12-19T11:28:49Z..11:28:59Z  full walk ×6 polls, 2s apart:
  every poll: n=6, reachable=0/6, dt≈0.01s
scripts/dev check: healthz OK, mesh self c3e30701, 6× OFFLINE (blank names)
```

**Flap count today: 0 transitions in 16 polls.** Severity is
not flicker but a steady all-offline picture at the dev peer.

### 2.3 Why the dev peer is all-offline (root cause, measured)

Every offline row, verbatim:

```
carrier: dial <peer_id>: connect: No addressing information available
probe_ms: 1–3     error_kind: "" (unclassified)
```

- `docker inspect deploy-peer-1` env: `FERRIAGE_IROH_ADDR=` **empty**.
  The dev peer was not recreated through `scripts/dev refresh*`,
  which is the path that injects the bootstrap map
  (`scripts/dev:168-171,184,207` `bootstrap_map()` →
  `FERRIAGE_IROH_ADDR`). `/tmp/bootstrap-map.txt` exists with all
  7 entries (test peers at 172.21.0.20-24, dev at 172.21.0.2:36229,
  snake-a) — the map is fine; the running dev peer never got it.
- Consequence in the sidecar: no bootstrap addresses →
  `MemoryLookup` empty (`iroh/src/main.rs:438-446`) → bare-id
  dials fail instantly with "No addressing information
  available" (1–3ms, never reaching the 10s budget). Relay/DNS
  discovery answers this in prod; hermetically it does not.
- Duration: dev peer started `09:39:33Z`; sync log shows the
  same addressing failure every
  30s round since start (218 rounds by 11:28Z). The container
  log holds only 19 `mesh-walk: walk` completion lines total —
  mesh polls have been sparse (no UI-driven 60s cadence
  recently), so the all-offline picture was mostly unseen.
- Contrast, test peers p1–p5: healthy and syncing (sync rounds
  every 30s, ticket fetch `err=<nil>`, `consecutive_failures: 0`)
  via gossip/doc — but their `/peer/mesh` answers `peers: []`
  because their configured `sync_peers` is empty
  (`/peer/config` source `env`, `[]`). No rows → nothing to
  flicker. Sync health and meshread probe health are different
  subsystems; the tester must not conflate them.
- Note the honest oddity: dev peer `/peer` `sync_status` claims
  `last_success_at` current and `consecutive_failures: 0` for all
  6 peers while ticket fetch fails every round — two subsystems
  reporting differently. Recorded here; fixing the tracker is
  **out of fence** (§4).

### 2.4 The other "roster" (for the record)

`internal/sync/publish.go:376,469-480`: the sync loop fires
`start_sync` on configured-roster change / marker change /
join tick (≤1 per 90s). Live today: `start_sync peers=6
(join repair)` every ~90s, no roster-change fires (configured
list constant). This matches the session-255 storm counts'
vocabulary. C1 does **not** touch sync; if a future slice
wants hysteresis there, it is a separate packet.

## 3. Decision (PM/planner defaults — logged, never operator-asked)

All choices below are reversible tech calls under
quality-over-speed / sustainable / reversible (PRODUCT.md
tradeoff defaults). The operator already approved the plain
packet (§0); nothing here goes back to him as a tech question.

1. **Damp server-side, in meshread, not in the UI.**
   One place (`internal/meshread`) covers every consumer at
   once — PeerList, Mesh Map (both depth=0 and full phases),
   StacksTable offline badge, AddStack/Migrate dialogs,
   `scripts/dev check`, MCP/API readers — and survives a UI
   container restart (mesh-first contract: UI is a participant,
   not the authority). UI-side damping would need duplicating
   in at least three surfaces and would still leave
   `scripts/dev check` flickering.
2. **Last-good row + grace window.** The long-lived
   `Aggregator` remembers, per peer (URL/peer-id key as probed),
   the last successful row and when. On a failed probe, if a
   success exists within the grace window, serve the cached
   row verbatim (`reachable:true`, its original `last_seen`,
   stats, etc.) instead of the offline row. On success,
   refresh the cache. This is honest: `last_seen` already
   means "when the aggregation observed this peer"
   (`internal/api/types.go:682`), and the UI already renders
   age-based stale states from `generated_at`
   (`meshGraph.ts:98-105`). We extend no lie — the row's own
   timestamp shows its age.
3. **Grace = 60s (PM default).** One UI safety-net poll
   (`SAFETY_NET_MS = 60_000`) and 2× the 30s walk cache.
   A single missed poll never flips the list; two consecutive
   missed polls (≥60s of failure) declare offline. Rationale
   logged; changing the constant later is a one-line reversible
   tuning, not a redesign.
4. **Never-succeeded peers are never damped.** No cached
   success → offline row immediately, exactly as today.
   This keeps §2.3-class wiring faults (missing bootstrap,
   wrong config) fully visible — damping them would hide a
   real fault behind a green list, the worst outcome.
5. **No failure-kind fence in v1.** Prior-success + grace is
   the fence (see 4). Permanently-dead-but-once-alive peers
   show online ≤60s extra — the approved tradeoff. Filtering
   by `error_kind` is rejected for v1: carrier dial errors
   classify to `""` today (§2.1), so a kind fence would
   silently not damp the exact transient (lookup loss after
   gossip `NeighborDown` / presence TTL expiry,
   `iroh/src/gossip.rs` `PRESENCE_TTL_SECS=180`) that
   motivates the slice. Revisit only with measured data.
6. **Direct-probe rows only.** Damping applies where
   `probe()` results land in `aggregate()` (first phase,
   :1005-1015). Merged transitive rows keep verbatim-merge
   semantics (ADR 0046 doc discipline): once every peer runs
   this code, each frontier's damped view propagates
   correctly. Stacks-handler probing (`StacksHandler.serve`
   :2280) is a sibling surface — **out of fence**, recorded
   OPEN; its rows flip independently today and nobody has
   measured it flickering.
7. **Concurrency shape follows the existing pattern.**
   `cloneForRequest` copies the `Aggregator` per request, so
   the last-good store must survive cloning safely: a
   `map` field (header copy shares the backing map) guarded
   by a `*sync.Mutex` field re-initialized on clone exactly
   like `RoutesMu` (:588-596, :668-693). Lazy-init under the
   lock; `-race` clean is part of acceptance. Bounded size:
   cap entries (e.g. evict successes older than grace on
   access/write — successes are by construction ≤ grace old
   when read, so the map stays O(configured peers)).
8. **Measurement harness lands with the fix (Phase A always).**
   A small read-only probe script (stdlib Python, precedent
   `scripts/pm-callback.py`) so "before" and "after" are the
   same instrument. The coder runs it for the baseline on a
   *healthy* fleet (see §5 step 0 — the current all-offline
   dev peer proves the never-succeeded fence, not flap).
9. **`scripts/dev check` honesty fix (small, same slice).**
   Print reachable count (`n/m reachable`) and, for offline
   rows, short peer id from `url` + `error_kind`/error snippet
   — today it prints blank-named OFFLINE lines (§2.1), which
   is how an all-offline dev peer hid in plain sight. This is
   the operator's fastest "is it flickering / is it broken"
   instrument and must not need a JSON spelunk.

**ADR / wire / Zone-1 flag (explicit):** the fenced design
needs **none**. Response shape is unchanged — a damped row is
a previously-emitted `PeerMeshPeer` re-served verbatim; no
field added, removed, or re-typed; `reachable`/`last_seen`
semantics already exist. No identity change. No pre-login
surface touched (Zone 1 untouched; `/peer/mesh` is Zone 2).
If the coder finds the fence cannot hold (e.g. merged rows
need a shape change, or `error_kind` vocabulary must grow),
**stop and escalate for an ADR before coding** — do not widen
the fence silently. Adding an `error_kind` *value* later
would be an additive vocabulary extension to discuss then,
not assumed now.

**Conditional branch (honest-slice rule):** if the §5 baseline
on a healthy fleet shows a truly stable list *and* the
fake-fetcher unit proof (§5.2) cannot demonstrate a flip
under today's code, the coder lands Phase A (harness +
`dev check` fix) only and closes C1 as measured-wontfix with
the series attached. Inventing damping with no demonstrable
flip is not allowed. (Planner's expectation, stated openly:
the §5.2 fake-fetcher flip *will* demonstrate — one failed
probe → instant offline row is deterministic in today's
code — so damping lands with unit proof plus live
never-succeeded/no-flap proof.)

## 4. Scope fence (exact files — coder edits only these)

| File | Change |
|---|---|
| `internal/meshread/meshread.go` | Last-good store on `Aggregator` (+ mutex, lazy init, `New()` wiring), damped-row substitution in `aggregate()` direct-probe landing, `cloneForRequest` contract comment update, grace const (60s) with rationale comment |
| `internal/meshread/meshread_test.go` | New tests per §5.2 (fake fetcher + fake clock); existing tests byte-unchanged unless a helper is shared |
| `scripts/mesh-flap-probe.py` | **New.** Read-only: polls `GET /peer/mesh?depth=0` and `GET /peer/mesh` at a stated interval, prints timestamped per-peer `reachable/error_kind/probe_ms/last_seen` series + transition counts, optional JSONL out |
| `scripts/dev` | `check` mesh lines only (:93-99): reachable count + offline id/error snippet |

Explicitly **not** touched: `internal/api/types.go` (wire
frozen), `internal/api/openapi.go`, `web/**` (no UI surface
change → no screenshots, no visual sign-off),
`internal/sync/**` (sync roster ≠ host list, §2.4),
`iroh/**`, `internal/carrier/**`, `cmd/peer/main.go`,
`deploy/**`, `scripts/test-peers.sh`, any fleet config.
`StacksHandler.serve` probing untouched (§3.6 OPEN).

## 5. Acceptance proof (tester, fresh session)

### 5.0 Baseline establishment (before counts)

1. Dev peer on the healthy path: `scripts/dev refresh-go`
   (Tier 1, standing-approved) so `deploy-peer-1` gets
   `FERRIAGE_IROH_ADDR` from `bootstrap_map()`. Verify env
   non-empty (`docker inspect`) and one
   `GET /peer/mesh?depth=0` shows reachable peers. Record
   hashes via `scripts/dev check` (0 stale).
   *If refresh-go is refused/unavailable, tester records the
   all-offline baseline as-is and proceeds to §5.2 unit proof
   + the never-succeeded live arm (§5.3b) — and says so.*
2. **Before series:** `scripts/mesh-flap-probe.py` (or the
   equivalent curl loop if the script is the deliverable
   under test — run the script itself) against the healthy
   dev peer: **30 × `depth=0` polls + 10 × full polls**,
   ≥5 min span. Report per-peer transition count
   (T→F and F→T), min/max `probe_ms`, any `error_kind`.

### 5.1 Unit proof (fake fetcher, deterministic)

In `internal/meshread` tests with injected `Fetcher` and
fake `Now`:

- success then one failure at +10s → row stays reachable,
  verbatim last-good fields;
- success then failures spanning >60s → offline row with the
  failure's `Error`/`ErrorKind` (not stale success);
- failure with **no** prior success → offline immediately
  (never-succeeded fence, §3.4);
- success after a damped period refreshes the cache
  (subsequent failure within grace damps again);
- concurrent clones race-clean (`go test -race ./internal/meshread/`).

### 5.2 Live after-series

1. **After series:** same probe, same counts/span as §5.0.2.
   Pass bar: **0 online→offline→online round-trips** for
   peers that answered at series start; any peer that goes
   offline in the series was unreachable for the full grace
   (timestamps in the series prove it).
2. **Never-succeeded arm:** a peer that has never answered
   in this process still shows offline on the first poll
   (the §2.2/§2.3 all-offline dev-peer state qualifies if
   §5.0.1 was skipped; otherwise tester may use a test-fleet
   peer id not configured anywhere… simpler: record the
   pre-refresh-go poll from §5.0.1 as this arm's evidence).
3. **Dead-host arm (optional, test fleet only):** stop ONE
   test peer (`ferriage-test-p1` only — never snake, never
   deploy by hand beyond refresh), poll: stays listed
   reachable ≤ grace, then offline; start it again, poll:
   reachable promptly. Standing-approved test-env restart
   scope; snake untouched. Skip only with recorded reason.

### 5.3 Gates

- `scripts/test.sh --fast` — **Layer 1, 6/0 required**
  (gofmt/vet/lint/go test/web lint/web test).
- `go test -race ./internal/meshread/ -count=1` PASS.
- Tier 1: `scripts/dev refresh-go`; `scripts/dev check`
  shows reachable mesh rows + honest offline lines if any.
- `scripts/dev check` mesh printer exercised in both states
  (healthy reachable + at least one offline-with-error line
  from §5.2.2 evidence).
- Diff fence = §4 table exactly (`git diff --stat`).
- No screenshots: no `web/` change (§4). If the coder
  touches `web/` at all, stop — that reopens the visual
  contract (AGENTS.md §2) and needs a re-plan.

## 6. Contract with the next slice

- On PASS: STATUS C1 row = citation point (baseline series,
  after series, grace value, never-succeeded fence). Scribe
  records in the same commit per AGENTS.md §8/§10.
- **OPEN (not gates):** (a) `StacksHandler` sibling probing
  has the same undamped boolean — measure before damping;
  (b) merged-row damping once fleet is uniformly upgraded;
  (c) `error_kind == ""` for carrier dial errors — classify
  (vocabulary decision) separately; (d) dev-peer
  `sync_status` claims success while ticket fetch fails
  (§2.3) — tracker honesty, separate slice; (e) session-256
  "roster-flap" wording ambiguity (§2.4) — if PM wants sync
  `start_sync` hysteresis measured, that's its own packet;
  (f) walk-semaphore saturation degrade (`Aggregate` returns
  self-only empty peers, meshread.go:~843) can also flicker
  *counts* — untouched here.
- Rollback: revert the meshread commit + `scripts/dev` lines;
  delete `scripts/mesh-flap-probe.py`. No state migration.
- No push/tag/release. `main` untouched.
