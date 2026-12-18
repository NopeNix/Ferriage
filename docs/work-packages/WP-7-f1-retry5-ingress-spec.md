---
date: 2026-12-18
session: 253
slug: wp7-f1-retry5-ingress-spec
topics: [WP-7, F1, retry5, ingress, D7-revert, StartSync, sig-v2, session-139]
---

# WP-7 tail F1 — retry-5 ingress spec (planner session 253, RETRY-5)

> Parent: `WP-7-f1-d7-convergence-trigger-spec.md` (250, D7 as built) +
> tester 252 record (`/tmp/wp7-evidence/F1-d7/SUMMARY.md`, FAIL on
> DELETE snake-a 126.9s >90 and STORM 4–5 `start_sync`/peer/129s;
> REVIVE PASS 10/10 ≤43.8s, zero second-deletes). **Verdict up front:
> the D7 sig term as built is REVERTED (term removed, `headTrigger`
> keeps markers-only), and the ≤90s delete bound is pursued by a
> different mechanism (§Decision): a join-cadence StartSync repair
> (candidate (c) narrowed) + a Go-side Apply-sidecar
> `DocEntries`-per-peer fix (§Q2 — the actual ingress mechanism).**
> No Rust change is required by this spec (§Gate). Interval 30s and
> join cadence frozen. **Read-only planner session: this spec is the
> only writable file.** Line cites verified this session against
> HEAD `7bb7655` + uncommitted diff (10 files incl. D7) and against
> the pinned crate `iroh-docs =0.101.0` (`iroh/Cargo.toml:8`, source
> fetched to `/tmp/iroh-docs/` for tracing — not shipped).

---

## Why

Tester 252 proves D7 as built fails both of its acceptance arms,
and code tracing this session shows both failures are structural,
not tuning issues:

1. **Storm:** at live rest the head-winner signature changes every
   tick on every peer (`head change` fires 4–5×/peer/129s,
   `storm-counts.txt`), because the sig includes `updatedAtUs`
   (`publish.go:572`) and live heads re-stamp winners every tick
   (§Q1). The unit `AtRestStormGuard` passed only because its fake
   head is static (`join_test.go:618-630`) — "stable at rest" was
   asserted in the harness, never true live.
2. **Latency unchanged:** snake-a fired `start_sync (head change)`
   at 10:58:21/51, 10:59:21/51 yet the marker ingressed only at
   11:00:21 (126.9s, byte-identical shape to pre-D7 249). Firing
   more often does not move ingress because (a) repeated
   `start_sync` in the pinned crate is *additive and gated*, not a
   reset — it neither helps nor hurts an in-flight session
   (§Q2, refutes H2-reset); and (b) the round's Apply never reads
   a remote head at all — `CarrierFetcher.GetManifest` returns
   the *local* sidecar's head for every peer
   (`carrier_fetch.go:38`), so peer→peer propagation is entirely
   sidecar doc-sync replication, whose cadence `StartSync`
   frequency does not control once the set is live.

The session-139 fence (never re-dial per tick at rest,
`publish.go:366-370,455-457`) is therefore re-asserted by
*removing* the sig term, and delete latency is attacked where the
trace says the wait actually is: replication sessions that are
not running (join-tick repair fire) and an Apply path that only
ever sees the local head (per-peer manifest read). D6/D4/D5/D1/
D2.2-retry2 predicates, wire/ledger shapes: frozen, untouched.

## Input snapshot

| Item | Frozen value | Source |
|---|---|---|
| HEAD / diff | `7bb7655` + 10 modified files incl. D7 (`publish.go`, `join_test.go` D7 test), tests green | brief; tester 252 SUMMARY |
| Fleet (252) | all-10 sha256 `b35bd194…`, iroh `d47a0534…`, 0 stale 9/9 | `F1-d7/SUMMARY.md` |
| DELETE (252) | ≤90 class: origin 10.9, p1/p2/p4/p5 43.5 PASS, **snake-a 126.9 BREACH**; ≤180: p3 43.5, snake-b/c 137.2, snake-d 147.4 PASS; fleet max 147.4 ≤300 | `F1-d7/SUMMARY.md`; `gate-run.txt` |
| DELETE contrast (249, pre-D7) | snake-a 127.5 BREACH, same ~4-tick shape (no fire until delete tick); 246: snake-a 32.8 PASS (anomaly, §Q2) | `F1-retry4/SUMMARY.md`; retry4 spec Input |
| REVIVE (252) | 10/10 ≤43.8s, zero post-PUT second-deletes, per-peer total round-deleted == 1 (D6 intact) | `F1-d7/SUMMARY.md`; `second-delete-watch.txt` |
| STORM (252) | settled idle 129s: 4–5 `start_sync`/peer, mostly `(head change)`; RSS/fd flat, delta0 | `storm-counts.txt`; `storm-rss-*.json` |
| Gate today | roster ‖ markers ‖ sig (`publish.go:478`); sig = SHA-256 over `path\x00author\x00hash\x00updatedAtUs\x00isEmpty` winners (`:542-575`) | this session |
| Crate | `iroh-docs =0.101.0`, `iroh =1.0.0` | `iroh/Cargo.toml:7-9` |
| Bound (ratified, unchanged) | ≤90s origin+direct / ≤180s others / 300s cap, delete+revive | operator instruction (250) |

**Conflicts recorded (fresh reading wins):** (i) D7 spec (250)
Root-cause claimed "marker ingress is the gating event" and that
a content-triggered re-arm repairs a stalled set — 252 refutes
the repair half: per-tick fires changed nothing (§Q2). (ii) The
`doc.rs:531` comment "Doc::start_sync REPLACES the sync set" is
**stale/wrong for the pinned crate** — 0.101 unions with stored
peers and never removes (§Q2); the Go roster-gate comment citing
session-139 dial storms (`publish.go:455-457`) is about dial
*cost*, not set semantics. (iii) Retry-4/250 specs assumed
`Apply` fetches the serving peer's head (`carrier_fetch.go:34-66`
per 250) — in fact it fetches the *local* head regardless of
`base` (§Q2); 250's "Apply does not need local ingress" is
therefore inverted for this codebase as built.

## Q1 — Sig churn root cause (what changes every tick at rest)

**Proven by code trace (deterministic):**

- **Every local file is re-`Set` every tick unless the winner is
  same-author+same-blob.** `PublishOnce` re-import loop
  (`publish.go:203-256`): a path is skipped only if (a) ledger
  origin is another peer (`:208-216`), (b) marker-winner
  lineage arm (`:223-236`), or (c) `winner.PeerID == self &&
  winner.BlobHash == blob` (`:250-252`). Otherwise
  `Backend.Set` (`:253`) → `CarrierDocBackend.Set`
  (`doc.go:56-58`) → carrier `doc_set` (`carrier.go:314-315`) →
  Rust `set_file` (`doc.rs:428-440`) → `doc.import_file`
  (`doc.rs:435`) → crate `insert_local` → `Replica::insert`
  (`sync.rs:382-403`) → `Record::new_current` stamps
  `system_time_now()` µs (`sync.rs:1034-1038,1185-1188`).
  **Every `Set` therefore mints a fresh `updatedAtUs` even for
  identical bytes** — there is no dedup in the crate insert path.
- **At rest, arms (a)/(c) do not cover the fleet's files.** (c)
  requires the *winner* to be self-authored: for any path whose
  winner is a foreign author (pulled copy that converged —
  the normal mesh state for origin-written stacks on
  non-origin peers), (c) fails unless (a) fires; (a) fires only
  when the ledger carries a non-deleted entry with a foreign
  `OriginID` for that path (`:208-216`). Paths with **no ledger
  entry** (never pulled through Apply, or pulled before origin
  tracking) and paths whose ledger entry is deleted/missing
  fall through both arms and re-`Set` every tick. Additionally
  `SetOrigins(p.Ledger.Origins())` runs per round (`:74`, D2) —
  it only affects manifest `OriginID` reporting
  (`sync.go:122-127,222`), not the skip arms above; it does not
  create cross-peer stamp churn by itself.
- **Cross-peer winner rotation is the second source.**
  `headTrigger` winner = `(UpdatedAtUs, Author, Hash)` max
  (`publish.go:553-558`, mirroring `pull.go:47-55`). When peer
  X re-`Set`s path P (fresh stamp, author X, same hash), X's row
  becomes P's winner in *every* head it replicates to; peer Y's
  next tick re-`Set`s P under author Y (if Y falls through arms
  (a)/(c)), minting a newer stamp that wins in X's head on next
  ingress, and so on. The winner tuple churns
  `(author, updatedAtUs)` every tick even though `hash` and
  `isEmpty` never change. Because the sig includes `updatedAtUs`
  (`publish.go:572`), **even a single peer re-stamping its own
  winning row changes the sig every tick** — no rotation needed.
- **Fix-shape consequence:** sig-v2 excluding `updatedAtUs`
  (`path|author|hash|isEmpty`) still churns under rotation
  (author flips X→Y→X each tick as each peer's re-stamp wins
  LWW). Excluding *author too* (`path|hash|isEmpty`) is stable
  under same-bytes re-stamps from any author — but then a
  same-hash author-change (origin attribution change, ADR 0054
  marker author) no longer fires; that is observable only via
  the markers count term / roster term, which remain.
  §Decision adjudicates; the churn simulation test (§Tests)
  must include the rotation arm, not just same-author stamps.

**Quantified from 252 logs (provable vs unlogged):**

- Provable: `head change` fired on **every** peer in the storm
  window (counts in `storm-counts.txt`), i.e. sig changed on
  ≥4–5 consecutive ticks per peer over 129s at settled rest
  (delta0: files0 bytes0 whole window). Roster-flap contribution
  is separable and smaller: `logs-total.txt` round rosters in
  11:05:25–11:07:34 show test p1/p2/p4 flip 4↔5 peers (2–3
  roster fires/peer — H3 confirmed for p1–p4 only), while
  p5/snake-a/b/c/d rosters are **constant** yet fire 4–5×
  `(head change)` — sig churn alone explains those 6 peers.
  H3 is a contributor on 4 peers, not the storm cause.
- Unlogged (cannot quantify from 252): which paths/authors
  churned (no per-path winner logging exists — `headTrigger`
  logs only the aggregate reason, `publish.go:491`); whether
  churn is own-re-stamp (arm (c)-miss) vs foreign rotation vs
  both, per path. The coder must not need this split: sig-v2
  design in §Decision is stable under *both* sources by
  construction (`path|hash|isEmpty`), and the unit churn
  simulation covers both arms deterministically.

## Q2 — Ingress mechanism (how a marker row reaches snake-a's head)

**Exact path, origin head → snake-a head:**

1. Origin `PublishOnce` emits the marker: deletes-first loop
   `Backend.Delete` (`publish.go:165`) → carrier `doc_delete`
   (`carrier.go:330-341`) → Rust `delete()` (`doc.rs:443-448`) →
   crate `delete_prefix` (`sync.rs:408-418`, `empty_current`
   stamp `sync.rs:1176`). Origin's same-round gate then fires
   `(deletion marker)` (`publish.go:477-491`) — origin emission
   ≤1 tick after DELETE (252: origin absent-flag 10.9s is the
   HTTP handler, not doc emission; first origin round after
   t0 emits).
2. The marker leaves origin's head by **exactly two sidecar
   paths**, neither of which is a Go fetch:
   - **Gossip `Op::Put`** (fast path): local insert while
     syncing broadcasts the entry to the gossip swarm
     (`live.rs:712-720` `on_replica_event` LocalInsert →
     `gossip.broadcast`); receivers `insert_remote`
     (`gossip.rs:165-184` Op::Put arm) → RemoteInsert event →
     content download queued (`live.rs:722-745`). Neighbors of
     neighbors get it via `ContentReady` broadcasts +
     `SyncReport` heads (`live.rs:560-580,640-675`).
   - **Direct doc-sync session**: `connect_and_sync` per peer
     (`live.rs:364-385`), triggered by `NeighborUp`
     (`live.rs:303-310`), `SyncReport` news (`:683-700`), or
     `join_peers` DirectJoin (`:480-486`).
   Then each holder's *next* `publish.go` round: PublishOnce
   (D4-suppressed, no re-emit) → gate (markers↑ fires) →
   `SyncOnceDetailed` Apply (`publish.go:497`).
3. **Apply does not fetch the remote head.** `SyncOnceDetailed`
   (`pull.go:284-322`) calls `fetch.GetManifest(ctx, base)` per
   peer, but `CarrierFetcher.GetManifest`
   (`carrier_fetch.go:34-66`) ignores `base` for the read: it
   calls `f.Carrier.DocEntries(ctx)` (`:38`) — the **local**
   sidecar's head (`carrier.go:290-291` `doc_entries` has no
   peer field; Rust `entries()` `doc.rs:407-424` reads the local
   `Doc`). `PerPeerFetcher` (`fetch.go:35-37`) routes by id
   class only; `GetBlob` likewise exports from the local head
   (`carrier_fetch.go:79`, `doc.rs:455-508`). **Consequence:
   Apply's delete arm (`pull.go:233-254`, ADR 0054 lineage) can
   only delete once the marker has already replicated into the
   local head.** Local ingress *is* Apply's input. This is why
   every snake peer's `round deleted` coincides with its first
   `(deletion marker)` fire (both 249 and 252): the fire is an
   *effect* of ingress (gate reads the head after PublishOnce,
   `publish.go:477`), not its cause. D7's premise — fire
   StartSync on local change to speed ingress of the *next*
   change — targets the wrong direction: local sig change
   proves ingress already happened.

**Why ~4 ticks in both 252 (per-tick fires) and 249 (rare fires)
— binding constraint adjudicated:**

- **H2-reset REFUTED by crate trace.** Repeated `start_sync`
  does not abort/replace sessions in 0.101:
  `live.rs:401-440` `start_sync` only opens the namespace if not
  already syncing (`:407-411`), **unions** the stored peer set
  (`get_sync_peers` `:414-433` — peers are only ever added,
  `register_useful_peer` on finish `:560-568`), then
  `join_peers` (`:469-490`): gossip `join` is add-if-absent
  (`gossip.rs:47-70` Occupied → `join_peers` bootstrap union),
  and each `sync_with_peer(DirectJoin)` is gated by
  `state.start_connect` (`state.rs:196-213`): if a sync to that
  peer is `Running`, the new connect is **aborted, session
  continues** (only `SyncReport` queues a resync flag,
  `state.rs:203-206`). Ferriage never calls `leave`
  (grep: no `DocLeave`/`doc_leave` caller in Go or `iroh/src`),
  so nothing tears a session down. Per-tick fires in 252 were
  therefore harmless no-ops for in-flight sessions — and
  equally useless: a fire cannot create a session the state
  machine already has, nor accelerate one it doesn't.
- **Join-cadence REFUTED as the carrier.** `joinMeshDoc`
  (`publish.go:273-347`) never calls `StartSync` and, once
  `hasPublished`, never re-imports (`:307-310` skip). Ticket
  fetch (`:286`, `fetchDocTicket :583-623`) is drift detection
  only. The 11:00:21 ingress in 252 aligns with a gossip/
  DirectJoin session completing, not with a join tick (join
  ticks are tick%3==0, `publish.go:426` — snake-a ticks at
  :21/:51 cadence put joins every :21+90s; 11:00:21 is *a*
  join-tick second but 249's 10:09:05 ingress has the same
  :05 phase with no join import either — coincidence of tick
  phase, not mechanism; no `joined/upgraded` log exists in
  either window's collected lines, and the collector keeps
  only round/start_sync/deleted lines, `logs_collect.py`).
- **Ticket TTL: no such thing.** Tickets are share-derived
  (`doc.rs:315-320` `share(Write)`) with no expiry in the Go
  path; `fetchDocTicket` re-fetches fresh each join tick.
  Ruled out.
- **Binding constraint = sidecar session liveness.** Ingress
  waits for a gossip `Put` delivery or a completing
  `connect_and_sync` session to the origin (direct) or to a
  marker holder (chained snake-b/c/d). When the session to the
  relevant peer is not running — gossip neighbor down, sync
  finished and no new `NeighborUp`/`SyncReport`, dial failing
  on the DinD host — **nothing in Go re-arms it except a
  `start_sync` call**, and a `start_sync` call only helps if
  `start_connect` admits it (Idle peer state). That is the
  repair D7 wanted, but triggered on the wrong signal: local
  sig change cannot detect a *stalled* session (no local change
  is exactly the symptom). 246's snake-a 32.8s anomaly is
  consistent: its session happened to be live (gossip `Put`
  delivered within 1 tick of origin emission) — luck of session
  state at t0, same mechanism as 249-revive 11.7s after
  delete-phase markers had re-armed every peer via the
  markers-count fire at their delete ticks.
- **Evidence/code for "session must be live":** fast peers in
  252 (p1–p5 deleted 43.5s ≈ 1–2 ticks incl. quantization)
  vs snake-a/b/c/d (137–147s): identical Go code, identical
  fire patterns by delete tick — the differentiator logged is
  only *when* ingress completed. Per-peer sidecar logs
  (`doc start_sync ok`, `sync finished`) were not collected in
  252 (collector filter, above), so session-drop vs dial-fail
  vs gossip-neighbor-down remains **unlogged** — §Decision's
  mechanism must not depend on which (§Open).

## Decision (exact — coder-executable, Go-only)

Frozen: D1, D2.2-retry2, D4, D5, D6 predicates; wire/ledger
shapes; 30s interval (`cmd/peer/main.go:103`); join cadence
(tick 1 / every 3rd, `publish.go:426`). Candidates adjudicated:

| Candidate | Verdict |
|---|---|
| (a) sig-v2 excl. `updatedAtUs` (+cooldown) | **REJECTED as the latency mechanism; sig term REVERTED entirely (see below).** `path\|author\|hash\|isEmpty` still churns under rotation (§Q1). Cooldown/min-interval would bound the storm cosmetically while keeping a trigger proved useless for ingress (§Q2). |
| (b) throttle sig-trigger to join ticks | **REJECTED.** Same useless-trigger problem at lower frequency; join-tick placement adds tick%3 quantization to a signal that fires *after* ingress anyway. |
| (c) revert sig term; unconditional `StartSync` at join ticks only | **ADOPTED (narrowed):** sig term removed; roster+markers terms kept; **plus** one unconditional repair fire at join ticks (tick 1 / tick%3==0) when `peerIDs` non-empty — bounded to ≤1 fire/90s, session-139 fence preserved (not per-tick). This is the only Go-side lever that re-arms a stalled session (`start_connect` admits when Idle, `state.rs:203-213`). Tick-1 fire already happens via sentinels; the join-tick fire makes every 3rd tick a guaranteed repair opportunity regardless of local head state. |
| (d) don't replace live set if unchanged (carrier/doc.rs) | **MOOT — no Rust needed.** Crate `start_sync` is already union+gated (§Q2); the `doc.rs:531` REPLACES comment is stale. Coder **may** fix the comment (`iroh/src/doc.rs:531-548`) — comment-only, no behavior, no gate impact; optional, not required. Do not add set-diff logic to the sidecar. |

**Plus the Apply-sidecar fix (the actual ingress-input repair,
Go-only):** `CarrierFetcher.GetManifest` must read the
**named peer's** head, not the local head. Today
`carrier_fetch.go:38` (`DocEntries` no-peer) makes Apply blind
to remote heads. The carrier IPC has no per-peer entries op
(`carrier.go:290-291`, `main.rs:670-676` `doc_entries` local
only); the Go-side remote read already exists over QUIC:
`fetchDocTicket`-style dial to the peer's `/peer/doc`-adjacent
handlers — concretely, the peer mux serves its head via the
existing manifest carrier path used by meshread
(`meshread.go:489-493` has the same local-read shape — do **not**
copy it). **Coder instruction:** add a per-peer entries fetch
reusing the carrier QUIC dial (`RoundTripBudget`,
`carrier.go:532-`) to the serving peer's existing doc-head
handler if one is exposed on the peer mux (grep
`handledoc.go` this session: handler serves ticket/namespace;
if no head handler exists, add `GET /peer/doc/entries` on the
peer mux projecting `pub.Backend.Entries` via
`docEntriesToManifest` — peer-mux only, Zone-1 authenticated,
no new wire shape beyond the existing manifest JSON), and
route `CarrierFetcher.GetManifest(base)` to it for
`KindPeerID` bases, falling back to local-head read only when
the dial fails (per-peer error tolerance, ADR 0012 — a failed
remote read must degrade to today's behavior, never abort the
round). This makes Apply's ADR 0054 lineage arm
(`pull.go:233-254`) fire on the **origin's** marker directly —
delete latency becomes origin-emission (≤1 tick) + first
direct-peer Apply tick (≤1 tick) ≈ ≤60s+poll for direct
class, **independent of sidecar replication liveness**.
Chained peers (snake-b/c/d) still converge via replication +
their own Apply against holders, within their ≤180s class;
their relied-upon path is unchanged and proven (249/252:
127–148s).

**D7 sig-term revert (exact):**

1. `publish.go:478` fire condition →
   `key != lastRoster || markers != lastMarkers || isJoinTick`
   where `isJoinTick` is the join-tick predicate already used
   at `:426` (`tick == 1 || tick%3 == 0`), hoisted to a bool
   computed once per round. Reason precedence: roster →
   `"roster change"`; markers → `"deletion marker"`; else
   `"join repair"`. Log format unchanged (`:491`).
2. `lastHeadSig` (`:389`) and its update (`:490`) **deleted**.
   `headTrigger` (`:542-575`) returns markers only (rename
   acceptable, e.g. `countDocMarkers` restored); the one
   `Entries` read in the gate is retained (markers term is
   live-proven, 249/252 delete-tick fires). Success-only state
   update for roster/markers unchanged (`:487-490` minus sig).
   Read-failure parity: `-1` markers sentinel unchanged.
3. The unconditional join-tick fire (§(c)) must respect the
   existing empty-`peerIDs` skip (`:465`) and must not update
   `lastRoster`/`lastMarkers` to values read this round unless
   the fire succeeds (same success block) — a failed join
   repair retries next join tick, not next tick (fence).
4. Comments at `publish.go:366-386,455-457,473-476,533-541`
   rewritten to state the adjudicated semantics: crate
   `start_sync` unions + gates (no reset), repeated fires are
   no-ops against Running sessions, join-tick fire is the
   bounded repair, sig term removed per 252 evidence. The
   stale REPLACES claim must not survive in Go comments.

**Why this meets both bounds (phase-bounded):** DELETE direct
≤90: origin emission ≤30s (tick phase) + direct peer's next
Apply tick ≤30s (remote-head read, no replication wait) +
poll ≈ ≤71s worst-case phase; snake-a is direct
(`[dfeba97c, origin]`, 252 classes) so covered. STORM ~0:
fires now only on roster change (live roster flap on p1–p4
gives ≤3/129s there — recorded as known residual, §Open),
marker-count change (0 at rest), or join tick (≤1/90s =
≤2 per 129s window worst case; tester storm arm §Acceptance
counts join-repair fires and expects ≤1/peer/min — see
Acceptance for the exact counting rule so this is not a
silent redefinition).

## Scope fence

- **In:** `internal/sync/publish.go` (gate + `headTrigger`),
  `internal/sync/carrier_fetch.go` (per-peer manifest read),
  peer-mux head handler if missing (`internal/sync/handledoc.go`
  or its owner — coder confirms by grep before adding),
  `internal/sync/join_test.go` (D7 test amended per §Tests).
  Optional comment-only: `iroh/src/doc.rs:531-548`.
- **Out (frozen):** D1/D2.2-retry2/D4/D5/D6 predicates in
  `publish.go:124-256` and `pull.go` Apply arms except the
  fetcher routing; wire/ledger/manifest JSON shapes (the
  per-peer head response **is** the existing `Manifest` shape);
  30s interval; join cadence; `Backend.Set/Delete/Entries`
  semantics; Rosters/gossip config; snake pins.
- **No Rust behavior change.** No new IPC op. No ADR-relevant
  wire change (manifest projection reused verbatim,
  `doc.go:97-185`).

## Tests (fail-first, then green)

Unit — `join_test.go` D7 test **amended** (recorded, not
weakened): the 5-case `TestPublishWithTracker_HeadChangeRetriggersStartSync`
becomes the retry-5 gate test:

1. **ChurnSimulationNoFire (NEW, fail-first pre-fix):** fake
   head whose winner for path P cycles every round:
   (i) same author+hash, `UpdatedAtUs` advancing (+1000/round);
   (ii) author rotating A→B→A…, hash constant, stamps
   advancing. Roster+markers constant, non-join ticks.
   **Pre-fix:** fires every round (sig churn — reproduce 252
   signature). **Post-fix:** zero fires on non-join ticks;
   exactly the join-tick repairs (test tick is 5ms in the
   harness — assert fires ⊆ join ticks, count ≤ rounds/3+1).
   This is the live-churn shape `AtRestStormGuard` missed.
2. `ContentWinnerReplacementFires` → **renamed/re-scoped**
   `JoinTickRepairFires`: content-winner replacement alone
   (hash change, roster/markers constant) must **not** fire on
   a non-join tick, and **must** fire at the next join tick.
   (Behavior change recorded: D7's content-trigger is
   deliberately removed; the join-tick arm is its replacement.)
3. `AtRestStormGuard` **kept verbatim** (static head, exactly
   tick-1 fire in 12 rounds) **plus** arm 1 above as its
   live-shape sibling — additions-only strengthening, recorded
   here per brief.
4. `MarkerBecomesWinnerFires`, `RosterFlipFires`,
   `NonWinnerArrivalDoesNotFire` **kept verbatim** (markers/
   roster terms preserved; non-winner arrival still inert —
   now trivially, no sig term).
5. **Fetcher routing (NEW):** fake backend serving two
   distinct heads (local vs "remote" via the new per-peer
   path); `CarrierFetcher.GetManifest(peerID)` returns the
   remote head's manifest (marker row present in `Deleted`),
   and a dial failure falls back to local-head behavior
   without round error. Must fail pre-fix (returns local head).

Existing suites: all `internal/sync` tests unweakened; Layer 1
6/0 (`scripts/test.sh --fast`) is the pre-commit gate. No
test may be deleted to pass; arm 2's re-scope is the single
recorded amendment.

## Acceptance (tester, live — evidence `/tmp/wp7-evidence/F1-retry5/`)

Preconditions: 10-peer verified fleet (hash-verify all-10,
0 stale 9/9, classes recorded pre-seed as in 249/252).

1. **DELETE primary:** direct class (origin + p1/p2/p4/p5 +
   snake-a) absent ≤90s **including snake-a**; ≤180 class
   ≤180s; fleet ≤300s. Phase logs collected (round/
   start_sync/deleted + new fetch-source line if added).
2. **REVIVE regression:** 10/10 within class bounds; zero
   post-PUT second-deletes (60s+ watch); per-peer total
   round-deleted == 1 (D6 intact).
3. **STORM arm:** settled idle ≥2min; `start_sync` per peer:
   `join repair` ≤1 per 90s by construction — pass threshold
   **≤2/peer/129s window with every fire reasoned**
   (`join repair` pins cadence; any `head change` reason =
   automatic FAIL, term must not exist; roster fires on
   p1–p4 counted separately and reported, not hidden).
   RSS/fd flat, delta0 files0/bytes0.
4. Unit fail-first evidence recorded (arm 1 + fetcher test
   red pre-fix, green post-fix); Layer 1 6/0.

## Gate

**Go-only ⇒ no operator gate** for implementation (window
PM-confirmed per brief). No Rust touch required; the optional
`doc.rs` comment fix does not trigger a gate. If the coder
finds the per-peer head read *cannot* be done over the
existing peer mux (no suitable handler and adding one crosses
a frozen surface), **stop and escalate** — alternatives
(per-peer `doc_entries` IPC op) are Rust-touching and gated.
That escalation path is the only gate trigger in this slice.

## Contract

State is files; peers are peers; the fetcher fallback preserves
"dead peer = offline row, never management dead" (ADR 0012);
Zone-1 unchanged (peer mux is authenticated mesh surface;
no new unauthenticated route, no payload-in-query — the
per-peer head read is a POST-style carrier dial carrying the
peer id in the dial key, consistent with ADR 0033 routing-key
allowance, mirroring `fetchDocTicket`). Session-139 fence:
maximum repair cadence 1 fire/90s/peer absent roster/marker
change — strictly stronger than pre-D7 (which allowed
unbounded roster-flap fires; unchanged here, recorded §Open).

## Open

1. **Roster flap (H3 residual):** p1–p4 rosters flap 4↔5 at
   rest (gossip presence churn, `effectivePeers`
   `cmd/peer/main.go:116-131`). Post-fix storm arm will still
   show 2–3 roster fires/peer/129s on those peers. Fixing
   presence flapping is out of this slice; if tester storm
   threshold fails on roster alone, PM decides dampening
   (e.g. roster-key hysteresis) as a follow-up — do not
   smuggle it into this slice.
2. **Why sessions stall (unlogged):** sidecar per-peer logs
   (`sync finished`, dial errors) not collected in 252.
   Tester 253+ should collect `docker logs` unfiltered for
   snake-a sidecar lines around t0 to classify dial-fail vs
   gossip-down vs finished-and-idle. The fetcher fix makes
   DELETE independent of this answer; revive/chained still
   benefit from the join-repair fire either way.
3. **Meshread same-shape bug:** `meshread.go:489-493`
   `CarrierFetcher.GetManifest` has the identical local-head
   read. Out of fence here (read-only mesh view); flag for
   PM follow-up — likely same per-peer routing fix applies.
4. **Revive latency via remote-head Apply:** revive content
   rows also become visible to direct peers via the fetcher
   fix (content winner in origin head → Apply pulls next
   tick) — expected improvement, not a gate; watch for
   pull-storm interaction with D6 arms in tester logs.
5. `doc.rs:531` REPLACES comment stale vs crate 0.101 —
   comment-only fix optional in this slice (§Decision (d)).

CHANGED_FILES: docs/work-packages/WP-7-f1-retry5-ingress-spec.md only
ROOT_CAUSE: Sig churn — sig includes updatedAtUs (publish.go:572) while PublishOnce re-Sets every non-skipped path every tick (publish.go:203-256, skip only foreign-origin :208-216 or same-author+same-hash winner :250-252) and each Set mints a fresh µs stamp (doc.rs:435 import_file → crate sync.rs:1034,1185), so own re-stamps and cross-peer winner rotation (LWW publish.go:553-558) change the sig every tick at rest on all peers (252 storm-counts; roster flap H3 only p1-p4 per logs-total); ingress — Apply never reads a remote head (carrier_fetch.go:38 local DocEntries for every base; carrier.go:290/main.rs:670 local-only), so propagation is purely sidecar replication (gossip Put live.rs:712-722/gossip.rs:165-184 + connect_and_sync live.rs:364-385), repeated start_sync neither resets nor accelerates it (union+gated start_connect state.rs:196-213, live.rs:401-490; H2-reset/ticket-TTL/join-carrier refuted), bind = session liveness, and the delete-tick (deletion marker) fire is an effect of ingress (gate reads head publish.go:477), not its cause — hence ~4 ticks in both 252 and 249.
FIX_DESIGN: REVERT D7 sig term (delete lastHeadSig publish.go:389,490; headTrigger publish.go:542-575 → markers-only; fire condition publish.go:478 → roster‖markers‖joinTick) + ADD unconditional join-tick repair fire (tick1/tick%3==0 pub.Backend.StartSync, success-only state update, ≤1/90s) in PublishWithTracker round closure; PLUS Go-only CarrierFetcher.GetManifest per-peer remote-head read (carrier_fetch.go:38 → peer-mux head handler reusing docEntriesToManifest doc.go:97-185, local fallback on dial failure) so Apply's ADR0054 arm (pull.go:233-254) acts on origin marker ≤1 tick after emission. No Rust behavior change (optional stale-comment fix doc.rs:531).
TEST_DESIGN: join_test.go D7 5-case amended+recorded: NEW ChurnSimulationNoFire (same author+hash advancing stamps AND author-rotation arms, constant roster/markers → zero non-join fires, fires ⊆ join ticks; fails pre-fix per-tick) + AtRestStormGuard kept verbatim + MarkerBecomesWinner/RosterFlip/NonWinner kept verbatim + ContentWinnerReplacement rescoped to JoinTickRepairFires (no fire non-join tick, fire at join tick) + NEW fetcher-routing test (remote head returned, dial-failure fallback); Layer1 6/0.
GATE_NEEDED: no — Go-only by design (publish.go gate, carrier_fetch.go, peer-mux handler); Rust touch only if per-peer head read proves impossible on existing mux → then yes, stop+escalate.
TESTS: none — code reading only (crate iroh-docs 0.101.0 traced from /tmp/iroh-docs/)
LIVE_PROOF: none, tester proof required
OPEN: roster-flap residual p1-p4 (2-3 fires/129s, follow-up hysteresis PM call); sidecar stall classification unlogged (collect snake-a sidecar logs next run); meshread.go:489 same local-head shape out of fence; revive-via-fetcher pull interaction watch
NEXT: PM ratifies revert+join-repair+fetcher fix → coder implements per §Decision with fail-first churn test, tester runs F1-retry5 gates (delete incl snake-a ≤90, storm arm, revive regression)
