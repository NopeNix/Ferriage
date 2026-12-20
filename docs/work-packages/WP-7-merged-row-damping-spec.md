# WP-7 — Merged-row damping (session 336 planner spec)

## 0. Operator Packet (plain)

- **Outcome you'll see:** hosts you only reach through another host
  (the far end of a chain, e.g. snake-d) stop blinking online/offline
  in the mesh list when one check in the middle misses — the same
  calm behaviour the nearby hosts already have since the host-list
  flicker fix.
- **Demo proof:** transition counts before/after from a timed live
  series (before: a far host can vanish or flip on a single missed
  poll — this planner caught one such one-poll disappearance live);
  plus a tester fault arm that stops a middle host and shows the far
  rows staying calm for up to a minute, then honestly going offline,
  then coming back on the first good check.
- **If it breaks:** a far host that really died may look online for
  up to ~1 minute longer than today, with its old "last seen" time
  frozen so you can see it is stale. Nothing else changes; nearby
  hosts behave exactly as before.
- **Tradeoff:** up to a minute of stale "online" linger for far
  hosts vs. far hosts blinking on every hiccup. Same bargain already
  accepted for nearby hosts in the earlier flicker fix.
- **My call:** extend the existing last-good memory to far (merged)
  rows with the same ~1 minute grace. Smallest sustainable change,
  reuses proven code, no new wire format, fully reversible.
- **Reversible?** Yes — one small change inside one file; undoing it
  restores today's verbatim behaviour. No data migration.

## 1. Why

### 1.1 Code classification (this session, file:line verified)

Constants and store (`internal/meshread/meshread.go`):

- `meshread.go:49-61` — `meshFlapGrace = 60 * time.Second` (line 61),
  comment: "a direct peer that answered successfully within this
  window keeps serving its verbatim last-good row on a failed probe"
  (50-53); "= one UI safety-net poll interval … and 2x meshCacheTTL
  (30s)" (53-55); "two consecutive missed polls (>=60s of failure)
  declare offline" (55-57); "Peers that have never succeeded in this
  process are NOT damped (decision 4): wiring faults stay visible
  immediately" (57-59). Reversible one-line tuning (59-60).
- `meshread.go:654-668` — `Aggregator.lastGood map[string]lastGoodEntry`
  + `lastGoodMu *sync.Mutex`; comment 654-656: "keyed by the probed
  URL/peer-id string exactly as direct probes are keyed in
  aggregate()"; survives `cloneForRequest` (657-660); evicted on
  access/write past grace (664-666).
- `meshread.go:671-676` — `lastGoodEntry{row, at}`.
- `meshread.go:689-699` `ensureLastGood()`, `702-704`
  `lastGoodLock()`, `709-743` `rememberLastGood(key,row,at)` (evicts
  `at.Sub(e.at) > meshFlapGrace` at 716-719, deep-copies slices/
  pointers 723-741), `749-765` `dampedLastGood(key,now)` (miss +
  evict past grace 760-763; "Never-succeeded peers miss here and
  stay offline (decision 4)" 747-748).
- `meshread.go:797-808` + `808-836` `cloneForRequest`: shared-mutex-
  pointer deviation logged in C1 (source ensured before copy,
  808-810; fresh cache 834, store shared 797-807).
- `meshread.go:847-853` `meshCacheTTL = 30 * time.Second`;
  `meshread.go:3165-3166` `New()` wires `lastGood` map + mutex.

Direct landing — the ONLY damping site:

- `meshread.go:1141-1168` probe fan-out; `1152` `row := probe(...)`;
  `1153-1160` comment verbatim: "direct-probe rows only, at this
  landing… Transitive merged rows below keep verbatim-merge
  semantics."; `1161-1165`: reachable → `rememberLastGood(url,row,nowFn())`,
  else `dampedLastGood(url,nowFn())` substitutes the verbatim row.
  Key = `url` (the configured sync-peer string iterated at 1141,
  `syncPeers` from 1072-1089). In the live fleet configured peers
  are peer-id strings, so the key is effectively the peer id / dial
  string — **target only, never source+target**.
- `meshread.go:2321-2415` `probe()`: `Reachable=true` only after
  `GetPeer` success (2355); `LastSeen` stamped at success (2378);
  failure row carries `Error`/`ErrorKind`/`ProbeMs` and stays
  offline (2342-2346).
- Carrier-dialed direct rows ARE damped: `fetcherFor` (1766-1771)
  swaps in `CarrierFetch` when `carrier.IsPeerID(base)`, but the
  result lands at the same 1152-1165 site, so HTTP-dialed and
  carrier-dialed *direct* (configured) peers share the store/key.
  "Carrier-dialed routed" probes for stacks (`nextHopFetcher`,
  1773-1802, `fetchRouted` 1804-…) are **not** mesh rows and never
  touch `lastGood`.

Merged/transitive landing — NO damping:

- `meshread.go:1171-1220` BFS seed: frontier = reachable direct
  rows only (1215-1220); `discovered` keyed by URL and peer_id
  (1209-1214).
- `meshread.go:1241-1276` level loop; `1267` `fetchMesh(...,depth=1,...)`
  per frontier peer (parallel, fanout-bounded 1252-1269); nil result
  → `continue // keep row as-is` (1283-1285) — a failed expand
  contributes no rows at all this poll.
- `meshread.go:1286-1296` `via := frontier[i]`; ADR 0046 verbatim
  merge comment (1287-1295): rows merge "verbatim (reachable +
  offline…) instead of re-probing every candidate from here".
- `meshread.go:1304-1489` per-row merge: dedupe by URL/peer_id
  first-report-wins (1324-1353), known-set/self guards (1356-1392),
  `rowVia`/`skipRoute` route learning (1423-1445), then
  `1446 row := rp`, `1456 row.Via = rowVia`, history trim
  (1462-1464), `LoadStatus{Depth: depth+1,…}` (1465-1470), append
  (1472), push to `nextFrontier` (1482). **No `rememberLastGood`,
  no `dampedLastGood`, no grace check anywhere in 1241-1496.**
  `Reachable`/`LastSeen`/`ProbeMs`/`Error` are whatever the
  reporting frontier peer served (its own damping applied to *its*
  direct row, if any — see §1.3 nuance).
- Wire shape: `internal/api/types.go:688-743` `PeerMeshPeer`;
  `Via` (731-738): "empty = directly dialable from the reporting
  peer; set = the row was merged from that frontier peer's expand
  response and NOT re-probed"; `LastSeen` 699, `Reachable` 690,
  `ProbeMs` 704-706.
- Handler: `meshread.go:3075-3102` `serve` (`?depth=0` → `MaxDepth=-1`
  direct-only via `parseDepth` 3051-3059), `3110-3131` `serveExpand`
  (POST, depth+known in body, ADR 0033). Both clone per request
  (3087-3093, 3119-3122) — clones share the last-good store today.

| Row class | How built | Damped today? | Key | Grace / eviction | Never-succeeded |
|---|---|---|---|---|---|
| Direct self-probed (configured peer, HTTP or carrier dial) | `probe()` 2321-2415, landed 1152-1165 | **YES** | `url` dial string (peer-id in live fleet), target only | 60s `meshFlapGrace` 61; evict on access/write 716-719, 760-762 | Honest offline immediately 747-748, 2342-2346 |
| Carrier-dialed *routed* stacks probe | `nextHopFetcher` 1773-1802 | N/A (not a mesh row) | — | — | — |
| Merged/transitive (via ≠ "") | Verbatim `rp` 1446-1472 from frontier expand (depth=1, 1267) | **NO** | — (first-report-wins dedupe by URL/peer_id 1324) | None — served exactly as reported this poll; absent entirely if expand fails/nil (1283-1285) or reporter omits it | Served offline verbatim if reporter serves offline (trusted, cf. `TestTransitiveFarRowOfflineFromReporterIsTrusted` meshread_test.go:1223) |

### 1.2 Measured live series (this session, passive, no fault injection)

Shape: deploy peer (`127.0.0.1:18080`, self `c3e30701`) full mesh +
`?depth=0` arms plus snake-a's own full mesh via read-only
`docker exec ferriage-snake-a wget -qO- http://127.0.0.1:8080/peer/mesh`.
Class mapping from response fields (types.go:731-738): `via==""` →
direct (depth 0/absent); `via!=""` → merged/transitive.

Row census (first full polls): deploy = 6 direct (test p1-p5
`13258f4b d062bf92 88f168a8 f0c8841d 3d95d98a` + snake-a `0a5525bd`)
+ 3 merged via snake-a (`dfeba97c`=snake-b, `2f0f9b5d`=snake-c,
`62da33ad`=snake-d). Snake-a view = 2 direct (`dfeba97c`, `c3e30701`)
+ 7 merged via snake-b (`2f0f9b5d`, `62da33ad`, test p1-p5).

Verbatim counts (`/tmp/wp7-evidence/mergedrow-planner/analysis.txt`):

```text
span 2026-12-20T18:10:01Z 2026-12-20T18:22:46Z 765.0
deploy-full polls 30 reachable_flips_direct 0 merged 0 presence_losses_vs_prev 2
  direct probe_ms 37 97 n 180
  merged probe_ms 30 114 n 88
deploy-depth0 polls 30 reachable_flips_direct 0 merged 0 presence_losses_vs_prev 0
  direct probe_ms 36 91 n 180
snakea-full polls 23 reachable_flips_direct 0 merged 0 presence_losses_vs_prev 9
  direct probe_ms 29 63 n 44
  merged probe_ms 36 121 n 154
TOTAL_TRANSITIONS reachable flips = 0 (direct 0, merged 0) across all arms
```

Span honesty: main loop 18:10:01Z–18:20:04Z = 603s (≥10 min) with
30 deploy-full + 30 deploy-depth0 + 15 snake-a polls; top-up
18:20:53Z–18:22:46Z added 8 snake-a polls → 23 total (≥20 arm met).
Cadence note: cycle sleep was 15s *after* ~16s of polls in early
cycles (deploy-full elapsed 15.9-16.2s while cache-cold, then
~1s cache-warm from cycle 9 — `meshCacheTTL=30s` meshread.go:853
means some planned 15s polls joined the same cached walk; polling
therefore does not prove independent probe freshness every cycle,
same caveat class as C1's baseline method).

### 1.3 The one natural event (presence loss, NOT a reachable flip)

At `2026-12-20T18:18:41Z` deploy-full returned `n=7` (vs 9 every
other poll) and snake-a-full returned `n=0` the same second:

```text
BEFORE 18:18:25Z n=9: 2f0f9b5d reachable=true via=0a5525bd last_seen=18:18:25Z probe_ms=41 depth=1
                     62da33ad reachable=true via=0a5525bd last_seen=18:18:25Z probe_ms=79 depth=1
AT     18:18:41Z n=7: 2f0f9b5d ABSENT, 62da33ad ABSENT (dfeba97c still present, via=0a5525bd, last_seen=18:18:41Z)
AFTER  18:18:57Z n=9: 2f0f9b5d reachable=true via=0a5525bd last_seen=18:18:56Z probe_ms=36
                     62da33ad reachable=true via=0a5525bd last_seen=18:18:56Z probe_ms=44
```

Snake-a logs same second (`2026/12/20 18:18:41`): its walk served
`peers=2 cause=complete` (direct-only shape) for our poll, and
deploy expand lines show `expand peer=dfeba97c… depth=1 … peers=0`
twice — i.e. the reporter's expand came back empty/marked-drained
for that one walk (consistent with the walk-semaphore/cache-degrade
shapes at meshread.go:976-993, 1283-1285; root cause NOT proven by
this planner and NOT needed for this slice). Effect on the operator:
two far hosts vanished from the list for one poll and returned the
next — the merged-row analogue of flicker, via *absence* rather
than reachable↔offline. Direct rows never vanished (always present
in all 30+30 polls, damped-or-probed at 1149/1152-1165).

Honest limits: **zero reachable flips occurred passively** in
either class. The code proof (§1.1: merged rows have no damping
call at all) is what establishes the gap; the fault arm in §5 is
what proves the fix live. Passive zero flips do NOT prove merged
rows are safe — they prove the fleet was healthy for 603s except
the 18:18:41Z expand-empty poll above.

Nuance the coder must preserve: a merged row's `reachable` is the
*reporter's* verdict. When snake-a reports snake-d, snake-a's own
row for snake-d is direct-from-snake-a and damped at snake-a
(meshread.go:1163) — so deploy's merged row inherits one layer of
upstream damping. But deploy's own walk adds none: if snake-a's
expand fails, is cache-degraded empty (976-993), times out
(`fetchMesh` nil, 2680-2682), or simply omits the row this poll,
deploy serves absence/offline immediately. Damping must therefore
live at the merging peer (every peer does this for its own view),
not rely on the reporter.

## 2. Input snapshot

- HEAD at start/end: `13bbc7e` session 335 (records only), ahead 2,
  `git status` clean at start. This spec is the only untracked write.
- Fleet start AND end (`scripts/dev check`, EXIT 0 both):
  `peers: 10 checked, 10 fresh, 0 stale, 0 unknown`, mesh `9/9 reachable`,
  bindir `90fba69aa8a500418c1535d5318fe8cf` (post-334 build, matches
  expectation), iroh `d47a05341e8ee0d3f9ad00b53e186ee9`.
- Damping constants: `meshFlapGrace=60s` meshread.go:61;
  `meshCacheTTL=30s` :853; seen-window `Total_TRANSITIONS=0`
  (direct 0 / merged 0) over 603s main span, probe_ms ranges in §1.2.
- C1 precedent: spec `WP-7-c1-host-list-flicker-spec.md` decisions
  2-4,6,7 (lines 213-269: last-good+grace, 60s default, no
  failure-kind fence, never-succeeded fence, clone-shared store);
  STATUS rows 264-267 (baseline 438.3s/0 transitions, tester
  dead-host arm: damped reachable with frozen last_seen then
  offline past grace, never-succeeded honest); carried OPEN in
  STATUS 274/278/282 lists and 335 OPEN list ("merged-row damping
  (NEXT 336 planner investigate-first)" — HANDOVER.md:9,19).
- Read first for coder: this spec; meshread.go:49-61, 654-765,
  1141-1220, 1241-1508, 3051-3131; meshread_test.go:418-495
  (transitive), 1183-1248 (verbatim merge trust), 3109-3260
  (damping harness `flapHarnessAgg`/`flapPoll` 3115-3134 — note
  harness is direct-only `MaxDepth:-1`, a merged-row harness must
  be built/adapted); types.go:688-743.

## 3. Decision

**Extend the existing last-good store to merged rows at the merge
landing (meshread.go:1446-1472), same 60s grace.** Concretely, the
coder shape (smallest sustainable; exact key mechanics below are
the spec, implementation detail free within §4):

1. On merging a row with `Reachable=true`: `rememberLastGood(key, mergedRow, nowFn())`
   where `mergedRow` is the row *as served* (post Via/history/
   LoadStatus stamping at 1456-1470 — or stamp-then-remember so the
   damped copy carries the same Via/depth shape the UI saw).
2. On merging a row with `Reachable=false`, or when a previously
   merged peer is *absent* from this poll's merge (see 4): serve
   `dampedLastGood(key, now)` verbatim if within grace, else the
   honest offline/absent result. Absence handling is REQUIRED —
   the measured 18:18:41Z failure mode is omission, not an offline
   row; damping only the offline-row branch would fix nothing that
   was measured.
3. Key: **target peer id when present, else target URL** — i.e.
   `rp.PeerID` if non-empty else `rp.URL` (cand at 1305). NOT
   source+target: the same far peer reported via two frontiers is
   one host in the UI (first-report-wins dedupe 1324-1353 already
   treats peer_id as identity); source+target would double-key one
   host and let a stale grazing copy outlive the genuine route.
   Collision check the coder must handle: direct rows key by dial
   `url` (1162) which in the live fleet IS the peer id, but in
   URL-configured fleets differs from `rp.PeerID`. A peer that is
   both direct-configured and (transitively) reported must not get
   two divergent dampings: prefer ONE canonical key function —
   if `row.PeerID != ""` key by peer_id else by url — applied at
   BOTH landings. Changing the direct key from url→peer_id when
   peer_id is known is behaviour-preserving where url==peer_id
   (live fleet) and strictly more correct elsewhere; existing C1
   tests (meshread_test.go:3136-3260) are the regression fence and
   must pass unchanged OR be updated only where the key name is
   asserted (none assert the raw key — verify).
4. Absence: remember the set of merged peer keys served reachable
   this walk; after the BFS loop (before return at 1507), for each
   remembered merged key not served this walk and within grace,
   append the damped row (with fresh `LoadStatus.DeliveredAt`/
   depth as stamped today, everything else verbatim). Past grace:
   serve nothing (today's absence) — do NOT synthesise an offline
   row for a never-served-reachable peer (never-succeeded fence).
   Bound: eviction already caps the map (709-743); merged entries
   share the same store and eviction sweep.
5. Never-succeeded merged rows: if the first-ever report of a
   target is offline/absent, serve exactly today's verbatim/
   absent result. No phantom reachability.
6. Grace: SAME `meshFlapGrace` 60s (meshread.go:61). Measurement
   argues nothing else: 0 flips passive, one omission recovered
   next poll (~16-32s later); 60s = one UI poll (C1 decision 3)
   covers a single missed/empty expand without hiding a death
   beyond a minute. A separate merged grace constant is rejected
   (two tunables, no evidence).

Alternatives rejected:

- *No-change-if-code-already-damps*: DISPROVEN by §1.1 — merged
  landing 1446-1472 has no damping call; comment 1159-1160 says
  so explicitly; measured omission 18:18:41Z confirms live.
- *Per-source damping* (key = via+target): rejected in (3) —
  identity is the target; first-report-wins already picks one
  reporter per walk; per-source keys would flicker when the
  winning frontier changes between polls.
- *UI-only smoothing*: rejected — hides the flicker in one view
  while every API consumer (and the next UI) still sees absence/
  flips; C1 precedent dampens at the meshread landing
  (WP-7-c1 spec §3 decision 2); server-side also fixes the
  measured absence, which a UI reachable-boolean smoother cannot
  (the row is not in the payload).
- *Re-probe merged targets from the merger*: rejected — ADR 0046
  verbatim-merge rationale stands (1287-1295): merger usually has
  no route to a two-hop target; re-probing would mark it offline
  and discard the reporter's correct answer.

**ADR verdict: NONE.** Internal `meshread` only; no wire change
(`PeerMeshPeer` unchanged, types.go:688-743), no state-sync/
snapshot/identity change, no new endpoint. Damped merged rows are
byte-shaped exactly like previously served merged rows (verbatim
store precedent, C1 decision 2).

## 4. Scope fence

IN (exact, verified this session):

- `internal/meshread/meshread.go` — damping store helpers
  (654-765, reuse as-is, extend canonical-key helper if adopted),
  direct landing (1152-1165, key canonicalisation only if needed),
  BFS merge landing (1446-1472 + post-loop absence sweep before
  1507), `meshFlapGrace` comment (49-61, extend "direct" wording).
- `internal/meshread/meshread_test.go` — new merged-row damping
  tests beside 3109-3260; possibly a transitive harness modelled
  on 418-495 / 1183-1248 fakes. EXISTING tests unchanged except a
  proven key-name assertion (none known).

OUT (pins — do not touch):

- `meshRead` peers contract: handler/watch: `Handler.serve`/
  `serveExpand` (3075-3131), `parseDepth` (3051-3059), `GetMesh`
  fetchers (307-…, 438-…; POST-expand ADR 0033 payloads), wire
  types `internal/api/types.go:688-756`. No measurement forces
  otherwise: the defect is entirely inside the aggregator landing.
- `StacksHandler` damping (2417-…): separate C1-carried OPEN,
  untouched (its rows are per-peer stack lists, not host rows).
- BFS/dedupe/route semantics: first-report-wins (1324-1353),
  skipRoute (1423-1424), Routes writes (1433-1445), frontier
  expansion (1482), `fetchMesh` budgets/`routedCallBudget`
  (2668-2740, session 333 fix), cache/semaphore (847-1024).
  Damping must not write Routes, must not resurrect a route for an
  absent peer, and must not extend `nextFrontier` for a damped
  row (absence ≠ expandable — nextFrontier stays exactly as today:
  only rows actually merged this poll at 1482).
- `cloneForRequest` sharing (797-836): reuse, do not redesign.
- No UI/web change, no scripts change, no restart of any container
  by planner/coder (tester owns live arms per §5).

Stopping rule: if the coder finds absence-sweep at the merger
cannot be bounded by the existing store eviction (it can — same
map, same sweep), STOP and return to planner rather than adding a
second store.

## 5. Acceptance proof

### 5.1 Coder unit proof (new tests, `internal/meshread/meshread_test.go`)

Red-first (old code must FAIL the merged tests), then green:

1. **Merged damped within grace**: reporter serves reachable far
   row at T; reporter then serves it offline at T+10s (fake clock,
   harness style of 3115-3134 but transitive — two Aggregators or
   fake fetchers: direct peer B whose GetMesh reports far peer C).
   Merged row at T+10s: `Reachable=true`, verbatim fields incl.
   frozen `LastSeen`, `Via` preserved, `Error==""`.
2. **Merged expires after grace**: silent/offline at T+61s →
   honest offline row (reporter verbatim) with its Error; and the
   absence variant: reporter omits C at T+61s → C absent (no row).
3. **Merged absence within grace** (the measured 18:18:41Z mode):
   reporter omits C (or whole expand empty/nil at the merger) at
   T+10s → merger still serves C's verbatim reachable row with
   frozen `LastSeen`; at T+61s omission → C absent.
4. **Never-succeeded merged honest**: first report offline (and
   first report absent) → offline/absent immediately, still so at
   +5s/+30s (mirror `TestMeshreadDampingNeverSucceededOfflineImmediately`
   meshread_test.go:3184-3201).
5. **Refresh**: reachable again at T+50s with new `LastSeen`/
   version → store refreshed; failure at T+80s (30s after refresh)
   damps again (mirror 3203-3238).
6. **Direct regression**: existing C1 tests 3136-3260 pass
   unchanged (direct key canonicalisation, if adopted, must not
   change their outcomes).
7. **No route/frontier side effects**: damped-absent row creates
   no `Routes` entry and is not added to `nextFrontier` (assert
   expand call counts / `ResolveTarget` as the transitive tests
   at 418-495 do).

Gate: `go test ./internal/meshread/ -run Damping -count=1 -race`
clean; full `scripts/test.sh --fast` Layer 1 **6/0** (pre-commit
hook per AGENTS.md §10).

### 5.2 Tester live proof (fault arm — tester executes, planner did not)

Environment: dev fleet as-is (bindir `90fba69a…` refreshed by coder
via `scripts/dev refresh-go` Tier-1; snake chain deploy→snake-a→
snake-b→snake-c→snake-d gives merged rows at deploy for b/c/d and
at snake-a for c/d + test peers). Pre-arm baseline: 5 deploy-full
polls, all 9 rows reachable (quote them).

Arm A — stop a transitive SOURCE (the measured failure mode):
`docker stop ferriage-snake-a` (tester/tier-2, dev only). Poll
`curl -s http://127.0.0.1:18080/peer/mesh` every ~15s for ≥150s
(timestamped lines, same shape as §1.2). Expected post-fix:
snake-a's own direct row damps per C1 then goes offline (existing
behaviour, control); merged rows `dfeba97c`(b) / `2f0f9b5d`(c) /
`62da33ad`(d) via snake-a stay `reachable=true` with FROZEN
`last_seen` (the last pre-stop value) for ≤60s from stop, then are
absent (or honest) — quote the transition poll verbatim with
timestamps proving the ≤~75s bound (60s grace + one poll cadence
+ meshCacheTTL join slop). Pre-fix comparison (optional but
decisive): same stop on the pre-fix binary shows merged rows
absent/offline at the FIRST post-stop poll.
Restart: `docker start ferriage-snake-a`; merged rows back
reachable on the first poll after snake-a's expand serves again
(quote it; allow one cache-TTL poll of lag, ≤~45s, say so).

Arm B — stop a merged TARGET only (discriminator): `docker stop
ferriage-snake-d` with snake-a/c up. Merged row `62da33ad` at
deploy (and at snake-a) must: stay damped≤60s frozen, then flip
to reporter's honest offline (reachable=false with error) — NOT
vanish silently before grace, NOT stay reachable past ~75s.
Restart snake-d → reachable on first re-report.
(Arm B proves reporter-upstream damping + merger damping compose
without double-grace: total linger must be ≤~75s from stop, not
~120s. If it measures ~120s, that is a FINDING — spec decision:
acceptable only if quoted and PM accepts; preferred is ≤75s
because snake-a's damped row already carries frozen last_seen and
deploy keys its entry at merge-serve time… coder note: to land
≤75s, key merged entry `at` by the row's own `LastSeen` when
parseable, else merge time. Choose at implementation, prove live.)

Warmup guard (335 carried watch): first poll after refresh-go may
show expand/stacks timeouts for non-snake peers — discard the
first 60s after any restart before counting transitions, quote
`walkLog` lines if seen.

Close gates: Layer1 6/0; `scripts/dev check` EXIT 0, `10 fresh`,
mesh 9/9, bindir quoted; transition counts quoted verbatim
(`TOTAL_TRANSITIONS` pre/post per class, direct vs merged);
`git status` shows only meshread.go + meshread_test.go (+ records
by scribe). No push (operator-gated).

## 6. Contract + OPENs carried

After this slice, next work may assume: merged rows in every
peer's mesh view are damped with the same 60s last-good grace as
direct rows (offline-after-grace or absence-after-grace, frozen
`last_seen` while damped, never-succeeded stays honest), keyed by
target identity, with no wire change and no route/frontier side
effects.

Citation for close (scribe): STATUS rows for sessions 336-339
(planner/coder/tester/scribe) per spec §5 — defined exactly as:
§5.1 unit tests 1-7 green (red-first shown) **and** §5.2 Arm A
merged rows damped ≤grace-then-absent + restart recovery **and**
Arm B linger quoted ≤~75s (or PM-accepted finding) **and**
Layer1 6/0 + dev check EXIT 0. Neither half alone closes it.

OPENs carried (unchanged by this spec): snake-d routed budget
CLOSED-BY-SNAKED-HUNT (335) stays closed; warmup log-nuance watch
(334/335); `StacksHandler` damping; preserved-old-mtime by design;
D6 skew; roster wording; walk-semaphore; UI version-skew;
Save&Deploy accepted-as-is; dev-check frozen-annotation;
mesh-gating candidate; `handler.go:228` comment; generator-comment
+ gen-wiring candidates. Push pending operator word (ahead 2 at
spec time). Evidence: `/tmp/wp7-evidence/mergedrow-planner/`
(series.jsonl, series-topup.jsonl, analysis.txt, code-*.txt,
devcheck-{start,end}.txt, probe-*.json).
